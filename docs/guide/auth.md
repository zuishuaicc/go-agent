# 认证与安全：JWT / 加密

本章实现一套生产可用的登录鉴权：密码不存明文、双 Token、可主动吊销、接口鉴权中间件、API Key 落库加密。对应源码：`internal/security/`、`internal/service/auth.go`、`internal/api/middleware.go`。

## ① 先搞懂 4 个概念

| 概念 | 白话解释 | 项目用法 |
|---|---|---|
| **哈希（bcrypt）** | 把密码变成不可逆的乱码，登录时用同样的算法验证 | 用户密码存 `password_hash` |
| **JWT** | 一段带签名、防篡改的令牌，服务端不用查库就能知道"你是谁" | 放在 `Authorization: Bearer <token>` |
| **双 Token** | Access 短命（15 分钟）随身带；Refresh 长命（7 天）只用来换新 Access | Access 内存保存，Refresh 存 localStorage |
| **白名单** | 签发的 Refresh Token 记在 Redis，登出/刷新即删，实现主动吊销与一次性轮换 | `nx:auth:refresh:<userID>` Set |

为什么要双 Token？Access 短命即使泄露损失小；Refresh 存在服务端可吊销，用户不用频繁重新登录。

## ② 密码：bcrypt 哈希

注册与登录的完整实现都在 `internal/service/auth.go`：

- 同一个密码每次 Hash 结果都不同（自带随机盐），所以数据库里看不到明文、无法反推；
- **永远不要自己写加密算法存密码**，也不要用 MD5/SHA256（可被彩虹表/暴力破解），用 bcrypt/argon2；
- 注册规则：用户名 3~64 字符、邮箱格式、密码 12~72 字节；第一个注册的用户自动成为 `admin`。

完整 `internal/service/auth.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/redis/go-redis/v9`（`v9.22.0`）、`golang.org/x/crypto`（`v0.55.0`）、`gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get github.com/redis/go-redis/v9@v9.22.0 golang.org/x/crypto@v0.55.0 gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/auth.go

## ③ 签发与校验 JWT

`internal/security/jwt.go` 完整实现（包含 `Generate`、`Parse`、随机 `jti`、issuer 区分与过期处理）：

> **依赖安装**：本文件导入了第三方包 `github.com/golang-jwt/jwt/v5`（`v5.3.1`）。自己新建模块时，先执行 `go get github.com/golang-jwt/jwt/v5@v5.3.1` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/security/jwt.go

校验时要点：
- 必须校验签名算法是 HMAC（防 `alg=none` 攻击）；
- 按 `isRefresh` 检查 `Issuer` 是哪种令牌（`nexus-agent` / `nexus-agent:refresh`）；
- 过期返回 `jwt.ErrTokenExpired`，上层统一转「凭证失效」。

## ④ 刷新与登出：Redis 白名单 + 一次性轮换

登录成功把 refresh token 加入 Redis Set 白名单（下面两段均摘自上文完整 `auth.go`，便于单独阅读关键逻辑）：

```go
func (s *AuthService) StoreRefreshToken(ctx context.Context, userID int64, token string, ttl time.Duration) error {
    key := refreshKey(userID) // "nx:auth:refresh:" + userID
    pipe := s.rdb.Pipeline()
    pipe.SAdd(ctx, key, token)
    pipe.Expire(ctx, key, ttl)
    _, err := pipe.Exec(ctx)
    return err
}
```

刷新时旧 refresh 必须一次消费、换发新的一对 token。用 Lua 脚本保证原子性，防止并发刷新互相踢掉：

```lua
-- KEYS[1] = 白名单 key；ARGV[1] = 旧 token；ARGV[2] = 新 token；ARGV[3] = TTL(ms)
if redis.call('SREM', KEYS[1], ARGV[1]) == 0 then
    return 0                       -- 旧 token 不在白名单：无效/已用过/反复重放
end
redis.call('SADD', KEYS[1], ARGV[2])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return 1
```

登出只需 `DEL` 该用户的白名单 key，所有 refresh token 一起失效。

> 前端因此要做"刷新单飞"：多个请求同时 401，只允许一个去 refresh，其余等结果，否则后发的会把先到的换掉（见[前端章节](/guide/frontend#_3-http-请求层与-401-自动刷新)）。

## ⑤ 中间件：Auth 与 AdminOnly

`internal/api/middleware.go` 完整源码（包含 CORS、Recovery、访问日志、Tracing、Auth、AdminOnly 以及错误包络常量）：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/middleware.go

Handler 里取当前用户 ID、判断管理员的辅助函数在 `internal/api/handler.go`，完整源码：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler.go

认证组与用户/管理组路由注册在 `internal/api/router.go`，完整源码：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/prometheus/client_golang`（`v1.24.1`）、`github.com/prometheus/common`（`v0.71.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/prometheus/client_golang@v1.24.1 github.com/prometheus/common@v0.71.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/router.go

## ⑥ 敏感配置加密：AES-256-GCM

模型供应商的 `api_key` 要落库给后端调用模型用，不能明文存。`internal/security/encryption.go` 用主密钥（`NX_SECRET_KEY`）派生 AES-256 密钥，加密后存 `base64(nonce + 密文)`。完整实现：

<<< @/examples/reference/backend/internal/security/encryption.go

写入时 Encrypt，调用模型前 Decrypt。主密钥只在环境变量里，不存数据库——数据库泄露也拿不到 API Key。

## ⑦ 其它安全细节

- **输入清洗**（`security/sanitizer.go`）：去掉零宽字符等绕过手段；
- **Prompt 注入防护**（`security/prompt_guard.go`）：对用户输入和检索到的资料做标记/隔离；
- **只读 SQL 工具**：`db_query` 仅允许 SELECT（见工具章节）；
- **SSE 令牌只走 Header**：不把 token 放 URL 查询参数，避免进浏览器历史和访问日志；
- **生产校验**：`NX_ENV=prod` 时拒绝默认 JWT secret / AES key / 两者相同。

## ⑧ 本章验收

> 以下验收基于**完整后端**（`backend/` 已补全、依赖已安装、容器与 `make migrate` 已完成；若用独立示例，见本章末尾的 `ch06-auth`）。把示例密码换成你 `make migrate` 时设置的 `NX_SEED_ADMIN_PASSWORD`。

```bash
# 1. 登录拿 token
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"你的密码"}'

# 2. 带 token 访问受保护接口
curl -s http://localhost:8080/api/v1/me -H "Authorization: Bearer <access_token>"

# 3. 不带 token 应返回 401
curl -s -o /dev/null -w '%{http_code}\n' http://localhost:8080/api/v1/me

# 4. 用 refresh_token 刷新（旧 token 随即失效）
curl -s -X POST http://localhost:8080/api/v1/auth/refresh \
  -H 'Content-Type: application/json' \
  -d '{"refresh_token":"<refresh_token>"}'
```

## ⑨ 常见坑

| 问题 | 说明 |
|---|---|
| 刷新接口 401 | refresh token 过期、已被使用过（一次性轮换）或已登出 |
| 密码一直提示错误 | 长度必须在 12~72 字节；或旧库里的老密码哈希格式不兼容 |
| 改了 `NX_SECRET_KEY` 后模型调用报解密失败 | 之前加密的 API Key 解不开了，需要回「模型管理」重新填写 |
| 前端刷新偶尔被踢出 | 并发 refresh 没做单飞；后端 refresh 是一次性原子轮换 |

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch06-auth/`，按真实语义实现：注册参数校验（用户名 3~64 字符、合法邮箱、密码 12~72 字节）、首个用户自动成为 `admin`、bcrypt 密码哈希、JWT 双 Token（issuer 区分、`uid` claims）、Refresh Token 一次性轮换（内存白名单模拟 Redis Set）与鉴权中间件。

依赖安装：示例用到 Hertz、`github.com/golang-jwt/jwt/v5`、`golang.org/x/crypto/bcrypt`，统一模块 `docs/examples/go/go.mod` 已声明；完整后端 `auth.go` 还会使用 `github.com/redis/go-redis/v9`。首次运行先 `go mod download`：

```bash
cd docs/examples/go
go mod download
go run ./ch06-auth
```

<details>
<summary>如果是在自己的空模块里逐个补依赖</summary>

```bash
go get github.com/cloudwego/hertz@v0.10.6
go get github.com/golang-jwt/jwt/v5@v5.3.1
go get golang.org/x/crypto@v0.55.0
# 完整后端还需要 Redis 客户端
go get github.com/redis/go-redis/v9@v9.22.0
```

</details>

另开终端执行（示例进程默认监听 `:8081`）：

```bash
curl -s -X POST http://127.0.0.1:8081/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","email":"alice@example.com","password":"secret123456"}'
# {"code":0,"message":"ok","data":{"id":1,"username":"alice","email":"alice@example.com","role":"admin"}}

LOGIN=$(curl -s -X POST http://127.0.0.1:8081/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"secret123456"}')
echo "$LOGIN"

ACCESS=$(echo "$LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["access_token"])')
REFRESH=$(echo "$LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["refresh_token"])')
curl -s http://127.0.0.1:8081/api/v1/me -H "Authorization: Bearer $ACCESS"
# {"code":0,"message":"ok","data":{"role":"admin","user_id":1,"username":"alice"}}

# 刷新一次成功，旧 refresh token 随即失效
curl -s -X POST http://127.0.0.1:8081/api/v1/auth/refresh \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"
curl -s -X POST http://127.0.0.1:8081/api/v1/auth/refresh \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"
# 第二次返回 {"code":20103,"message":"invalid refresh token"}

curl -s http://127.0.0.1:8081/api/v1/me
# {"code":20101,"message":"未登录"}
```

完整 `main.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/golang-jwt/jwt/v5`（`v5.3.1`）、`golang.org/x/crypto`（`v0.55.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/golang-jwt/jwt/v5@v5.3.1 golang.org/x/crypto@v0.55.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/ch06-auth/main.go

下一章让模型开口说话：[LLM 网关](/guide/llm)。

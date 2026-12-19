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

注册时（`internal/service/auth.go`）：

```go
hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
u := &model.User{Username: in.Username, Email: in.Email, PasswordHash: string(hash)}
```

登录时：

```go
if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
    return nil, errcode.ErrLoginFailed
}
```

- 同一个密码每次 Hash 结果都不同（自带随机盐），所以数据库里看不到明文、无法反推；
- **永远不要自己写加密算法存密码**，也不要用 MD5/SHA256（可被彩虹表/暴力破解），用 bcrypt/argon2。

注册规则：用户名 3~64 字符、邮箱格式、密码 12~72 字节；第一个注册的用户自动成为 `admin`。

## ③ 签发与校验 JWT

`internal/security/jwt.go` 核心代码（可复制理解，完整实现见源码）：

```go
type Claims struct {
    UserID   int64  `json:"uid"`
    Role     string `json:"role"`
    Username string `json:"username"`
    jwt.RegisteredClaims
}

func (m *JWTManager) Generate(userID int64, role, username string) (*TokenPair, error) {
    now := time.Now()
    // Access Token：issuer=nexus-agent
    access := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
        UserID: userID, Role: role, Username: username,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(now.Add(m.accessTTL)),
            IssuedAt:  jwt.NewNumericDate(now),
            Issuer:    "nexus-agent",
            ID:        newTokenID(),
        },
    })
    accessStr, _ := access.SignedString(m.secret)

    // Refresh Token：issuer=nexus-agent:refresh（区分类型，防止拿 Access 当 Refresh）
    refresh := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
        UserID: userID, Role: role, Username: username,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(now.Add(m.refreshTTL)),
            IssuedAt:  jwt.NewNumericDate(now),
            Issuer:    "nexus-agent:refresh",
            ID:        newTokenID(),
        },
    })
    refreshStr, _ := refresh.SignedString(m.secret)
    return &TokenPair{AccessToken: accessStr, RefreshToken: refreshStr,
        ExpiresIn: int64(m.accessTTL.Seconds()), UserID: userID}, nil
}
```

校验时要点：
- 必须校验签名算法是 HMAC（防 `alg=none` 攻击）；
- 按 `isRefresh` 检查 `Issuer` 是哪种令牌；
- 过期返回 `jwt.ErrTokenExpired`，上层统一转「凭证失效」。

## ④ 刷新与登出：Redis 白名单 + 一次性轮换

登录成功把 refresh token 加入 Redis Set 白名单：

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

> 前端因此要做"刷新单飞"：多个请求同时 401，只允许一个去 refresh，其余等结果，否则后发的会把先到的换掉（见[前端章节](/guide/frontend#③-http-请求层401-自动刷新)）。

## ⑤ 中间件：Auth 与 AdminOnly

`internal/api/middleware.go`（可复制，作用是解析 Header 中的 Bearer Token 并把 `Claims` 放入请求上下文）：

```go
func Auth(jwt *security.JWTManager) app.HandlerFunc {
    return func(ctx context.Context, c *app.RequestContext) {
        auth := string(c.GetHeader("Authorization"))
        token := ""
        if strings.HasPrefix(auth, "Bearer ") {
            token = strings.TrimPrefix(auth, "Bearer ")
        }
        if token == "" {
            abort(c, 401, errUnauthorized)
            return
        }
        claims, err := jwt.Parse(token, false)
        if err != nil {
            abort(c, 401, errTokenInvalid)
            return
        }
        c.Set("auth_claims", claims)
        c.Next(ctx)
    }
}

func AdminOnly() app.HandlerFunc {
    return func(ctx context.Context, c *app.RequestContext) {
        if !isAdmin(c) {
            abort(c, 403, errForbidden)
            return
        }
        c.Next(ctx)
    }
}
```

Handler 里这样取当前用户：

```go
func userID(c *app.RequestContext) int64 {
    if claims, ok := c.Get("auth_claims").(*security.Claims); ok {
        return claims.UserID
    }
    return 0
}
```

路由注册（`router.go`）：

```go
auth := v1.Group("/auth")
auth.POST("/login", h.Login)
auth.POST("/refresh", h.Refresh)
auth.POST("/logout", Auth(jwt), h.Logout)

user := v1.Group("", Auth(jwt))          // 这一组都要登录
admin := v1.Group("/admin", Auth(jwt), AdminOnly())
```

## ⑥ 敏感配置加密：AES-256-GCM

模型供应商的 `api_key` 要落库给后端调用模型用，不能明文存。`internal/security/encryption.go` 用主密钥（`NX_SECRET_KEY`）派生 AES-256 密钥，加密后存 `base64(nonce + 密文)`：

```go
func (e *Encryptor) Encrypt(plain string) (string, error) {
    nonce := make([]byte, e.gcm.NonceSize())
    io.ReadFull(rand.Reader, nonce)
    ct := e.gcm.Seal(nonce, nonce, []byte(plain), nil)
    return base64.StdEncoding.EncodeToString(ct), nil
}
```

写入时 Encrypt，调用模型前 Decrypt。主密钥只在环境变量里，不存数据库——数据库泄露也拿不到 API Key。

## ⑦ 其它安全细节

- **输入清洗**（`security/sanitizer.go`）：去掉零宽字符等绕过手段；
- **Prompt 注入防护**（`security/prompt_guard.go`）：对用户输入和检索到的资料做标记/隔离；
- **只读 SQL 工具**：`db_query` 仅允许 SELECT（见工具章节）；
- **SSE 令牌只走 Header**：不把 token 放 URL 查询参数，避免进浏览器历史和访问日志；
- **生产校验**：`NX_ENV=prod` 时拒绝默认 JWT secret / AES key / 两者相同。

## ⑧ 本章验收

```bash
# 1. 登录拿 token
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"NexusAgent@2026!"}'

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
| 改了 `NX_SECRET_KEY` 后模型调用报解密失败 | 之前加密的 API Key 解不开了，需要回管理后台重新填写 |
| 前端刷新偶尔被踢出 | 并发 refresh 没做单飞；后端 refresh 是一次性原子轮换 |

下一章让模型开口说话：[LLM 网关](/guide/llm)。

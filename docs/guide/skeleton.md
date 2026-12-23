# 工程骨架：配置 / 日志 / HTTP

本章从空目录搭起后端骨架：能读配置、打日志、启动 HTTP 服务、统一返回格式。对应源码：`backend/cmd/server/main.go`、`internal/config/`、`internal/api/`。

## ① 初始化模块与目录

```bash
mkdir -p backend && cd backend
go mod init github.com/zuishuaicc/go-agent
```

推荐目录结构（分层的目的是**每层只干一件事**）：

```text
backend/
├── cmd/                 # 可执行程序入口（main 包）
│   ├── server/          # API 服务
│   ├── worker/          # 异步任务消费者
│   ├── cli/             # 终端聊天客户端
│   └── migrate/         # 数据库迁移工具
├── configs/config.yaml  # 配置文件
├── migrations/          # SQL 版本化迁移
├── deployments/         # compose / Dockerfile / Prometheus / Grafana
└── internal/
    ├── config/          # 读写配置
    ├── api/             # HTTP 协议层：路由、Handler、中间件
    ├── service/         # 业务编排层
    ├── repo/            # 数据访问层（GORM）
    ├── model/           # 数据结构（表模型 + 请求响应模型）
    ├── llm/ tool/ agent/ rag/ workflow/ memory/ mcp/ a2a/
    ├── infra/           # PG / Redis / Milvus / MinIO 连接
    ├── security/        # JWT / 加密 / 输入清洗
    ├── observability/   # 日志 / 追踪 / 指标
    └── pkg/             # 通用小工具：错误码、响应、分页、SSE
```

> 依赖方向只能自上而下：`api → service → repo/model`，以及 `service → 领域组件(llm/tool/agent...)`。**禁止反向依赖**，否则会出现循环引用且难以测试。

初始化模块后，先安装 Go 依赖。这里要区分两种运行目标：

**方式 A：直接运行本章的完整示例（推荐）**

本章示例是统一模块 `docs/examples/go` 下的 `ch04-skeleton`，依赖已经写在 `docs/examples/go/go.mod` 里：

```bash
cd docs/examples/go
go mod download
go run ./ch04-skeleton
```

**方式 B：在自己的 `backend/` 空项目里从零写**

只复现本章最小骨架（Hertz + Viper + Zap），在你的 `backend/` 目录执行：

```bash
go get github.com/cloudwego/hertz@v0.10.6
go get github.com/spf13/viper@v1.21.0
go get go.uber.org/zap@v1.28.0
```

如果要继续编译本章后文嵌入的**完整参考源码**（`cmd/server/main.go`、`internal/api/router.go`、`internal/api/middleware.go` 等），还需要更多第三方依赖：

```bash
go get \
  github.com/cloudwego/hertz@v0.10.6 \
  github.com/spf13/viper@v1.21.0 \
  go.uber.org/zap@v1.28.0 \
  gorm.io/gorm@v1.30.0 gorm.io/driver/postgres@v1.5.0 \
  github.com/golang-jwt/jwt/v5@v5.3.1 golang.org/x/crypto@v0.55.0 \
  github.com/prometheus/client_golang@v1.24.1 github.com/prometheus/common@v0.71.0 \
  go.opentelemetry.io/otel@v1.46.0 \
  go.opentelemetry.io/otel/sdk@v1.46.0 \
  go.opentelemetry.io/otel/trace@v1.46.0 \
  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp@v1.46.0 \
  github.com/redis/go-redis/v9@v9.22.0
```

> 完整后端的全部直接依赖（含 Milvus/MinIO/Docker SDK/PDF 等）汇总在[环境搭建 → 安装 Go 模块依赖](/guide/env#安装-go-模块依赖)。依赖版本以仓库 `backend/go.mod` 为准；直接复制仓库现成 `go.mod` / `go.sum` 后，只需执行一次 `go mod download`，不需要逐条 `go get`。
>
> 注意：`go get` / `go mod tidy` 只能补第三方模块，不能替你在项目内创建 `internal/security`、`internal/service` 等目录。本章完整参考源码依赖整个后端目录树；如果只是照本章敲代码，请以 `ch04-skeleton` 为准，或复制完整的 `backend/` 后再编译。遇到 `no required module provides package ...` / `BrokenImport` 就是缺少上面某条依赖或缺少本地包。
>
> **不想翻源码找文件？** 完整后端的所有文件（`cmd/`、`internal/`、`configs/`、`migrations/`、`deployments/`、`go.mod`、`go.sum` 等）都已按目录收录在[完整后端源码（可直接复制）](/appendix/source)，直接在那页复制即可。

## ② 配置：YAML + 环境变量覆盖

配置文件 `configs/config.yaml` 的完整内容如下（仓库路径 `backend/configs/config.yaml`；示例模块里放在 `docs/examples/go/configs/config.yaml`，与仓库文件逐字一致）：

<<< @/examples/go/configs/config.yaml

对应的配置加载代码 `internal/config/config.go` 全文（仓库路径 `backend/internal/config/config.go`；示例模块里放在 `docs/examples/go/internal/config/config.go`，同样与仓库源码逐字一致）：

> **依赖安装**：本文件导入了第三方包 `github.com/spf13/viper`（`v1.21.0`）。自己新建模块时，先执行 `go get github.com/spf13/viper@v1.21.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/internal/config/config.go

加载流程：定位 `configDir`（为空时尝试 `configs/` 和可执行文件旁的 `configs/`）→ 读取 `config.yaml` → 合并可选的 `config.<env>.yaml` → 用 `NX_` 环境变量覆盖（配置键里的 `.` 映射成 `__`）→ 解码到 `Config` → `validate` 做生产环境密钥校验。

**为什么这么设计**：本地开发用 YAML 方便看；容器/生产通过环境变量注入密钥，不用改文件。例如在示例模块里覆盖端口：

```bash
cd docs/examples/go
NX_HTTP__PORT=9090 go run ./ch04-skeleton
```

> `NX_HTTP__PORT=9090 make run` 这种写法只适用于**已经拥有完整 `backend/`** 的情况（完整后端才有 `Makefile` 和 `cmd/server`）；只学完本章时 `backend/` 里还没有 `Makefile`，请用上面的 `docs/examples/go` 示例验收。

生产模式还会校验：`NX_ENV=prod` 时 JWT secret 与 secret_key 必须 ≥32 字符、不能是默认值且互不相同。

## ③ 日志：zap 结构化日志

不要用 `fmt.Println` 打业务日志。用 `zap` 输出 JSON，方便日志系统检索。最小用法：

```go
logger, _ := zap.NewProduction()
defer logger.Sync()
logger.Info("server started", zap.String("port", "8080"))
// {"level":"info","ts":1766239428.130,"caller":"ch04-skeleton/main.go:12","msg":"server started","port":"8080"}
```

但业务代码不应在每个文件里重复 `zap.NewProduction()`。本项目统一封装在两层：

- `internal/observability/logger/logger.go`：初始化全局 logger，支持 `level` / `format`（JSON 或 console）、error 级别自动带堆栈，并提供 `TraceID` 字段构造方法；
- `internal/observability/log.go`：给业务层用的 `LogInfo` / `LogWarn` / `LogError`，参数是 `key, value` 字符串对。直接用 zap 时，每个字段都要手写 `zap.String("k", "v")` / `zap.Int("n", 1)` 这类 `zap.Field` 构造；`log.go` 把这些构造统一封装进 `kvToFields`，业务代码只传字符串键值即可。

两种写法对比：

```go
// 直接调 zap：每个字段都要构造一次 zap.Field
logger.L().Info("request failed",
    zap.String("code", "90001"),
    zap.String("path", "/api/v1/demo"),
)

// 用 log.go 的快捷封装：只写 key, value 字符串对
observability.LogInfo("request failed", "code", "90001", "path", "/api/v1/demo")
```

> 快捷封装的参数都是字符串，值会统一成为 JSON 字符串。需要数字、耗时、`error` 等强类型字段时，仍用 `logger.L()` + `zap.Int` / `zap.Duration` / `zap.Error`。

启动时初始化一次，然后业务代码直接调用：

```go
logger.Init(cfg.Log.Level, cfg.Log.Format)

observability.LogInfo("nexus-agent server started", "port", cfg.HTTP.Port, "env", cfg.Env)
observability.LogError("agent llm call failed", "err", err.Error())
```

需要 `error`、`time.Duration`、数字等强类型字段时，直接用 `logger.L()`：

```go
logger.L().Info("llm call",
    logger.TraceID(traceID),
    zap.String("model", model),
    zap.Duration("elapsed", time.Since(start)),
)
```

> `logger.TraceID(id)` 只是构造 `trace_id` 字段，调用方需要显式传进去；它不会自动给所有日志补 `trace_id`。

完整 `internal/observability/logger/logger.go`：

> **依赖安装**：本文件导入了第三方包 `go.uber.org/zap`（`v1.28.0`）。自己新建模块时，先执行 `go get go.uber.org/zap@v1.28.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/logger/logger.go

完整 `internal/observability/log.go`：

> **依赖安装**：本文件导入了第三方包 `go.uber.org/zap`（`v1.28.0`）。自己新建模块时，先执行 `go get go.uber.org/zap@v1.28.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/log.go

## ④ 统一响应包络与错误码

`/api/v1/**` 下的 JSON 接口统一返回包络（例外：`/healthz` 返回原始 `{"status":"ok"}`，`/metrics` 返回 Prometheus 文本，`POST /api/v1/chat/stream` 返回 SSE 流）：

```json
{ "code": 0, "message": "ok", "data": { ... } }
```

`code=0` 成功；非 0 是业务错误码。完整业务错误定义 `internal/pkg/errcode/errcode.go`（内置错误码、`WithCause` / `WithMsg` 包装与 `From` 规范化）：

<<< @/examples/reference/backend/internal/pkg/errcode/errcode.go

错误码分段：

| 码段 | 含义 | 例子 |
|---|---|---|
| 1xxxx | 参数错误 | `10001 参数错误` |
| 2xxxx | 认证鉴权 | `20101 未登录`、`20202 用户名或密码错误` |
| 3xxxx | Agent/会话/工作流 | `30002 超过最大迭代次数` |
| 4xxxx | 限流 | `40001 请求过于频繁` |
| 5xxxx | LLM 上游 | `50001 模型暂不可用` |
| 6xxxx | RAG/知识库 | `60003 知识库不存在` |
| 7xxxx | 工具/沙箱 | `70001 工具不存在` |
| 8xxxx | MCP/A2A | `80001 MCP 连接失败` |
| 9xxxx | 系统 | `90001 系统内部错误` |

完整 `internal/api/response.go`（`OK` 成功包络、`Fail` 把任意 error 识别为 `errcode.Error` 并按 HTTP 状态/业务码返回）：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/response.go

`response.go` 中使用的 `logError` 来自同包 `internal/api/logging.go`（日志快捷入口）：

<<< @/examples/reference/backend/internal/api/logging.go

**关键安全原则**：`WithCause(err)` 里的内部错误原因只写日志，不返回给客户端。

## ⑤ HTTP 服务：Hertz 路由与中间件

为什么用 Hertz？它是字节开源的 Go HTTP 框架，性能好，风格类似 Gin，本项目用它同时支持普通 JSON 接口和 SSE 流式响应。

最小可运行示例（可以先单独跑一遍）：

> **依赖安装**：本示例导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

```go
package main

import (
    "context"
    "net/http"

    "github.com/cloudwego/hertz/pkg/app"
    "github.com/cloudwego/hertz/pkg/app/server"
)

func main() {
    h := server.New(server.WithHostPorts(":8080"))
    h.GET("/healthz", func(ctx context.Context, c *app.RequestContext) {
        c.JSON(http.StatusOK, map[string]string{"status": "ok"})
    })
    h.Spin() // 真正监听端口，阻塞运行
}
```

路由注册按权限分组（`internal/api/router.go`）：

```text
/api/v1/auth/*          注册 / 登录 / 刷新公开；登出需要登录（Auth 中间件）
/api/v1/**              需要登录（Auth 中间件）：会话、对话、Agent、知识库、工作流、记忆
/api/v1/admin/**        需要登录且是 admin（Auth + AdminOnly）：模型配置、MCP、A2A
/healthz                健康检查（无认证）
/metrics                Prometheus 指标（无认证）
```

完整 `internal/api/router.go`（全量路由注册 + `Healthz` / `Metrics` handler）：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/prometheus/client_golang`（`v1.24.1`）、`github.com/prometheus/common`（`v0.71.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/prometheus/client_golang@v1.24.1 github.com/prometheus/common@v0.71.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/router.go

路由方法挂在 `Handler` 上，它持有全部业务服务；`userID` / `isAdmin` 等辅助函数也在这个文件。完整 `internal/api/handler.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler.go

中间件链在 `main.go` 中注册（节选，完整 `cmd/server/main.go` 见下一节）：

```go
root := h.Group("/")
root.Use(api.Tracing(), api.Recovery(), api.CORS(), api.AccessLog())
root.GET("/healthz", api.Healthz())
root.GET("/metrics", api.Metrics())
api.Register(root, api.New(svcs), jwtMgr)
```

`Auth` 与 `AdminOnly` 不挂在根路由，而是按路由组挂载（见 `router.go`）。完整 `internal/api/middleware.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/middleware.go

每个中间件的作用：

| 中间件 | 作用 | 对应源码 |
|---|---|---|
| Tracing | 每个 HTTP 请求创建根 span，串起后续 LLM/工具/检索 | `middleware.go` |
| Recovery | 捕获 panic，返回 500，进程不崩 | 同上 |
| CORS | 允许跨域（教学版全放开） | 同上 |
| AccessLog | 记录 method/path/status/耗时 | 同上 |
| Auth | 解析 `Authorization: Bearer <token>`，把用户身份放进请求上下文 | 同上 |
| AdminOnly | 校验角色必须是 `admin` | 同上 |

## ⑥ 依赖装配：main.go 是总装车间

分层项目里，`main.go` 是唯一知道所有具体实现的地方。按依赖顺序装配（对应源码 `cmd/server/main.go`）：

```text
① 配置与日志 → ② 可观测性（OTel + Metrics）→ ③ 基础设施（PG / Redis / Milvus / MinIO）
→ ④ 安全组件（Encryptor / JWT）→ ⑤ LLM 网关与向量库 → ⑥ Repo 与工具系统
→ ⑦ service 层 → ⑧ RAG 引擎 → ⑨ 工作流引擎 → ⑩ 长期记忆
→ ⑪ MinIO 与 kb_search 工具 → ⑫ Hertz 路由 → ⑬ A2A 服务端 → ⑭ 优雅关停
```

完整 `backend/cmd/server/main.go`（本章涉及 ①~⑥，⑧~⑪ 的组件会在后续章节逐个实现）：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/minio/minio-go/v7`（`v7.3.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/minio/minio-go/v7@v7.3.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/cmd/server/main.go

**优雅关停**：监听 `SIGINT`/`SIGTERM`，收到后调用 `h.Shutdown(ctx)` 让进行中的请求有机会完成（SSE 长连接由 handler 自己结束）。写代码时记住：`server.New` 只装配不监听，`go h.Spin()` 才真正绑定端口。

## ⑦ 本章验收

**先验收本章独立示例（学完本章即可运行，不需要完整后端）：**

```bash
cd docs/examples/go
go mod download
go run ./ch04-skeleton
```

另开一个终端：

```bash
curl -s http://127.0.0.1:8080/healthz
# {"code":0,"message":"ok","data":{"env":"dev","status":"ok"}}

curl -s http://127.0.0.1:8080/api/v1/boom
# {"code":90001,"message":"internal server error"}
```

> 本章嵌入的 `backend/cmd/server/main.go` 是**最终完整版总装入口**，会初始化 PostgreSQL、Redis、Milvus、MinIO、service、RAG、工作流等后续章节才出现的包。只学完本章时直接执行 `cd backend && make run` 会编译失败或缺少 `Makefile`，这不是你的问题，也不要在这里提前启动完整后端。

**如果你已经按[完整后端源码（可直接复制）](/appendix/source) 复制了全部后端文件，并完成了[环境搭建](/guide/env) 的基础设施与迁移步骤**，才可以用完整后端验收：

```bash
cd backend
make compose-core   # 首次需要：启动 PG / Redis / MinIO / Milvus
NX_SEED_ADMIN_PASSWORD='你的至少16位密码' make migrate   # 首次需要：建表 + 管理员，密码换成自己的
make run
# 另一个终端
curl -s http://localhost:8080/healthz   # {"status":"ok"}
```

完整后端至少需要先执行 `make compose-core` 和 `make migrate`，因为它的 `main.go` 启动时会连接数据库等基础设施。

## ⑧ 自己动手的建议顺序

1. 先搭一个只有 `/healthz` 的最小 `main.go`，跑通；
2. 加上 `config.Load`，让端口从 `configs/config.yaml` 读取；
3. 加 `OK/Fail` 和 `errcode`，写一个故意返回错误的 `/api/v1/demo` 测试；
4. 加上日志中间件和 Recovery，故意写一个 panic handler 验证服务不退出。

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch04-skeleton/`，配置、日志封装和配置加载代码直接使用仓库真实文件；`ch04-skeleton/main.go` 为了单文件可运行，把响应包络、Recovery、AccessLog 写成最小等价实现（真实项目完整 `errcode` / `response` / `router` / `middleware` / `main.go` 源码已见上文 ④⑤⑥）：

```text
docs/examples/go/
├── configs/config.yaml                         # 与 backend/configs/config.yaml 逐字一致
├── internal/config/config.go                   # 与 backend/internal/config/config.go 逐字一致
├── internal/observability/logger/logger.go     # 与 backend 同名文件逐字一致
├── internal/observability/log.go               # 与 backend 同名文件逐字一致（模块路径改为示例模块）
└── ch04-skeleton/main.go                       # 本章可运行入口
```

配置、日志封装的完整内容已分别见上文「② 配置：YAML + 环境变量覆盖」和「③ 日志：zap 结构化日志」。

依赖安装：本章示例在统一模块 `docs/examples/go` 中，首次运行先下载 `go.mod` 里的依赖（涉及 Hertz、Viper、Zap）：

```bash
cd docs/examples/go
go mod download
go run ./ch04-skeleton
```

启动日志是 zap JSON，例如：

```json
{"level":"info","ts":"2026-12-20T22:03:48.130+0800","msg":"nexus-agent server started","port":"8080","env":"dev"}
```

另开终端验证：

```bash
curl -s http://127.0.0.1:8080/healthz
# {"code":0,"message":"ok","data":{"env":"dev","status":"ok"}}

curl -s http://127.0.0.1:8080/api/v1/boom
# {"code":90001,"message":"internal server error"}
```

试一下环境变量覆盖端口：

```bash
NX_HTTP__PORT=9090 go run ./ch04-skeleton
# 服务会监听 :9090，而不是 config.yaml 里的 8080
```

### `ch04-skeleton/main.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`go.uber.org/zap`（`v1.28.0`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 go.uber.org/zap@v1.28.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/ch04-skeleton/main.go

> 说明：`config.Load("")` 会按当前工作目录寻找 `configs/`，因此从 `docs/examples/go` 和从真实的 `backend/` 目录启动行为一致。

下一章让服务连上真正的数据库：[数据层：PostgreSQL 与 GORM](/guide/database)。

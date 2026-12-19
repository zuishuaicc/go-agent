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

先装本章需要的包：

```bash
go get github.com/cloudwego/hertz@v0.10.6
go get github.com/spf13/viper@v1.21.0
go get go.uber.org/zap@v1.28.0
go get gorm.io/gorm@v1.30.0 gorm.io/driver/postgres@v1.5.0
```

（直接使用仓库现成 `go.mod` 时这一步已由 `go mod download` 完成，不必重复。）

## ② 配置：YAML + 环境变量覆盖

配置文件 `configs/config.yaml` 顶部定义了所有配置节：`http`、`pg`、`redis`、`milvus`、`minio`、`jwt`、`llm`、`rag`、`agent`……完整内容见源码，这里截取关键结构。

对应 Go 结构体（`internal/config/config.go`）：

```go
type Config struct {
    Env       string        `mapstructure:"env"`
    HTTP      HTTP          `mapstructure:"http"`
    PG        PG            `mapstructure:"pg"`
    Redis     Redis         `mapstructure:"redis"`
    JWT       JWT           `mapstructure:"jwt"`
    SecretKey string        `mapstructure:"secret_key"`
    // ... 其余配置节省略
}

type HTTP struct {
    Port            string        `mapstructure:"port"`
    ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
}
```

加载函数（可整段复制，作用是：读 YAML → 合并 `config.<env>.yaml` → 用 `NX_` 环境变量覆盖 → 校验）：

```go
func Load(configDir string) (*Config, error) {
    if configDir == "" {
        configDir = "configs" // 实际源码还会尝试可执行文件旁的 configs 目录
    }
    env := os.Getenv("NX_ENV")
    if env == "" {
        env = "dev"
    }

    v := viper.New()
    v.SetConfigName("config")
    v.SetConfigType("yaml")
    v.AddConfigPath(configDir)
    if err := v.ReadInConfig(); err != nil {
        return nil, fmt.Errorf("read config.yaml: %w", err)
    }

    // 环境专属配置（可选）：config.dev.yaml / config.prod.yaml
    v.SetConfigName("config." + env)
    _ = v.MergeInConfig()

    // 环境变量覆盖规则：http.port -> NX_HTTP__PORT（点变双下划线）
    v.SetEnvPrefix("NX")
    v.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
    v.AutomaticEnv()

    // viper 对 duration/字符串覆盖偶发类型问题，端口手动兜底
    if s := os.Getenv("NX_HTTP__PORT"); s != "" {
        v.Set("http.port", s)
    }

    var cfg Config
    if err := v.Unmarshal(&cfg); err != nil {
        return nil, err
    }
    cfg.Env = env
    return &cfg, nil
}
```

**为什么这么设计**：本地开发用 YAML 方便看；容器/生产通过环境变量注入密钥，不用改文件。例如：

```bash
NX_HTTP__PORT=9090 make run
NX_JWT__SECRET='一段至少32字符的随机密钥' NX_ENV=prod make run
```

生产模式还会校验：`NX_ENV=prod` 时 JWT secret 与 secret_key 必须 ≥32 字符、不能是默认值且互不相同。

## ③ 日志：zap 结构化日志

不要用 `fmt.Println` 打业务日志。用 `zap` 输出 JSON，方便日志系统检索：

```go
logger, _ := zap.NewProduction()
defer logger.Sync()
logger.Info("server started", zap.String("port", "8080"))
// {"level":"info","msg":"server started","port":"8080"}
```

本项目把它封装在 `internal/observability/logger` 和 `internal/observability/log.go`，并加上了 `trace_id` 字段，方便和链路追踪串联。业务里直接用：

```go
observability.LogInfo("nexus-agent server started", "port", cfg.HTTP.Port)
observability.LogError("agent llm call failed", "err", err.Error())
```

## ④ 统一响应包络与错误码

所有接口统一返回：

```json
{ "code": 0, "message": "ok", "data": { ... } }
```

`code=0` 成功；非 0 是业务错误码。`internal/api/response.go`：

```go
type envelope struct {
    Code    int    `json:"code"`
    Message string `json:"message"`
    Data    any    `json:"data,omitempty"`
}

func OK(c *app.RequestContext, data any) {
    c.JSON(200, envelope{Code: 0, Message: "ok", Data: data})
}

func Fail(c *app.RequestContext, err error) {
    var be *errcode.Error
    if !errors.As(err, &be) {
        be = errcode.ErrInternal.WithCause(err)
    }
    if be.Cause() != nil {
        logError("request failed", "code", itoa(be.Code), "cause", be.Cause().Error())
    }
    c.JSON(be.HTTPStatus, envelope{Code: be.Code, Message: be.Message})
}
```

业务错误集中定义在 `internal/pkg/errcode/errcode.go`（可整段复制），分段规则：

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

**关键安全原则**：`WithCause(err)` 里的内部错误原因只写日志，不返回给客户端。

## ⑤ HTTP 服务：Hertz 路由与中间件

为什么用 Hertz？它是字节开源的 Go HTTP 框架，性能好，风格类似 Gin，本项目用它同时支持普通 JSON 接口和 SSE 流式响应。

最小可运行示例（可以先单独跑一遍）：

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

路由注册分三组（`internal/api/router.go`）：

```text
/api/v1/auth/*          公开：注册 / 登录 / 刷新
/api/v1/**             需要登录（Auth 中间件）：会话、对话、Agent、知识库、工作流、记忆
/api/v1/admin/**       需要登录且是 admin（Auth + AdminOnly）：模型配置、MCP、A2A
/healthz               健康检查（无认证）
/metrics               Prometheus 指标（无认证）
```

中间件链在 `main.go` 注册：

```go
root := h.Group("/")
root.Use(api.Tracing(), api.Recovery(), api.CORS(), api.AccessLog())
root.GET("/healthz", api.Healthz())
root.GET("/metrics", api.Metrics())
api.Register(root, api.New(svcs), jwtMgr)
```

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

```go
// ① 配置与日志
cfg, err := config.Load("")

// ② 可观测性（OTel 追踪 + Prometheus 指标）
observability.InitMetrics()

// ③ 基础设施连接
db, err := infra.NewPG(ctx, &cfg.PG)
rdb, err := infra.NewRedis(ctx, &cfg.Redis)
mcli, err := infra.NewMilvus(ctx, &cfg.Milvus)
mio, err := infra.NewMinIO(ctx, &cfg.MinIO)

// ④ 安全组件
encryptor, err := security.NewEncryptor(cfg.SecretKey)
jwtMgr := security.NewJWTManager(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)

// ⑤ LLM 网关与向量库
gateway := llm.NewGateway(&cfg.LLM)
store := vector.NewMilvusStore(mcli)

// ⑥ 数据访问 + 工具系统
repos := repo.New(db)
reg := tool.NewRegistry()
tool.RegisterSimple(reg)

// ⑦ service 层
svcs, err := service.New(service.Deps{ /* 把上面所有对象注入 */ })

// ⑧-⑪ RAG 引擎 / 工作流引擎 / 长期记忆 / kb_search 工具

// ⑫ Hertz 路由 → ⑬ A2A 服务 → ⑭ 等待退出信号，优雅关停
```

**优雅关停**：监听 `SIGINT`/`SIGTERM`，收到后调用 `h.Shutdown(ctx)` 让进行中的请求有机会完成（SSE 长连接由 handler 自己结束）。写代码时记住：`server.New` 只装配不监听，`go h.Spin()` 才真正绑定端口。

## ⑦ 本章验收

复制并使用仓库完整代码时，执行：

```bash
cd backend
make run
# 另一个终端
curl -s http://localhost:8080/healthz   # {"status":"ok"}
```

## ⑧ 自己动手的建议顺序

1. 先搭一个只有 `/healthz` 的最小 `main.go`，跑通；
2. 加上 `config.Load`，让端口从 `configs/config.yaml` 读取；
3. 加 `OK/Fail` 和 `errcode`，写一个故意返回错误的 `/api/v1/demo` 测试；
4. 加上日志中间件和 Recovery，故意写一个 panic handler 验证服务不退出。

下一章让服务连上真正的数据库：[数据层：PostgreSQL 与 GORM](/guide/database)。

# 渐进式开发与调试路线

这一页解决一个核心问题：**怎样一边写代码、一边打断点调试，而不是先把完整后端一次性复制过来。**

答案是按功能拆分，分成两条轨道：

1. **单功能独立轨道（边写边调，推荐）**：每章都有一份完整的可运行示例 `docs/examples/go/chXX`，只包含当前功能，可以随意修改、打断点、重启调试；
2. **完整后端集成轨道（后期联调）**：完整后端作为可运行基线，每学完一个功能，只改对应包，改完立刻编译、测试、启动验证，保持工程一直可运行。

## ① 单功能独立调试

所有 Go 单章示例都在统一模块 `docs/examples/go` 下：

```bash
cd docs/examples/go
go mod download      # 首次执行
```

在 GoLand / VS Code 中直接打开 `docs/examples/go` 目录，选择对应的 `chXX` 包或 `chXX/main.go` 打断点，用 Debug 模式运行；也可以在终端直接 `go run`：

| 阶段 | 功能 | 独立可运行示例 | 运行 / 调试方式 | 依赖与端口 |
|---|---|---|---|---|
| Go 基础 | 语法、结构体、goroutine | `ch03-go-basics` | `go run ./ch03-go-basics` | 仅标准库 |
| 工程骨架 | 配置、日志、Hertz、中间件 | `ch04-skeleton` | `go run ./ch04-skeleton` | 监听 `:8080`，`curl http://127.0.0.1:8080/healthz` |
| 数据层 | PostgreSQL、GORM、迁移 | `ch05-database` | `go run ./ch05-database` | 需先启动 PostgreSQL 容器（`cd docs/examples/ch02-env && docker compose --profile core up -d`）；操作 `demo_users` 表 |
| 认证安全 | bcrypt、JWT 双 Token、刷新轮换、鉴权 | `ch06-auth` | `go run ./ch06-auth` | 监听 `:8081`；可用 `PORT=8084 go run ./ch06-auth` 改端口 |
| LLM 网关 | OpenAI 兼容协议、SSE 解析、重试/熔断 | `ch07-llm` | `go run ./ch07-llm` | 默认启动本地 mock，不需要 API Key |
| 工具系统 | 注册表、Schema、执行器、calculator | `ch08-tools` | `go run ./ch08-tools` | 仅 expr-lang |
| ReAct Agent | 模型决策 → 工具调用 → 回答循环 | `ch09-agent` | `go run ./ch09-agent` | 仅标准库，脚本化 mock LLM |
| RAG 知识库 | 切分、哈希向量、混合检索、RRF | `ch10-rag` | `go run ./ch10-rag` | 仅标准库，离线可跑 |
| 记忆系统 | 短期窗口、摘要、长期事实召回 | `ch11-memory` | `go run ./ch11-memory` | 仅标准库 |
| 工作流引擎 | YAML DSL、条件、审批、恢复 | `ch12-workflow` | `AUTO_APPROVE=1 go run ./ch12-workflow` | 仅 expr-lang + yaml.v3 |
| MCP / A2A | JSON-RPC、Agent Card、message/send | `ch13-mcp-a2a` | `go run ./ch13-mcp-a2a` | 监听 `:8083` |
| 异步与可观测 | Worker 池、context 取消、Zap、原子指标 | `ch14-async-observability` | `go run ./ch14-async-observability` | Zap |

> 这些示例都是完整 `package main`，互不依赖。你可以直接修改当前章示例代码、加日志、打断点、改参数重跑，不影响其他章节。

## ② 按功能拆分：每章该写哪些文件

下表把每个功能阶段对应到**单功能调试示例**和**完整后端源码文件**。学习时先在前一列的独立示例里写和调；理解后再对照后一列的完整后端文件。

### 阶段 1：工程骨架（配置 / 日志 / HTTP）

- 独立调试：`docs/examples/go/ch04-skeleton/`
- 完整后端对应：
  - `cmd/server/main.go`
  - `configs/config.yaml`、`internal/config/config.go`
  - `internal/observability/logger/logger.go`、`internal/observability/log.go`
  - `internal/pkg/errcode/errcode.go`、`internal/pkg/pagination/pagination.go`、`internal/pkg/response/response.go`
  - `internal/api/router.go`、`internal/api/middleware.go`、`internal/api/response.go`、`internal/api/logging.go`
- 验收：`curl -s http://127.0.0.1:8080/healthz` 返回 JSON。

### 阶段 2：数据层（PostgreSQL / GORM）

- 独立调试：`docs/examples/go/ch05-database/`
- 完整后端对应：
  - `internal/infra/pg.go`
  - `internal/model/auth.go` 及 `internal/model/` 下其他模型
  - `internal/repo/repo.go`、`internal/repo/user.go` 等
  - `migrations/*.up.sql`、`migrations/*.down.sql`
  - `cmd/migrate/main.go`
- 验收：启动 PostgreSQL 后 `cd docs/examples/go && go run ./ch05-database`；完整后端用 `make migrate` 确认建表。

### 阶段 3：认证与安全（JWT / 加密）

- 独立调试：`docs/examples/go/ch06-auth/`
- 完整后端对应：
  - `internal/security/jwt.go`、`internal/security/encryption.go`、`internal/security/context.go`、`internal/security/sanitizer.go`、`internal/security/prompt_guard.go`
  - `internal/service/auth.go`、`internal/service/service.go`
  - `internal/api/handler_auth.go`、`internal/api/middleware.go`
- 调试：`ch06-auth` 监听 `:8081`，用 `curl` 走一遍注册 → 登录 → `/me` → refresh → 旧 refresh 失效。
- 完整后端测试：`cd backend && go test ./internal/security ./internal/service`。

### 阶段 4：LLM 网关

- 独立调试：`docs/examples/go/ch07-llm/`
- 完整后端对应：
  - `internal/llm/types.go`、`provider.go`、`openai_compatible.go`
  - `internal/llm/gateway.go`、`retry.go`、`ratelimiter.go`、`fallback.go`、`tokenizer.go`
  - `internal/model/llm.go`、`internal/repo/llm.go`、`internal/service/modelsvc.go`
  - `internal/api/handler_model.go`
- 调试：`ch07-llm` 默认启动 mock SSE 服务，可直接观察流式输出解析；接真实模型时再配 API Key / Ollama。

### 阶段 5：工具系统

- 独立调试：`docs/examples/go/ch08-tools/`
- 完整后端对应：
  - `internal/tool/registry.go`、`executor.go`、`executor_impl.go`
  - `internal/tool/builtin_simple.go`、`builtin_code.go`、`builtin_files.go`、`builtin_web.go`
  - `internal/tool/sandbox.go`、`util.go`
- 调试：修改 `ch08-tools` 里的工具注册或参数，观察执行结果与错误返回；完整后端用 `go test ./internal/tool` 或对话触发工具调用。

### 阶段 6：ReAct Agent

- 独立调试：`docs/examples/go/ch09-agent/`
- 完整后端对应：
  - `internal/agent/event.go`、`internal/agent/naive/react_loop.go`
  - `internal/agent/runtime/runner.go`、`planner.go`、`util.go`
  - `internal/agent/host/host.go`
  - `internal/service/agentsvc.go`、`internal/service/chatsvc.go`
  - `internal/api/handler_agent.go`、`internal/api/handler_chat.go`
  - `internal/pkg/sse/sse.go`
- 调试：在 `ch09-agent` 的循环里打断点，观察每轮消息如何追加；完整后端通过 `POST /api/v1/chat/stream` 调 SSE。

### 阶段 7：RAG 知识库

- 独立调试：`docs/examples/go/ch10-rag/`
- 完整后端对应：
  - `internal/rag/loader/loader.go`、`internal/rag/splitter/splitter.go`
  - `internal/rag/engine/engine.go`、`fusion.go`
  - `internal/vector/store.go`、`internal/vector/milvus_store.go`
  - `internal/infra/milvus.go`、`internal/infra/minio.go`
  - `internal/model/rag.go`、`internal/repo/rag.go`
  - `internal/service/kbsvc.go`、`internal/worker/worker.go`
  - `internal/api/handler_kb.go`
- 调试：先跑 `ch10-rag` 调通切分/检索；完整后端需要 `make compose-core` 启动 Milvus / MinIO 和 Worker。

### 阶段 8：记忆系统

- 独立调试：`docs/examples/go/ch11-memory/`
- 完整后端对应：
  - `internal/memory/short_term/short_term.go`、`summarizer.go`
  - `internal/memory/session/session.go`
  - `internal/memory/long_term/long_term.go`
  - `internal/model/memory.go`、`internal/repo/session.go`
  - `internal/service/memorysvc.go`、`internal/api/handler_memory.go`
- 调试：修改 `ch11-memory` 的窗口大小/摘要阈值/召回规则，直接打印观察。

### 阶段 9：工作流引擎

- 独立调试：`docs/examples/go/ch12-workflow/`
- 完整后端对应：
  - `internal/workflow/dsl.go`、`internal/workflow/engine.go`
  - `internal/model/workflow.go`、`internal/repo/ops.go`
  - `internal/service/workflowsvc.go`、`internal/api/handler_workflow.go`
- 调试：`AUTO_APPROVE=1 go run ./ch12-workflow`；修改 `ch12-workflow/workflow.yaml` 验证条件分支、审批暂停/恢复与循环保护。

### 阶段 10：MCP 与 A2A

- 独立调试：`docs/examples/go/ch13-mcp-a2a/`
- 完整后端对应：
  - `internal/mcp/client.go`
  - `internal/a2a/types.go`、`internal/a2a/client.go`、`internal/a2a/server.go`
  - `internal/service/mcpsvc.go`、`internal/service/a2asvc.go`
  - `internal/api/handler_integration.go`
  - `internal/model/ops.go`
- 调试：`go run ./ch13-mcp-a2a`，另开终端请求 `http://127.0.0.1:8083/.well-known/agent.json` 和 `/mcp`；完整后端 A2A 在 `:8082`。

### 阶段 11：异步 Worker 与可观测性

- 独立调试：`docs/examples/go/ch14-async-observability/`
- 完整后端对应：
  - `internal/worker/worker.go`
  - `internal/observability/otel.go`、`metrics.go`、`agent_trace.go`、`logger/logger.go`、`log.go`
  - `internal/infra/redis.go`、`internal/pkg/sse/sse.go`
  - `cmd/worker/main.go`
- 调试：先跑 `ch14-async-observability` 观察 Worker 消费与取消；观测栈用：

```bash
cd backend
docker compose -f deployments/docker-compose.yaml --profile obs up -d
```

### 阶段 12：前端与部署

- 前端独立调试：

```bash
cd docs/examples/frontend
pnpm install
pnpm run dev
```

- 前端源码对应：`frontend/src/`（`request.ts`、`sse.ts`、`stores/`、页面与路由）。
- 部署/联调：`docs/examples/deploy/`、`backend/Makefile`、`backend/deployments/`；验证命令见[联调、测试与上线](/guide/deploy)。

## ③ 完整后端渐进改造（保持随时可运行）

如果要在 `backend/` 里一边改完整项目一边调试，建议不要从空目录按章零散复制片段，而是：

1. **先用完整后端作为可运行基线**：按[完整后端源码（可直接复制）](/appendix/source) 复制全部文件，或者直接使用 `docs/examples/reference/backend/`；
2. 确认基线通过：

```bash
cd backend
go mod tidy
go build ./...
go test ./...
```

3. **每学一个阶段，只改对应的包**。例如学认证时只改：
   ```text
   internal/security/jwt.go
   internal/service/auth.go
   internal/api/handler_auth.go
   ```
   改完立即回归：

```bash
cd backend
go build ./...
go test ./...
```

4. 需要运行完整服务调试时：

```bash
cd backend
make compose-core
NX_SEED_ADMIN_PASSWORD='你的至少16位密码' make migrate   # 换成你自己的管理员密码
make run
```

在 IDE 中对 `cmd/server/main.go` 打断点调试，同时用 `curl` 或前端访问接口。

> 原则：**同一时间只动一个功能包，保证其余部分仍能编译运行**。这样既有完整工程环境，又能一部分一部分地自己写、自己调。

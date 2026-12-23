# 术语表

按学习过程中遇到的顺序整理，用大白话解释，再标注项目中的对应位置。

## A–Z 与核心概念

| 术语 | 白话解释 | 本项目中的位置 |
|---|---|---|
| **Agent（智能体）** | 能思考、调用工具、参考资料、按流程完成任务的 AI 程序，不只是聊天 | `internal/agent/` |
| **LLM（大语言模型）** | 像 DeepSeek、GPT 这样接收消息并生成回复的模型 | `internal/llm/` |
| **Token** | 模型计费和上下文长度的单位，约等于 0.7~1 个汉字/单词；中英文换算不同 | `llm.EstimateTokens` |
| **Prompt（提示词）** | 发给模型的指令/上下文，包括 system 人设、历史消息、资料等 | `internal/agent/prompt/`、`security/prompt_guard.go` |
| **System Prompt** | 给模型设定角色和规则的开头消息，优先级最高 | Agent 配置的 `system_prompt` |
| **Function Calling / Tool Calling** | 模型不直接执行函数，而是输出「请调用某工具和参数」的结构化指令，由程序执行 | `llm.ToolCall`、`internal/tool/` |
| **ReAct** | Reasoning + Acting 循环：思考→调工具→观察结果→再思考，直到给出最终答案 | `internal/agent/runtime/runner.go` |
| **SSE（Server-Sent Events）** | 基于 HTTP 长连接的服务端单向推送协议，文本分帧 `event:` + `data:` + 空行 | `internal/api/handler_chat.go`、`frontend/src/lib/sse.ts` |
| **Channel** | Go 中 goroutine 之间传值的管道，Agent 事件流用它解耦生产/消费 | `internal/agent/event.go` |
| **Goroutine** | Go 的轻量级线程，`go f()` 即可并发执行 | 项目中的 worker、SSE 写入、记忆抽取等 |
| **Context** | Go 的上下文对象，用于超时、取消和传递请求级数据（如用户 ID、trace） | 所有函数第一个参数 `ctx` |
| **Middleware（中间件）** | 请求进入 Handler 前（或返回后）统一执行的逻辑：鉴权、日志、CORS、追踪、防 panic | `internal/api/middleware.go` |
| **JWT** | 带数字签名的令牌，服务端验签即可识别身份，不必查库 | `internal/security/jwt.go` |
| **Access / Refresh Token（双 Token）** | Access 短命（15 分钟）用于访问接口；Refresh 长命（7 天）只用于换新 Access | `internal/service/auth.go` |
| **bcrypt** | 专门用于密码的慢哈希算法，自带随机盐，不可逆 | `internal/service/auth.go` |
| **AES-GCM** | 对称加密算法，同时提供加密和完整性校验；项目用来加密模型 API Key | `internal/security/encryption.go` |
| **Lua 脚本（Redis）** | 在 Redis 内部原子执行的脚本，用于「检查旧 refresh 存在并换成新 refresh」的原子轮换 | `internal/service/auth.go` |
| **Embedding（向量化）** | 把文本变成固定长度数字数组，语义相近的文本向量距离近 | `llm.Provider.Embed` |
| **向量数据库 / Milvus** | 存储向量并支持近似最近邻搜索（找最相似 topK）的数据库 | `internal/vector/milvus_store.go` |
| **Collection（集合）** | Milvus 中类似「表」的概念，每个知识库一个 `kb_{id}`，记忆一个 `memories` | `internal/rag/engine/engine.go` |
| **RAG（检索增强生成）** | 先从你的资料里检索相关片段，再把片段塞进 Prompt 让模型「开卷答题」 | `internal/rag/` |
| **Chunk（分块）** | 把长文档切成小段（默认 512 字符，重叠 64），作为检索和引用单位 | `internal/rag/splitter/` |
| **Dense / Sparse Retrieval（稠密/稀疏检索）** | 稠密=向量语义检索；稀疏=关键词字面匹配（教学版用 bigram + BM25-lite） | `Engine.Retrieve` |
| **RRF（Reciprocal Rank Fusion）** | 按两路检索的名次倒数相加融合：`Σ 1/(k+rank)`，k=60 | `internal/rag/engine/fusion.go` |
| **Rerank（重排）** | 用专门的 rerank 模型对候选片段再精排，提高相关性 | `llm.Provider.Rerank` |
| **Refs（引用来源）** | 检索命中的文档名/页码/片段，前端展示为参考来源角标 | `engine.Ref`、SSE `refs` 事件 |
| **Memory（记忆）** | 程序把该记住的信息在下次调用前重新塞回上下文的机制 | `internal/memory/` |
| **短期记忆** | 当前会话最近 N 条消息 + 压缩/摘要，受 Token 预算控制 | `internal/memory/short_term/` |
| **长期记忆** | 跨会话抽取的用户事实，向量化存 Milvus，按问题相关性召回 | `internal/memory/long_term/` |
| **HITL（Human-In-The-Loop）** | 人工在环：高风险节点暂停等用户审批通过后再恢复执行 | `internal/workflow/engine.go`、`WorkflowService.Approve` |
| **Workflow DSL** | 用 YAML 描述流程（节点、边、条件、并行、审批）的领域语言 | `internal/workflow/dsl.go` |
| **Subflow（子流程）** | 工作流节点调用另一个工作流 | `runSubflow` |
| **MCP** | Anthropic 提出的模型上下文协议，让 Agent 用统一 JSON-RPC 接入外部工具 | `internal/mcp/` |
| **JSON-RPC 2.0** | 一种简单的远程调用格式：`{jsonrpc, id, method, params}` → `{result}` 或 `{error}` | MCP / A2A |
| **Streamable HTTP** | MCP 的一种传输方式：HTTP POST + 可选 SSE 响应 + `Mcp-Session-Id` 会话头 | `internal/mcp/client.go` |
| **A2A** | Agent-to-Agent 协议：用 Agent Card 名片描述能力，通过 JSON-RPC 委派任务 | `internal/a2a/` |
| **Agent Card（名片）** | 描述一个 Agent 的 name/description/url/skills 的 JSON，放在 `/.well-known/agent.json` | `a2a.AgentCard` |
| **Consumer Group（Redis Streams）** | 多个消费者共同消费一条消息流，每条消息只给其中一个，支持 ACK 和重试 | `internal/worker/worker.go` |
| **DLQ（死信队列）** | 反复失败无法处理的消息转存的地方，避免阻塞正常消息，便于人工排查 | `stream:doc-etl:dlq` |
| **XAUTOCLAIM** | Redis Streams 把超时未确认（消费者可能宕机）的消息转给其他消费者的命令 | `claimLoop` |
| **OpenTelemetry（OTel）** | 开源可观测性标准，统一生成 Trace/Metrics/Logs | `internal/observability/otel.go` |
| **Span / Trace** | Span 是一次操作（一次模型调用）；Trace 是由多个 Span 组成的完整请求链路 | `internal/observability/agent_trace.go`、Jaeger |
| **OTLP** | OpenTelemetry 的数据导出协议，Jaeger 监听 4318（HTTP） | `otel_endpoint` |
| **Prometheus** | 指标监控系统，定时拉取 `/metrics` 文本指标 | `internal/observability/metrics.go` |
| **Grafana** | 可视化仪表盘，读取 Prometheus 画图 | `:3004` |
| **pprof** | Go 自带的性能分析工具，可看 CPU、内存、goroutine 堆栈 | `:6060` |
| **Zap** | Go 高性能结构化日志库，输出 JSON | `internal/observability/logger/` |
| **Zustand** | React 轻量状态管理库，本项目的登录态和对话状态机 | `frontend/src/stores/` |
| **Envelope（响应包络）** | 后端统一响应格式 `{code, message, data}` | `internal/api/response.go` |
| **errcode** | 业务错误码分段定义，含 HTTP 状态与用户可读消息 | `internal/pkg/errcode/` |
| **Repository 模式** | 把数据库访问封装在 Repo 结构体中，Service 只调方法不写 SQL | `internal/repo/` |
| **ORM / GORM** | 对象关系映射库，用 Go 结构体操作表；本项目表结构仍由 SQL 迁移管理 | `internal/model/` |
| **golang-migrate 风格迁移** | 每个变更一对 `xxx.up.sql` / `xxx.down.sql`，记录在 `schema_migrations`，可追溯可回滚 | `backend/migrations/` |
| **Viper** | Go 配置库，支持 YAML + 环境变量覆盖 | `internal/config/config.go` |
| **Hertz** | 字节跳动开源的高性能 Go HTTP 框架，API 类似 Gin | `cmd/server/main.go` |
| **优雅关停** | 收到退出信号后停止接收新请求，等待进行中的请求处理完再退出 | `h.Shutdown(shutdownCtx)` |
| **单飞（Singleflight）** | 多个并发调用合并成一次执行，共享结果；用于前端 refresh token | `refreshOnce()` |
| **幂等（Idempotent）** | 同一操作执行多次结果相同；如文档已 ready 时 Worker 跳过重复任务 | `handleDocETL` |
| **熔断（Circuit Breaker）** | 某上游错误率过高时暂时直接拒绝请求，给它恢复时间，避免雪崩 | `internal/llm/fallback.go` |
| **限流 / 信号量** | 限制并发或速率；网关按供应商限制最多 16 个并发调用 | `internal/llm/ratelimiter.go` |
| **重试退避（Backoff）** | 失败后等待逐渐变长再重试（指数退避+抖动），避免瞬间压垮上游 | `internal/llm/retry.go` |
| **降级 / Fallback** | 主模型不可用时自动改用备用模型 | `llm.Gateway` |
| **多智能体 Host/Expert** | 一个调度 Agent（Host）根据问题选择专家 Agent 处理，再汇总结果 | `internal/agent/host/` |
| **Plan-and-Execute** | 先让模型制定 JSON 步骤计划，再逐步执行，失败可重规划 | `internal/agent/runtime/planner.go` |

## 常用命令速查

| 场景 | 命令 |
|---|---|
| 启动核心依赖 | `cd backend && make compose-core` |
| 启动观测栈 | `cd backend && docker compose -f deployments/docker-compose.yaml --profile obs up -d` |
| 启动完整依赖（full + obs：Ollama/SearXNG + Jaeger/Prometheus/Grafana） | `cd backend && make compose-up` |
| 仅加本地模型/搜索（Ollama + SearXNG） | `cd backend && docker compose -f deployments/docker-compose.yaml --profile full up -d` |
| 迁移 + 管理员 | `cd backend && NX_SEED_ADMIN_PASSWORD='...' make migrate` |
| 启动后端 | `cd backend && make run` |
| 启动 Worker | `cd backend && make run-worker` |
| 终端聊天 | `cd backend && go run ./cmd/cli -user admin -pass '你的密码'`（`make run-cli` 不传参数会报「需要 -user 与 -pass」） |
| 测试 | `cd backend && make test` |
| 启动前端 | `cd frontend && pnpm run dev` |
| 前端检查 | `cd frontend && pnpm run typecheck` |
| 查看 8080 占用 | `lsof -iTCP:8080 -sTCP:LISTEN` |
| 杀掉占用 8080 的进程 | `lsof -ti:8080 \| xargs kill` |

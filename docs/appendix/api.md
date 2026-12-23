# 接口与 SSE 事件速查

`/api/v1/**` 下的 JSON 接口返回统一包络：

```json
{ "code": 0, "message": "ok", "data": {} }
```

- `code = 0` 成功；非 0 为业务错误码（同时 HTTP 状态码通常为 400/401/403/404/429/500 等）；
- 列表接口的 `data` 通常是 `{ "list": [...], "total": 42 }`，分页参数 `page`、`page_size`（默认见 `internal/pkg/pagination`）；
- 受保护接口需带 `Authorization: Bearer <access_token>`；
- 例外：`GET /healthz` 返回原始 `{"status":"ok"}`；`GET /metrics` 返回 Prometheus 文本；`POST /api/v1/chat/stream` 返回 SSE 流，均不使用 JSON 包络；
- 网关根路径默认 `http://localhost:8080`，前端经 Vite 代理 `/api` → 8080。

## 公开接口

| 方法 | 路径 | 说明 | 请求体关键字段 |
|---|---|---|---|
| GET | `/healthz` | 健康检查 | — |
| GET | `/metrics` | Prometheus 指标文本 | — |
| POST | `/api/v1/auth/register` | 注册（首个用户自动成为 admin；密码 12~72 字节） | `username`, `email`, `password` |
| POST | `/api/v1/auth/login` | 登录，返回 `access_token` / `refresh_token` / `expires_in`（不含用户资料，需再查 `/me`） | `username`, `password` |
| POST | `/api/v1/auth/refresh` | 用 refresh token 换新一对 token（一次性轮换，旧 refresh 失效） | `refresh_token` |

## 需登录接口（`/api/v1`）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/auth/logout` | 登出（吊销该用户所有 refresh token；需 Bearer） |
| GET | `/me` | 当前登录用户信息 |
| GET | `/models` | 可选择的对话题模型列表 |
| POST | `/chat/stream` | **SSE 流式对话**。请求体：`{ "session_id"?: string, "agent_id"?: number, "content": string, "model_config_id"?: number }`；`session_id` 为空自动新建会话（通过首个 `meta` 事件返回），`agent_id=0` 用默认助手，`model_config_id=0` 沿用 Agent 绑定模型 |
| GET | `/sessions` | 会话列表（分页） |
| GET | `/sessions/:id/messages` | 某会话消息历史（含 `metadata.agent_trace`） |
| PUT | `/sessions/:id` | 重命名会话 `{ "title": "..." }` |
| DELETE | `/sessions/:id` | 删除会话 |
| GET | `/memories` | 当前用户长期记忆列表 |
| POST | `/memories/extract` | 手动触发一次记忆抽取 |
| POST | `/memories/:id/archive` | 归档记忆（不再召回） |
| DELETE | `/memories/:id` | 删除记忆及向量 |
| GET | `/agents` | Agent 列表 |
| GET | `/agents/:id` | Agent 详情 |
| POST | `/agents` | 新建 Agent（字段对应 `model.Agent`，见 `internal/model/agent.go`） |
| PUT | `/agents/:id` | 更新 Agent |
| DELETE | `/agents/:id` | 删除 Agent |
| GET | `/tools` | 工具清单（可带 `type` 过滤，绑定 Agent 用） |
| GET | `/kbs` | 知识库列表 |
| GET | `/kbs/:id` | 知识库详情 |
| POST | `/kbs` | 新建知识库（自动建 Milvus 集合 `kb_{id}`） |
| DELETE | `/kbs/:id` | 删除知识库（含文档、向量） |
| POST | `/kbs/:id/documents` | 上传文档（`multipart/form-data`，文件字段名 `file`，≤20MB，支持 pdf/docx/md/txt/html） |
| GET | `/kbs/:id/documents` | 文档列表及处理状态 |
| DELETE | `/kbs/:id/documents/:docID` | 删除文档（分块、向量、原件） |
| POST | `/kbs/:id/retrieve` | 检索测试台 `{ "query": "..." }`，返回引用列表（GET 版本同样支持 query 参数） |
| GET | `/documents/:docID/chunks` | 查看文档分块（排查 ETL 质量） |
| GET | `/workflows` | 工作流列表 |
| GET | `/workflows/:id` | 工作流详情 |
| POST | `/workflows` | 新建工作流 `{ "name", "description", "dsl" }` |
| PUT | `/workflows/:id` | 更新工作流（`name`/`description`/`dsl`/`is_active`/`status` 均可选） |
| DELETE | `/workflows/:id` | 删除工作流 |
| POST | `/workflows/validate` | 只校验 DSL `{ "dsl": "..." }`，不保存 |
| POST | `/workflows/run` | 运行工作流 `{ "workflow_id": 1, "input": { "topic": "..." } }`；碰到 human 节点返回 `waiting_approval` |
| GET | `/workflows/runs` | 运行历史列表 |
| GET | `/workflows/runs/:id` | 运行详情（状态、steps 快照、state） |
| POST | `/workflows/runs/:id/approve` | 人工审批 `{ "approved": true/false, "comment"?: "..." }`；通过则恢复执行，驳回则取消 |

## 管理员接口（`/api/v1/admin`，需 admin 角色）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/models/providers` | 模型供应商列表（`api_key` 不返回，只回显 `api_key_masked` 打码摘要，空串表示未配置） |
| POST | `/models/providers` | 新建供应商（`code`, `name`, `base_url`, `api_key`, `status` 等；`api_key` 明文入参，服务端加密存储） |
| PUT | `/models/providers/:id` | 局部更新供应商（未传字段不修改；`api_key` 留空表示不修改，填写则重新加密存储） |
| DELETE | `/models/providers/:id` | 删除供应商 |
| GET | `/models` | 模型配置列表 |
| POST | `/models` | 新建模型配置（供应商、上游 `model_name`、`alias`、类型 `chat/embedding/rerank`、上下文窗口、计价、默认/优先级等） |
| PUT | `/models/:id` | 更新模型配置 |
| DELETE | `/models/:id` | 删除模型配置 |
| GET | `/mcp/servers` | MCP 服务端列表 |
| POST | `/mcp/servers` | 新增 MCP 服务端（名称、URL、可选 headers JSON） |
| PUT | `/mcp/servers/:id` | 更新 MCP 服务端 |
| DELETE | `/mcp/servers/:id` | 删除 MCP 服务端及其同步工具 |
| POST | `/mcp/servers/:id/sync` | 同步远程工具（握手 + `tools/list` + 全量替换 + 注册执行器） |
| POST | `/mcp/servers/:id/health` | 健康检查（Ping） |
| POST | `/mcp/servers/:id/call` | 直接调用某个远程工具 `{ "name": "...", "args": {...} }`（调试用） |
| GET | `/a2a/agents` | 已注册远程 Agent 列表 |
| POST | `/a2a/agents` | 注册远程 Agent `{ "name"?: "...", "base_url": "..." }`（先拉名片验活） |
| DELETE | `/a2a/agents/:id` | 注销远程 Agent |
| POST | `/a2a/agents/:id/health` | 重新拉名片验活 |
| POST | `/a2a/agents/:id/tasks` | 委派任务 `{ "text": "..." }`，返回 `task_id` / `state` / `text` |

## SSE 事件速查（`POST /api/v1/chat/stream`）

帧格式：

```text
event: <type>\n
data: <json>\n
\n
```

| event | 含义 | data 字段 |
|---|---|---|
| `meta` | 会话元信息，新会话时携带新建的 session_id | `session_id`；多智能体时可能有 `expert` 等 |
| `reasoning` | 推理模型的增量思考内容 | `content` |
| `delta` | 回答正文增量 | `content` |
| `plan` | Plan-and-Execute 计划步骤（协议预留；当前对话流不产生） | 计划数据（步骤列表） |
| `tool_call` | 模型发起工具调用 | `id`, `name`, `args` |
| `tool_result` | 工具执行结果 | `id`, `result`, `ms`, `status`（ok/error/timeout） |
| `agent_event` | 多智能体事件 | `type`（delegate/progress/merge）, `expert`, `detail` |
| `refs` | RAG 引用来源 | `items`（含 filename/page/content 等） |
| `usage` | Token 用量与成本 | `prompt_tokens`, `completion_tokens`, `cost`, `model` |
| `approval` | HITL 审批请求（协议预留；当前对话流不产生，审批走工作流运行记录接口） | 审批相关数据 |
| `done` | 正常结束 | `finish_reason` |
| `error` | 失败结束 | `code`, `message` |

当前默认对话流实际产生的顺序大致为：`meta` →（`reasoning` / `tool_call` → `tool_result` / `agent_event` / `refs`）* → `delta`* → `usage` → `done`；出错时以 `error` 结束。`plan`、`approval` 属于协议预留类型，当前默认链路不会发送。

## 其他端口

| 地址 | 服务 | 说明 |
|---|---|---|
| `http://localhost:8080` | 后端 API | Hertz；`/healthz`、`/metrics`、`/api/v1/*` |
| `http://localhost:8082` | A2A 端点 | `GET /.well-known/agent.json` 名片；`POST /a2a` JSON-RPC（`message/send`、`message/ping`） |
| `http://localhost:6060` | pprof 诊断 | 仅本机，生产不暴露 |
| `http://localhost:5173` | 前端 Vite | 开发环境，代理 `/api` 与 `/healthz` 到 8080 |
| `http://localhost:16686` | Jaeger UI | 链路追踪（obs profile） |
| `http://localhost:9090` | Prometheus | 指标查询（obs profile） |
| `http://localhost:3004` | Grafana | 看板 `admin / admin`（obs profile） |
| `http://localhost:9001` | MinIO Console | `minioadmin / minioadmin` |
| `http://localhost:11434` | Ollama | 本地模型（full profile） |
| `http://localhost:8081` | SearXNG | 联网搜索（full profile） |

## curl 速查

```bash
# 登录并取 token（需要本机有 python3）
TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"你的密码"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["access_token"])')

# 当前用户
curl -s http://localhost:8080/api/v1/me -H "Authorization: Bearer $TOKEN"

# 流式对话
curl -N -X POST http://localhost:8080/api/v1/chat/stream \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"content":"你好"}'

# 创建知识库
curl -s -X POST http://localhost:8080/api/v1/kbs \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"测试知识库","description":"学习用"}'

# 上传文档（假设知识库 id 为 1）
curl -s -X POST http://localhost:8080/api/v1/kbs/1/documents \
  -H "Authorization: Bearer $TOKEN" -F 'file=@./demo.md'

# 校验工作流 DSL
curl -s -X POST http://localhost:8080/api/v1/workflows/validate \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"dsl":"name: demo\nnodes:\n  - key: a\n    type: llm\n    prompt: hi"}'
```

> 请求体字段最终以 `internal/api/handler_*.go` 和 `internal/model/*.go` 中的 `json` tag 为准；如字段有出入以源码为准。

# 学习路线与项目全景

## 你将做出什么

NexusAgent 是一个 **通用智能体（Agent）平台**：用户在前端聊天，后端调用大模型，模型可以查你的知识库、调用计算器/搜索工具、执行工作流，还能接入外部 MCP 工具和远程 A2A 智能体。

一句话理解 Agent（智能体）：

> 普通聊天机器人 = 只会说话的大脑；
> Agent = 会思考、会使用工具、会查资料、会记住你、还能按流程干活的数字员工。

整个项目分三层：

```text
┌──────────────────────────────────────────────┐
│  frontend/  React 控制台（:5173）             │
│  登录 / 对话 / Agents / 知识库 / 工作流 / 管理  │
└──────────────────┬───────────────────────────┘
                   │ HTTP + SSE（/api 代理到 :8080）
┌──────────────────▼───────────────────────────┐
│  backend/  Go 后端（Hertz :8080，A2A :8082）   │
│  api(协议层) → service(业务编排) → repo(数据)   │
│  核心域：llm / tool / agent / rag / workflow   │
│          memory / mcp / a2a / security         │
└──────────────────┬───────────────────────────┘
                   │
┌──────────────────▼───────────────────────────┐
│  基础设施（docker compose，profile core）      │
│  PostgreSQL  Redis  MinIO  Milvus + etcd       │
└──────────────────────────────────────────────┘
```

## 三条主线

学习时不要把项目看成 100 个文件，它其实只围绕三条数据流：

1. **一次对话（最重要的主线）**
   `用户消息 → 组装上下文(记忆 + RAG + 历史) → 调模型 → 模型要调用工具？→ 执行工具 → 结果回填 → 再调模型 → 最终答案`
   代码入口：`internal/service/chatsvc.go` → `internal/agent/runtime/runner.go` → `internal/api/handler_chat.go`
2. **一次文档入库（RAG）**
   `上传文件 → MinIO 存原件 → Redis Stream 投递任务 → Worker 拉取 → 解析/分块 → Embedding → 写 Milvus → 状态 ready`
   代码入口：`internal/service/kbsvc.go` → `internal/worker/worker.go` → `internal/rag/`
3. **一次认证**
   `登录 → 校验 bcrypt 密码 → 签发 access + refresh → Redis 存白名单 → 后续请求带 Bearer → 401 时自动刷新重放`
   代码入口：`internal/service/auth.go` → `internal/security/jwt.go` → `frontend/src/lib/request.ts`

## 里程碑与章节对应

| 里程碑 | 你要实现的东西 | 对应章节 | 验收标准 |
|---|---|---|---|
| M0 准备 | 装工具、启动依赖、跑通项目 | [环境搭建](/guide/env) | 浏览器能登录并完成一次对话 |
| M1 语言 | Go 基础语法与并发 | [Go 零基础](/guide/go-basics) | 能读懂并写出简单结构体 / 接口 / goroutine |
| M2 地基 | 配置、日志、HTTP 路由、错误包络 | [工程骨架](/guide/skeleton) | `curl /healthz` 返回 ok |
| M3 数据 | 建表、迁移、GORM 查询 | [数据层](/guide/database) | 迁移后 `users` 等表存在，管理账号创建成功 |
| M4 安全 | 注册/登录/刷新/登出 + 接口鉴权 | [认证与安全](/guide/auth) | 登录拿 token，未带 token 访问受保护接口返回 401 |
| M5 模型 | 模型配置、流式调用、网关保护 | [LLM 网关](/guide/llm) | 能流式调 DeepSeek 或本地 Ollama |
| M6 工具 | 工具注册、执行器、内置工具 | [工具系统](/guide/tools) | 对话里让模型算 `(1+2)*3` 并返回 9 |
| M7 智能体 | ReAct 循环 + SSE 事件流 | [ReAct 智能体](/guide/agent) | 对话页看到文本流、工具调用、思考过程 |
| M8 知识库 | 上传 → 解析 → 向量库 → 混合检索 | [RAG 知识库](/guide/rag) | 上传文档后提问能带引用作答 |
| M9 记忆 | 短期窗口 + 长期记忆抽取 | [记忆系统](/guide/memory) | 隔一次会话仍记得你的偏好 |
| M10 编排 | 工作流 DSL、HITL 审批 | [工作流引擎](/guide/workflow) | 创建一个带人工审批的流程并跑通 |
| M11 协议 | MCP Client + A2A Server/Client | [MCP 与 A2A](/guide/mcp-a2a) | 能同步外部 MCP 工具；A2A 卡片可访问 |
| M12 运维 | 异步 Worker、追踪、指标 | [异步与可观测](/guide/async-observability) | Jaeger 看到一条对话完整链路；`/metrics` 有数据 |
| M13 前端 | 页面、路由守卫、SSE 解析、状态管理 | [前端控制台](/guide/frontend) | 前端可登录、聊天、管理知识库与工作流 |
| M14 上线 | 测试、优雅关停、部署加固 | [联调测试与上线](/guide/deploy) | `make test` 通过，生产配置校验生效 |

> 建议节奏：完全零基础每天 2~3 小时，约 3~4 周；有后端基础 1~2 周。**每完成一章就运行一次验收命令**，不要攒到最后。

## 推荐源码阅读顺序

源码按依赖方向阅读，不容易迷失：

```text
cmd/server/main.go              ← 先看总装顺序（最重要）
  → internal/config/config.go   ← 配置从哪来
  → internal/api/router.go      ← 有哪些接口
  → internal/api/handler_*.go   ← 接口收什么、返回什么
  → internal/service/*.go       ← 业务怎么编排
  → internal/agent/runtime/runner.go ← ReAct 核心
  → internal/llm/openai_compatible.go ← 怎么和模型通信
  → internal/tool/executor_impl.go    ← 工具怎么执行
  → internal/rag/engine/engine.go     ← 检索怎么做
  → frontend/src/lib/{request,sse}.ts ← 前端如何对接
```

`main.go` 顶部的注释写了完整装配流程：配置 → 日志 → 追踪 → 基础设施 → 安全 → 网关/向量库 → 工具 → service → RAG → 工作流 → 记忆 → 路由 → A2A → 优雅关停。**看懂 `main.go` 就理解了整个项目的对象关系图。**

## 前置知识自检

不需要任何 Go / Agent 经验，但需要：

- 计算机基本操作、命令行不陌生（会 `cd`、`ls`、看报错）；
- 了解 JSON 是什么（`{"name": "张三"}`）；
- 愿意动手，遇到报错先看最后几行。

不需要提前学：Docker 深入原理、Kubernetes、微积分、机器学习。遇到新词就查[术语表](/appendix/glossary)。

## 关于费用

- 用 DeepSeek 等云端 API：学习阶段通常几元到十几元；
- 想零费用：启动 Ollama 本地模型（要求电脑内存 8GB+，速度慢但能跑通）；详细见[环境搭建](/guide/env#_5-配置模型)。

## 这套文档的约定

- 路径默认相对于仓库根目录 `nexus-agent/`；
- 通过 `<<< @/examples/reference/...` 引入的代码块是仓库真实源码全文（模块路径统一为示例模块 `github.com/zuishuaicc/go-agent`）；各章明确标注「节选 / 核心片段」的代码块用于对照说明，完整文件会同时给出；
- 每章末尾都有「本章完整可运行代码」，独立示例位于 `docs/examples/`，不依赖未展示的隐藏代码；
- 想一边写一边调试，按[渐进式开发与调试路线](/guide/incremental) 使用「单功能独立调试 + 完整后端渐进改造」两条轨道；
- 命令块可直接复制到终端执行。

## 完整示例索引

本章是路线图，没有单独的业务代码；从下一章开始，每章末尾都有「本章完整可运行代码」。所有完整示例统一放在 `docs/examples/`：执行示例前先安装对应依赖（进入模块目录执行；不是每次都要重新装）：

```bash
# Go 示例（ch03 ~ ch14 共用 docs/examples/go/go.mod）
cd docs/examples/go
go mod download

# 前端独立教学示例（在仓库根目录执行）
cd docs/examples/frontend
pnpm install

# 完整前端项目（在仓库根目录执行）
cd frontend
pnpm install
```

| 章节 | 完整示例位置 | 依赖安装 + 运行方式 |
|---|---|---|
| 环境搭建 | `docs/examples/ch02-env/` | `cd docs/examples/ch02-env && docker compose --profile core up -d` |
| Go 零基础 | `docs/examples/go/ch03-go-basics/` | 仅标准库；`go run ./ch03-go-basics` |
| 工程骨架 | `docs/examples/go/ch04-skeleton/` | Hertz/Viper/Zap（已在 go.mod）；`go run ./ch04-skeleton` |
| 数据层 | `docs/examples/go/ch05-database/` | GORM + PostgreSQL（已在 go.mod）且容器启动；`go run ./ch05-database` |
| 认证安全 | `docs/examples/go/ch06-auth/` | Hertz + JWT + crypto（已在 go.mod）；`go run ./ch06-auth` |
| LLM 网关 | `docs/examples/go/ch07-llm/` | 仅标准库；`go run ./ch07-llm` |
| 工具系统 | `docs/examples/go/ch08-tools/` | expr-lang（已在 go.mod）；`go run ./ch08-tools` |
| ReAct Agent | `docs/examples/go/ch09-agent/` | 仅标准库；`go run ./ch09-agent` |
| RAG | `docs/examples/go/ch10-rag/` | 仅标准库；`go run ./ch10-rag` |
| 记忆 | `docs/examples/go/ch11-memory/` | 仅标准库；`go run ./ch11-memory` |
| 工作流 | `docs/examples/go/ch12-workflow/` | expr-lang + yaml.v3（已在 go.mod）；`AUTO_APPROVE=1 go run ./ch12-workflow` |
| MCP/A2A | `docs/examples/go/ch13-mcp-a2a/` | 仅标准库；`go run ./ch13-mcp-a2a` |
| 异步与可观测 | `docs/examples/go/ch14-async-observability/` | Zap（已在 go.mod）；`go run ./ch14-async-observability` |
| 前端 | `docs/examples/frontend/` | `pnpm install && pnpm run dev` |
| 部署 | `docs/examples/deploy/` | 后端 `go mod download`；见该章命令 |

> 章节里的「完整示例」是便于单章运行的教学小项目；如果你要复制**完整后端**（`backend/` 下所有文件），全部源码已经按目录收录在[完整后端源码（可直接复制）](/appendix/source)，不需要去源码仓库里找文件。

除 `ch05-database` 需要项目 Docker Compose 启动的 PostgreSQL 容器、`ch04-skeleton`/`ch06-auth`/`ch13-mcp-a2a` 是常驻 HTTP 服务外，其余 Go 示例都可以直接 `go run` 看到输出。`ch04`~`ch14` 共用 `docs/examples/go/go.mod`，**只需在第一次执行一次 `cd docs/examples/go && go mod download`**；如果自行新增 import 报缺包，再执行 `go mod tidy`（只补第三方依赖，不补项目内部源码）。详细依赖说明见[环境搭建 → 安装 Go 模块依赖](/guide/env#安装-go-模块依赖)。

准备好了就进入下一章：[环境搭建与首次跑通](/guide/env)。

# 数据层：PostgreSQL 与 GORM

本章实现两件事：**用 SQL 管理表结构**，**用 GORM 读写数据**。对应源码：`backend/migrations/`、`internal/model/`、`internal/repo/`、`internal/infra/pg.go`。

## ① 先理解"表"和"模型"

Agent 平台需要存这些核心数据（完整 schema 见 `migrations/001_init.up.sql`，共 24 张表）：

| 表 | 存什么 | 关键字段 |
|---|---|---|
| `users` | 用户 | username、password_hash(bcrypt)、role |
| `sessions` | 会话 | user_id、agent_id、title、message_count |
| `messages` | 每条消息 | role、content、reasoning_content、tool_calls、refs、token 统计 |
| `model_providers` / `model_configs` | 模型供应商与模型 | base_url、api_key(加密)、model_name、alias、type(chat/embedding/rerank) |
| `agents` | 智能体配置 | system_prompt、model_config_id、tools(JSONB)、kb_ids(JSONB)、owner_id |
| `tools` | 工具定义 | code、description、parameters(JSON Schema)、timeout_ms、is_dangerous |
| `knowledge_bases` / `documents` / `document_chunks` | 知识库、文档、分块 | milvus_collection、status、content、vector_id |
| `memories` | 长期记忆 | content、category、status |
| `workflows` / `workflow_runs` | 工作流定义与运行记录 | dsl(YAML)、status、state(JSONB) |
| `mcp_servers` / `a2a_agents` | 外部集成 | url、transport、card、tools_cache |
| `agent_trace` / 其他表 | 决策链等 | — |

> **为什么不用 GORM 自动建表？** 自动迁移难以表达索引、约束演进和团队协作。项目用版本化 SQL 迁移（`golang-migrate` 风格）：每个功能变更对应一对 `001_init.up.sql` / `001_init.down.sql`，可追溯、可回滚。GORM 只负责读写。

## ② 执行迁移

```bash
cd backend
NX_SEED_ADMIN_PASSWORD='至少16位密码' make migrate
```

`cmd/migrate/main.go` 做三件事：

1. 用 DSN 连 PG，依次执行 `migrations/*.up.sql`（已执行过的会跳过，记录在 `schema_migrations`）；
2. 如果 `users` 表为空，用 `NX_SEED_ADMIN_PASSWORD`（或随机密码）创建管理员 `admin`（bcrypt 哈希）；
3. 兼容旧版本：如果 admin 还是历史默认密码 `admin123`，自动轮换为新密码。

完整 `cmd/migrate/main.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/golang-migrate/migrate/v4`（`v4.19.1`）、`golang.org/x/crypto`（`v0.55.0`）。自己新建模块时，先执行 `go get github.com/golang-migrate/migrate/v4@v4.19.1 golang.org/x/crypto@v0.55.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/cmd/migrate/main.go

查看结果：

```bash
docker exec nexus-agent-postgres-1 psql -U nexus -d nexus_agent -c "select id,username,role from users;"
```

`002_seed.up.sql` 还会预置 6 个模型供应商（DeepSeek、通义、智谱、Kimi、豆包、Ollama）与 8 个内置工具（calculator、datetime、web_search、http_client、code_exec、file_ops、db_query、kb_search）；`003_agent_ownership.up.sql` 给 `agents` 增加 `owner_id` 归属字段与索引。

## ③ 连接数据库：infra/pg.go

作用：创建 GORM 连接、设置连接池、启动时探活。完整 `internal/infra/pg.go`：

> **依赖安装**：本文件导入了第三方包 `gorm.io/driver/postgres`（`v1.5.0`）、`gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get gorm.io/driver/postgres@v1.5.0 gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/infra/pg.go

DSN 在 `configs/config.yaml`：

```yaml
pg:
  dsn: postgres://nexus:nexus123@localhost:5432/nexus_agent?sslmode=disable&search_path=public
  max_open_conns: 50
  max_idle_conns: 10
  conn_max_lifetime: 30m
```

## ④ 模型定义：internal/model/

每个表对应一个带 GORM tag 的结构体。认证与对话域完整 `internal/model/auth.go`：

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。自己新建模块时，先执行 `go get gorm.io/datatypes@v1.2.7` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/auth.go

注意几个细节：
- `json:"-"` 保证 `password_hash` 不会被序列化泄给前端；
- 灵活配置（Agent 绑定的工具、知识库 ID、消息的 tool_calls/refs）用 `datatypes.JSON`（底层是 `json.RawMessage`）存 JSONB；
- 模型定义文件按领域拆分：`auth.go`、`agent.go`、`llm.go`、`rag.go`、`memory.go`、`workflow.go`、`ops.go`。

## ⑤ 数据访问层：Repository 模式

不要在 Handler 或 Service 里直接拼 GORM 查询，而是每个领域一个 Repo。好处：业务层只调方法、SQL 集中管理、方便测试。

整体容器 `internal/repo/repo.go` 完整源码：

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/repo.go

以用户 Repo 为例，`internal/repo/user.go` 完整源码：

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/user.go

要点：
- **一律用 `WithContext(ctx)`**，请求取消能自动中断 SQL；
- **一律用参数占位符 `?`**，不要字符串拼接 SQL（防注入）；
- 查不到会返回 `gorm.ErrRecordNotFound`，由上层决定转成什么业务错误。

会话与消息是对话主链路最常用的 Repo，主要方法包括：`CreateSession`、`GetSession`、`ListSessions`、`CreateMessage`、`ListMessages`、`UpdateSessionStats`（具体方法签名以 `internal/repo/` 对应文件为准）。

## ⑥ 分页与通用查询

列表接口统一用 `page/page_size` 分页，`internal/pkg/pagination/pagination.go` 负责解析参数并计算 `offset/limit`；Repo 返回 `(list, total, error)`，Handler 包装成 `{"code":0,"message":"ok","data":{"list":[...],"total":42}}`。

完整 `internal/pkg/pagination/pagination.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。自己新建模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/pkg/pagination/pagination.go

## ⑦ 本章实践

1. 启动 PostgreSQL 容器（可执行 `cd docs/examples/ch02-env && docker compose --profile core up -d`）；如果已复制完整后端，再在 `backend/` 执行 `make migrate`；
2. 用 `psql` 或任何数据库客户端查看 `\dt`、`\d users`、`select * from model_providers;`（完整后端迁移后）；
3. 找到源码 `internal/model/auth.go` 与 `internal/repo/user.go`，对照本章理解字段映射；
4. 尝试写一个小测试：用 `repo.UserRepo.GetByUsername` 查询 `admin`，确认能取到。

## ⑧ 本章验收

- [ ] 独立示例通过：保持 PostgreSQL core 容器运行，执行 `cd docs/examples/go && go mod download && go run ./ch05-database`，输出包含 `upserted: id=1 username=alice email=alice@example.com`、`found: id=1 username=alice role=admin`、`demo_users count=1`、`deleted demo row, done`；
- [ ] 明确示例只操作独立的 `demo_users` 表，不会改动真实 `users` 表；示例本身即可完成验收，不要求先复制完整后端；
- [ ] 完整后端验收（可选，需先按[完整后端源码](/appendix/source)补齐 `backend/`）：启动 core 容器后执行 `cd backend && NX_SEED_ADMIN_PASSWORD='你的至少16位密码' make migrate`，再执行 `docker exec nexus-agent-postgres-1 psql -U nexus -d nexus_agent -c '\dt'`，能看到 24 张业务表及 `schema_migrations` 迁移记录表；`users` 中有 `admin`，`model_providers` 有 6 条、`tools` 有 8 条；
- [ ] 能结合 `internal/model/auth.go`、`internal/repo/user.go` 解释结构体字段/tag 到表列的映射、`WithContext`、`?` 参数占位符和 `gorm.ErrRecordNotFound` 的处理方式。

## ⑨ 常见坑

| 问题 | 原因 | 解法 |
|---|---|---|
| `relation "xxx" does not exist` | 没执行迁移 | `make migrate` |
| 迁移报错 `password authentication failed` | PG 尚未 ready 或 DSN 不对 | 先 `docker ps` 看 healthy，再核对 `config.yaml` |
| `make migrate` 后又用旧密码登录失败 | 旧版密码 `admin123` 被自动轮换 | 用你这次设置的 `NX_SEED_ADMIN_PASSWORD` |
| 时间字段时区混乱 | 忘用 `TIMESTAMPTZ` | 迁移 SQL 一律用 `TIMESTAMPTZ`，默认 `NOW()` |

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch05-database/`。先安装 Go 依赖并启动 PostgreSQL（可复用前文的 `docker compose --profile core up -d`，首次会拉取 `postgres:19-alpine` 镜像），再运行。

本章示例使用的第三方库是 `gorm.io/gorm` 与 `gorm.io/driver/postgres`（统一模块已声明）；如果迁移到自己的空模块，在模块目录执行：

```bash
go get gorm.io/gorm@v1.30.0 gorm.io/driver/postgres@v1.5.0
```

```bash
cd docs/examples/go
go mod download
go run ./ch05-database
```

预期输出：

```text
upserted: id=1 username=alice email=alice@example.com
found: id=1 username=alice role=admin
demo_users count=1
deleted demo row, done
```

示例使用独立的 `demo_users` 表，不会改动业务 `users` 表。示例自带的建表 SQL 位于 `docs/examples/go/ch05-database/migrations/001_init.up.sql`（只创建 `demo_users`，便于独立运行）：

<<< @/examples/go/ch05-database/migrations/001_init.up.sql

完整 `main.go`（连接池、GORM 模型、增删改查）：

> **依赖安装**：本文件导入了第三方包 `gorm.io/driver/postgres`（`v1.5.0`）、`gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get gorm.io/driver/postgres@v1.5.0 gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/ch05-database/main.go

真实项目的完整迁移 SQL 位于 `backend/migrations/`，按版本顺序执行。`001_init.up.sql`（24 张表）：

<<< @/examples/reference/backend/migrations/001_init.up.sql

`002_seed.up.sql`（6 个供应商 + 8 个内置工具）：

<<< @/examples/reference/backend/migrations/002_seed.up.sql

`003_agent_ownership.up.sql`（Agent 归属字段）：

<<< @/examples/reference/backend/migrations/003_agent_ownership.up.sql

> 默认连接项目 Docker Compose 独立启动的 PostgreSQL 容器（不依赖本机安装的 PostgreSQL）：用户名 `nexus`、密码 `nexus123`、数据库 `nexus_agent`、schema `public`。`DATABASE_URL` 可覆盖默认 DSN，例如：`DATABASE_URL='host=127.0.0.1 user=nexus password=nexus123 dbname=nexus_agent port=5432 sslmode=disable' go run ./ch05-database`。

下一章：保护这些数据安全，实现 [认证与安全](/guide/auth)。

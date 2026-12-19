# 数据层：PostgreSQL 与 GORM

本章实现两件事：**用 SQL 管理表结构**，**用 GORM 读写数据**。对应源码：`backend/migrations/`、`internal/model/`、`internal/repo/`、`internal/infra/pg.go`。

## ① 先理解"表"和"模型"

Agent 平台需要存这些核心数据（完整 schema 见 `migrations/001_init.up.sql`，约 20 张表）：

| 表 | 存什么 | 关键字段 |
|---|---|---|
| `users` | 用户 | username、password_hash(bcrypt)、role |
| `sessions` | 会话 | user_id、agent_id、title、message_count |
| `messages` | 每条消息 | role、content、reasoning_content、tool_calls、refs、token 统计 |
| `model_providers` / `model_configs` | 模型供应商与模型 | base_url、api_key(加密)、model_name、alias、type(chat/embed/rerank) |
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

查看结果：

```bash
docker exec nexus-agent-postgres-1 psql -U nexus -d nexus_agent -c "select id,username,role from users;"
```

`002_seed.up.sql` 还会预置 6 个模型供应商（DeepSeek、通义、智谱、Kimi、豆包、Ollama）与 8 个内置工具（calculator、datetime、web_search、code_client、code_exec、file_ops、db_query、kb_search）。

## ③ 连接数据库：infra/pg.go

作用：创建 GORM 连接、设置连接池、启动时探活。可整段复制（`internal/infra/pg.go`）：

```go
func NewPG(ctx context.Context, cfg *config.PG) (*gorm.DB, error) {
    db, err := gorm.Open(postgres.Open(cfg.DSN), &gorm.Config{
        DisableForeignKeyConstraintWhenMigrating: true, // 表结构交给 SQL 迁移
        Logger: gormlogger.New(gormWriter{},
            gormlogger.Config{SlowThreshold: 200 * time.Millisecond, LogLevel: gormlogger.Warn}),
    })
    if err != nil {
        return nil, fmt.Errorf("open postgres: %w", err)
    }
    sqlDB, err := db.DB()
    if err != nil {
        return nil, err
    }
    sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
    sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
    sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)

    // 启动探活：连不上尽早失败，避免服务带病运行
    pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()
    if err := sqlDB.PingContext(pingCtx); err != nil {
        return nil, fmt.Errorf("ping postgres: %w", err)
    }
    return db, nil
}
```

DSN 在 `configs/config.yaml`：

```yaml
pg:
  dsn: postgres://nexus:nexus123@localhost:5432/nexus_agent?sslmode=disable&search_path=public
  max_open_conns: 50
  max_idle_conns: 10
  conn_max_lifetime: 30m
```

## ④ 模型定义：internal/model/

每个表对应一个带 GORM tag 的结构体。以用户为例：

```go
type User struct {
    ID           int64     `gorm:"primaryKey" json:"id"`
    Username     string    `gorm:"uniqueIndex;size:64" json:"username"`
    Email        string    `gorm:"uniqueIndex;size:128" json:"email"`
    PasswordHash string    `json:"-"`            // json:"-" 永不输出密码哈希
    Role         string    `json:"role"`
    Status       int16     `json:"status"`
    CreatedAt    time.Time `json:"created_at"`
    UpdatedAt    time.Time `json:"updated_at"`
}
func (User) TableName() string { return "users" }
```

注意几个细节：
- `json:"-"` 保证 `password_hash` 不会被序列化泄给前端；
- 灵活配置（Agent 绑定的工具、知识库 ID、消息的 tool_calls/refs）用 `datatypes.JSON`（底层是 `json.RawMessage`）存 JSONB；
- 模型定义文件按领域拆分：`auth.go`、`agent.go`、`llm.go`、`rag.go`、`memory.go`、`workflow.go`、`ops.go`。

## ⑤ 数据访问层：Repository 模式

不要在 Handler 或 Service 里直接拼 GORM 查询，而是每个领域一个 Repo。好处：业务层只调方法、SQL 集中管理、方便测试。

整体容器 `internal/repo/repo.go`：

```go
type Repos struct {
    User    *UserRepo
    Session *SessionRepo
    Agent   *AgentRepo
    LLM     *LLMRepo
    KB      *KBRepo
    Memory  *MemoryRepo
    Tool    *ToolRepo
    // ...
}

func New(db *gorm.DB) *Repos {
    return &Repos{
        User: NewUserRepo(db),
        Session: NewSessionRepo(db),
        // ...
    }
}
```

以用户查询为例（`internal/repo/user.go` 近似实现）：

```go
type UserRepo struct{ db *gorm.DB }

func NewUserRepo(db *gorm.DB) *UserRepo { return &UserRepo{db: db} }

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*model.User, error) {
    var u model.User
    if err := r.db.WithContext(ctx).Where("username = ?", username).First(&u).Error; err != nil {
        return nil, err
    }
    return &u, nil
}
```

要点：
- **一律用 `WithContext(ctx)`**，请求取消能自动中断 SQL；
- **一律用参数占位符 `?`**，不要字符串拼接 SQL（防注入）；
- 查不到会返回 `gorm.ErrRecordNotFound`，由上层决定转成什么业务错误。

会话与消息是对话主链路最常用的 Repo，常用方法：

```go
CreateSession(ctx, session)
GetSession(ctx, id)
ListSessions(ctx, userID, offset, limit)
CreateMessage(ctx, msg)                  // 用户/助手消息落库
ListMessages(ctx, sessionID, limit)      // 取历史窗口
UpdateSessionStats(ctx, sessionID, delta)
```

## ⑥ 分页与通用查询

列表接口统一用 `page/page_size` 分页，`internal/pkg/pagination/pagination.go` 负责解析参数并计算 `offset/limit`；Repo 返回 `(list, total, error)`，Handler 包装成：

```json
{ "code": 0, "message": "ok", "data": { "list": [ ... ], "total": 42 } }
```

## ⑦ 本章实践

1. 启动基础设施并执行 `make migrate`；
2. 用 `psql` 或任何数据库客户端查看 `\dt`、`\d users`、`select * from model_providers;`；
3. 找到源码 `internal/model/auth.go` 与 `internal/repo/user.go`，对照本章理解字段映射；
4. 尝试写一个小测试：用 `repo.UserRepo.GetByUsername` 查询 `admin`，确认能取到。

## ⑧ 常见坑

| 问题 | 原因 | 解法 |
|---|---|---|
| `relation "xxx" does not exist` | 没执行迁移 | `make migrate` |
| 迁移报错 `password authentication failed` | PG 尚未 ready 或 DSN 不对 | 先 `docker ps` 看 healthy，再核对 `config.yaml` |
| `make migrate` 后又用旧密码登录失败 | 旧版密码 `admin123` 被自动轮换 | 用你这次设置的 `NX_SEED_ADMIN_PASSWORD` |
| 时间字段时区混乱 | 忘用 `TIMESTAMPTZ` | 迁移 SQL 一律用 `TIMESTAMPTZ`，默认 `NOW()` |

下一章：保护这些数据安全，实现 [认证与安全](/guide/auth)。

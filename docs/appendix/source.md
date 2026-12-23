# 完整后端源码（可直接复制）

这一页把完整后端 `backend/` 的**全部文件**按目录列出来，内容来自仓库真实源码（仅把模块路径替换为 `github.com/zuishuaicc/go-agent`）。不需要再去源码目录里找文件，按顺序复制到本地即可。

> 完整后端的 `internal/` 是相互依赖的整体：`internal/api` 依赖 `internal/service`、`internal/security`、`internal/model` 等，不能只复制其中一两个目录。本页包含全部 104 个 `.go` 文件以及配置、迁移 SQL、构建和部署文件。

## ① 先创建目录

```bash
mkdir -p backend/{cmd/{server,worker,cli,migrate},configs,deployments/{prometheus,grafana/provisioning/datasources},internal/{a2a,agent/{host,naive,runtime},api,config,infra,llm,mcp,memory/{long_term,session,short_term},model,observability/logger,pkg/{errcode,pagination,response,sse},rag/{engine,loader,splitter},repo,security,service,tool,vector,worker,workflow},migrations}
cd backend
```

## ② 依赖安装

本页开头「模块与构建文件」中的 `go.mod` / `go.sum` 已经包含完整后端的全部依赖，复制完成后在 `backend/` 执行：

```bash
go mod download
# 如果自己改过 import 或想自动整理依赖：
go mod tidy
# 访问 proxy.golang.org 超时时：
GOPROXY=https://goproxy.cn,direct go mod tidy
```

> 完整复制本页时不需要逐条 `go get`：依赖版本都写在 `go.mod` 里。下面每个文件前的「依赖安装」提示列出了该文件 import 的第三方包，方便你把单个文件复制到自己的模块时先 `go get` 安装。

## ③ 全部源码文件

### 模块与构建文件

#### `go.mod`

<<< @/examples/reference/backend/go.mod

#### `go.sum`

<<< @/examples/reference/backend/go.sum

#### `Makefile`

<<< @/examples/reference/backend/Makefile

#### `.gitignore`

<<< @/examples/reference/backend/.gitignore

### 配置

#### `configs/config.yaml`

<<< @/examples/reference/backend/configs/config.yaml

#### `internal/config/config.go`

> **依赖安装**：本文件导入了第三方包 `github.com/spf13/viper`（`v1.21.0`）。单独复制到自己的模块时，先执行 `go get github.com/spf13/viper@v1.21.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/config/config.go

#### `internal/config/config_test.go`

<<< @/examples/reference/backend/internal/config/config_test.go

### 程序入口

#### `cmd/server/main.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/minio/minio-go/v7`（`v7.3.0`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/minio/minio-go/v7@v7.3.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/cmd/server/main.go

#### `cmd/worker/main.go`

<<< @/examples/reference/backend/cmd/worker/main.go

#### `cmd/migrate/main.go`

> **依赖安装**：本文件导入了第三方包 `github.com/golang-migrate/migrate/v4`（`v4.19.1`）、`golang.org/x/crypto`（`v0.55.0`）。单独复制到自己的模块时，先执行 `go get github.com/golang-migrate/migrate/v4@v4.19.1 golang.org/x/crypto@v0.55.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/cmd/migrate/main.go

#### `cmd/cli/main.go`

<<< @/examples/reference/backend/cmd/cli/main.go

### 可观测性

#### `internal/observability/logger/logger.go`

> **依赖安装**：本文件导入了第三方包 `go.uber.org/zap`（`v1.28.0`）。单独复制到自己的模块时，先执行 `go get go.uber.org/zap@v1.28.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/logger/logger.go

#### `internal/observability/log.go`

> **依赖安装**：本文件导入了第三方包 `go.uber.org/zap`（`v1.28.0`）。单独复制到自己的模块时，先执行 `go get go.uber.org/zap@v1.28.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/log.go

#### `internal/observability/otel.go`

> **依赖安装**：本文件导入了第三方包 `go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp`（`v1.46.0`）、`go.opentelemetry.io/otel/sdk`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。单独复制到自己的模块时，先执行 `go get go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp@v1.46.0 go.opentelemetry.io/otel/sdk@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/otel.go

#### `internal/observability/metrics.go`

> **依赖安装**：本文件导入了第三方包 `github.com/prometheus/client_golang`（`v1.24.1`）。单独复制到自己的模块时，先执行 `go get github.com/prometheus/client_golang@v1.24.1`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/observability/metrics.go

#### `internal/observability/agent_trace.go`

<<< @/examples/reference/backend/internal/observability/agent_trace.go

### 安全

#### `internal/security/jwt.go`

> **依赖安装**：本文件导入了第三方包 `github.com/golang-jwt/jwt/v5`（`v5.3.1`）。单独复制到自己的模块时，先执行 `go get github.com/golang-jwt/jwt/v5@v5.3.1`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/security/jwt.go

#### `internal/security/encryption.go`

<<< @/examples/reference/backend/internal/security/encryption.go

#### `internal/security/context.go`

<<< @/examples/reference/backend/internal/security/context.go

#### `internal/security/sanitizer.go`

<<< @/examples/reference/backend/internal/security/sanitizer.go

#### `internal/security/prompt_guard.go`

<<< @/examples/reference/backend/internal/security/prompt_guard.go

#### `internal/security/jwt_test.go`

<<< @/examples/reference/backend/internal/security/jwt_test.go

### 数据模型

#### `internal/model/agent.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/agent.go

#### `internal/model/auth.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/auth.go

#### `internal/model/eval.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/eval.go

#### `internal/model/llm.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/llm.go

#### `internal/model/memory.go`

<<< @/examples/reference/backend/internal/model/memory.go

#### `internal/model/ops.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/ops.go

#### `internal/model/rag.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/rag.go

#### `internal/model/workflow.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/model/workflow.go

### 基础设施连接

#### `internal/infra/milvus.go`

> **依赖安装**：本文件导入了第三方包 `github.com/milvus-io/milvus-sdk-go/v2`（`v2.4.2`）。单独复制到自己的模块时，先执行 `go get github.com/milvus-io/milvus-sdk-go/v2@v2.4.2`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/infra/milvus.go

#### `internal/infra/minio.go`

> **依赖安装**：本文件导入了第三方包 `github.com/minio/minio-go/v7`（`v7.3.0`）。单独复制到自己的模块时，先执行 `go get github.com/minio/minio-go/v7@v7.3.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/infra/minio.go

#### `internal/infra/pg.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/driver/postgres`（`v1.5.0`）、`gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/driver/postgres@v1.5.0 gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/infra/pg.go

#### `internal/infra/redis.go`

> **依赖安装**：本文件导入了第三方包 `github.com/redis/go-redis/v9`（`v9.22.0`）。单独复制到自己的模块时，先执行 `go get github.com/redis/go-redis/v9@v9.22.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/infra/redis.go

### 数据访问层

#### `internal/repo/agent.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/agent.go

#### `internal/repo/llm.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/llm.go

#### `internal/repo/ops.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/ops.go

#### `internal/repo/rag.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/rag.go

#### `internal/repo/repo.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/repo.go

#### `internal/repo/session.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/session.go

#### `internal/repo/user.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/repo/user.go

### 数据库迁移

#### `migrations/001_init.down.sql`

<<< @/examples/reference/backend/migrations/001_init.down.sql

#### `migrations/001_init.up.sql`

<<< @/examples/reference/backend/migrations/001_init.up.sql

#### `migrations/002_seed.down.sql`

<<< @/examples/reference/backend/migrations/002_seed.down.sql

#### `migrations/002_seed.up.sql`

<<< @/examples/reference/backend/migrations/002_seed.up.sql

#### `migrations/003_agent_ownership.down.sql`

<<< @/examples/reference/backend/migrations/003_agent_ownership.down.sql

#### `migrations/003_agent_ownership.up.sql`

<<< @/examples/reference/backend/migrations/003_agent_ownership.up.sql

### 通用工具包

#### `internal/pkg/errcode/errcode.go`

<<< @/examples/reference/backend/internal/pkg/errcode/errcode.go

#### `internal/pkg/pagination/pagination.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/pkg/pagination/pagination.go

#### `internal/pkg/response/response.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/pkg/response/response.go

#### `internal/pkg/sse/sse.go`

<<< @/examples/reference/backend/internal/pkg/sse/sse.go

### 业务服务层

#### `internal/service/a2asvc.go`

<<< @/examples/reference/backend/internal/service/a2asvc.go

#### `internal/service/agentsvc.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/agentsvc.go

#### `internal/service/auth.go`

> **依赖安装**：本文件导入了第三方包 `github.com/redis/go-redis/v9`（`v9.22.0`）、`golang.org/x/crypto`（`v0.55.0`）、`gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get github.com/redis/go-redis/v9@v9.22.0 golang.org/x/crypto@v0.55.0 gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/auth.go

#### `internal/service/auth_test.go`

<<< @/examples/reference/backend/internal/service/auth_test.go

#### `internal/service/chatsvc.go`

<<< @/examples/reference/backend/internal/service/chatsvc.go

#### `internal/service/kbsvc.go`

> **依赖安装**：本文件导入了第三方包 `github.com/minio/minio-go/v7`（`v7.3.0`）。单独复制到自己的模块时，先执行 `go get github.com/minio/minio-go/v7@v7.3.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/kbsvc.go

#### `internal/service/mcpsvc.go`

<<< @/examples/reference/backend/internal/service/mcpsvc.go

#### `internal/service/memorysvc.go`

<<< @/examples/reference/backend/internal/service/memorysvc.go

#### `internal/service/modelsvc.go`

<<< @/examples/reference/backend/internal/service/modelsvc.go

#### `internal/service/service.go`

> **依赖安装**：本文件导入了第三方包 `github.com/redis/go-redis/v9`（`v9.22.0`）、`gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get github.com/redis/go-redis/v9@v9.22.0 gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/service.go

#### `internal/service/workflowsvc.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）、`gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7 gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/workflowsvc.go

### HTTP API 层

#### `internal/api/handler.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler.go

#### `internal/api/handler_agent.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_agent.go

#### `internal/api/handler_auth.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_auth.go

#### `internal/api/handler_chat.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_chat.go

#### `internal/api/handler_integration.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_integration.go

#### `internal/api/handler_kb.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_kb.go

#### `internal/api/handler_memory.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_memory.go

#### `internal/api/handler_model.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_model.go

#### `internal/api/handler_workflow.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/handler_workflow.go

#### `internal/api/logging.go`

<<< @/examples/reference/backend/internal/api/logging.go

#### `internal/api/middleware.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/middleware.go

#### `internal/api/response.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/response.go

#### `internal/api/router.go`

> **依赖安装**：本文件导入了第三方包 `github.com/cloudwego/hertz`（`v0.10.6`）、`github.com/prometheus/client_golang`（`v1.24.1`）、`github.com/prometheus/common`（`v0.71.0`）。单独复制到自己的模块时，先执行 `go get github.com/cloudwego/hertz@v0.10.6 github.com/prometheus/client_golang@v1.24.1 github.com/prometheus/common@v0.71.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/api/router.go

### LLM 网关

#### `internal/llm/fallback.go`

<<< @/examples/reference/backend/internal/llm/fallback.go

#### `internal/llm/gateway.go`

> **依赖安装**：本文件导入了第三方包 `go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。单独复制到自己的模块时，先执行 `go get go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/llm/gateway.go

#### `internal/llm/openai_compatible.go`

<<< @/examples/reference/backend/internal/llm/openai_compatible.go

#### `internal/llm/provider.go`

<<< @/examples/reference/backend/internal/llm/provider.go

#### `internal/llm/ratelimiter.go`

<<< @/examples/reference/backend/internal/llm/ratelimiter.go

#### `internal/llm/retry.go`

<<< @/examples/reference/backend/internal/llm/retry.go

#### `internal/llm/tokenizer.go`

<<< @/examples/reference/backend/internal/llm/tokenizer.go

#### `internal/llm/types.go`

<<< @/examples/reference/backend/internal/llm/types.go

### 工具系统

#### `internal/tool/builtin_code.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/builtin_code.go

#### `internal/tool/builtin_files.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/builtin_files.go

#### `internal/tool/builtin_simple.go`

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）。单独复制到自己的模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/builtin_simple.go

#### `internal/tool/builtin_web.go`

<<< @/examples/reference/backend/internal/tool/builtin_web.go

#### `internal/tool/executor.go`

<<< @/examples/reference/backend/internal/tool/executor.go

#### `internal/tool/executor_impl.go`

> **依赖安装**：本文件导入了第三方包 `go.opentelemetry.io/otel`（`v1.46.0`）。单独复制到自己的模块时，先执行 `go get go.opentelemetry.io/otel@v1.46.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/executor_impl.go

#### `internal/tool/registry.go`

<<< @/examples/reference/backend/internal/tool/registry.go

#### `internal/tool/sandbox.go`

> **依赖安装**：本文件导入了第三方包 `github.com/docker/docker`（`v28.5.2+incompatible`）。单独复制到自己的模块时，先执行 `go get github.com/docker/docker@v28.5.2+incompatible`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/sandbox.go

#### `internal/tool/util.go`

<<< @/examples/reference/backend/internal/tool/util.go

### Agent 与运行时

#### `internal/agent/event.go`

<<< @/examples/reference/backend/internal/agent/event.go

#### `internal/agent/host/host.go`

<<< @/examples/reference/backend/internal/agent/host/host.go

#### `internal/agent/naive/react_loop.go`

<<< @/examples/reference/backend/internal/agent/naive/react_loop.go

#### `internal/agent/runtime/planner.go`

<<< @/examples/reference/backend/internal/agent/runtime/planner.go

#### `internal/agent/runtime/runner.go`

<<< @/examples/reference/backend/internal/agent/runtime/runner.go

#### `internal/agent/runtime/util.go`

<<< @/examples/reference/backend/internal/agent/runtime/util.go

### RAG 与向量检索

#### `internal/rag/engine/engine.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/engine/engine.go

#### `internal/rag/engine/fusion.go`

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。单独复制到自己的模块时，先执行 `go get gorm.io/datatypes@v1.2.7`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/engine/fusion.go

#### `internal/rag/loader/loader.go`

> **依赖安装**：本文件导入了第三方包 `github.com/dslipak/pdf`（`v0.0.2`）。单独复制到自己的模块时，先执行 `go get github.com/dslipak/pdf@v0.0.2`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/loader/loader.go

#### `internal/rag/splitter/splitter.go`

<<< @/examples/reference/backend/internal/rag/splitter/splitter.go

#### `internal/vector/milvus_store.go`

> **依赖安装**：本文件导入了第三方包 `github.com/milvus-io/milvus-sdk-go/v2`（`v2.4.2`）。单独复制到自己的模块时，先执行 `go get github.com/milvus-io/milvus-sdk-go/v2@v2.4.2`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/vector/milvus_store.go

#### `internal/vector/store.go`

<<< @/examples/reference/backend/internal/vector/store.go

### 记忆系统

#### `internal/memory/long_term/long_term.go`

<<< @/examples/reference/backend/internal/memory/long_term/long_term.go

#### `internal/memory/session/session.go`

> **依赖安装**：本文件导入了第三方包 `github.com/redis/go-redis/v9`（`v9.22.0`）、`gorm.io/gorm`（`v1.30.0`）。单独复制到自己的模块时，先执行 `go get github.com/redis/go-redis/v9@v9.22.0 gorm.io/gorm@v1.30.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/memory/session/session.go

#### `internal/memory/short_term/short_term.go`

<<< @/examples/reference/backend/internal/memory/short_term/short_term.go

#### `internal/memory/short_term/summarizer.go`

<<< @/examples/reference/backend/internal/memory/short_term/summarizer.go

### 工作流引擎

#### `internal/workflow/dsl.go`

> **依赖安装**：本文件导入了第三方包 `gopkg.in/yaml.v3`（`v3.0.1`）。单独复制到自己的模块时，先执行 `go get gopkg.in/yaml.v3@v3.0.1`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/workflow/dsl.go

#### `internal/workflow/engine.go`

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）。单独复制到自己的模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/workflow/engine.go

### MCP 与 A2A

#### `internal/a2a/client.go`

<<< @/examples/reference/backend/internal/a2a/client.go

#### `internal/a2a/server.go`

<<< @/examples/reference/backend/internal/a2a/server.go

#### `internal/a2a/types.go`

<<< @/examples/reference/backend/internal/a2a/types.go

#### `internal/mcp/client.go`

<<< @/examples/reference/backend/internal/mcp/client.go

### 异步 Worker

#### `internal/worker/worker.go`

> **依赖安装**：本文件导入了第三方包 `github.com/minio/minio-go/v7`（`v7.3.0`）、`github.com/redis/go-redis/v9`（`v9.22.0`）。单独复制到自己的模块时，先执行 `go get github.com/minio/minio-go/v7@v7.3.0 github.com/redis/go-redis/v9@v9.22.0`；复制完整后端时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/worker/worker.go

### 部署与压测脚本

#### `deployments/Dockerfile`

<<< @/examples/reference/backend/deployments/Dockerfile

#### `deployments/docker-compose.yaml`

<<< @/examples/reference/backend/deployments/docker-compose.yaml

#### `deployments/grafana/provisioning/datasources/prometheus.yaml`

<<< @/examples/reference/backend/deployments/grafana/provisioning/datasources/prometheus.yaml

#### `deployments/prometheus/prometheus.yml`

<<< @/examples/reference/backend/deployments/prometheus/prometheus.yml

#### `k6-healthz.js`

<<< @/examples/reference/backend/k6-healthz.js

#### `k6-login.js`

<<< @/examples/reference/backend/k6-login.js


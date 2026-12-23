# 环境搭建与首次跑通

这一章的目标只有一个：**先把现成项目完整跑起来**，亲眼看到「登录 → 配模型 → 流式对话」。之后各章再拆开重写。

## ① 安装开发工具

| 工具 | 版本要求 | 检查命令 | 用途 |
|---|---|---|---|
| Go | ≥ 1.26 | `go version` | 编译运行后端 |
| Node.js | 20.19+ 或 22.12+ | `node -v` | 运行前端/文档站 |
| pnpm | ≥ 9（推荐新版） | `pnpm -v` | 安装前端与文档站依赖（本项目统一用 pnpm，不用 npm） |
| Docker Desktop（或 Podman） | 支持 `docker compose` | `docker --version` | 启动数据库等中间件 |
| Git | 任意 | `git --version` | 下载代码 |

> 只有 Podman 也可以，需要把 `backend/Makefile` 里的 `docker compose` 换成 `podman compose`，Prometheus 里的 `host.docker.internal` 换成 `host.containers.internal`。详见[联调与上线](/guide/deploy#_5-podman-适配)。

### 安装 Go 模块依赖

仓库里有两个独立的 Go 模块（各自有 `go.mod`）：

- 完整后端：`backend/`
- 教学示例：`docs/examples/go/`

拿到仓库后，进入对应模块目录下载 `go.mod` / `go.sum` 已经声明的依赖：

```bash
# 完整后端依赖（首次拉代码后执行一次）
cd backend
go mod download

# 文档里的 go run 示例依赖（首次拉代码后执行一次）
cd docs/examples/go
go mod download
```

> `go mod download` 只下载 `go.mod` 中已有的依赖，不会改动 `go.mod`，也不需要网络每次重新解析。不要在仓库根目录直接 `go run`：根目录没有 `go.mod`，必须先 `cd` 到对应模块目录。

如果你是在空目录里从零敲代码，遇到：

```text
could not import github.com/xxx/yyy (no required module provides package ...)
```

说明当前 `go.mod` 还没有这个第三方依赖，执行 `go get` 或 `go mod tidy`：

```bash
# 方式 A：只补某一个报错的包（在 go.mod 所在目录执行）
go get github.com/xxx/yyy

# 方式 B：根据源码 import 自动补齐/清理全部依赖（推荐）
go mod tidy

# 访问 proxy.golang.org 超时时使用国内代理
GOPROXY=https://goproxy.cn,direct go mod tidy
```

例如 `internal/api/router.go` 用到 Prometheus：

```bash
go get github.com/prometheus/client_golang/prometheus
go get github.com/prometheus/common/expfmt
```

注意两点：

1. `go get` 只能安装**第三方模块**，不能补项目自己的包。例如报 `package github.com/zuishuaicc/go-agent/internal/security: no required module provides package`，通常是 `backend/internal/security/` 源码目录缺失，要先补源码；
2. 只把 `internal/api/router.go` 等零散文件复制到空模块里是编译不过的，它依赖整个 `internal/` 源码树。想直接跑请使用 `docs/examples/go` 的完整可运行示例，或复制完整的 `backend/`。

> **想从零复制完整后端？** 不需要去源码目录找文件：[完整后端源码（可直接复制）](/appendix/source) 已经把 `backend/` 的全部 104 个 Go 文件、`configs/`、`migrations/`、`deployments/`、`Makefile`、`go.mod`、`go.sum` 按目录列好，逐个复制后执行 `go mod download` 即可编译。
>
> **想一边写一边调试？** 不要一次把完整后端全写完：按[渐进式开发与调试路线](/guide/incremental) 先在各章独立示例 `docs/examples/go/chXX` 中写和调，再用完整后端基线逐功能改造。

在执行 `go get` / `go mod tidy` 后，IDE（gopls）如果仍显示 `BrokenImport` 或 `No packages found`，重启一下 Go Language Server 或重开窗口即可。

### 安装前端与文档站依赖

前端、最小前端示例、VitePress 文档站都用 **pnpm**（本项目不使用 npm）：

```bash
# 完整前端
cd frontend
pnpm install

# 文档最小前端示例
cd docs/examples/frontend
pnpm install

# 本地预览/构建文档站
cd docs
pnpm install
```

### 各章示例需要哪些第三方依赖

统一模块 `docs/examples/go/go.mod` 已声明全部示例依赖，正常只需执行上面的 `go mod download`。下面列出每章涉及的第三方库，方便你迁移到自己的模块时按需 `go get`：

| 章节 | 第三方依赖 | 说明 |
|---|---|---|
| Go 零基础 | 无（仅标准库） | `ch03-go-basics` |
| 工程骨架 | Hertz、Viper、Zap | `ch04-skeleton` |
| 数据层 | GORM、PostgreSQL 驱动 | 另需启动 PostgreSQL 容器 |
| 认证安全 | Hertz、`golang-jwt/jwt/v5`、`golang.org/x/crypto` | 完整后端还用到 `go-redis` |
| LLM 网关 | 无（仅标准库） | 示例用 `net/http` 访问 OpenAI 兼容接口 |
| 工具系统 | `expr-lang/expr` | `calculator` 表达式求值 |
| ReAct Agent | 无（仅标准库） | `ch09-agent` |
| RAG | 无（仅标准库） | 真实后端额外使用 Milvus SDK、PDF 解析库 |
| 记忆 | 无（仅标准库） | 真实后端额外使用 Milvus SDK、Redis |
| 工作流 | `expr-lang/expr`、`gopkg.in/yaml.v3` | YAML DSL + 条件表达式 |
| MCP/A2A | 无（仅标准库） | `ch13-mcp-a2a` |
| 异步与可观测 | Zap（示例）、Prometheus、OpenTelemetry、Redis | 后三者用于真实后端/Worker 与观测栈 |

完整后端从零初始化时，直接依赖清单（与 `backend/go.mod` 一致；已有现成 `go.mod` 时不需要重复执行，直接 `go mod download`）：

```bash
go get \
  github.com/cloudwego/hertz@v0.10.6 \
  github.com/spf13/viper@v1.21.0 \
  go.uber.org/zap@v1.28.0 \
  gorm.io/gorm@v1.30.0 gorm.io/driver/postgres@v1.5.0 gorm.io/datatypes@v1.2.7 \
  github.com/golang-jwt/jwt/v5@v5.3.1 golang.org/x/crypto@v0.55.0 \
  github.com/expr-lang/expr@v1.17.8 gopkg.in/yaml.v3@v3.0.1 \
  github.com/prometheus/client_golang@v1.24.1 github.com/prometheus/common@v0.71.0 \
  go.opentelemetry.io/otel@v1.46.0 \
  go.opentelemetry.io/otel/sdk@v1.46.0 \
  go.opentelemetry.io/otel/trace@v1.46.0 \
  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp@v1.46.0 \
  github.com/redis/go-redis/v9@v9.22.0 \
  github.com/milvus-io/milvus-sdk-go/v2@v2.4.2 \
  github.com/minio/minio-go/v7@v7.3.0 \
  github.com/docker/docker@v28.5.2+incompatible \
  github.com/dslipak/pdf@v0.0.2 \
  github.com/golang-migrate/migrate/v4@v4.19.1
```

> 三个命令的关系：`go mod download` 按已有 `go.mod` 下载；`go get` 添加/升级某个依赖；`go mod tidy` 按源码实际 import 整理全部依赖。首次拿到现成项目只用第一条，自己新增 import 报错时用后面两种。

## ② 启动基础设施

```bash
cd backend
make compose-core
```

这条命令会执行：

```bash
docker compose -f deployments/docker-compose.yaml --profile core up -d
```

启动 6 个容器（都在项目名 `nexus-agent` 分组下）：

| 容器 | 端口 | 作用 | 默认账号 |
|---|---|---|---|
| postgres | 5432 | 项目独立容器（不依赖本机 PostgreSQL）：用户、会话、消息、知识库元数据 | `nexus / nexus123`，数据库 `nexus_agent` |
| redis | 6380 | 缓存、Token 白名单、异步任务队列 | 无密码 |
| minio | 9000 / 9001 | 对象存储（文档原件） | `minioadmin / minioadmin` |
| etcd | —（仅内网） | Milvus 的元数据存储依赖 | — |
| milvus | 19530 | 向量数据库（存文档向量、记忆向量） | — |
| milvus-minio | —（仅内网） | Milvus 专用对象存储 | — |

确认全部起来：

```bash
docker ps
# 看到 nexus-agent-* 容器都是 Up，其中 postgres 是 (healthy)
```

::: warning MinIO 镜像拉不动？
如果报 `pull access denied for minio/minio`，是因为官方已不在 Docker Hub 发布该仓库。本项目 compose 已改用 `pgsty/minio:latest`（社区维护 fork，用法一致）。若你拿到的是旧版本，把两处 `image: minio/minio:latest` 改成 `image: pgsty/minio:latest` 即可。
:::

## ③ 数据库迁移 + 初始化管理员

```bash
cd backend
# 把引号里的值换成你自己的管理员密码（至少 16 位；下文示例用它登录，实际以你设置的为准）
NX_SEED_ADMIN_PASSWORD='你的至少16位密码' make migrate
```

作用：执行 `migrations/*.up.sql` 建表，并创建管理员 `admin`（密码至少 16 位；不设环境变量则随机生成并打印在输出里，只出现一次）。

看到 `migrations applied` 和 `seeded admin user: admin` 就成功了。

验证表已建好：

```bash
docker exec nexus-agent-postgres-1 psql -U nexus -d nexus_agent -c '\dt'
```

## ④ 启动后端与前端

> 开始前确认 `backend/` 是**完整后端**（至少包含 `Makefile`、`cmd/server/main.go`、`cmd/migrate/main.go`、`internal/service/` 等全部文件）。如果 `backend/` 还只有零散文件，先按[完整后端源码（可直接复制）](/appendix/source) 补齐，否则 `make compose-core` / `make migrate` / `make run` 都会失败。

打开两个终端：

```bash
# 终端 A：后端
cd backend
make run
# 日志出现 nexus-agent server started  port=8080 即成功
# 同时启动 A2A :8082，pprof 诊断 :6060
```

```bash
# 终端 B：前端
cd frontend
pnpm install
pnpm run dev
# 打开 http://localhost:5173
```

> 前端 Vite 开发服务器会把 `/api` 和 `/healthz` 代理到 `http://localhost:8080`，所以浏览器只访问 5173 即可，不涉及跨域。
> 如果前端已经在运行，不要重复启动；`pnpm install` 只需第一次执行。

完整流程还需要异步任务 Worker（否则上传文档不会被解析）：

```bash
# 终端 C：Worker
cd backend
make run-worker
```

### 启动顺序总结

```text
0. cd backend && go mod download；cd frontend && pnpm install
1. make compose-core   （容器：PG/Redis/MinIO/Milvus/etcd）
2. make migrate        （建表 + 管理员）
3. make run            （后端 API :8080）
4. make run-worker     （异步 Worker，可选）
5. pnpm run dev         （前端 :5173）
```

## ⑤ 配置模型

1. 浏览器打开 `http://localhost:5173`，用 `admin` / 你设置的密码登录。
2. 进入左侧导航的 **模型管理** 页面（页面分为「模型供应商」和「模型配置」两个区块）。
   - 迁移只预置了 6 个**模型供应商**（`deepseek`、`qwen`、`zhipu`、`moonshot`、`doubao`、`ollama`），**没有预置任何模型配置**；
   - 在「模型供应商」里编辑 **DeepSeek**，填入你在 DeepSeek 平台申请的 `API Key` 并保存；
   - 在「模型配置」里新增一条对话模型：供应商选 DeepSeek、类型选 `chat`、上游模型名填 `deepseek-chat`、别名填 `deepseek-chat`、勾选「默认」；
   - 如需使用知识库（RAG）或长期记忆，再新增一条向量模型：类型选 `embedding`、别名必须为 `bge-m3`（维度 1024，与 `configs/config.yaml` 的 `milvus.dim` 一致）。**DeepSeek 没有 `/embeddings` 接口**，需要改用 Ollama，或新增 SiliconFlow 等支持 embedding 的供应商（例如 SiliconFlow 的上游模型名 `BAAI/bge-m3`）。

> **没有 API Key 想零成本学习？**
> 用本地 Ollama：
> ```bash
> cd backend
> docker compose -f deployments/docker-compose.yaml --profile full up -d   # 在 core 基础上加 ollama(:11434) 和 searxng(:8081)
> # 或者直接用 make compose-up：它等价于 --profile full --profile obs（还会额外启动 Jaeger/Prometheus/Grafana）
> docker exec -it nexus-agent-ollama-1 ollama pull qwen2.5:3b   # 拉一个对话模型
> docker exec -it nexus-agent-ollama-1 ollama pull bge-m3       # 拉向量模型
> ```
> 然后在左侧导航「模型管理」中，用已预置的 `ollama` 供应商（base_url 为 `http://127.0.0.1:11434/v1`，api_key 留空即可）分别新增一条 `chat` 模型（上游名 `qwen2.5:3b`，别名可设为 `deepseek-chat` 或按需选择）和一条 `embedding` 模型（上游名 `bge-m3`，别名 `bge-m3`）。
>
> 注意：`configs/config.yaml` 里的 `llm.local` 字段目前只是预留配置，源码中尚未实现「自动切换本地模型」，不要依赖它；请在模型管理中通过供应商与模型配置来切换。

3. 回到 **对话页** 发一句「你好」，应看到：
   - 文字逐字流式出现；
   - 若使用推理模型，还有思考过程折叠区；
   - 下方有 token 用量。

## ⑥ 验收清单

```bash
curl -s http://localhost:8080/healthz              # {"status":"ok"}
curl -s http://localhost:5173/healthz              # 经前端代理也返回 ok
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"你的密码"}'    # 返回 access_token / refresh_token
```

- [ ] 浏览器登录成功
- [ ] 对话页能流式回复
- [ ] 左侧导航「模型管理」中能看到模型供应商/模型配置
- [ ] `docker ps` 中 6 个容器正常

## ⑦ 常见启动问题

| 现象 | 原因 | 解决 |
|---|---|---|
| 后端启动报 `relation "model_configs" does not exist` | 没跑迁移 | 执行 `make migrate` |
| `make migrate` 连接失败 | 容器还没健康 | 等几秒或 `docker compose ... ps` 查看状态 |
| 前端打开但接口全报错 | 后端没起来或退出 | 看后端终端报错；`lsof -iTCP:8080 -sTCP:LISTEN` 检查 |
| 停后端后仍然端口占用 | `go run` 的子进程还在 | `lsof -ti:8080 \| xargs kill`（8082 同理） |
| `pull access denied for minio/minio` | 镜像仓库不存在 | 用 `pgsty/minio:latest` |
| 对话报「默认模型未配置」/ 模型错误 | 没填 API Key，或没有创建 chat 模型配置 | 左侧导航「模型管理」：给供应商填 Key，新建 `deepseek-chat` 的 chat 模型并设为默认 |
| 端口冲突 | 本机已占用 5432 等 | 修改 `docker-compose.yaml` 映射和 `configs/config.yaml` |
| 报 `could not import ... (no required module provides package)` / `BrokenImport` | 当前 `go.mod` 没声明第三方依赖 | 在 `backend/` 或 `docs/examples/go/` 执行 `go mod tidy`；只缺一个包时 `go get <包路径>` |
| IDE 报 `No packages found for open file ... (go list)` | `go list` 加载包失败（缺依赖、缺项目内部目录或 `go.mod` 未整理） | 先 `go mod tidy`；确认同目录源码完整；`cd 对应模块 && go build ./...` 定位真正错误 |
| 报 `undefined: logError` 等小写函数 | 只复制了单个 `.go` 文件，缺同 `package` 的配套文件 | 同目录放齐同包文件（如 `response.go` 需要 `logging.go`）；按包编译 `go build ./...` 而不是只编译单文件 |
| `go get` / `go mod tidy` 卡住或 `i/o timeout` | 无法访问 `proxy.golang.org` | `GOPROXY=https://goproxy.cn,direct go mod tidy` |

更多排错见[常见问题与排错](/appendix/faq)。

## 本章完整可运行代码

本章的完整编排文件在 `docs/examples/ch02-env/`。直接进入该目录启动核心基础设施：

```bash
cd docs/examples/ch02-env
docker compose --profile core up -d
docker compose --profile core ps
```

核心 6 个容器：`postgres`、`redis`、`minio`、`etcd`、`milvus`、`milvus-minio`。首次启动后确认 `postgres` 变为 `healthy`（启动时长以实际为准）：

```text
NAME                        IMAGE                         STATUS
nexus-agent-postgres-1      postgres:19-alpine            Up 2 minutes (healthy)
nexus-agent-redis-1         redis:7-alpine                Up 2 minutes
nexus-agent-minio-1         pgsty/minio:latest            Up 2 minutes
nexus-agent-etcd-1          quay.io/coreos/etcd:v3.5.14   Up 2 minutes
nexus-agent-milvus-1        milvusdb/milvus:v2.5.6        Up 2 minutes
nexus-agent-milvus-minio-1  pgsty/minio:latest            Up 2 minutes
```

完整 `docker-compose.yaml`：

<<< @/examples/ch02-env/docker-compose.yaml

观测栈使用的 Prometheus 配置 `prometheus/prometheus.yml`：

<<< @/examples/ch02-env/prometheus/prometheus.yml

Grafana 数据源配置 `grafana/provisioning/datasources/prometheus.yaml`：

<<< @/examples/ch02-env/grafana/provisioning/datasources/prometheus.yaml

> 说明：`--profile core` 只需要上面这些文件与 `init/` 目录；`--profile full` 里的 Ollama / SearXNG 配置与完整项目一致。示例目录里的 `init/README.md` 保证 PostgreSQL 初始化挂载目录存在。

下一步：正式动手写代码之前，先花一章补齐 [Go 零基础](/guide/go-basics)。

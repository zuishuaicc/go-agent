# 联调、测试与上线

恭喜你走到最后一章。前面 14 章分别实现了「零件」，这一章把它们装成一辆能上路的车：测试、编译、生产配置加固、容器化、启动顺序、Podman 适配和排错手册。

## ① 代码质量三道关

### 1. 编译检查

一开始先安装依赖，否则编译、类型检查和前端构建都会报缺包：

```bash
# 后端 Go 依赖（首次）
cd backend
go mod download

# 前端依赖（首次；统一用 pnpm）
cd ../frontend
pnpm install
```

```bash
cd backend
go mod download         # 首次下载 go.mod 中的依赖
go build ./...          # 编译所有包（不产出文件）
go vet ./...            # 官方静态检查，能抓出常见低级错误
make build              # 产出 bin/nexus-agent、nexus-agent-worker、nexus-agent-cli
```

前端类型检查：

```bash
cd frontend
pnpm install            # 首次安装依赖（package.json 声明的 React/Vite/TypeScript 等）
pnpm run typecheck      # tsc --noEmit，strict 模式
pnpm run build          # 类型检查 + 打包到 dist/
```

### 2. 自动化测试

```bash
cd backend
make test               # 等价于 go test ./... -race -timeout 120s
```

`-race` 开启 Go 的竞态检测器，能发现并发读写共享变量这类难查的 bug。现有测试集中在最关键的纯逻辑上：

| 测试文件 | 验证什么 |
|---|---|
| `internal/config/config_test.go` | `NX_ENV=prod` 时拒绝默认/过短/复用的密钥；dev 环境允许默认值 |
| `internal/security/jwt_test.go` | 同一秒生成的两个 refresh token 不同；refresh 不能当 access 用，反之亦然 |
| `internal/service/auth_test.go` | 注册接口拒绝过短用户名、非法邮箱、过短密码 |

三个测试文件的完整源码：

<<< @/examples/reference/backend/internal/config/config_test.go

<<< @/examples/reference/backend/internal/security/jwt_test.go

<<< @/examples/reference/backend/internal/service/auth_test.go

**自己补测试的建议**：优先给「纯函数、无外部依赖」的代码写表驱动测试，例如：

- `internal/rag/engine/fusion.go` 的 `Fuse`：给定两路命中，断言融合后的顺序和分数；
- `internal/rag/splitter`：给定固定文本，断言分块数量与 overlap 存在；
- `internal/workflow/dsl.go`：构造带环的 YAML，断言 `ParseDSL` 返回错误；
- `internal/security/encryption.go`：加密后能解密，密文互不相同。

表驱动测试模板（完整测试文件）：

```go
package demo

import "testing"

func TestAdd(t *testing.T) {
    cases := []struct {
        name string
        a, b int
        want int
    }{
        {"正数", 1, 2, 3},
        {"负数", -1, 1, 0},
    }
    for _, c := range cases {
        t.Run(c.name, func(t *testing.T) {
            if got := c.a + c.b; got != c.want {
                t.Fatalf("got %d, want %d", got, c.want)
            }
        })
    }
}
```

### 3. Lint（可选）

```bash
cd backend
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
make lint
```

## ② 生产配置加固

配置的加载顺序：`config.yaml` < `config.{env}.yaml` < 环境变量（`NX_` 前缀，`.` 变 `__`）。

生产模式校验（`internal/config/config.go` 的 `validate`，以下是生产校验片段，完整 `config.go` 见[工程骨架](/guide/skeleton)）在启动时会强制检查：

```go
if cfg.Env == "prod" || cfg.Env == "production" {
    if len(cfg.JWT.Secret) < 32 || cfg.JWT.Secret == "change-me-in-prod" {
        return fmt.Errorf("production requires NX_JWT__SECRET to be a unique secret of at least 32 characters")
    }
    if len(cfg.SecretKey) < 32 || cfg.SecretKey == "change-me-32-bytes!!" {
        return fmt.Errorf("production requires NX_SECRET_KEY to be a unique secret of at least 32 characters")
    }
    if cfg.JWT.Secret == cfg.SecretKey {
        return fmt.Errorf("production requires NX_JWT__SECRET and NX_SECRET_KEY to be different secrets")
    }
}
```

生成两段互不相同的强随机密钥（macOS/Linux）：

```bash
openssl rand -base64 48   # 作为 NX_JWT__SECRET
openssl rand -base64 48   # 作为 NX_SECRET_KEY
```

启动生产模式：

```bash
cd backend
NX_ENV=prod \
NX_JWT__SECRET='第一段随机串' \
NX_SECRET_KEY='第二段不同的随机串' \
NX_HTTP__PORT=8080 \
NX_PG__DSN='postgres://用户:强密码@数据库地址:5432/nexus_agent?sslmode=require' \
make run
```

生产上线前检查清单：

- [ ] `NX_ENV=prod`，两段密钥不同且 ≥32 字符，放入 Secret 管理而非代码仓库；
- [ ] 首次迁移时通过 `NX_SEED_ADMIN_PASSWORD` 设置强密码并妥善保管（当前版本没有自助修改密码接口，忘记后按[常见问题 Q5](/appendix/faq#q5-初始管理员账号密码是什么)重置）；
- [ ] 修改默认 PostgreSQL 密码，不要把 5432/19530/9000/9001/6379 直接暴露公网；
- [ ] 左侧导航「模型管理」中模型供应商的 API Key 已重新用新密钥录入（**更换 `secret_key` 后旧密文无法解密**）；
- [ ] 后端 `/metrics`、pprof `:6060` 只在内部网络可达，pprof 绝不能对外；
- [ ] HTTPS 终止放在 Nginx/SLB；Nginx 反代 SSE 需关闭缓冲：`proxy_buffering off; proxy_read_timeout 300s;`；
- [ ] 如果部署多个 API 实例，A2A 端口、Worker 独立部署（Worker 可水平扩展多个副本，消费组自动分摊）。

开发模式（`NX_ENV` 为空或 `dev`）允许使用 `config.yaml` 里的默认密钥，方便本地教学，但**绝不能直接用于公网**。

## ③ 容器化构建

`deployments/Dockerfile` 是多阶段构建，一个镜像通过 `TARGET` 参数决定编译哪个入口：

```dockerfile
# NexusAgent 多阶段构建（教学版单镜像：server/worker/cli 按参数切换）
FROM golang:1.26-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGET=server
RUN CGO_ENABLED=0 go build -o /out/app ./cmd/${TARGET}

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/app ./app
COPY configs ./configs
ENTRYPOINT ["./app"]
```

构建不同角色的镜像：

```bash
cd backend
docker build -f deployments/Dockerfile --build-arg TARGET=server -t nexus-agent-server:latest .
docker build -f deployments/Dockerfile --build-arg TARGET=worker -t nexus-agent-worker:latest .
docker build -f deployments/Dockerfile --build-arg TARGET=cli    -t nexus-agent-cli:latest .
```

说明：

- `CGO_ENABLED=0` 产出静态二进制，不依赖 C 运行库，所以最终镜像可以很小（alpine）；
- 镜像内包含 `configs/config.yaml`，生产通过环境变量覆盖；
- 若容器内要连宿主机上的服务（比如后端容器连宿主机上的其他组件），macOS/Windows 用 `host.docker.internal`，Linux 加 `--add-host=host.docker.internal:host-gateway`；
- 想跑 `db_query` 以外的文件工具（`file_ops`）需挂载数据卷；**沙箱 `code_exec` 需要访问宿主机 Docker socket**，默认关闭，生产开启需专门评估安全（挂载 socket 等于高权限）。

前端生产构建：

```bash
cd frontend
pnpm run build           # 输出 dist/，交给 Nginx 托管
```

Nginx 示例（把 `/api` 反代到后端，其余静态文件；同样关闭 SSE 缓冲）：

```nginx
server {
    listen 80;
    root /usr/share/nginx/html;
    location / {
        try_files $uri /index.html;      # SPA 前端路由回退
    }
    location /api/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_buffering off;             # SSE 必须
        proxy_read_timeout 300s;
    }
    location /healthz { proxy_pass http://127.0.0.1:8080; }
}
```

## ④ 启动顺序与运行核对

> 以下命令默认在**完整后端** `backend/` 与 `frontend/` 中执行（`backend/` 需包含全部源码与 `Makefile`）。首次使用先完成[环境搭建](/guide/env)。

```text
1. 基础设施（在 backend/ 下）：
   docker compose -f deployments/docker-compose.yaml --profile core up -d
   （PG / Redis / MinIO / Milvus / etcd；也可用 make compose-core）
   需要观测栈：再加 --profile obs（Jaeger / Prometheus / Grafana）
   需要本地模型/搜索：再加 --profile full（Ollama / SearXNG；make compose-up 会同时启用 full + obs）
2. 数据库迁移（在 backend/ 下）：make migrate            （建表 + 初始化 admin）
3. 后端 API（在 backend/ 下）：make run                 （:8080，同时 A2A :8082，pprof :6060）
4. Worker（在 backend/ 下）：make run-worker            （文档 ETL，建议常驻）
5. 前端（在 frontend/ 下）：pnpm run dev（开发）或部署 dist/（生产）
```

核对命令：

```bash
curl -s http://localhost:8080/healthz                     # {"status":"ok"}
curl -s http://localhost:8080/metrics | head              # Prometheus 文本
curl -s http://localhost:8082/.well-known/agent.json      # A2A 名片
lsof -iTCP:8080 -sTCP:LISTEN                              # 查看端口占用
```

**为什么按这个顺序？** 后端启动时就会连接 PG/Redis/Milvus/MinIO 并探测（连不上直接报错退出），且启动后会实时解析数据库里的模型配置；数据库没迁移则表不存在，会直接报错。Worker 依赖同样的基础设施和 RAG 引擎，晚于基础设施即可，和后端谁先谁后都可以。

## ⑤ Podman 适配

用 Podman 替代 Docker Desktop 时注意：

1. **macOS 先初始化虚拟机并启动**：

   ```bash
   podman machine init --cpus 4 --memory 4096 --disk-size 40
   podman machine start
   podman info            # 确认正常返回
   ```

2. **compose 命令**：安装 `podman-compose`（`brew install podman-compose`）或 docker-compose provider。然后在 `backend/Makefile` 顶部加变量，把 `docker compose` 换成 `$(COMPOSE)`：

   ```makefile
   COMPOSE ?= podman compose
   ```

   并将目标里的 `docker compose` 改为 `$(COMPOSE)`，例如：

   ```makefile
   compose-core:
   	$(COMPOSE) -f deployments/docker-compose.yaml --profile core up -d
   ```

   若 `podman compose` 报找不到 provider，可改为 `COMPOSE ?= podman-compose`。

3. **容器访问宿主机**：Prometheus 配置里的 `host.docker.internal:8080` 在 Podman 中可能不可用，换成 `host.containers.internal:8080`（或在 compose 服务里加 `extra_hosts: ["host.docker.internal:host-gateway"]`）。

4. **镜像加速/拉取失败**：Podman 的镜像仓库配置在 `~/.config/containers/registries.conf`（macOS 在 `podman machine ssh` 里的 `/etc/containers/registries.conf`），不是 Docker 的 `~/.docker/daemon.json`。MinIO 同样需使用 `pgsty/minio:latest`。

5. **Linux SELinux**：绑定挂载卷如 Grafana 配置可能需要加 `:z` 或 `:Z` 后缀（compose 的 volumes 里）。

6. **`db_query` 工具 / 沙箱**：代码执行沙箱通过 Docker SDK 连接 Docker socket（`DOCKER_HOST`），在 Podman 下需设置为 Podman socket 并确认兼容，或保持 `sandbox.enabled: false`。

7. **清理**：`podman compose ... down -v`，避免残留数据卷影响重新初始化。

## ⑥ 完整排错手册

| 现象 | 根因 | 解决 |
|---|---|---|
| 后端启动报错 `relation "model_configs" does not exist` | 没执行数据库迁移 | `cd backend && NX_SEED_ADMIN_PASSWORD='至少16位' make migrate` |
| 启动日志「默认模型未配置」/ 对话报模型错误 | 数据库没有 chat 类型模型配置，或没填 API Key | 左侧导航「模型管理」：给供应商填 Key，新建 `deepseek-chat` 的 chat 模型并设默认 |
| 建知识库报「未找到可用的向量化模型配置」 | 没有 embedding 模型 | 新建别名 `bge-m3` 的 embedding 模型（可用 Ollama 或 SiliconFlow 等，维度 1024 与 `milvus.dim` 一致） |
| 文档一直 `pending` | Worker 没启动 | `make run-worker` |
| 文档 `failed`，报 MinIO 相关 | Worker 构造时连 MinIO 失败或无对象 | 确认 MinIO 容器启动、`config.yaml` 中 endpoint/账号匹配；查看 `documents.error` |
| 拉 minio 镜像 `pull access denied` | `minio/minio` 仓库不可用 | compose 改用 `pgsty/minio:latest` |
| 端口已被占用 | 上次服务没退出或本机其他程序占用 | `lsof -ti:8080 \| xargs kill`；8082 同理；`make run` 会派生 `go run` 子进程，需终止监听进程 |
| 前端接口报 502/连接失败 | 后端没起或未监听 8080 | 看后端终端；`curl localhost:8080/healthz` |
| 登录一直说密码错误 | 注册时密码不满足 12~72 字节；或管理员密码不是迁移时设置的 `NX_SEED_ADMIN_PASSWORD`；或旧版默认 `admin123` 被迁移轮换 | 核对迁移时使用的密码；当前版本没有自助改密接口，忘记后按[常见问题 Q5](/appendix/faq#q5-初始管理员账号密码是什么)重置 |
| 404 on refresh（生产 Nginx） | SPA 刷新请求落到后端 | Nginx `try_files $uri /index.html` |
| SSE 回答一次性蹦出来 | 反向代理开了缓冲或 Hertz WriteTimeout 非 0 | `proxy_buffering off`；`server.WithWriteTimeout(0)` |
| 改了 `NX_SECRET_KEY` 后 LLM 调用报解密错误 | 数据库中 API Key 用旧密钥加密 | 「模型管理」重新录入 API Key |
| 生产启动被拒绝：「requires NX_JWT__SECRET...」 | 生产密钥校验不通过 | 设置两段不同的 ≥32 位密钥的环境变量 |
| 前端偶发跳回登录页 | 并发刷新 token 冲突 | 确认使用 `refreshOnce()` 单飞与 `bootstrapPromise` |
| 检索结果不准 / 召回失败 | embedding 模型或维度不一致；阈值过滤把 RRF 分杀光 | 确认模型维度 1024；未启用 rerank 时不要套 rerank 阈值（源码已处理） |
| Milvus 启动失败或耗时久 | etcd / milvus-minio 未就绪，首次启动需初始化 | `docker compose ps` 查看健康，稍等再试 |
| Jaeger 里找不到链路 | 未启动 obs profile 或 `observability.otel_enabled=false` / endpoint 错误 | 启动 `--profile obs`，确认 `otel_endpoint: http://127.0.0.1:4318` |
| Prometheus 抓不到 `/metrics` | 容器内访问不到宿主机 8080 | 确认 `host.docker.internal` 可解析（Linux 加 extra_hosts） |

更基础的环境问题（工具版本、首次启动、minio 镜像）见[环境搭建](/guide/env)和[常见问题](/appendix/faq)。

## ⑦ 本章验收

> 本章验收基于**完整后端** + 前端。`docs/examples/deploy/` 中的 `Dockerfile`、`Makefile`、`docker-compose.yaml` 是完整项目的构建与编排文件，不能脱离完整源码独立运行；如果 `backend/` 还缺文件，先按[完整后端源码（可直接复制）](/appendix/source) 补齐，并完成[环境搭建](/guide/env)的容器与迁移步骤。

- [ ] **编译与测试**：`cd backend && go mod download && go build ./... && go vet ./... && make test` 全部通过；`cd frontend && pnpm install && pnpm run typecheck && pnpm run build` 通过并生成 `dist/`；
- [ ] **生产配置校验**：使用默认密钥、少于 32 字符的密钥或两段相同的密钥时，`NX_ENV=prod` 启动会被拒绝并提示配置错误；换成两段不同的随机密钥后（基础设施与迁移已就绪时）服务能正常启动；
- [ ] **构建产物**：`cd backend && make build` 生成 `bin/nexus-agent`、`bin/nexus-agent-worker`、`bin/nexus-agent-cli`；Docker 可用时 `docker build -f deployments/Dockerfile --build-arg TARGET=server -t nexus-agent-server:latest .` 成功；
- [ ] **启动核对**：按 ④ 的顺序启动后，`curl -s http://localhost:8080/healthz` 返回 `{"status":"ok"}`，`curl -s http://localhost:8080/metrics | head` 有指标输出；启用 A2A 时 `curl -s http://localhost:8082/.well-known/agent.json` 返回名片；前端能登录并完成一次对话；
- [ ] **排错能力**：能对照 ⑥ 的表格定位迁移缺失、模型未配置、Worker 未启动、端口占用、SSE 被缓冲、反向代理和密钥更换等常见问题。

## ⑧ 学完之后：下一步可以做什么

你已经有了一个完整的生产级 Agent 平台骨架，可以尝试以下演进方向作为练手：

1. **补评估与反馈闭环**：数据库已有 `eval_cases` / `eval_runs` / `feedbacks` 表和 `stream:eval` 预留，实现用 LLM 打分、坏例回流为评估集；
2. **重试与 DAG 工作流**：当前工作流是线性/条件/并行近似图，可支持真正的 DAG 调度、失败重试、定时触发；
3. **更多模型供应商**：新增非 OpenAI 兼容协议实现 `llm.Provider` 接口（如 Anthropic 原生协议）；
4. **RAG 增强**：混合检索加入真 BM25、查询改写、多路召回、重排模型接入；
5. **权限与多租户**：目前按 `owner_id` 隔离，可引入组织/团队、共享知识库权限；
6. **部署**：写 `docker-compose.prod.yml` 或 Helm chart，把 API/Worker/前端容器化编排。

## 本章完整可运行代码

部署章节使用的完整构建文件位于 `docs/examples/deploy/`，与项目 `backend/` 中的文件对应：

- `Dockerfile` → `backend/deployments/Dockerfile`
- `Makefile` → `backend/Makefile`
- `deployments/docker-compose.yaml` → `backend/deployments/docker-compose.yaml`

> 这些是**完整后端**的构建与编排文件。如果 `backend/` 还不是完整源码（缺 `cmd/`、`internal/` 等），先按[完整后端源码（可直接复制）](/appendix/source) 补齐；`docs/examples/deploy/` 本身不是可独立构建的 Go 项目。

在完整项目里执行（首次先装依赖；`Dockerfile` 内部也会 `COPY go.mod go.sum` 并 `go mod download`，因此 Docker 构建阶段需要能访问 Go 模块代理）：

```bash
# 后端 Go 依赖与前端 pnpm 依赖（首次）
cd backend
go mod download
cd ../frontend
pnpm install

cd ../backend
make build                     # 生成 bin/nexus-agent、bin/nexus-agent-worker、bin/nexus-agent-cli
docker build -f deployments/Dockerfile --build-arg TARGET=server -t nexus-agent-server:latest .
make compose-core              # 启动基础设施；后端进程另行 make run
```

### `Dockerfile`

<<< @/examples/deploy/Dockerfile

### `Makefile`

<<< @/examples/deploy/Makefile

### `deployments/docker-compose.yaml`

<<< @/examples/deploy/deployments/docker-compose.yaml

回到[学习路线](/guide/roadmap)可以对照各里程碑复盘；遇到不认识的词查[术语表](/appendix/glossary)。

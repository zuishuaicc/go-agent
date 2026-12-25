# 常见问题与排错

按「首次启动 → 登录 → 模型 → 对话 → 知识库 → 工作流 → 前端 → 部署」顺序整理。

## 一、环境与首次启动

### Q1：`make compose-core` 拉 MinIO 镜像失败，报 `pull access denied for minio/minio`？

Docker Hub 上的 `minio/minio` 仓库已不可用。本仓库的 `backend/deployments/docker-compose.yaml` 已将两处镜像改为社区维护的 `pgsty/minio:latest`（API 与账号完全一致）。如果你看到的是旧版本，手动把 compose 中的 `image: minio/minio:latest` 改为 `image: pgsty/minio:latest` 后重新 `up -d`。

### Q2：可以用 Podman 代替 Docker Desktop 吗？

可以。要点：

1. macOS 上先 `podman machine init --memory 4096 && podman machine start`；
2. 安装 `podman-compose`，或在 `backend/Makefile` 把 `docker compose` 替换为 `podman compose`；
3. Prometheus 的 `host.docker.internal` 在 Podman 中改为 `host.containers.internal`；
4. 镜像加速写在 `~/.config/containers/registries.conf`，不是 Docker 的 daemon.json；
5. Linux SELinux 下挂载卷可能加 `:z`。

完整步骤见 [联调、测试与上线 → Podman 适配](/guide/deploy#_5-podman-适配)。

### Q3：`docker compose` 里的容器分组怎么回事？为什么有些容器没起来？

compose 文件顶部的 `name: nexus-agent` 把整个栈归到 Docker Desktop 的 `nexus-agent` 分组。服务按 profile 划分：

- `core`：postgres、redis、minio、etcd、milvus、milvus-minio（运行必需，全部默认启动）；
- `full`：另外加 ollama（:11434）、searxng（:8081）；
- `obs`：另外加 jaeger（:16686，OTLP :4318）、prometheus（:9090）、grafana（:3004）。

`make compose-core` 只启动 core 组，所以看不到 ollama/jaeger 是正常的。core 组里 postgres/redis/minio/etcd/milvus/milvus-minio 这 6 个服务都包含在 core profile 中，都会启动。

### Q4：首次启动后端报错 `relation "model_configs" does not exist`？

数据库还没建表。执行（密码换成你自己的，至少 16 位）：

```bash
cd backend
NX_SEED_ADMIN_PASSWORD='你的至少16位密码' make migrate
```

（如果不想自己设密码，不传环境变量时迁移会随机生成并打印一次。项目登录要求密码 12~72 字节，建议至少 16 位。）

### Q5：初始管理员账号密码是什么？

账号固定是 `admin`，密码是你在执行 `make migrate` 时通过 `NX_SEED_ADMIN_PASSWORD` 指定的值（文档命令里的密码都是占位符，实际以你迁移时设置的为准）。旧版本默认密码 `admin123` 在重新迁移时会被自动轮换。当前版本没有自助修改密码接口；如果忘了密码，可以清空/重建 `users` 表业务数据后重新迁移（注意会丢失该表数据，且可能受其他表外键/关联影响），或直接注册一个新用户再手动把 `role` 改为 `admin`。

### Q6：启动顺序是什么？

> 前提：`backend/` 是完整后端源码（缺文件先按[完整后端源码（可直接复制）](/appendix/source) 补齐）。

```text
0. cd backend && go mod download
   cd frontend && pnpm install
1. cd backend && make compose-core    （容器：PG/Redis/MinIO/Milvus/etcd）
2. cd backend && make migrate         （建表 + 管理员）
3. cd backend && make run             （后端 :8080）
4. cd backend && make run-worker      （Worker，处理文档上传）
5. cd frontend && pnpm run dev        （:5173）
```

后端/Worker 启动时会连 PG、Redis、Milvus（Worker 还需 MinIO），所以必须等容器就绪；未迁移则启动即报错。

### Q7：本机端口被占用 / 停不掉后端？

`make run` 实际是 `go run ./cmd/server`，会派生编译后的子进程，直接 `Ctrl+C` 有时没清干净。检查并终止：

```bash
lsof -iTCP:8080 -sTCP:LISTEN
lsof -iTCP:8082 -sTCP:LISTEN
lsof -ti:8080 | xargs kill
lsof -ti:8082 | xargs kill
```

常见端口映射：PG 5432、Redis 6379、MinIO 9000/9001、Milvus 19530、后端 8080、A2A 8082、前端 5173、Grafana 3004、Jaeger 16686、Prometheus 9090。冲突时修改 compose 端口映射和 `backend/configs/config.yaml` 对应地址（Redis 特别注意：宿主机映射是 6379，配置里写 `127.0.0.1:6379`）。

## 二、模型与对话

### Q8：日志报「默认模型 "deepseek-chat" 未配置」，对话失败？

数据库只预置了模型供应商（`model_providers`），**没有预置模型配置**（`model_configs`）。登录前端后进入左侧导航「模型管理」：

1. 编辑 DeepSeek 供应商，填入 API Key；
2. 在模型配置新增一条：供应商 DeepSeek、类型 `chat`、上游模型名 `deepseek-chat`、别名 `deepseek-chat`、设为默认；
3. 如需 RAG/记忆，再新增一条 embedding 模型：别名 `bge-m3`，维度 1024（可用 Ollama 或 SiliconFlow 等支持 embedding 的服务）。

别名必须和 `configs/config.yaml` 里的 `llm.default_chat: deepseek-chat`、`llm.default_embedding: bge-m3` 一致。

### Q9：不想花钱买 API Key，能用本地模型吗？

可以：

```bash
cd backend
docker compose -f deployments/docker-compose.yaml --profile full up -d   # 在 core 基础上加 ollama(:11434) 和 searxng(:8081)
# 也可用 make compose-up：它相当于 --profile full --profile obs（会连同观测栈一起启动）
docker exec -it nexus-agent-ollama-1 ollama pull qwen2.5:3b
docker exec -it nexus-agent-ollama-1 ollama pull bge-m3
```

然后在左侧导航「模型管理」给 `ollama` 供应商添加 chat 模型（上游名 `qwen2.5:3b`、别名建议 `deepseek-chat` 以匹配默认对话别名）和 embedding 模型（上游名 `bge-m3`、别名 `bge-m3`）。预置的 ollama 供应商 `base_url` 为 `http://127.0.0.1:11434/v1`（因为后端跑在宿主机，Ollama 端口映射到了宿主机 11434）。若后端也跑在容器里，需要把 base_url 改为容器可达地址。`configs/config.yaml` 的 `llm.local` 目前是预留字段，不会自动切换模型。本地模型生成速度较慢且工具调用能力弱于云端模型，属正常现象。

### Q10：对话一直是空白 / 一次性输出 / 报「连接中断」？

- 如果是自己在改代码，检查 Hertz `server.WithWriteTimeout(0)`、SSE 响应头 `X-Accel-Buffering: no`；使用 Nginx 时加 `proxy_buffering off`。
- 前端解析必须按 `\n\n` 切帧并保留半帧；流结束时只有没收到 `done`/`error` 才提示连接中断。
- 如果刷新后立刻弹「连接中断」，检查前端 sse.ts 的 `terminal` 标记逻辑。

### Q11：模型不调用工具怎么办？工具调用结果不带？

1. 确认 Agent 配置里绑定了工具（`tools` 字段）且工具状态启用；
2. 确认该模型的 function calling 支持良好（部分小参数本地模型不稳定）；
3. 工具 `description` 写清用途和参数说明（给模型看的！）；
4. 确认工具不在危险/禁用状态，且 `db_query` 等工具执行不报错——工具报错会作为观察结果回传模型，它可能据此放弃。

### Q12：登录后很快就提示登录过期 / 被踢回登录页？

- Access Token 默认 15 分钟，Refresh Token 168 小时；前端会在 401 时用 refresh 自动续期并单飞。
- 如果你改了 `jwt.access_ttl` 太短或客户端并发刷新没单飞，会导致 refresh 一次性轮换互相挤掉。
- 前端只在内存里保存 Access Token，Refresh Token 存在 localStorage 的 `nx.refresh` 键；请求层通过 `refreshOnce()` 单飞刷新，启动时恢复会话依赖 `bootstrapPromise`。
- 后端使用的签名密钥（`NX_JWT__SECRET`）如果变更，此前签发的所有 token 立刻失效，需要重新登录。

### Q13：改了 `secret_key` 后所有模型调用提示解密失败？

模型供应商的 API Key 用 `secret_key` 加密存在数据库里。更换主密钥后旧密文解不开，需要到「模型管理」重新填写 API Key。

## 三、知识库与记忆

### Q14：上传文档后一直 `pending`？

没有启动 Worker。另开终端执行 `cd backend && make run-worker`。同时确认 Redis 正常（任务投递到 `stream:doc-etl`）。

### Q15：文档状态 `failed` 是什么原因？

看数据库 `documents.error` 字段或 Worker 终端日志。常见原因：

- MinIO 连接失败或对象不存在（Worker 启动时连不上 MinIO 会退化，但 ETL 需要从 MinIO 取回原件）；
- PDF 加密或损坏无法解析；
- embedding 模型未配置/调用失败（Key 无效、超时、维度不一致）；
- 文件类型不支持（支持 pdf/docx/md/txt/html）。

### Q16：建知识库报「未找到可用的向量化模型配置」？

缺少 `type=embedding` 的模型配置。到左侧导航「模型管理」新增一个 embedding 模型，别名 `bge-m3`，确保向量维度与 `configs/config.yaml` 中 `milvus.dim: 1024` 一致。DeepSeek 没有 `/embeddings` 接口，请使用 Ollama（`bge-m3`）或 SiliconFlow 等支持 embedding 的供应商。若你用的 embedding 模型不是 1024 维（例如 768 维），要么换模型，要么改 `milvus.dim` 并重建知识库（已有集合 schema 维度不会自动变，需删除后重建）。

### Q17：检索测试台有结果，但对话里不引用文档？

1. 确认 Agent 绑定了该知识库（`kb_ids`），或绑定了 `kb_search` 工具；
2. 确认该 Agent 的模型与知识库都正常；
3. 看 SSE 中是否有 `refs` 事件；前端有 `refs` 才会显示引用角标；
4. 长期记忆和 RAG 失败都是降级不阻断对话的，留意后端 warn 日志。

### Q18：长期记忆不生效？

- 默认助手不启用长期记忆；需要在 Agent 配置里开启 `memory_long_enabled`；
- 抽取默认每 6 条消息触发一次，也可以到「记忆」页点「手动抽取」并填写会话 `session_id`；
- 需要 embedding 模型可用，否则抽取/召回静默降级；
- `memories` 集合初始化失败时日志会有警告，检查 Milvus 是否正常。

## 四、工作流与集成

### Q19：工作流保存/运行报校验错误？

常见：节点 `key` 重复、`edges` 引用了不存在的节点、存在环、节点 `type` 写了不支持的值、缺少 `name` 或节点。可以先用 `POST /api/v1/workflows/validate` 在保存前校验。注意 YAML 缩进必须用空格不能 Tab。

### Q20：工作流运行后停在 `waiting_approval`？

这是遇到 `human` 节点后的正常行为。在运行记录里点「通过」后恢复执行；「驳回」会把状态置为 `canceled`。只有运行创建者能审批，且只有 `waiting_approval` 状态才能审批。

### Q21：MCP 同步工具失败？

- 本项目的 MCP 客户端只支持 **Streamable HTTP** 传输，不支持 stdio 启动子进程；本地 stdio MCP Server 需要先转成 HTTP 服务；
- 确认 URL 从宿主机和后端都能访问，鉴权 headers 是合法 JSON；MCP 服务地址在左侧导航「集成中心」逐个添加（没有 `MCP_SERVER_URL` 环境变量）；
- 如果填 `localhost`，当后端在容器里时 `localhost` 指向容器自己，需要改成宿主机地址。

### Q22：A2A 端口 8082 没起来？

检查 `configs/config.yaml` 的 `a2a.enabled: true`，以及 8082 是否被占用。名片地址是 `GET http://localhost:8082/.well-known/agent.json`，JSON-RPC 端点是 `POST http://localhost:8082/a2a`（注意路径是 `/a2a`；名片里的 `url` 字段也是它）。

## 五、可观测性与性能

### Q23：Jaeger 里看不到链路？

1. 启动 obs profile：`cd backend && docker compose -f deployments/docker-compose.yaml --profile obs up -d`；
2. 确认 `config.yaml` 的 `observability.otel_enabled: true` 且 `otel_endpoint: http://127.0.0.1:4318`；
3. 打开 `http://localhost:16686`，Service 选 `nexus-agent`；
4. 如果链路耗时异常短，检查 SSE 的根 span 是否被 Handler 提前结束（应使用 `TakeRootSpan` 由写流协程结束）。

### Q24：Prometheus 抓不到指标？

`deployments/prometheus/prometheus.yml` 里目标为 `host.docker.internal:8080`。macOS/Windows Docker Desktop 支持该域名；Linux 需在 compose 给 prometheus 加 `extra_hosts: ["host.docker.internal:host-gateway"]`。也要确认后端 `/metrics` 可以直接 `curl` 到。

### Q25：Grafana 账号是什么？

`http://localhost:3004`，账号 `admin`，密码 `admin`（由 compose 中的 `GF_SECURITY_ADMIN_PASSWORD` 设置；如果修改了该环境变量，以修改后的值为准，生产部署请务必修改）。数据源已通过 provisioning 配好指向 Prometheus，直接建 Dashboard 查询即可。

## 六、前端与部署

### Q26：前端打开 5173 但接口全部失败？

先确认后端在 8080 运行：`curl http://localhost:8080/healthz`。再检查 `frontend/vite.config.ts` 的 proxy 目标。前端开发时依赖 `pnpm install`；Node 版本建议 20.19+ 或 22.12+。

### Q27：生产模式 `NX_ENV=prod` 启动被拒绝？

配置校验要求：

- `NX_JWT__SECRET` 至少 32 字符且不能是默认值 `change-me-in-prod`；
- `NX_SECRET_KEY` 至少 32 字符且不能是默认值 `change-me-32-bytes!!`；
- 两者不能相同。

用 `openssl rand -base64 48` 各生成一段。

### Q28：前端刷新 404 / 静态部署后路由打不开？

`pnpm run build` 后把 `dist/` 交给静态服务器，并配置 SPA 回退（Nginx `try_files $uri /index.html`）。API 反向代理 `/api` 到 8080，SSE 路径需要关闭缓冲。

### Q29：测试跑不过 / 数据库相关测试怎么跑？

`make test` 只包含不依赖外部服务的单元测试（配置校验、JWT、注册入参校验）。如果你新增了依赖 PG/Redis/Milvus 的测试，需要确保容器已启动并处于迁移后的状态，或者用接口+内存实现替换（项目里 LLM 网关、Vector Store 都有接口抽象，方便替换）。

## 七、学习相关

### Q30：README 里提到的 `eino`、`internal/domain` 目录找不到？

仓库 README 有些描述早于代码演进（比如提到基于 eino 框架和 `internal/domain`）。实际代码结构请以 `backend/internal/` 为准：领域模型在 `internal/model/`，Agent 手撕版在 `internal/agent/naive/`，生产运行器在 `internal/agent/runtime/`，多智能体在 `internal/agent/host/`。本手册全部按真实代码编写。

### Q31：学完文档就能自己写出来吗？

文档的目标是让你理解每个模块「为什么这样分层、核心算法/协议是什么、对应源码在哪」。推荐方式：每章先跑通仓库代码，再按每章「动手实现」在空项目里重写核心函数（先写 naive 版，再补工程化能力），最后对照源码补齐错误处理与边界条件。不要一开始追求逐行默写。

## 八、依赖安装与 IDE 报错

### Q32：IDE 报 `could not import ... (no required module provides package ...)` / `BrokenImport`？

这是当前模块的 `go.mod` 没有声明该第三方依赖。进入 `go.mod` 所在目录（`backend/` 或 `docs/examples/go/`）：

```bash
go get <报错的包路径>    # 只补一个第三方包
# 或
go mod tidy              # 根据源码自动补齐全部第三方依赖

# 访问 proxy.golang.org 超时
GOPROXY=https://goproxy.cn,direct go mod tidy
```

例如 `internal/api/router.go` 用到 Prometheus，可以这样补：

```bash
cd backend
go get github.com/prometheus/client_golang/prometheus
go get github.com/prometheus/common/expfmt
```

`go get` 只解决第三方模块；如果报的是项目自己的包（如 `github.com/zuishuaicc/go-agent/internal/security`）找不到，说明 `backend/internal/security/` 源码目录没复制完整，需要先把本地源码补齐。完整后端的全部文件已收录在[完整后端源码（可直接复制）](/appendix/source)，直接照那一页复制到 `backend/` 即可；详细依赖清单和每章对应关系见[环境搭建 → 安装 Go 模块依赖](/guide/env#安装-go-模块依赖)。

### Q33：IDE 报 `No packages found for open file .../router.go. (go list)`？

意思是 gopls 运行 `go list` 加载该包失败，并不一定是 `router.go` 语法错误。常见原因：

1. 依赖没下载完整或 `go.mod` 需要整理：在模块目录运行 `go mod tidy`；
2. 缺少项目内部包目录（如 `internal/security`、`internal/service`）导致当前包无法加载：按[完整后端源码（可直接复制）](/appendix/source) 补齐全部文件，或直接运行 `docs/examples/go` 的完整示例；
3. 只复制了零散几个文件：`internal/` 是一个整体，只复制 `internal/api` 不够，需要按附录完整复制。

在模块目录执行下面两条命令可以定位真正错误：

```bash
cd backend
go mod tidy
go build ./...
```

处理完成后重启 Go Language Server 或重开 IDE 窗口。

### Q34：报 `undefined: logError`（或其他小写开头函数）？

这类小写函数不是标准库或外部包，不能 `import`。例如 `logError` 是 `internal/api/logging.go` 中定义的同包私有函数，`response.go` 调用它需要：

1. `logging.go` 和 `response.go` 在同一目录且同为 `package api`；
2. 执行 `go build ./...` 或 `go run ./cmd/server` 按整个包/项目编译，不要只运行单个 `response.go`；
3. 若分属不同 package，小写函数无法跨包访问，需要放到同包或改为导出函数。

### Q35：前端或文档站 `pnpm install` 报错？

先确认 Node.js 20.19+ 或 22.12+ 且已安装 pnpm ≥ 9：`node -v && pnpm -v`。在对应目录安装：

```bash
cd frontend && pnpm install
# 或
cd docs/examples/frontend && pnpm install
# 文档站
cd docs && pnpm install
```

本项目统一使用 pnpm，不要用 `npm install`，否则可能生成冲突的 `package-lock.json`。

还有疑问？回到[学习路线](/guide/roadmap)按模块查对应章节，或查看[术语表](/appendix/glossary)与[接口速查](/appendix/api)。

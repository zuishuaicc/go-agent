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

> 只有 Podman 也可以，需要把 `backend/Makefile` 里的 `docker compose` 换成 `podman compose`，Prometheus 里的 `host.docker.internal` 换成 `host.containers.internal`。详见[联调与上线](/guide/deploy#podman-适配)。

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
| postgres | 5432 | 关系数据库：用户、会话、消息、知识库元数据 | `nexus / nexus123` |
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
NX_SEED_ADMIN_PASSWORD='NexusAgent@2026!' make migrate
```

作用：执行 `migrations/*.up.sql` 建表，并创建管理员 `admin`（密码至少 16 位；不设环境变量则随机生成并打印在输出里，只出现一次）。

看到 `migrations applied` 和 `seeded admin user: admin` 就成功了。

验证表已建好：

```bash
docker exec nexus-agent-postgres-1 psql -U nexus -d nexus_agent -c '\dt'
```

## ④ 启动后端与前端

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
1. make compose-core   （容器：PG/Redis/MinIO/Milvus/etcd）
2. make migrate        （建表 + 管理员）
3. make run            （后端 API :8080）
4. make run-worker     （异步 Worker，可选）
5. pnpm run dev         （前端 :5173）
```

## ⑤ 配置模型

1. 浏览器打开 `http://localhost:5173`，用 `admin` / 你设置的密码登录。
2. 进入 **管理后台 → 模型配置**：
   - 找到预置的 **DeepSeek** 供应商，点击编辑，填入你在 DeepSeek 平台申请的 `API Key`；
   - 确认已有别名 `deepseek-chat`（对话模型）和 `bge-m3`（向量模型）的模型配置并启用（预置数据里通常已有，若缺则新建）。

> **没有 API Key 想零成本学习？**
> 用本地 Ollama：
> ```bash
> cd backend && make compose-up   # 会额外启动 ollama(:11434) 和 searxng(:8081)
> docker exec -it nexus-agent-ollama-1 ollama pull qwen2.5:3b   # 拉一个对话模型
> docker exec -it nexus-agent-ollama-1 ollama pull bge-m3       # 拉向量模型
> ```
> 然后在管理后台给 `ollama` 供应商配置模型（base_url 已预置为 `http://127.0.0.1:11434/v1`，api_key 留空即可），或者在 `config.yaml` 里把 `llm.local` 改为 `true` 并重启后端。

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
- [ ] 管理后台能看到模型供应商/模型配置
- [ ] `docker ps` 中 6 个容器正常

## ⑦ 常见启动问题

| 现象 | 原因 | 解决 |
|---|---|---|
| 后端启动报 `relation "model_configs" does not exist` | 没跑迁移 | 执行 `make migrate` |
| `make migrate` 连接失败 | 容器还没健康 | 等几秒或 `docker compose ... ps` 查看状态 |
| 前端打开但接口全报错 | 后端没起来或退出 | 看后端终端报错；`lsof -iTCP:8080 -sTCP:LISTEN` 检查 |
| 停后端后仍然端口占用 | `go run` 的子进程还在 | `lsof -ti:8080 \| xargs kill`（8082 同理） |
| `pull access denied for minio/minio` | 镜像仓库不存在 | 用 `pgsty/minio:latest` |
| 对话报「默认模型未配置」/ 模型错误 | 没填 API Key | 管理后台→模型配置里填 Key |
| 端口冲突 | 本机已占用 5432 等 | 修改 `docker-compose.yaml` 映射和 `configs/config.yaml` |

更多排错见[常见问题与排错](/appendix/faq)。

下一步：正式动手写代码之前，先花一章补齐 [Go 零基础](/guide/go-basics)。

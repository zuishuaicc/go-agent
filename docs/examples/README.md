# 完整可运行示例

本目录存放学习文档各章的完整示例，文档中通过 VitePress 代码片段引用展示全文。

- `go/`：统一 Go 模块的可运行示例（各章 `ch03`~`ch14`），每个 `chXX` 都是独立完整、可打断点调试的 `package main`；按功能拆分的写/调顺序见[渐进式开发与调试路线](/guide/incremental)；
- `ch02-env/`、`frontend/`、`deploy/`：环境编排、最小前端与部署配置示例；
- `reference/`：文档中以 `<<<` 引用的仓库真实源码副本（仅将模块路径统一为 `github.com/zuishuaicc/go-agent`），方便离线阅读与核对。

## 依赖安装（首次）

`docs/examples/go` 是统一 Go 模块，所有 Go 示例的依赖都在 `go.mod` 中：

```bash
cd docs/examples/go
go mod download
```

如果执行 `go run` 或 IDE 报 `no required module provides package ...` / `BrokenImport`，说明 `go.mod` 缺少对应第三方模块：

```bash
go mod tidy          # 自动补齐/清理 go.mod、go.sum
# 国内网络超时：
GOPROXY=https://goproxy.cn,direct go mod tidy
```

> `go get` / `go mod tidy` 只解决**第三方依赖**，不会补项目自己的源码目录（如 `internal/security`、`internal/service`）。本章示例都包含完整依赖文件；不要只复制单个 `router.go` 到空模块里编译。

前端示例首次执行 `pnpm install`（统一用 pnpm）：

```bash
cd docs/examples/frontend
pnpm install
```

## Go 示例

统一模块位于 `docs/examples/go`：

```bash
cd docs/examples/go
go mod download
go build ./...
go run ./ch03-go-basics
go run ./ch04-skeleton
go run ./ch05-database        # 需要 PostgreSQL
go run ./ch06-auth
go run ./ch07-llm             # 默认使用本地 mock，无需 API Key
go run ./ch08-tools
go run ./ch09-agent
go run ./ch10-rag
go run ./ch11-memory
AUTO_APPROVE=1 go run ./ch12-workflow
go run ./ch13-mcp-a2a
go run ./ch14-async-observability
```

各章新增的第三方包：`ch04` Hertz/Viper/Zap；`ch05` GORM + PostgreSQL 驱动；`ch06` JWT + `x/crypto`；`ch08` expr-lang；`ch12` expr-lang + yaml.v3；`ch14` Zap；`ch03`/`ch07`/`ch09`/`ch10`/`ch11`/`ch13` 仅标准库。

## 环境编排示例

```bash
cd docs/examples/ch02-env
docker compose --profile core up -d     # 首次会拉取 postgres/redis/minio/etcd/milvus 镜像
```

## 前端示例

```bash
cd docs/examples/frontend
pnpm install
pnpm run build
pnpm run dev
```

## 部署配置示例

`docs/examples/deploy` 收录了项目使用的 Dockerfile、Makefile 与 compose 文件（它们与 `backend/` 中的同名文件一致）。这些文件需要放进完整的 `backend/` 源码目录里才能构建，不能单独在 `docs/examples/deploy` 下执行：

```bash
# 前置：已按 /appendix/source 补齐完整 backend/（包含 cmd/、internal/、go.mod 等）
cd backend
go mod download
make build
docker build -f deployments/Dockerfile --build-arg TARGET=server -t nexus-agent-server:latest .
```

## `reference/` 与文档站依赖

- `reference/backend/` 是完整后端的源码副本（包含全部 `cmd/`、`internal/`、`configs/`、`migrations/`、`deployments/`、`Makefile`、`go.mod`、`go.sum`，模块路径统一为 `github.com/zuishuaicc/go-agent`），可以直接 `cd docs/examples/reference/backend && go mod download && go build ./...`。
- 文档附录[完整后端源码（可直接复制）](/appendix/source) 把 `reference/backend/` 的全部文件按目录逐页展开，不想翻源码目录时直接从该页复制即可。
- `reference/frontend/` 下的前端源码片段只是阅读副本，不是独立 pnpm 项目；运行前端请使用上面的 `docs/examples/frontend` 或完整 `frontend/`。
- 文档站自身依赖使用 pnpm 安装：

```bash
cd docs
pnpm install
pnpm run dev      # 本地预览文档
pnpm run build    # 构建静态站点
```

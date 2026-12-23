# go-agent 常用开发命令。
COMPOSE = docker compose -f deployments/docker-compose.yaml

.PHONY: help compose-core compose-down migrate run dev build

help:
	@echo "compose-core  启动 PostgreSQL（profile: core）"
	@echo "compose-down  停止并移除 PostgreSQL 容器（保留数据卷）"
	@echo "migrate       执行数据库迁移"
	@echo "run           启动 API 服务"
	@echo "dev           使用 air 热重载启动"
	@echo "build         编译服务端二进制到 bin/server"

compose-core:
	$(COMPOSE) --profile core up -d --wait

compose-down:
	$(COMPOSE) --profile core down

migrate:
	go run ./cmd/migrate

run:
	go run ./cmd/server

dev:
	air

build:
	go build -o bin/server ./cmd/server

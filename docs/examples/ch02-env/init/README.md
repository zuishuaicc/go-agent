# init 目录

`docker-compose.yaml` 会把该目录挂载到 PostgreSQL 容器的
`/docker-entrypoint-initdb.d`。本示例不放置额外初始化 SQL；需要初始化表结构时，
把 `001_init.up.sql` 等文件放到这里，首次创建数据卷时会自动执行。

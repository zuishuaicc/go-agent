// 数据库迁移工具：执行 migrations/*.sql。
//
// 用法：
//
//	go run ./cmd/migrate          # 执行全部 up 迁移
//	go run ./cmd/migrate -down 1  # 回滚最近 1 个版本
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"github.com/zuishuaicc/go-agent/internal/config"
)

func main() {
	down := flag.Int("down", 0, "回滚 N 个版本（默认 0 = 执行升级）")
	flag.Parse()

	if err := run(*down); err != nil {
		fmt.Fprintf(os.Stderr, "migrate failed: %v\n", err)
		os.Exit(1)
	}
}

func run(down int) error {
	cfg, err := config.Load("")
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	m, err := migrate.New("file://migrations", cfg.PG.DSN)
	if err != nil {
		return fmt.Errorf("new migrator: %w", err)
	}
	defer func() { _, _ = m.Close() }()

	if down > 0 {
		if err := m.Steps(-down); err != nil && err != migrate.ErrNoChange {
			return fmt.Errorf("step down %d: %w", down, err)
		}
		fmt.Printf("rolled back %d version(s)\n", down)
		return nil
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("up: %w", err)
	}
	fmt.Println("migrations applied")
	return nil
}

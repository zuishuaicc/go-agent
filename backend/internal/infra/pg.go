// Package infra 基础设施连接初始化：PostgreSQL。
package infra

import (
	"context"
	"fmt"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/zuishuaicc/go-agent/internal/config"
	"github.com/zuishuaicc/go-agent/internal/observability/logger"
)

// NewPG 初始化 GORM PostgreSQL 连接并完成启动探活。
func NewPG(ctx context.Context, cfg *config.PG) (*gorm.DB, error) {
	if cfg.DSN == "" {
		return nil, fmt.Errorf("pg dsn is empty")
	}

	db, err := gorm.Open(postgres.Open(cfg.DSN), &gorm.Config{
		// 表结构由 migrations 管理，GORM 只负责读写。
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger: gormlogger.New(
			gormWriter{},
			gormlogger.Config{
				SlowThreshold:             200 * time.Millisecond,
				LogLevel:                  gormlogger.Warn,
				IgnoreRecordNotFoundError: true,
			},
		),
	})
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	logger.L().Info("postgres connected")
	return db, nil
}

// gormWriter 把 GORM 日志转发到 zap，保持日志出口统一。
type gormWriter struct{}

func (gormWriter) Printf(format string, args ...any) {
	logger.L().Sugar().Infof("[gorm] "+format, args...)
}

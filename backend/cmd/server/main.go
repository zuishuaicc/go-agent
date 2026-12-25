// go-agent API 服务入口。
//
// 当前阶段装配：配置 → 日志 → 数据库 → Hertz HTTP → 基础路由 → 优雅关停。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/zuishuaicc/go-agent/internal/api"
	"github.com/zuishuaicc/go-agent/internal/config"
	"github.com/zuishuaicc/go-agent/internal/infra"
	"github.com/zuishuaicc/go-agent/internal/observability"
	"github.com/zuishuaicc/go-agent/internal/observability/logger"
	"github.com/zuishuaicc/go-agent/internal/repo"
	"github.com/zuishuaicc/go-agent/internal/security"
	"github.com/zuishuaicc/go-agent/internal/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "server exited: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	logger.Init(cfg.Log.Level, cfg.Log.Format)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// PostgreSQL：启动时连接并探活，失败直接退出，避免带病运行。
	db, err := infra.NewPG(ctx, &cfg.PG)
	if err != nil {
		return fmt.Errorf("init postgres: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get sql.DB: %w", err)
	}
	defer func() {
		if err := sqlDB.Close(); err != nil {
			observability.LogError("close postgres failed", "err", err.Error())
		}
	}()

	// 数据层与认证依赖装配。
	repos := repo.New(db)
	jwtManager := security.NewJWTManager(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	authSvc := service.NewAuthService(repos.User, jwtManager)

	h := server.New(
		server.WithHostPorts(":"+cfg.HTTP.Port),
		server.WithReadTimeout(30*time.Second),
		server.WithWriteTimeout(0), // 为后续 SSE 长连接预留
		server.WithIdleTimeout(120*time.Second),
		server.WithExitWaitTime(cfg.HTTP.ShutdownTimeout),
		server.WithHandleMethodNotAllowed(true), // 路径存在但方法不匹配时返回统一 405
	)

	// 中间件顺序：RequestID 最外层让所有响应都带 trace_id；
	// AccessLog 包住 Recovery，请求 panic 被恢复后仍能记录 500 访问日志。
	h.Use(api.RequestID(), api.AccessLog(), api.Recovery(), api.CORS())
	h.NoRoute(api.NotFound())
	h.NoMethod(api.MethodNotAllowed())
	api.RegisterRoutes(h.Group("/"), api.Dependencies{
		Env:   cfg.Env,
		Ready: sqlDB,
		Auth:  authSvc,
		JWT:   jwtManager,
	})

	observability.LogInfo("go-agent server started", "port", cfg.HTTP.Port, "env", cfg.Env)

	// Run 阻塞监听；放到 goroutine 中，主 goroutine 负责等待退出信号或启动错误。
	errCh := make(chan error, 1)
	go func() { errCh <- h.Run() }()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case sig := <-quit:
		observability.LogInfo("shutting down server...", "signal", sig.String())
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer shutdownCancel()
	if err := h.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errCh; err != nil {
		return err
	}
	observability.LogInfo("server stopped")
	return nil
}

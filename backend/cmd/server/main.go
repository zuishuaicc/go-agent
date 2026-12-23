// go-agent API 服务入口。
//
// 当前阶段只装配最小可运行骨架：配置 → 日志 → Hertz HTTP → 基础路由 → 优雅关停。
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
	"github.com/zuishuaicc/go-agent/internal/observability"
	"github.com/zuishuaicc/go-agent/internal/observability/logger"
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

	h := server.New(
		server.WithHostPorts(":"+cfg.HTTP.Port),
		server.WithReadTimeout(30*time.Second),
		server.WithWriteTimeout(0), // 为后续 SSE 长连接预留
		server.WithIdleTimeout(120*time.Second),
		server.WithExitWaitTime(cfg.HTTP.ShutdownTimeout),
	)

	// 全局中间件放在路由匹配之前：404 与跨域预检请求同样受 CORS/Recovery/AccessLog 保护。
	h.Use(api.CORS(), api.Recovery(), api.AccessLog())
	api.Register(h.Group("/"), cfg.Env)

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

	ctx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errCh; err != nil {
		return err
	}
	observability.LogInfo("server stopped")
	return nil
}

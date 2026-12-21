// 第 4 章完整可运行示例：Viper 配置 + Zap 日志 + Hertz HTTP + 中间件。
// 运行：go run ./ch04-skeleton
package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/zuishuaicc/go-agent/internal/config"
	"github.com/zuishuaicc/go-agent/internal/observability"
	"github.com/zuishuaicc/go-agent/internal/observability/logger"
	"go.uber.org/zap"
)

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func OK(c *app.RequestContext, data any) {
	c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

func Fail(c *app.RequestContext, status, code int, message string) {
	c.JSON(status, envelope{Code: code, Message: message})
}

// recovery：某个请求 panic 时返回 500，进程继续工作。
func recovery() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		defer func() {
			if r := recover(); r != nil {
				logger.L().Error("panic recovered", zap.String("path", string(c.Path())), zap.Any("panic", r))
				Fail(c, http.StatusInternalServerError, 90001, "internal server error")
				c.Abort()
			}
		}()
		c.Next(ctx)
	}
}

func accessLog() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)
		logger.L().Info("access",
			zap.String("method", string(c.Method())),
			zap.String("path", string(c.Path())),
			zap.Int("status", c.Response.StatusCode()),
			zap.Duration("elapsed", time.Since(start)),
		)
	}
}

func main() {
	cfg, err := config.Load("")
	if err != nil {
		panic(err)
	}

	logger.Init(cfg.Log.Level, cfg.Log.Format)

	h := server.Default(
		server.WithHostPorts(":"+cfg.HTTP.Port),
		server.WithExitWaitTime(cfg.HTTP.ShutdownTimeout),
	)
	h.Use(recovery(), accessLog())

	h.GET("/healthz", func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"status": "ok", "env": cfg.Env})
	})

	api := h.Group("/api/v1")
	api.GET("/demo", func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"message": "hello hertz"})
	})
	api.GET("/demo-error", func(ctx context.Context, c *app.RequestContext) {
		Fail(c, http.StatusBadRequest, 10001, errors.New("参数错误").Error())
	})
	api.GET("/boom", func(ctx context.Context, c *app.RequestContext) {
		panic("demo panic")
	})

	observability.LogInfo("nexus-agent server started", "port", cfg.HTTP.Port, "env", cfg.Env)
	h.Spin()
}

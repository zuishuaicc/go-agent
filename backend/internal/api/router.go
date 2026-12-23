// 基础路由注册：根路径与健康检查。
package api

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route"
)

// Register 注册基础路由。
func Register(g *route.RouterGroup, env string) {
	g.GET("/", func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"service": "go-agent", "status": "ok"})
	})
	g.GET("/healthz", Healthz(env))
}

// Healthz 健康检查 handler。
func Healthz(env string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"status": "ok", "env": env})
	}
}

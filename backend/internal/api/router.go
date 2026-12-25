// 路由注册：基础健康检查与认证接口。
package api

import (
	"context"
	"errors"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route"

	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/security"
	"github.com/zuishuaicc/go-agent/internal/service"
)

// ReadinessChecker 就绪检查依赖（通常是 *sql.DB）。
type ReadinessChecker interface {
	PingContext(ctx context.Context) error
}

// Dependencies 路由层依赖。
type Dependencies struct {
	Env   string
	Ready ReadinessChecker
	Auth  *service.AuthService
	JWT   *security.JWTManager
}

// RegisterRoutes 注册 HTTP 路由。
func RegisterRoutes(g *route.RouterGroup, deps Dependencies) {
	g.GET("/", func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"service": "go-agent", "status": "ok"})
	})
	g.GET("/healthz", Healthz(deps.Env))
	g.GET("/readyz", Readyz(deps.Ready))

	h := NewHandler(deps.Auth)
	v1 := g.Group("/api/v1")
	auth := v1.Group("/auth")
	auth.POST("/register", h.RegisterUser)
	auth.POST("/login", h.Login)
	v1.GET("/me", Auth(deps.JWT), h.Me)
}

// Healthz 存活检查：进程能响应即可，不依赖外部资源。
func Healthz(env string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{"status": "ok", "env": env})
	}
}

// Readyz 就绪检查：真实探测数据库连接，失败返回 503。
func Readyz(ready ReadinessChecker) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if ready == nil {
			Fail(c, errcode.ErrUnavailable.WithCause(errors.New("readiness checker is nil")))
			return
		}
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := ready.PingContext(pingCtx); err != nil {
			Fail(c, errcode.ErrUnavailable.WithCause(err))
			return
		}
		OK(c, map[string]string{"status": "ready"})
	}
}

// NotFound 统一 404 响应。
func NotFound() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		Fail(c, errcode.ErrRouteNotFound)
	}
}

// MethodNotAllowed 统一 405 响应。
func MethodNotAllowed() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		Fail(c, errcode.ErrMethodNotAllowed)
	}
}

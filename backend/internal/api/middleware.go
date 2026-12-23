// HTTP 基础中间件：CORS / panic 恢复 / 访问日志。
package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
)

// CORS 跨域中间件（教学版全放开；生产按需收紧 Origin）。
func CORS() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-Id")
		c.Header("Access-Control-Max-Age", "86400")
		if string(c.Method()) == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next(ctx)
	}
}

// Recovery panic 恢复：单请求异常不拖垮进程，返回 500。
func Recovery() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		defer func() {
			if r := recover(); r != nil {
				logError("panic recovered", "path", string(c.Path()), "err", toString(r))
				Fail(c, errcode.ErrInternal)
			}
		}()
		c.Next(ctx)
	}
}

// AccessLog 访问日志（method path status 耗时）。
func AccessLog() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)
		logInfo("access",
			"method", string(c.Method()),
			"path", string(c.Path()),
			"status", strconv.Itoa(c.Response.StatusCode()),
			"ms", strconv.Itoa(int(time.Since(start).Milliseconds())),
		)
	}
}

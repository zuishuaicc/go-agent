// HTTP 基础中间件：RequestID / CORS / panic 恢复 / 访问日志。
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/zuishuaicc/go-agent/internal/observability"
	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/security"
)

const (
	traceIDKey      = "trace_id"
	requestIDHeader = "X-Request-Id"
	maxRequestIDLen = 64
)

// RequestID 为每个请求分配 trace_id：优先透传合法的 X-Request-Id，否则生成新的随机 ID。
// 同时写入 Hertz 上下文、标准 context 和响应头，供响应包络、日志和下游链路使用。
func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := normalizeRequestID(string(c.GetHeader(requestIDHeader)))
		if id == "" {
			id = newRequestID()
		}
		c.Set(traceIDKey, id)
		c.Header(requestIDHeader, id)

		ctx = observability.WithTraceID(ctx, id)
		c.Next(ctx)
	}
}

// normalizeRequestID 只接受长度受限的常见可见字符，避免日志注入或超长请求头。
func normalizeRequestID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxRequestIDLen {
		return ""
	}
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.' {
			continue
		}
		return ""
	}
	return raw
}

var requestIDFallbackSeq atomic.Uint64

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	// crypto/rand 在受支持平台上不会失败；保留兜底保证请求始终有 trace_id。
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" +
		strconv.FormatUint(requestIDFallbackSeq.Add(1), 36)
}

func requestTraceID(c *app.RequestContext) string {
	return c.GetString(traceIDKey)
}

// CORS 跨域中间件（教学版全放开；生产按需收紧 Origin）。
func CORS() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-Id")
		c.Header("Access-Control-Expose-Headers", "X-Request-Id")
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
				logError("panic recovered",
					"trace_id", requestTraceID(c),
					"path", string(c.Path()),
					"err", toString(r),
				)
				Fail(c, errcode.ErrInternal)
				c.Abort()
			}
		}()
		c.Next(ctx)
	}
}

// AccessLog 访问日志（trace_id method path status 耗时）。
func AccessLog() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)
		logInfo("access",
			"trace_id", requestTraceID(c),
			"method", string(c.Method()),
			"path", string(c.Path()),
			"status", strconv.Itoa(c.Response.StatusCode()),
			"ms", strconv.Itoa(int(time.Since(start).Milliseconds())),
		)
	}
}

// Auth JWT 认证：校验 Bearer Token 并把用户声明注入请求上下文。
func Auth(jwt *security.JWTManager) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		const prefix = "Bearer "
		raw := string(c.GetHeader("Authorization"))
		token := ""
		if strings.HasPrefix(raw, prefix) {
			token = strings.TrimSpace(strings.TrimPrefix(raw, prefix))
		}
		if token == "" {
			Fail(c, errcode.ErrUnauthorized)
			c.Abort()
			return
		}
		claims, err := jwt.Parse(token, false)
		if err != nil {
			Fail(c, errcode.ErrTokenInvalid)
			c.Abort()
			return
		}
		c.Set(claimsKey, claims)
		c.Next(ctx)
	}
}

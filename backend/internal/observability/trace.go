// trace_id 在标准 context 中的传递，供非 HTTP 层日志关联同一请求。
package observability

import "context"

type traceIDContextKey struct{}

// WithTraceID 将 trace_id 写入标准 context。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	if traceID == "" {
		return ctx
	}
	return context.WithValue(ctx, traceIDContextKey{}, traceID)
}

// TraceIDFromContext 读取 trace_id，不存在时返回空字符串。
func TraceIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(traceIDContextKey{}).(string)
	return id
}

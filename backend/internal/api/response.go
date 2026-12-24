// Package api HTTP 接口层（td.md §7.2）。
//
// 职责边界：协议适配（JSON 编解码 / SSE 转写 / 参数解析 / 认证鉴权），
// 不写业务逻辑 —— 业务在 service 层。
package api

import (
	"net/http"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/pkg/pagination"
)

// 统一响应包络：{code, message, data, trace_id}。
// code=0 成功；非 0 为业务错误码（见 errcode）。
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
	TraceID string `json:"trace_id,omitempty"`
}

// OK 200 成功响应。
func OK(c *app.RequestContext, data any) {
	c.JSON(http.StatusOK, envelope{
		Code:    0,
		Message: "ok",
		Data:    data,
		TraceID: requestTraceID(c),
	})
}

// parsePagination 分页参数解析。
func parsePagination(c *app.RequestContext) pagination.Query {
	return pagination.Parse(c)
}

// forbidden 403 快捷响应。
func forbidden(c *app.RequestContext) {
	Fail(c, errcode.ErrForbidden)
}

// Fail 错误响应：识别 errcode.Error 取状态码/业务码，未知错误按 500 处理。
func Fail(c *app.RequestContext, err error) {
	be := errcode.From(err)
	if be.Cause() != nil {
		// 内部原因只进日志，不暴露给客户端（安全基线）
		logError("request failed",
			"trace_id", requestTraceID(c),
			"code", strconv.Itoa(be.Code),
			"msg", be.Message,
			"cause", be.Cause().Error(),
		)
	}
	c.JSON(be.HTTPStatus, envelope{
		Code:    be.Code,
		Message: be.Message,
		TraceID: requestTraceID(c),
	})
}

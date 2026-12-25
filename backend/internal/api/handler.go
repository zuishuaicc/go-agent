// Handler 依赖持有与通用辅助。
package api

import (
	"github.com/cloudwego/hertz/pkg/app"

	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/security"
	"github.com/zuishuaicc/go-agent/internal/service"
)

const claimsKey = "auth_claims"

// Handler HTTP 处理器集合。
type Handler struct {
	auth *service.AuthService
}

// NewHandler 构造 Handler。
func NewHandler(auth *service.AuthService) *Handler {
	return &Handler{auth: auth}
}

// bindJSON 解析 JSON 请求体，失败时写入统一参数错误响应。
func bindJSON(c *app.RequestContext, dst any) bool {
	if err := c.BindAndValidate(dst); err != nil {
		Fail(c, errcode.ErrInvalidParam.WithCause(err).WithMsg("请求参数格式错误"))
		return false
	}
	return true
}

// currentClaims 取 Auth 中间件注入的当前用户声明。
func currentClaims(c *app.RequestContext) *security.Claims {
	if v, ok := c.Get(claimsKey); ok {
		if claims, ok := v.(*security.Claims); ok {
			return claims
		}
	}
	return nil
}

// userID 当前登录用户 ID；未认证时返回 0。
func userID(c *app.RequestContext) int64 {
	if claims := currentClaims(c); claims != nil {
		return claims.UserID
	}
	return 0
}

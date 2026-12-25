// 认证接口：注册 / 登录 / 当前用户信息。
package api

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/zuishuaicc/go-agent/internal/model"
	"github.com/zuishuaicc/go-agent/internal/service"
)

// RegisterReq 注册请求。
type RegisterReq struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginReq 登录请求。
type LoginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userView struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

func toUserView(u *model.User) userView {
	return userView{ID: u.ID, Username: u.Username, Email: u.Email, Role: u.Role}
}

// RegisterUser POST /api/v1/auth/register
func (h *Handler) RegisterUser(ctx context.Context, c *app.RequestContext) {
	var req RegisterReq
	if !bindJSON(c, &req) {
		return
	}
	u, err := h.auth.RegisterUser(ctx, &service.RegisterInput{
		Username: req.Username,
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, toUserView(u))
}

// Login POST /api/v1/auth/login
func (h *Handler) Login(ctx context.Context, c *app.RequestContext) {
	var req LoginReq
	if !bindJSON(c, &req) {
		return
	}
	pair, err := h.auth.Login(ctx, req.Username, req.Password)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, pair)
}

// Me GET /api/v1/me（需 Auth 中间件）
func (h *Handler) Me(ctx context.Context, c *app.RequestContext) {
	u, err := h.auth.Profile(ctx, userID(c))
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, toUserView(u))
}

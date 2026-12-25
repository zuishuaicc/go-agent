// Package service 业务编排层：聚合 repo / security 等依赖，实现用例逻辑。
package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/zuishuaicc/go-agent/internal/model"
	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/repo"
	"github.com/zuishuaicc/go-agent/internal/security"
)

// UserStore 认证服务需要的用户数据访问能力（由 repo.UserRepo 实现）。
type UserStore interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
	GetByUsername(ctx context.Context, username string) (*model.User, error)
	ExistsBy(ctx context.Context, username, email string) (bool, error)
	CreateFirstOrUser(ctx context.Context, user *model.User) error
}

// AuthService 认证业务：注册 / 登录 / 当前用户信息。
type AuthService struct {
	users UserStore
	jwt   *security.JWTManager
}

// NewAuthService 构造认证服务。
func NewAuthService(users UserStore, jwt *security.JWTManager) *AuthService {
	return &AuthService{users: users, jwt: jwt}
}

// RegisterInput 注册参数。
type RegisterInput struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RegisterUser 注册用户；首个注册用户自动成为 admin。
func (s *AuthService) RegisterUser(ctx context.Context, in *RegisterInput) (*model.User, error) {
	username := strings.TrimSpace(in.Username)
	email := strings.TrimSpace(in.Email)

	if len(username) < 3 || len(username) > 64 {
		return nil, errcode.ErrInvalidParam.WithMsg("用户名长度必须为 3 至 64 个字符")
	}
	if len(email) > 128 {
		return nil, errcode.ErrInvalidParam.WithMsg("请提供有效邮箱地址")
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return nil, errcode.ErrInvalidParam.WithMsg("请提供有效邮箱地址")
	}
	if len(in.Password) < 12 || len(in.Password) > 72 {
		return nil, errcode.ErrInvalidParam.WithMsg("密码长度必须为 12 至 72 个字节")
	}

	exists, err := s.users.ExistsBy(ctx, username, email)
	if err != nil {
		return nil, errcode.ErrInternal.WithCause(err)
	}
	if exists {
		return nil, errcode.ErrUserExists
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errcode.ErrInternal.WithCause(err)
	}

	u := &model.User{
		Username:     username,
		Email:        email,
		PasswordHash: string(hash),
		Role:         "user",
		Status:       1,
	}
	if err := s.users.CreateFirstOrUser(ctx, u); err != nil {
		if errors.Is(err, repo.ErrUserAlreadyExists) {
			return nil, errcode.ErrUserExists
		}
		return nil, errcode.ErrInternal.WithCause(err)
	}
	return u, nil
}

// Login 校验用户名密码并签发 Token。
func (s *AuthService) Login(ctx context.Context, username, password string) (*security.TokenPair, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, errcode.ErrMissingParam.WithMsg("用户名和密码不能为空")
	}

	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errcode.ErrLoginFailed
		}
		return nil, errcode.ErrInternal.WithCause(err)
	}
	if u.Status != 1 {
		return nil, errcode.ErrUserLocked
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, errcode.ErrLoginFailed
	}

	pair, err := s.jwt.Generate(u.ID, u.Role, u.Username)
	if err != nil {
		return nil, errcode.ErrInternal.WithCause(err)
	}
	return pair, nil
}

// Profile 查询当前登录用户信息。
func (s *AuthService) Profile(ctx context.Context, userID int64) (*model.User, error) {
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errcode.ErrUnauthorized
		}
		return nil, errcode.ErrInternal.WithCause(err)
	}
	return u, nil
}

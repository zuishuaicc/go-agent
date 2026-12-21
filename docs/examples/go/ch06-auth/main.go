// 第 6 章完整可运行示例：注册 / 登录 / JWT 双 Token / Refresh 轮换 / 鉴权中间件。
// 对齐 backend/internal/service/auth.go 与 internal/security/jwt.go 的核心语义；
// 为了让示例单文件离线可跑，用户与 refresh 白名单存内存（生产分别存 PostgreSQL 与 Redis Set）。
// 运行：go run ./ch06-auth
// 默认监听 :8081，可用 PORT、JWT_SECRET 环境变量覆盖。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type user struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
}

type authService struct {
	mu       sync.RWMutex
	nextID   int64
	users    map[string]user
	refresh  map[int64]map[string]struct{}
	secret   []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
}

func newAuthService(secret string) *authService {
	return &authService{
		nextID:     1,
		users:      make(map[string]user),
		refresh:    make(map[int64]map[string]struct{}),
		secret:     []byte(secret),
		accessTTL:  15 * time.Minute,
		refreshTTL: 7 * 24 * time.Hour,
	}
}

type claims struct {
	UserID   int64  `json:"uid"`
	Role     string `json:"role"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

func newTokenID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *authService) sign(u user, ttl time.Duration, issuer string) (string, error) {
	now := time.Now()
	id, err := newTokenID()
	if err != nil {
		return "", err
	}
	c := claims{
		UserID:   u.ID,
		Username: u.Username,
		Role:     u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			ID:        id,
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.secret)
}

func (s *authService) parse(tokenStr string, isRefresh bool) (*claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.secret, nil
	})
	if err != nil {
		return nil, err
	}
	c, ok := token.Claims.(*claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	wantIssuer := "nexus-agent"
	if isRefresh {
		wantIssuer = "nexus-agent:refresh"
	}
	if c.Issuer != wantIssuer {
		return nil, errors.New("token type mismatch")
	}
	return c, nil
}

func (s *authService) issueTokens(u user) (access, refresh string, err error) {
	access, err = s.sign(u, s.accessTTL, "nexus-agent")
	if err != nil {
		return "", "", err
	}
	refresh, err = s.sign(u, s.refreshTTL, "nexus-agent:refresh")
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	if s.refresh[u.ID] == nil {
		s.refresh[u.ID] = make(map[string]struct{})
	}
	s.refresh[u.ID][refresh] = struct{}{}
	s.mu.Unlock()
	return access, refresh, nil
}

func (s *authService) register(username, email, password string) (user, error) {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(email)
	if len(username) < 3 || len(username) > 64 {
		return user{}, errors.New("用户名长度必须为 3 至 64 个字符")
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 128 {
		return user{}, errors.New("请提供有效邮箱地址")
	}
	if len(password) < 12 || len(password) > 72 {
		return user{}, errors.New("密码长度必须为 12 至 72 个字节")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[username]; ok {
		return user{}, errors.New("用户已存在")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return user{}, err
	}
	role := "user"
	if len(s.users) == 0 {
		role = "admin" // 首个用户自动成为 admin
	}
	u := user{ID: s.nextID, Username: username, Email: email, PasswordHash: string(hash), Role: role}
	s.nextID++
	s.users[username] = u
	return u, nil
}

func (s *authService) login(username, password string) (user, error) {
	s.mu.RLock()
	u, ok := s.users[username]
	s.mu.RUnlock()
	if !ok {
		return user{}, errors.New("用户名或密码错误")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return user{}, errors.New("用户名或密码错误")
	}
	return u, nil
}

// refresh 一次性轮换：旧 refresh token 必须在白名单里，消费后立即删除并签发新对。
func (s *authService) refreshTokens(refreshToken string) (access, refresh string, err error) {
	c, err := s.parse(refreshToken, true)
	if err != nil {
		return "", "", errors.New("invalid refresh token")
	}
	s.mu.Lock()
	if _, ok := s.refresh[c.UserID][refreshToken]; !ok {
		s.mu.Unlock()
		return "", "", errors.New("invalid refresh token")
	}
	u, ok := s.users[c.Username]
	if !ok {
		s.mu.Unlock()
		return "", "", errors.New("user not found")
	}
	delete(s.refresh[c.UserID], refreshToken)
	s.mu.Unlock()
	return s.issueTokens(u)
}

func (s *authService) authMiddleware() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		raw := string(c.GetHeader("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(raw, prefix) {
			c.JSON(http.StatusUnauthorized, envelope{Code: 20101, Message: "未登录"})
			c.Abort()
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
		if token == "" {
			c.JSON(http.StatusUnauthorized, envelope{Code: 20101, Message: "未登录"})
			c.Abort()
			return
		}
		c2, err := s.parse(token, false)
		if err != nil {
			c.JSON(http.StatusUnauthorized, envelope{Code: 20103, Message: "无效凭证"})
			c.Abort()
			return
		}
		c.Set("user_id", c2.UserID)
		c.Set("username", c2.Username)
		c.Set("role", c2.Role)
		c.Next(ctx)
	}
}

func main() {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "demo-secret-key-at-least-32-characters-long"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	svc := newAuthService(secret)
	h := server.Default(server.WithHostPorts(":" + port))

	h.POST("/api/v1/auth/register", func(ctx context.Context, c *app.RequestContext) {
		var req struct {
			Username string `json:"username"`
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := c.BindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, envelope{Code: 10001, Message: "invalid json"})
			return
		}
		u, err := svc.register(req.Username, req.Email, req.Password)
		if err != nil {
			c.JSON(http.StatusBadRequest, envelope{Code: 10002, Message: err.Error()})
			return
		}
		c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok", Data: u})
	})

	h.POST("/api/v1/auth/login", func(ctx context.Context, c *app.RequestContext) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := c.BindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, envelope{Code: 10001, Message: "invalid json"})
			return
		}
		u, err := svc.login(req.Username, req.Password)
		if err != nil {
			c.JSON(http.StatusUnauthorized, envelope{Code: 20202, Message: err.Error()})
			return
		}
		access, refresh, err := svc.issueTokens(u)
		if err != nil {
			c.JSON(http.StatusInternalServerError, envelope{Code: 90001, Message: "sign token failed"})
			return
		}
		c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
			"access_token":  access,
			"refresh_token": refresh,
			"expires_in":    int64(svc.accessTTL.Seconds()),
			"user":          u,
		}})
	})

	h.POST("/api/v1/auth/refresh", func(ctx context.Context, c *app.RequestContext) {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := c.BindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, envelope{Code: 10001, Message: "invalid json"})
			return
		}
		access, refresh, err := svc.refreshTokens(req.RefreshToken)
		if err != nil {
			c.JSON(http.StatusUnauthorized, envelope{Code: 20103, Message: err.Error()})
			return
		}
		c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
			"access_token":  access,
			"refresh_token": refresh,
			"expires_in":    int64(svc.accessTTL.Seconds()),
		}})
	})

	h.POST("/api/v1/auth/logout", svc.authMiddleware(), func(ctx context.Context, c *app.RequestContext) {
		uid := c.GetInt64("user_id")
		svc.mu.Lock()
		delete(svc.refresh, uid)
		svc.mu.Unlock()
		c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok"})
	})

	protected := h.Group("/api/v1")
	protected.Use(svc.authMiddleware())
	protected.GET("/me", func(ctx context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
			"user_id":  c.GetInt64("user_id"),
			"username": c.GetString("username"),
			"role":     c.GetString("role"),
		}})
	})

	fmt.Printf("auth demo listening on http://127.0.0.1:%s\n", port)
	h.Spin()
}

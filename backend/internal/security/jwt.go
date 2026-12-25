// Package security 安全模块：密码哈希与 JWT 认证。
package security

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	accessIssuer  = "nexus-agent"
	refreshIssuer = "nexus-agent:refresh"
)

// Claims JWT 载荷。
type Claims struct {
	UserID   int64  `json:"uid"`
	Role     string `json:"role"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// TokenPair 双 Token。
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"` // access 有效期（秒）
	UserID       int64  `json:"-"`          // 签发对象（后续白名单存储用，不外泄）
}

// JWTManager JWT 签发与校验。
type JWTManager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
}

// NewJWTManager 构造 JWTManager。
func NewJWTManager(secret string, accessTTL, refreshTTL time.Duration) *JWTManager {
	return &JWTManager{
		secret:     []byte(secret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

// Generate 签发 access + refresh 双 Token。
func (m *JWTManager) Generate(userID int64, role, username string) (*TokenPair, error) {
	now := time.Now()
	accessID, err := newTokenID()
	if err != nil {
		return nil, fmt.Errorf("generate access token id: %w", err)
	}
	refreshID, err := newTokenID()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token id: %w", err)
	}

	accessStr, err := m.sign(userID, role, username, accessIssuer, accessID, now, now.Add(m.accessTTL))
	if err != nil {
		return nil, fmt.Errorf("sign access token: %w", err)
	}
	refreshStr, err := m.sign(userID, role, username, refreshIssuer, refreshID, now, now.Add(m.refreshTTL))
	if err != nil {
		return nil, fmt.Errorf("sign refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  accessStr,
		RefreshToken: refreshStr,
		ExpiresIn:    int64(m.accessTTL.Seconds()),
		UserID:       userID,
	}, nil
}

func (m *JWTManager) sign(userID int64, role, username, issuer, id string, issuedAt, expiresAt time.Time) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
		UserID:   userID,
		Role:     role,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			ID:        id,
			IssuedAt:  jwt.NewNumericDate(issuedAt),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	return token.SignedString(m.secret)
}

func newTokenID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Parse 解析并校验 Token；isRefresh 区分 access / refresh 两类令牌。
func (m *JWTManager) Parse(tokenStr string, isRefresh bool) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(
		tokenStr,
		claims,
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, err
		}
		return nil, fmt.Errorf("parse token: %w", err)
	}

	wantIssuer := accessIssuer
	if isRefresh {
		wantIssuer = refreshIssuer
	}
	if claims.Issuer != wantIssuer {
		return nil, fmt.Errorf("token type mismatch")
	}
	return claims, nil
}

// AccessTTL 返回 access token 有效期。
func (m *JWTManager) AccessTTL() time.Duration { return m.accessTTL }

// RefreshTTL 返回 refresh token 有效期。
func (m *JWTManager) RefreshTTL() time.Duration { return m.refreshTTL }

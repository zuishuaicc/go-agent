package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	"gorm.io/gorm"

	"github.com/zuishuaicc/go-agent/internal/model"
	"github.com/zuishuaicc/go-agent/internal/observability"
	"github.com/zuishuaicc/go-agent/internal/repo"
	"github.com/zuishuaicc/go-agent/internal/security"
	"github.com/zuishuaicc/go-agent/internal/service"
)

type testReadiness struct {
	err error
}

func (s testReadiness) PingContext(context.Context) error { return s.err }

type testEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	TraceID string          `json:"trace_id"`
}

// memoryUserStore 内存用户仓储，避免 API 测试依赖真实 PostgreSQL。
type memoryUserStore struct {
	users  map[int64]*model.User
	nextID int64
}

func newMemoryUserStore() *memoryUserStore {
	return &memoryUserStore{users: map[int64]*model.User{}}
}

func (s *memoryUserStore) GetByID(_ context.Context, id int64) (*model.User, error) {
	u, ok := s.users[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *u
	return &cp, nil
}

func (s *memoryUserStore) GetByUsername(_ context.Context, username string) (*model.User, error) {
	for _, u := range s.users {
		if u.Username == username {
			cp := *u
			return &cp, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *memoryUserStore) ExistsBy(_ context.Context, username, email string) (bool, error) {
	for _, u := range s.users {
		if u.Username == username || u.Email == email {
			return true, nil
		}
	}
	return false, nil
}

func (s *memoryUserStore) CreateFirstOrUser(_ context.Context, u *model.User) error {
	for _, existing := range s.users {
		if existing.Username == u.Username || existing.Email == u.Email {
			return repo.ErrUserAlreadyExists
		}
	}
	s.nextID++
	u.ID = s.nextID
	if len(s.users) == 0 {
		u.Role = "admin"
	} else {
		u.Role = "user"
	}
	cp := *u
	s.users[u.ID] = &cp
	return nil
}

func newTestEngine(t *testing.T, env string, ready ReadinessChecker) *route.Engine {
	t.Helper()
	opts := hertzconfig.NewOptions([]hertzconfig.Option{
		{F: func(o *hertzconfig.Options) {
			o.HandleMethodNotAllowed = true
			o.DisablePrintRoute = true
		}},
	})
	e := route.NewEngine(opts)
	e.Use(RequestID(), AccessLog(), Recovery(), CORS())
	e.NoRoute(NotFound())
	e.NoMethod(MethodNotAllowed())

	jwtManager := security.NewJWTManager("test-secret", 15*time.Minute, 7*24*time.Hour)
	authSvc := service.NewAuthService(newMemoryUserStore(), jwtManager)
	RegisterRoutes(e.Group("/"), Dependencies{
		Env:   env,
		Ready: ready,
		Auth:  authSvc,
		JWT:   jwtManager,
	})
	return e
}

func perform(e *route.Engine, method, path string, headers ...ut.Header) *ut.ResponseRecorder {
	return ut.PerformRequest(e, method, path, nil, headers...)
}

func performJSON(e *route.Engine, method, path, body string, headers ...ut.Header) *ut.ResponseRecorder {
	b := []byte(body)
	hs := append([]ut.Header{{Key: "Content-Type", Value: "application/json"}}, headers...)
	return ut.PerformRequest(e, method, path, &ut.Body{
		Body: bytes.NewReader(b),
		Len:  len(b),
	}, hs...)
}

func decodeEnvelope(t *testing.T, rec *ut.ResponseRecorder) testEnvelope {
	t.Helper()
	var env testEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("response is not JSON envelope: %v; body=%q", err, rec.Body.String())
	}
	return env
}

func assertTrace(t *testing.T, rec *ut.ResponseRecorder, env testEnvelope) {
	t.Helper()
	headerID := rec.Header().Get(requestIDHeader)
	if headerID == "" {
		t.Fatalf("missing %s response header", requestIDHeader)
	}
	if env.TraceID != headerID {
		t.Fatalf("body trace_id=%q, header=%q", env.TraceID, headerID)
	}
}

func TestHealthz(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})
	rec := perform(e, http.MethodGet, "/healthz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != 0 || env.Message != "ok" {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	assertTrace(t, rec, env)

	var data map[string]string
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data["status"] != "ok" || data["env"] != "test" {
		t.Fatalf("unexpected health data: %v", data)
	}
}

func TestRequestIDForwardedAndInjectedIntoContext(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})
	e.GET("/trace-context", func(ctx context.Context, c *app.RequestContext) {
		OK(c, map[string]string{
			"trace_id":         requestTraceID(c),
			"context_trace_id": observability.TraceIDFromContext(ctx),
		})
	})

	const incoming = "client-trace-123"
	rec := perform(e, http.MethodGet, "/trace-context", ut.Header{Key: requestIDHeader, Value: incoming})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get(requestIDHeader); got != incoming {
		t.Fatalf("response header=%q, want %q", got, incoming)
	}
	env := decodeEnvelope(t, rec)
	assertTrace(t, rec, env)

	var data map[string]string
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data["trace_id"] != incoming || data["context_trace_id"] != incoming {
		t.Fatalf("trace id not propagated: %v", data)
	}
}

func TestRequestIDGeneratedForMissingOrInvalidHeader(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})

	first := perform(e, http.MethodGet, "/healthz")
	second := perform(e, http.MethodGet, "/healthz")
	firstID := first.Header().Get(requestIDHeader)
	secondID := second.Header().Get(requestIDHeader)
	if firstID == "" || secondID == "" {
		t.Fatal("generated trace id is empty")
	}
	if firstID == secondID {
		t.Fatalf("independent requests reused trace id %q", firstID)
	}

	for _, bad := range []string{"bad id!", strings.Repeat("a", maxRequestIDLen+1)} {
		rec := perform(e, http.MethodGet, "/healthz", ut.Header{Key: requestIDHeader, Value: bad})
		if got := rec.Header().Get(requestIDHeader); got == "" || got == bad {
			t.Fatalf("invalid request id %q was not replaced: got %q", bad, got)
		}
	}
}

func TestReadyz(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		e := newTestEngine(t, "test", testReadiness{})
		rec := perform(e, http.MethodGet, "/readyz")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d, body=%s", rec.Code, rec.Body.String())
		}
		env := decodeEnvelope(t, rec)
		assertTrace(t, rec, env)
		var data map[string]string
		if err := json.Unmarshal(env.Data, &data); err != nil {
			t.Fatalf("decode data: %v", err)
		}
		if data["status"] != "ready" {
			t.Fatalf("unexpected ready data: %v", data)
		}
	})

	t.Run("database error", func(t *testing.T) {
		e := newTestEngine(t, "test", testReadiness{err: errors.New("database password leaked")})
		rec := perform(e, http.MethodGet, "/readyz")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status=%d, want 503; body=%s", rec.Code, rec.Body.String())
		}
		env := decodeEnvelope(t, rec)
		if env.Code != 90003 {
			t.Fatalf("code=%d, want 90003", env.Code)
		}
		if strings.Contains(rec.Body.String(), "database password leaked") {
			t.Fatalf("internal cause leaked to client: %s", rec.Body.String())
		}
		assertTrace(t, rec, env)
	})

	t.Run("nil checker", func(t *testing.T) {
		e := newTestEngine(t, "test", nil)
		rec := perform(e, http.MethodGet, "/readyz")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status=%d, want 503; body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestDirectEnvelopeOmitsEmptyTraceID(t *testing.T) {
	// 没有 RequestID 中间件时 trace_id 为空，omitempty 不应输出该字段。
	ctx := ut.CreateUtRequestContext(http.MethodGet, "/", nil)
	OK(ctx, nil)
	body := string(ctx.Response.Body())
	if strings.Contains(body, `"trace_id"`) {
		t.Fatalf("empty trace_id should be omitted: %s", body)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})

	notFound := perform(e, http.MethodGet, "/not-exist")
	if notFound.Code != http.StatusNotFound {
		t.Fatalf("404 status=%d, want 404; body=%s", notFound.Code, notFound.Body.String())
	}
	notFoundEnv := decodeEnvelope(t, notFound)
	if notFoundEnv.Code != 90004 || notFoundEnv.Message != "路由不存在" {
		t.Fatalf("unexpected 404 envelope: %+v", notFoundEnv)
	}
	assertTrace(t, notFound, notFoundEnv)
	if got := notFound.Header().Get("Content-Type"); !strings.Contains(got, "application/json") {
		t.Fatalf("404 content-type=%q, want JSON", got)
	}

	notAllowed := perform(e, http.MethodPost, "/healthz")
	if notAllowed.Code != http.StatusMethodNotAllowed {
		t.Fatalf("405 status=%d, want 405; body=%s", notAllowed.Code, notAllowed.Body.String())
	}
	notAllowedEnv := decodeEnvelope(t, notAllowed)
	if notAllowedEnv.Code != 90005 || notAllowedEnv.Message != "请求方法不允许" {
		t.Fatalf("unexpected 405 envelope: %+v", notAllowedEnv)
	}
	assertTrace(t, notAllowed, notAllowedEnv)
}

func TestPanicRecoveryAbortsHandlerChain(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})
	nextCalled := false
	e.GET("/panic",
		func(ctx context.Context, c *app.RequestContext) {
			panic("boom")
		},
		func(ctx context.Context, c *app.RequestContext) {
			nextCalled = true
		},
	)

	rec := perform(e, http.MethodGet, "/panic")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != 90001 || env.Message != "系统内部错误" {
		t.Fatalf("unexpected panic envelope: %+v", env)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("panic details leaked: %s", rec.Body.String())
	}
	assertTrace(t, rec, env)
	if nextCalled {
		t.Fatal("handler after panic was executed")
	}

	// 一次 panic 后服务仍然能响应正常请求。
	next := perform(e, http.MethodGet, "/healthz")
	if next.Code != http.StatusOK {
		t.Fatalf("service unhealthy after panic: %d", next.Code)
	}
}

func TestFailHidesUnknownCause(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})
	e.GET("/fail", func(ctx context.Context, c *app.RequestContext) {
		Fail(c, errors.New("internal detail"))
	})

	rec := perform(e, http.MethodGet, "/fail")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != 90001 || env.Message != "系统内部错误" {
		t.Fatalf("unexpected fail envelope: %+v", env)
	}
	if strings.Contains(rec.Body.String(), "internal detail") {
		t.Fatalf("internal detail leaked: %s", rec.Body.String())
	}
	assertTrace(t, rec, env)
}

func TestCORSPreflight(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})
	rec := perform(e, http.MethodOptions, "/healthz",
		ut.Header{Key: "Origin", Value: "http://localhost:5173"},
		ut.Header{Key: "Access-Control-Request-Method", Value: "GET"},
	)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d, want 204; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("allow-origin=%q", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != requestIDHeader {
		t.Fatalf("expose-headers=%q", got)
	}
	if got := rec.Header().Get(requestIDHeader); got == "" {
		t.Fatal("preflight response missing trace id")
	}
}

type testUserData struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

type testTokenData struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func TestAuthRegisterLoginMe(t *testing.T) {
	e := newTestEngine(t, "test", testReadiness{})

	// 注册：首个用户自动成为 admin，响应不包含密码哈希。
	rec := performJSON(e, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","email":"alice@example.com","password":"long-enough-password"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register status=%d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("register response leaked password: %s", rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	assertTrace(t, rec, env)
	var alice testUserData
	if err := json.Unmarshal(env.Data, &alice); err != nil {
		t.Fatalf("decode register data: %v", err)
	}
	if alice.ID == 0 || alice.Username != "alice" || alice.Role != "admin" {
		t.Fatalf("unexpected register data: %+v", alice)
	}

	// 第二个用户为普通 user。
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/register",
		`{"username":"bob","email":"bob@example.com","password":"another-long-password"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register second status=%d, body=%s", rec.Code, rec.Body.String())
	}
	env = decodeEnvelope(t, rec)
	var bob testUserData
	if err := json.Unmarshal(env.Data, &bob); err != nil {
		t.Fatalf("decode register second data: %v", err)
	}
	if bob.Role != "user" {
		t.Fatalf("second user role=%q, want user", bob.Role)
	}

	// 重复注册 / 参数不合法。
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","email":"alice2@example.com","password":"long-enough-password"}`)
	if rec.Code != http.StatusConflict || decodeEnvelope(t, rec).Code != 20204 {
		t.Fatalf("duplicate register status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/register",
		`{"username":"carol","email":"carol@example.com","password":"short"}`)
	if rec.Code != http.StatusBadRequest || decodeEnvelope(t, rec).Code != 10001 {
		t.Fatalf("weak password register status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/register", `{bad json`)
	if rec.Code != http.StatusBadRequest || decodeEnvelope(t, rec).Code != 10001 {
		t.Fatalf("malformed JSON status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 登录失败与成功。
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/login",
		`{"username":"alice","password":"wrong-password-xx"}`)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != 20202 {
		t.Fatalf("wrong password status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = performJSON(e, http.MethodPost, "/api/v1/auth/login",
		`{"username":"alice","password":"long-enough-password"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body.String())
	}
	env = decodeEnvelope(t, rec)
	assertTrace(t, rec, env)
	var tokens testTokenData
	if err := json.Unmarshal(env.Data, &tokens); err != nil {
		t.Fatalf("decode login data: %v", err)
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.ExpiresIn != 900 {
		t.Fatalf("unexpected token pair: %+v", tokens)
	}

	// /me：缺 token、无效 token、用 refresh token 冒充 access token、正常访问。
	rec = perform(e, http.MethodGet, "/api/v1/me")
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != 20101 {
		t.Fatalf("missing token status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = perform(e, http.MethodGet, "/api/v1/me",
		ut.Header{Key: "Authorization", Value: "Bearer not-a-jwt"})
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != 20103 {
		t.Fatalf("invalid token status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = perform(e, http.MethodGet, "/api/v1/me",
		ut.Header{Key: "Authorization", Value: "Bearer " + tokens.RefreshToken})
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != 20103 {
		t.Fatalf("refresh token as access status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = perform(e, http.MethodGet, "/api/v1/me",
		ut.Header{Key: "Authorization", Value: "Bearer " + tokens.AccessToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("me status=%d body=%s", rec.Code, rec.Body.String())
	}
	env = decodeEnvelope(t, rec)
	assertTrace(t, rec, env)
	var me testUserData
	if err := json.Unmarshal(env.Data, &me); err != nil {
		t.Fatalf("decode me data: %v", err)
	}
	if me.ID != alice.ID || me.Username != "alice" || me.Email != "alice@example.com" || me.Role != "admin" {
		t.Fatalf("unexpected me data: %+v", me)
	}
}

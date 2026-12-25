package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/zuishuaicc/go-agent/internal/model"
	"github.com/zuishuaicc/go-agent/internal/pkg/errcode"
	"github.com/zuishuaicc/go-agent/internal/repo"
	"github.com/zuishuaicc/go-agent/internal/security"
)

type fakeUserStore struct {
	users  map[int64]*model.User
	nextID int64
}

func newFakeUserStore() *fakeUserStore {
	return &fakeUserStore{users: map[int64]*model.User{}}
}

func (s *fakeUserStore) GetByID(_ context.Context, id int64) (*model.User, error) {
	u, ok := s.users[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *u
	return &cp, nil
}

func (s *fakeUserStore) GetByUsername(_ context.Context, username string) (*model.User, error) {
	for _, u := range s.users {
		if u.Username == username {
			cp := *u
			return &cp, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *fakeUserStore) ExistsBy(_ context.Context, username, email string) (bool, error) {
	for _, u := range s.users {
		if u.Username == username || u.Email == email {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeUserStore) CreateFirstOrUser(_ context.Context, u *model.User) error {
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

func newTestAuthService() (*AuthService, *fakeUserStore) {
	store := newFakeUserStore()
	jwtManager := security.NewJWTManager("test-secret", 15*time.Minute, 7*24*time.Hour)
	return NewAuthService(store, jwtManager), store
}

func TestRegisterRejectsInvalidInput(t *testing.T) {
	svc, _ := newTestAuthService()
	cases := []RegisterInput{
		{Username: "ab", Email: "user@example.com", Password: "long-enough-password"},
		{Username: "alice", Email: "not-an-email", Password: "long-enough-password"},
		{Username: "alice", Email: "alice@example.com", Password: "short"},
		{Username: "alice", Email: "alice@example.com", Password: string(make([]byte, 73))},
	}
	for _, in := range cases {
		_, err := svc.RegisterUser(context.Background(), &in)
		if err == nil || errcode.From(err).Code != errcode.ErrInvalidParam.Code {
			t.Errorf("RegisterUser(%+v) err=%v, want ErrInvalidParam", in, err)
		}
	}
}

func TestRegisterFirstUserIsAdminAndPasswordHashed(t *testing.T) {
	svc, _ := newTestAuthService()

	first, err := svc.RegisterUser(context.Background(), &RegisterInput{
		Username: " alice ", Email: "alice@example.com", Password: "long-enough-password",
	})
	if err != nil {
		t.Fatalf("Register first: %v", err)
	}
	if first.Role != "admin" || first.Username != "alice" {
		t.Fatalf("first user=%+v, want admin named alice", first)
	}
	if first.PasswordHash == "long-enough-password" {
		t.Fatal("password stored in plaintext")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(first.PasswordHash), []byte("long-enough-password")); err != nil {
		t.Fatalf("stored hash does not match password: %v", err)
	}

	second, err := svc.RegisterUser(context.Background(), &RegisterInput{
		Username: "bob", Email: "bob@example.com", Password: "another-long-password",
	})
	if err != nil {
		t.Fatalf("Register second: %v", err)
	}
	if second.Role != "user" {
		t.Fatalf("second user role=%q, want user", second.Role)
	}

	_, err = svc.RegisterUser(context.Background(), &RegisterInput{
		Username: "alice", Email: "alice2@example.com", Password: "long-enough-password",
	})
	if err == nil || errcode.From(err).Code != errcode.ErrUserExists.Code {
		t.Fatalf("duplicate register err=%v, want ErrUserExists", err)
	}
}

func TestLogin(t *testing.T) {
	svc, store := newTestAuthService()
	u, err := svc.RegisterUser(context.Background(), &RegisterInput{
		Username: "alice", Email: "alice@example.com", Password: "long-enough-password",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Login(context.Background(), "", ""); err == nil {
		t.Fatal("empty credentials accepted")
	}
	if _, err := svc.Login(context.Background(), "alice", "wrong-password-xx"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if _, err := svc.Login(context.Background(), "nobody", "long-enough-password"); err == nil {
		t.Fatal("unknown user accepted")
	}

	pair, err := svc.Login(context.Background(), "alice", "long-enough-password")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" || pair.UserID != u.ID {
		t.Fatalf("unexpected token pair: %+v", pair)
	}

	store.users[u.ID].Status = 0
	if _, err := svc.Login(context.Background(), "alice", "long-enough-password"); err == nil ||
		errcode.From(err).Code != errcode.ErrUserLocked.Code {
		t.Fatalf("disabled user login err=%v, want ErrUserLocked", err)
	}
}

func TestProfile(t *testing.T) {
	svc, _ := newTestAuthService()
	u, _ := svc.RegisterUser(context.Background(), &RegisterInput{
		Username: "alice", Email: "alice@example.com", Password: "long-enough-password",
	})

	got, err := svc.Profile(context.Background(), u.ID)
	if err != nil || got.Username != "alice" {
		t.Fatalf("Profile got=%+v err=%v", got, err)
	}
	if _, err := svc.Profile(context.Background(), 999); !errors.Is(err, errcode.ErrUnauthorized) {
		t.Fatalf("missing profile err=%v, want ErrUnauthorized", err)
	}
}

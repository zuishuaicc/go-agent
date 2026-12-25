package security

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestGenerateAndParseTokenPair(t *testing.T) {
	m := NewJWTManager("test-signing-secret", 15*time.Minute, 7*24*time.Hour)
	pair, err := m.Generate(7, "admin", "alice")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("empty token generated")
	}
	if pair.AccessToken == pair.RefreshToken {
		t.Fatal("access and refresh token must differ")
	}
	if pair.ExpiresIn != int64((15 * time.Minute).Seconds()) {
		t.Fatalf("expires_in=%d, want 900", pair.ExpiresIn)
	}

	claims, err := m.Parse(pair.AccessToken, false)
	if err != nil {
		t.Fatalf("Parse access: %v", err)
	}
	if claims.UserID != 7 || claims.Role != "admin" || claims.Username != "alice" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	if _, err := m.Parse(pair.RefreshToken, true); err != nil {
		t.Fatalf("Parse refresh: %v", err)
	}
	if _, err := m.Parse(pair.RefreshToken, false); err == nil {
		t.Fatal("refresh token accepted as access token")
	}
	if _, err := m.Parse(pair.AccessToken, true); err == nil {
		t.Fatal("access token accepted as refresh token")
	}
}

func TestGenerateUsesUniqueTokenIDs(t *testing.T) {
	m := NewJWTManager("test-signing-secret", time.Minute, time.Hour)
	first, err := m.Generate(1, "user", "alice")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Generate(1, "user", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if first.AccessToken == second.AccessToken || first.RefreshToken == second.RefreshToken {
		t.Fatal("tokens must differ even when issued in the same second")
	}
}

func TestParseRejectsInvalidToken(t *testing.T) {
	m := NewJWTManager("test-signing-secret", time.Minute, time.Hour)
	pair, err := m.Generate(1, "user", "alice")
	if err != nil {
		t.Fatal(err)
	}

	other := NewJWTManager("another-secret", time.Minute, time.Hour)
	if _, err := other.Parse(pair.AccessToken, false); err == nil {
		t.Fatal("token signed with another secret was accepted")
	}
	if _, err := m.Parse(pair.AccessToken+"x", false); err == nil {
		t.Fatal("tampered token was accepted")
	}
}

func TestParseReturnsExpiredError(t *testing.T) {
	m := NewJWTManager("test-signing-secret", -time.Second, time.Hour)
	pair, err := m.Generate(1, "user", "alice")
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Parse(pair.AccessToken, false)
	if !errors.Is(err, jwt.ErrTokenExpired) {
		t.Fatalf("Parse expired token error=%v, want ErrTokenExpired", err)
	}
}

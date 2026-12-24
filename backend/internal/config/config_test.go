package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const validConfigYAML = `
http:
  port: 8080
  shutdown_timeout: 10s
pg:
  dsn: postgres://nexus:nexus123456@localhost:5432/nexus_agent?sslmode=disable
  max_open_conns: 50
  max_idle_conns: 10
  conn_max_lifetime: 30m
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return dir
}

func validDevConfig() Config {
	return Config{
		Env: "dev",
		HTTP: HTTP{
			Port:            "8080",
			ShutdownTimeout: 10 * time.Second,
		},
		PG: PG{
			DSN:             "postgres://nexus:nexus123456@localhost:5432/nexus_agent?sslmode=disable",
			MaxOpenConns:    50,
			MaxIdleConns:    10,
			ConnMaxLifetime: 30 * time.Minute,
		},
	}
}

func TestLoadValidConfig(t *testing.T) {
	t.Setenv("NX_ENV", "dev")
	dir := writeConfig(t, validConfigYAML)

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "dev" {
		t.Fatalf("env=%q, want dev", cfg.Env)
	}
	if cfg.HTTP.Port != "8080" || cfg.HTTP.ShutdownTimeout != 10*time.Second {
		t.Fatalf("unexpected http config: %+v", cfg.HTTP)
	}
	if cfg.PG.DSN == "" || cfg.PG.MaxOpenConns != 50 || cfg.PG.MaxIdleConns != 10 || cfg.PG.ConnMaxLifetime != 30*time.Minute {
		t.Fatalf("unexpected pg config: %+v", cfg.PG)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	dir := writeConfig(t, validConfigYAML)
	t.Setenv("NX_ENV", "dev")
	t.Setenv("NX_HTTP__PORT", "18080")
	t.Setenv("NX_HTTP__SHUTDOWN_TIMEOUT", "25s")
	t.Setenv("NX_PG__DSN", "postgres://override:override@localhost:5432/override?sslmode=disable")
	t.Setenv("NX_PG__MAX_OPEN_CONNS", "77")
	t.Setenv("NX_PG__MAX_IDLE_CONNS", "7")
	t.Setenv("NX_PG__CONN_MAX_LIFETIME", "15m")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTP.Port != "18080" {
		t.Fatalf("http.port=%q, want 18080", cfg.HTTP.Port)
	}
	if cfg.HTTP.ShutdownTimeout != 25*time.Second {
		t.Fatalf("http.shutdown_timeout=%v, want 25s", cfg.HTTP.ShutdownTimeout)
	}
	if !strings.Contains(cfg.PG.DSN, "override") {
		t.Fatalf("pg.dsn=%q, want override", cfg.PG.DSN)
	}
	if cfg.PG.MaxOpenConns != 77 || cfg.PG.MaxIdleConns != 7 || cfg.PG.ConnMaxLifetime != 15*time.Minute {
		t.Fatalf("pg pool override not applied: %+v", cfg.PG)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	t.Setenv("NX_ENV", "dev")
	dir := writeConfig(t, `
http:
  port: 8080
  shutdown_timeout: 10s
pg:
  dsn: ""
`)
	if _, err := Load(dir); err == nil {
		t.Fatal("Load accepted empty pg.dsn")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{
			name:   "valid dev",
			mutate: func(*Config) {},
		},
		{
			name:    "missing pg dsn",
			mutate:  func(c *Config) { c.PG.DSN = " " },
			wantErr: true,
		},
		{
			name:    "invalid port text",
			mutate:  func(c *Config) { c.HTTP.Port = "abc" },
			wantErr: true,
		},
		{
			name:    "port zero",
			mutate:  func(c *Config) { c.HTTP.Port = "0" },
			wantErr: true,
		},
		{
			name:    "port too large",
			mutate:  func(c *Config) { c.HTTP.Port = "65536" },
			wantErr: true,
		},
		{
			name:    "zero shutdown timeout",
			mutate:  func(c *Config) { c.HTTP.ShutdownTimeout = 0 },
			wantErr: true,
		},
		{
			name:    "negative pool size",
			mutate:  func(c *Config) { c.PG.MaxOpenConns = -1 },
			wantErr: true,
		},
		{
			name:    "negative idle conns",
			mutate:  func(c *Config) { c.PG.MaxIdleConns = -1 },
			wantErr: true,
		},
		{
			name:    "negative conn lifetime",
			mutate:  func(c *Config) { c.PG.ConnMaxLifetime = -time.Second },
			wantErr: true,
		},
		{
			name: "production default secrets rejected",
			mutate: func(c *Config) {
				c.Env = "prod"
				c.JWT.Secret = "change-me-in-prod"
				c.SecretKey = "change-me-32-bytes!!"
			},
			wantErr: true,
		},
		{
			name: "production accepts distinct secrets",
			mutate: func(c *Config) {
				c.Env = "production"
				c.JWT.Secret = "jwt-secret-with-at-least-32-characters"
				c.SecretKey = "encryption-secret-with-at-least-32-chars"
			},
		},
		{
			name: "production rejects reused secrets",
			mutate: func(c *Config) {
				secret := "same-secret-with-at-least-32-characters"
				c.Env = "production"
				c.JWT.Secret = secret
				c.SecretKey = secret
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validDevConfig()
			tt.mutate(&cfg)
			err := validate(&cfg)
			if tt.wantErr && err == nil {
				t.Fatal("validate() error = nil, want error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("validate() error = %v, want nil", err)
			}
		})
	}
}

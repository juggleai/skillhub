package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("SKILLHUB_DATABASE_URL", "postgres://skillhub:skillhub@localhost:5432/skillhub?sslmode=disable")
	t.Setenv("SKILLHUB_HTTP_ADDR", "")
	t.Setenv("SKILLHUB_REQUEST_TIMEOUT", "")
	t.Setenv("SKILLHUB_READ_HEADER_TIMEOUT", "")
	t.Setenv("SKILLHUB_IDLE_TIMEOUT", "")
	t.Setenv("SKILLHUB_SHUTDOWN_TIMEOUT", "")
	t.Setenv("SKILLHUB_SESSION_TTL", "")
	t.Setenv("SKILLHUB_SECURE_COOKIES", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.RequestTimeout != 15*time.Second {
		t.Fatalf("RequestTimeout = %s", cfg.RequestTimeout)
	}
}

func TestLoadRejectsInvalidDuration(t *testing.T) {
	t.Setenv("SKILLHUB_DATABASE_URL", "postgres://skillhub:skillhub@localhost:5432/skillhub?sslmode=disable")
	t.Setenv("SKILLHUB_REQUEST_TIMEOUT", "soon")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want invalid duration error")
	}
}

func TestLoadParsesCORSOrigins(t *testing.T) {
	t.Setenv("SKILLHUB_DATABASE_URL", "postgres://skillhub:skillhub@localhost:5432/skillhub?sslmode=disable")
	t.Setenv("SKILLHUB_CORS_ALLOWED_ORIGINS", "http://localhost:3000, https://skillhub.example.com ")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.CORSAllowedOrigins) != 2 {
		t.Fatalf("CORSAllowedOrigins = %#v", cfg.CORSAllowedOrigins)
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("SKILLHUB_DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want missing database URL error")
	}
}

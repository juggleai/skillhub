package token

import (
	"errors"
	"testing"
	"time"
)

func TestParseExpiration(t *testing.T) {
	now := time.Date(2026, 8, 5, 10, 0, 0, 0, time.UTC)
	value, err := parseExpiration("2026-08-06T10:00:00+08:00", now)
	if err != nil || value == nil || !value.Equal(time.Date(2026, 8, 6, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("parseExpiration() = %v, %v", value, err)
	}
	if _, err := parseExpiration("2026-08-05T09:00:00Z", now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past parseExpiration() error = %v, want ErrInvalidInput", err)
	}
}

func TestAuthenticatedTokenHasScope(t *testing.T) {
	credential := AuthenticatedToken{Scopes: []string{"skill:read", "skill:publish"}}
	if !credential.HasScope("skill:publish") || credential.HasScope("token:manage") {
		t.Fatalf("unexpected scope decision")
	}
}

package namespace

import (
	"errors"
	"testing"
)

func TestNormalizeSlug(t *testing.T) {
	value, err := NormalizeSlug("@Team-AI")
	if err != nil || value != "team-ai" {
		t.Fatalf("NormalizeSlug() = %q, %v", value, err)
	}
	if _, err := NormalizeSlug("../team"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NormalizeSlug traversal error = %v", err)
	}
}

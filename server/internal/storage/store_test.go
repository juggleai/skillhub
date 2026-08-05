package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLocalStoreRoundTrip(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	info, err := store.Put(context.Background(), "skills/global/demo/1.0.0/SKILL.md", strings.NewReader("# Demo"))
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if info.Size != 6 {
		t.Fatalf("Put() size = %d, want 6", info.Size)
	}

	reader, openedInfo, err := store.Open(context.Background(), info.Key)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(content) != "# Demo" || openedInfo.Size != info.Size {
		t.Fatalf("unexpected object: content=%q info=%#v", content, openedInfo)
	}

	if err := store.Delete(context.Background(), info.Key); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, _, err := store.Open(context.Background(), info.Key); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("Open() error = %v, want ErrObjectNotFound", err)
	}
}

func TestLocalStoreRejectsTraversal(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	for _, key := range []string{"../secret", "/tmp/secret", `..\secret`} {
		if _, err := store.Put(context.Background(), key, strings.NewReader("secret")); err == nil {
			t.Fatalf("Put(%q) error = nil, want traversal error", key)
		}
	}
}

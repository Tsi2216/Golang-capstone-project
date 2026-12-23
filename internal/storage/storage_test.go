package storage

import (
	"context"
	"errors"
	"testing"
)

func TestLocalStoreRoundTripAndTraversalGuard(t *testing.T) {
	dir := t.TempDir()
	st, err := NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	ctx := context.Background()
	payload := []byte("hello-image-bytes")
	if err := st.Put(ctx, "dish-1234.png", payload); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := st.Get(ctx, "dish-1234.png")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}

	for _, bad := range []string{"", "../secret.txt", "..\\secret.txt", "a/b.png", "."} {
		if err := st.Put(ctx, bad, payload); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("Put(%q) = %v, want ErrInvalidKey", bad, err)
		}
	}

	if err := st.Delete(ctx, "dish-1234.png"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, "dish-1234.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

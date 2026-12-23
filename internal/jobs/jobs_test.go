package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestPoolPanicRecoveryRetriesAndDrain(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	p := NewPool(logger, 8, 2)
	p.baseBackoff = 5 * time.Millisecond

	var succeeded atomic.Bool
	err := p.Submit(Job{
		Name: "test.panic",
		Run: func(_ context.Context) error {
			panic("boom")
		},
	})
	if err != nil {
		t.Fatalf("submit panic job: %v", err)
	}

	err = p.Submit(Job{
		Name: "test.retry",
		Key:  "dedup-1",
		Run: func() func(context.Context) error {
			var n int
			return func(_ context.Context) error {
				n++
				if n < 2 {
					return errors.New("transient")
				}
				succeeded.Store(true)
				return nil
			}
		}(),
	})
	if err != nil {
		t.Fatalf("submit retry job: %v", err)
	}

	// Duplicate key should be deduplicated without queueing a second run.
	if err := p.Submit(Job{Name: "test.retry", Key: "dedup-1", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatalf("duplicate submit: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if !succeeded.Load() {
		t.Fatal("expected retried job to succeed before drain completed")
	}
	queued, failed := p.Stats()
	if queued != 2 || failed != 1 {
		t.Fatalf("stats = (%d, %d), want (2, 1)", queued, failed)
	}
}

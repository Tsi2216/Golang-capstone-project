package stream

import (
	"testing"
	"time"
)

func TestHubPublishAndClose(t *testing.T) {
	hub := NewHub()
	ch, cancel := hub.Subscribe("o-1")
	if got := hub.OpenConnections(); got != 1 {
		t.Fatalf("open connections = %d, want 1", got)
	}

	ev := Event{OrderID: "o-1", Status: "accepted", UpdatedAt: time.Now().UTC()}
	hub.Publish("o-1", ev)

	select {
	case got := <-ch:
		if got.Status != "accepted" {
			t.Fatalf("got status %q, want accepted", got.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}

	// Publishing to an order with no subscribers must be a silent no-op.
	hub.Publish("o-none", ev)

	cancel()
	if got := hub.OpenConnections(); got != 0 {
		t.Fatalf("open connections after cancel = %d, want 0", got)
	}

	hub.Close()
}

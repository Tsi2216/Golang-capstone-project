package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStubClientTriage(t *testing.T) {
	c := NewStubClient()
	cat, err := c.Triage(context.Background(), "My delivery arrived very late and cold")
	if err != nil {
		t.Fatalf("Triage: %v", err)
	}
	if cat != "late_delivery" {
		t.Fatalf("got %q, want late_delivery", cat)
	}
	if c.TokensTotal() <= 0 {
		t.Fatal("expected positive token counter")
	}
}

func TestHTTPClientDegradesOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c, err := NewHTTPClient(srv.URL, "test-key")
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if _, err := c.Triage(context.Background(), "wrong dish"); err == nil {
		t.Fatal("expected error on 503 provider response")
	}
}

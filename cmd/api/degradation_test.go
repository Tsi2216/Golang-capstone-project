package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
)

type brokenEventStore struct{}

func (brokenEventStore) EnsureSchema(context.Context) error { return nil }
func (brokenEventStore) Record(context.Context, events.OrderEvent) error {
	return errors.New("mongo down")
}
func (brokenEventStore) ByOrderID(context.Context, string) ([]events.OrderEvent, error) {
	return nil, errors.New("connection refused: mongodb:27017")
}
func (brokenEventStore) Ping(context.Context) error { return errors.New("mongo down") }

type brokenGraphStore struct{}

func (brokenGraphStore) EnsureConstraints(context.Context) error { return nil }
func (brokenGraphStore) ProjectOrder(context.Context, graph.OrderProjection) error {
	return errors.New("neo4j down")
}
func (brokenGraphStore) SuggestDishes(context.Context, string, string, int) ([]graph.DishSuggestion, error) {
	return nil, errors.New("connection refused: neo4j:7687")
}
func (brokenGraphStore) Ping(context.Context) error { return errors.New("neo4j down") }

func TestOrderDetailGracefulDegradation(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config{
		port:           "0",
		env:            "test",
		jwtSecret:      "unit-test-secret-key",
		allowedOrigins: []string{"http://localhost:3000"},
		uploadDir:      t.TempDir(),
	}
	app, err := buildApplication(cfg, logger)
	if err != nil {
		t.Fatalf("buildApplication: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		app.hub.Close()
		_ = app.jobs.Shutdown(ctx)
	}()

	app.events = brokenEventStore{}
	app.graph = brokenGraphStore{}

	h := app.routes()
	almazTok, _ := loginAs(t, h, "0911223344", "password123")

	logBuf.Reset()
	res := doJSON(h, http.MethodGet, "/v1/orders/o-seed-1", almazTok, "")
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on degraded composed read, got %d (%s)", res.Code, res.Body.String())
	}

	var parsed struct {
		Data struct {
			ID          string          `json:"id"`
			Timeline    json.RawMessage `json:"timeline"`
			Suggestions json.RawMessage `json:"suggestions"`
			Degraded    []string        `json:"degraded"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if parsed.Data.ID != "o-seed-1" {
		t.Fatalf("order id = %q, want o-seed-1", parsed.Data.ID)
	}
	if string(parsed.Data.Timeline) != "[]" {
		t.Fatalf("expected empty JSON array [] for degraded timeline, got %s", parsed.Data.Timeline)
	}
	if string(parsed.Data.Suggestions) != "null" {
		t.Fatalf("expected null for degraded suggestions, got %s", parsed.Data.Suggestions)
	}
	if len(parsed.Data.Degraded) != 2 {
		t.Fatalf("expected 2 degraded stores, got %v", parsed.Data.Degraded)
	}

	logs := logBuf.String()
	if !strings.Contains(logs, "mongo timeline unavailable") || !strings.Contains(logs, "neo4j suggestions unavailable") {
		t.Fatalf("expected structured WARN logs for degraded stores, got: %s", logs)
	}

	// Healthcheck reports degraded stores accurately.
	hc := doJSON(h, http.MethodGet, "/v1/healthcheck", "", "")
	if hc.Code != http.StatusOK || !strings.Contains(hc.Body.String(), `"status":"degraded"`) {
		t.Fatalf("expected degraded healthcheck, got %d %s", hc.Code, hc.Body.String())
	}
}

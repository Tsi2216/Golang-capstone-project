package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/tsion/addis-eats-api/internal/ai"
	"github.com/tsion/addis-eats-api/internal/auth"
	"github.com/tsion/addis-eats-api/internal/complaint"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
	"github.com/tsion/addis-eats-api/internal/jobs"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/notify"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/storage"
	"github.com/tsion/addis-eats-api/internal/stream"
	"github.com/tsion/addis-eats-api/internal/user"
)

type config struct {
	port           string
	env            string
	jwtSecret      string
	allowedOrigins []string
	uploadDir      string
	aiEnabled      bool
	aiAPIKey       string
	aiEndpoint     string
	smtpHost       string
	postgresDSN    string
	mongoURI       string
	mongoDB        string
	neo4jURI       string
	neo4jUser      string
	neo4jPassword  string
}

func loadConfig() (config, error) {
	cfg := config{
		port:          envOrDefault("PORT", "8080"),
		env:           envOrDefault("ENV", "development"),
		jwtSecret:     strings.TrimSpace(os.Getenv("JWT_SECRET")),
		uploadDir:     envOrDefault("UPLOAD_DIR", "./uploads"),
		aiEnabled:     strings.EqualFold(strings.TrimSpace(os.Getenv("AI_ENABLED")), "true"),
		aiAPIKey:      strings.TrimSpace(os.Getenv("AI_API_KEY")),
		aiEndpoint:    strings.TrimSpace(os.Getenv("AI_ENDPOINT")),
		smtpHost:      strings.TrimSpace(os.Getenv("SMTP_HOST")),
		postgresDSN:   strings.TrimSpace(os.Getenv("POSTGRES_DSN")),
		mongoURI:      strings.TrimSpace(os.Getenv("MONGO_URI")),
		mongoDB:       envOrDefault("MONGO_DB", "addis_eats"),
		neo4jURI:      strings.TrimSpace(os.Getenv("NEO4J_URI")),
		neo4jUser:     envOrDefault("NEO4J_USER", "neo4j"),
		neo4jPassword: envOrDefault("NEO4J_PASSWORD", "addiseats_dev"),
	}

	if cfg.jwtSecret == "" {
		return config{}, errors.New("JWT_SECRET is required")
	}

	rawOrigins := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if rawOrigins == "" {
		return config{}, errors.New("ALLOWED_ORIGINS is required (comma-separated origins, e.g. http://localhost:3000)")
	}
	for _, o := range strings.Split(rawOrigins, ",") {
		trimmed := strings.TrimSpace(o)
		if trimmed != "" {
			cfg.allowedOrigins = append(cfg.allowedOrigins, trimmed)
		}
	}
	if len(cfg.allowedOrigins) == 0 {
		return config{}, errors.New("ALLOWED_ORIGINS must contain at least one origin")
	}

	if cfg.aiEnabled && cfg.aiAPIKey == "" {
		return config{}, errors.New("AI_API_KEY is required when AI_ENABLED=true")
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type metricsRegistry struct {
	mu            sync.Mutex
	requestsTotal map[string]int64
}

func newMetricsRegistry() *metricsRegistry {
	return &metricsRegistry{
		requestsTotal: make(map[string]int64),
	}
}

func (m *metricsRegistry) recordStatus(status int) {
	key := fmt.Sprintf("%d", status)
	m.mu.Lock()
	m.requestsTotal[key]++
	m.mu.Unlock()
}

type metricsSnapshot struct {
	RequestsTotal   map[string]int64 `json:"requests_total"`
	JobsQueued      int64            `json:"jobs_queued"`
	JobsFailed      int64            `json:"jobs_failed"`
	OpenConnections int64            `json:"open_connections"`
	AITokensTotal   int64            `json:"ai_tokens_total"`
}

func (m *metricsRegistry) snapshot(jobsQueued, jobsFailed, openConns, aiTokens int64) metricsSnapshot {
	m.mu.Lock()
	copied := make(map[string]int64, len(m.requestsTotal))
	for k, v := range m.requestsTotal {
		copied[k] = v
	}
	m.mu.Unlock()

	return metricsSnapshot{
		RequestsTotal:   copied,
		JobsQueued:      jobsQueued,
		JobsFailed:      jobsFailed,
		OpenConnections: openConns,
		AITokensTotal:   aiTokens,
	}
}

type application struct {
	cfg            config
	logger         *slog.Logger
	users          user.Store
	auth           *auth.Service
	dishes         menu.Store
	orders         order.Store
	complaints     complaint.Store
	events         events.Store
	graph          graph.Store
	pgPing         func(context.Context) error
	closers        []func()
	storage        storage.Store
	notifier       notify.Notifier
	jobs           *jobs.Pool
	hub            *stream.Hub
	ai             ai.Client
	metrics        *metricsRegistry
	globalLimiter  *rateLimiter
	loginLimiter   *rateLimiter
	loginIPLimiter *rateLimiter
}

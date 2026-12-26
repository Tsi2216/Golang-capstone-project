package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tsion/addis-eats-api/internal/database"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
	"github.com/tsion/addis-eats-api/internal/outbox"
)

func main() {
	once := flag.Bool("once", false, "drain pending outbox events once and exit")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pgDSN := envOrDefault("POSTGRES_DSN", "postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable")
	mongoURI := envOrDefault("MONGO_URI", "mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin")
	mongoDB := envOrDefault("MONGO_DB", "addis_eats")
	neo4jURI := envOrDefault("NEO4J_URI", "bolt://localhost:7687")
	neo4jUser := envOrDefault("NEO4J_USER", "neo4j")
	neo4jPass := envOrDefault("NEO4J_PASSWORD", "addiseats_dev")

	pool, err := database.OpenPostgres(ctx, pgDSN)
	if err != nil {
		logger.Error("postgres connection failed", "err", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	mongoStore, err := events.NewMongoStore(ctx, mongoURI, mongoDB)
	if err != nil {
		logger.Error("mongodb connection failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = mongoStore.Close(context.Background()) }()

	graphStore, err := graph.NewNeo4jStore(ctx, neo4jURI, neo4jUser, neo4jPass)
	if err != nil {
		logger.Error("neo4j connection failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = graphStore.Close(context.Background()) }()

	proc := outbox.NewProcessor(outbox.NewPostgresStore(pool), mongoStore, graphStore, logger)

	if *once {
		n, err := proc.DrainOnce(ctx, 100)
		if err != nil {
			logger.Error("outbox drain failed", "err", err.Error())
			os.Exit(1)
		}
		logger.Info("outbox single drain complete", "drained", n)
		return
	}

	pollInterval := 2 * time.Second
	if raw := strings.TrimSpace(os.Getenv("OUTBOX_POLL_INTERVAL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			pollInterval = d
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	logger.Info("outbox worker started", "poll_interval", pollInterval.String())
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		if _, err := proc.DrainOnce(ctx, 100); err != nil {
			logger.Warn("outbox poll error", "err", err.Error())
		}
		select {
		case sig := <-sigCh:
			logger.Info("outbox worker stopping", "signal", sig.String())
			return
		case <-ticker.C:
		}
	}
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/tsion/addis-eats-api/internal/database"
	"github.com/tsion/addis-eats-api/internal/events"
	"github.com/tsion/addis-eats-api/internal/graph"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx := context.Background()

	pgDSN := envOrDefault("POSTGRES_DSN", "postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable")
	mongoURI := envOrDefault("MONGO_URI", "mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin")
	mongoDB := envOrDefault("MONGO_DB", "addis_eats")
	neo4jURI := envOrDefault("NEO4J_URI", "bolt://localhost:7687")
	neo4jUser := envOrDefault("NEO4J_USER", "neo4j")
	neo4jPass := envOrDefault("NEO4J_PASSWORD", "addiseats_dev")

	pool, err := database.OpenPostgres(ctx, pgDSN)
	if err != nil {
		logger.Error("postgres connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.MigrateFile(ctx, pool, "migrations/001_init.sql"); err != nil {
		logger.Error("postgres migration failed", "err", err.Error())
		os.Exit(1)
	}
	logger.Info("postgresql migration applied", "file", "migrations/001_init.sql")

	mongoStore, err := events.NewMongoStore(ctx, mongoURI, mongoDB)
	if err != nil {
		logger.Error("mongodb connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = mongoStore.Close(context.Background()) }()
	if err := mongoStore.EnsureSchema(ctx); err != nil {
		logger.Error("mongodb schema setup failed", "err", err.Error())
		os.Exit(1)
	}
	logger.Info("mongodb schema & ESR indexes ensured")

	graphStore, err := graph.NewNeo4jStore(ctx, neo4jURI, neo4jUser, neo4jPass)
	if err != nil {
		logger.Error("neo4j connect failed", "err", err.Error())
		os.Exit(1)
	}
	defer func() { _ = graphStore.Close(context.Background()) }()
	if err := graphStore.EnsureConstraints(ctx); err != nil {
		logger.Error("neo4j constraints setup failed", "err", err.Error())
		os.Exit(1)
	}
	logger.Info("neo4j uniqueness constraints ensured")
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

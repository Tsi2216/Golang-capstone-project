package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tsion/addis-eats-api/internal/ai"
	"github.com/tsion/addis-eats-api/internal/auth"
	"github.com/tsion/addis-eats-api/internal/complaint"
	"github.com/tsion/addis-eats-api/internal/database"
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

// @title                       Addis Eats API
// @version                     1.0
// @description                 Food-delivery REST API for Addis Ababa backed by PostgreSQL (source of truth + outbox), MongoDB (timeline), and Neo4j (recommendations).
// @BasePath                    /v1
// @securityDefinitions.apikey  bearerAuth
// @in                          header
// @name                        Authorization
// @description                 "Bearer " followed by the access token.

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := loadConfig()
	if err != nil {
		logger.Error("configuration error", "err", err.Error())
		os.Exit(1)
	}

	app, err := buildApplication(cfg, logger)
	if err != nil {
		logger.Error("startup error", "err", err.Error())
		os.Exit(1)
	}
	defer func() {
		for _, fn := range app.closers {
			fn()
		}
	}()

	srv := &http.Server{
		Addr:         ":" + cfg.port,
		Handler:      app.routes(),
		IdleTimeout:  time.Minute,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting server", "addr", srv.Addr, "env", cfg.env)
		errCh <- srv.ListenAndServe()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()

		// Drain in reverse: stop accepting HTTP traffic, close streams, then drain jobs.
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("http shutdown error", "err", err.Error())
		}
		app.hub.Close()
		if err := app.jobs.Shutdown(ctx); err != nil {
			logger.Error("worker pool drain timeout", "err", err.Error())
		}
		logger.Info("server stopped cleanly")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err.Error())
			os.Exit(1)
		}
	}
}

func buildApplication(cfg config, logger *slog.Logger) (*application, error) {
	ctx := context.Background()

	var (
		userStore      user.Store
		dishStore      menu.Store
		orderStore     order.Store
		complaintStore complaint.Store
		refreshStore   auth.RefreshStore
		eventStore     events.Store
		graphStore     graph.Store
		pgPing         func(context.Context) error
		closers        []func()
	)

	if cfg.postgresDSN != "" {
		pool, err := database.OpenPostgres(ctx, cfg.postgresDSN)
		if err != nil {
			return nil, err
		}
		closers = append(closers, pool.Close)
		pgPing = func(c context.Context) error { return pool.Ping(c) }

		userStore = user.NewPostgresStore(pool)
		dishStore = menu.NewPostgresStore(pool)
		orderStore = order.NewPostgresStore(pool)
		complaintStore = complaint.NewPostgresStore(pool)
		refreshStore = auth.NewPostgresRefreshStore(pool)
		logger.Info("persistence configured", "primary", "postgresql")
	} else {
		memUsers := user.NewMemoryStore()
		memDishes := menu.NewMemoryStore()
		memOrders := order.NewMemoryStore()
		if cfg.env == "development" || cfg.env == "test" {
			if err := user.Seed(ctx, memUsers); err != nil {
				return nil, err
			}
			if err := menu.Seed(ctx, memDishes); err != nil {
				return nil, err
			}
			if err := order.Seed(ctx, memOrders); err != nil {
				return nil, err
			}
		}
		userStore = memUsers
		dishStore = memDishes
		orderStore = memOrders
		complaintStore = complaint.NewMemoryStore()
		refreshStore = auth.NewMemoryRefreshStore()
		pgPing = func(context.Context) error { return nil }
		logger.Info("persistence configured", "primary", "memory")
	}

	if cfg.mongoURI != "" {
		ms, err := events.DialMongo(ctx, cfg.mongoURI, cfg.mongoDB)
		if err != nil {
			logger.Warn("mongodb client dial failed; timeline degraded", "err", err.Error())
			eventStore = events.NewMemoryStore()
		} else {
			eventStore = ms
			closers = append(closers, func() { _ = ms.Close(context.Background()) })
		}
	} else {
		eventStore = events.NewMemoryStore()
	}

	if cfg.neo4jURI != "" {
		gs, err := graph.DialNeo4j(cfg.neo4jURI, cfg.neo4jUser, cfg.neo4jPassword)
		if err != nil {
			logger.Warn("neo4j driver dial failed; suggestions degraded", "err", err.Error())
			graphStore = graph.NewMemoryStore()
		} else {
			graphStore = gs
			closers = append(closers, func() { _ = gs.Close(context.Background()) })
		}
	} else {
		graphStore = graph.NewMemoryStore()
	}

	authSvc, err := auth.NewService(cfg.jwtSecret, refreshStore)
	if err != nil {
		return nil, err
	}

	localStore, err := storage.NewLocalStore(cfg.uploadDir)
	if err != nil {
		return nil, err
	}

	var notifier notify.Notifier
	if cfg.smtpHost != "" {
		notifier = notify.NewSMTPNotifier(cfg.smtpHost, "noreply@addiseats.local")
	} else {
		notifier = notify.NewLogNotifier(logger)
	}

	var aiClient ai.Client
	if cfg.aiEnabled {
		aiClient, err = ai.NewHTTPClient(cfg.aiEndpoint, cfg.aiAPIKey)
		if err != nil {
			return nil, err
		}
	} else {
		aiClient = ai.NewStubClient()
	}

	pool := jobs.NewPool(logger, 64, 4)
	hub := stream.NewHub()

	return &application{
		cfg:            cfg,
		logger:         logger,
		users:          userStore,
		auth:           authSvc,
		dishes:         dishStore,
		orders:         orderStore,
		complaints:     complaintStore,
		events:         eventStore,
		graph:          graphStore,
		pgPing:         pgPing,
		closers:        closers,
		storage:        localStore,
		notifier:       notifier,
		jobs:           pool,
		hub:            hub,
		ai:             aiClient,
		metrics:        newMetricsRegistry(),
		globalLimiter:  newRateLimiter(50, 300),
		loginLimiter:   newRateLimiter(0.05, 5),
		loginIPLimiter: newRateLimiter(1, 20),
	}, nil
}

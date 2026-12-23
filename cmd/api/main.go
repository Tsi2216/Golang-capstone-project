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
// @description                 Food-delivery REST API for Addis Ababa serving customers, couriers, and restaurants.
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

	userStore := user.NewMemoryStore()
	dishStore := menu.NewMemoryStore()
	orderStore := order.NewMemoryStore()
	complaintStore := complaint.NewMemoryStore()

	if cfg.env == "development" || cfg.env == "test" {
		if err := user.Seed(ctx, userStore); err != nil {
			return nil, err
		}
		if err := menu.Seed(ctx, dishStore); err != nil {
			return nil, err
		}
		if err := order.Seed(ctx, orderStore); err != nil {
			return nil, err
		}
	}

	authSvc, err := auth.NewService(cfg.jwtSecret, auth.NewMemoryRefreshStore())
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
		cfg:           cfg,
		logger:        logger,
		users:         userStore,
		auth:          authSvc,
		dishes:        dishStore,
		orders:        orderStore,
		complaints:    complaintStore,
		storage:       localStore,
		notifier:      notifier,
		jobs:          pool,
		hub:           hub,
		ai:            aiClient,
		metrics:       newMetricsRegistry(),
		globalLimiter: newRateLimiter(50, 300),
		loginLimiter:  newRateLimiter(0.05, 5),
		loginIPLimiter: newRateLimiter(1, 20),
	}, nil
}

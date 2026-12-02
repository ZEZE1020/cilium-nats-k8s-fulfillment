package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/nats-io/nats.go"
	"github.com/ogembo/prod-k8s-eda/services/notifications-api/internal/httpx"
	"github.com/ogembo/prod-k8s-eda/services/notifications-api/internal/notifications"
)

func main() {
	logger := httpx.NewLogger("notifications-api")

	port := getenv("PORT", "8080")
	dsn := os.Getenv("DATABASE_URL")
	natsURL := os.Getenv("NATS_URL")
	if dsn == "" || natsURL == "" {
		logger.Error("DATABASE_URL and NATS_URL are required")
		os.Exit(1)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		logger.Error("failed to open postgres connection", "error", err.Error())
		os.Exit(1)
	}
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(15 * time.Minute)

	nc, err := nats.Connect(natsURL,
		nats.Name("notifications-api"),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		logger.Error("failed to connect to nats", "error", err.Error())
		os.Exit(1)
	}

	store := notifications.NewPostgresStore(db)
	proc := notifications.NewProcessor(store, logger)

	consumerCtx, cancelConsumer := context.WithCancel(context.Background())
	drainConsumer, err := notifications.StartConsumer(consumerCtx, nc, proc, logger)
	if err != nil {
		logger.Error("failed to start jetstream consumer", "error", err.Error())
		os.Exit(1)
	}

	natsReady := func(_ context.Context) error {
		if !nc.IsConnected() {
			return errors.New("nats connection not ready")
		}
		return nil
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           notifications.NewMux(store, natsReady, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	err = httpx.RunServer(srv, logger, cancelConsumer, func(_ context.Context) {
		drainConsumer()
		if drainErr := nc.Drain(); drainErr != nil {
			logger.Error("failed to drain nats connection", "error", drainErr.Error())
		}
		if closeErr := db.Close(); closeErr != nil {
			logger.Error("failed to close postgres pool", "error", closeErr.Error())
		}
	})
	if err != nil {
		logger.Error("server exited with error", "error", err.Error())
		os.Exit(1)
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

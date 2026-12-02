package main

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/nats-io/nats.go"
	"github.com/ogembo/prod-k8s-eda/services/orders-api/internal/httpx"
	"github.com/ogembo/prod-k8s-eda/services/orders-api/internal/orders"
)

func main() {
	logger := httpx.NewLogger("orders-api")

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
		nats.Name("orders-api"),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		logger.Error("failed to connect to nats", "error", err.Error())
		os.Exit(1)
	}

	initCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	pub, err := orders.NewJetStreamPublisher(initCtx, nc)
	cancel()
	if err != nil {
		logger.Error("failed to initialize jetstream publisher", "error", err.Error())
		os.Exit(1)
	}

	store := orders.NewPostgresStore(db)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           orders.NewMux(store, pub, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	err = httpx.RunServer(srv, logger, func(_ context.Context) {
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

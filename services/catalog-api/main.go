package main

import (
	"context"
	"database/sql"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/ogembo/prod-k8s-eda/services/catalog-api/internal/catalog"
	"github.com/ogembo/prod-k8s-eda/services/catalog-api/internal/httpx"
	"net/http"
)

func main() {
	logger := httpx.NewLogger("catalog-api")

	port := getenv("PORT", "8080")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		logger.Error("DATABASE_URL is required")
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

	store := catalog.NewPostgresStore(db)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           catalog.NewMux(store, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	err = httpx.RunServer(srv, logger, func(_ context.Context) {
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

package main

import (
	"embed"
	"net/http"
	"os"
	"time"

	"github.com/ogembo/prod-k8s-eda/services/frontend/internal/httpx"
	"github.com/ogembo/prod-k8s-eda/services/frontend/internal/web"
)

//go:embed static/*
var staticFS embed.FS

func main() {
	logger := httpx.NewLogger("frontend")
	port := getenv("PORT", "8080")

	assets, err := web.SubStatic(staticFS)
	if err != nil {
		logger.Error("failed to initialize static assets", "error", err.Error())
		os.Exit(1)
	}

	handler, err := web.NewMux(assets, web.BackendConfig{
		CatalogURL:       os.Getenv("CATALOG_API_URL"),
		OrdersURL:        os.Getenv("ORDERS_API_URL"),
		NotificationsURL: os.Getenv("NOTIFICATIONS_API_URL"),
	}, logger)
	if err != nil {
		logger.Error("failed to configure frontend routes", "error", err.Error())
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := httpx.RunServer(srv, logger); err != nil {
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

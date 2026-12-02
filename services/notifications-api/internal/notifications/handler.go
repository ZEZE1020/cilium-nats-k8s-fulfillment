package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/ogembo/prod-k8s-eda/services/notifications-api/internal/httpx"
)

const serviceName = "notifications-api"

// ReadinessChecker checks NATS or consumer readiness alongside Postgres.
type ReadinessChecker func(context.Context) error

// NewMux wires HTTP routes for notifications-api.
func NewMux(store Store, natsReady ReadinessChecker, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", httpx.HealthzHandler(serviceName))
	mux.HandleFunc("GET /readyz", httpx.ReadyzHandler(serviceName, func(ctx context.Context) error {
		if err := store.Ping(ctx); err != nil {
			return fmt.Errorf("postgres: %w", err)
		}
		if natsReady != nil {
			if err := natsReady(ctx); err != nil {
				return fmt.Errorf("nats: %w", err)
			}
		}
		return nil
	}))
	mux.HandleFunc("GET /api/notifications", listNotificationsHandler(store, logger))
	return httpx.WithRequestID(logger, mux)
}

func listNotificationsHandler(store Store, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := store.ListNotifications(r.Context())
		if err != nil {
			logger.Error("failed to list notifications",
				"request_id", httpx.RequestIDFromContext(r.Context()),
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list notifications"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"notifications": items,
		})
	}
}

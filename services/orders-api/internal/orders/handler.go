package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/ogembo/prod-k8s-eda/services/orders-api/internal/httpx"
)

const serviceName = "orders-api"

// NewMux wires HTTP routes for orders-api.
func NewMux(store Store, pub EventPublisher, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", httpx.HealthzHandler(serviceName))
	mux.HandleFunc("GET /readyz", httpx.ReadyzHandler(serviceName, func(ctx context.Context) error {
		if err := store.Ping(ctx); err != nil {
			return fmt.Errorf("postgres: %w", err)
		}
		if err := pub.Ping(ctx); err != nil {
			return fmt.Errorf("nats: %w", err)
		}
		return nil
	}))
	mux.HandleFunc("POST /api/orders", createOrderHandler(store, pub, logger))
	mux.HandleFunc("GET /api/orders", listOrdersHandler(store, logger))
	return httpx.WithRequestID(logger, mux)
}

func createOrderHandler(store Store, pub EventPublisher, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reqID := httpx.RequestIDFromContext(r.Context())

		var req CreateOrderRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := ValidateAndNormalize(&req); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		orderID, err := NewUUIDv4()
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate order id"})
			return
		}
		eventID := req.EventID
		if eventID == "" {
			eventID, err = NewUUIDv4()
			if err != nil {
				httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate event id"})
				return
			}
		}

		order, err := store.CreateOrder(r.Context(), req, orderID)
		if errors.Is(err, ErrUnknownSKU) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			logger.Error("failed to persist order",
				"request_id", reqID,
				"order_id", orderID,
				"event_id", eventID,
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create order"})
			return
		}

		evt := OrderCreatedEvent{
			EventID:       eventID,
			EventType:     OrderSubject,
			EventVersion:  1,
			OccurredAt:    time.Now().UTC(),
			Producer:      serviceName,
			OrderID:       order.ID,
			CustomerEmail: order.CustomerEmail,
			Items:         order.Items,
			TotalCents:    order.TotalCents,
		}
		if err := pub.PublishOrderCreated(r.Context(), evt); err != nil {
			logger.Error("failed to publish orders.created event",
				"request_id", reqID,
				"order_id", order.ID,
				"event_id", evt.EventID,
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{
				"error":   "order saved but event publish failed",
				"orderId": order.ID,
				"eventId": evt.EventID,
			})
			return
		}

		logger.Info("order created and event published",
			"request_id", reqID,
			"order_id", order.ID,
			"event_id", evt.EventID,
			"total_cents", order.TotalCents,
		)

		httpx.WriteJSON(w, http.StatusCreated, map[string]any{
			"orderId":    order.ID,
			"eventId":    evt.EventID,
			"status":     order.Status,
			"totalCents": order.TotalCents,
			"items":      order.Items,
		})
	}
}

func listOrdersHandler(store Store, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := store.ListOrders(r.Context())
		if err != nil {
			logger.Error("failed to list orders",
				"request_id", httpx.RequestIDFromContext(r.Context()),
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list orders"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": items})
	}
}

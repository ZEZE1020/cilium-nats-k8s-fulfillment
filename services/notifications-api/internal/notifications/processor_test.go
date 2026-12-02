package notifications_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ogembo/prod-k8s-eda/services/notifications-api/internal/notifications"
)

type memoryStore struct {
	items   map[string]notifications.Notification
	saveErr error
	pingErr error
}

func newMemoryStore() *memoryStore {
	return &memoryStore{items: make(map[string]notifications.Notification)}
}

func (m *memoryStore) SaveIdempotent(_ context.Context, n notifications.Notification) (bool, error) {
	if m.saveErr != nil {
		return false, m.saveErr
	}
	if _, exists := m.items[n.EventID]; exists {
		return false, nil
	}
	n.CreatedAt = time.Now().UTC()
	m.items[n.EventID] = n
	return true, nil
}

func (m *memoryStore) ListNotifications(_ context.Context) ([]notifications.Notification, error) {
	out := make([]notifications.Notification, 0, len(m.items))
	for _, n := range m.items {
		out = append(out, n)
	}
	return out, nil
}

func (m *memoryStore) Ping(_ context.Context) error {
	return m.pingErr
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestProcessorIdempotencyAndValidation(t *testing.T) {
	store := newMemoryStore()
	proc := notifications.NewProcessor(store, discardLogger())

	validPayload := []byte(`{
		"eventId": "evt-001",
		"eventType": "orders.created",
		"eventVersion": 1,
		"orderId": "ord-001",
		"customerEmail": "customer@example.com",
		"totalCents": 2400
	}`)

	dup, err := proc.ProcessOrderCreated(context.Background(), validPayload)
	if err != nil || dup {
		t.Fatalf("first event expected created (dup=false, err=nil), got dup=%v, err=%v", dup, err)
	}

	// Replay the exact same eventId -> must be deduplicated without error.
	dup, err = proc.ProcessOrderCreated(context.Background(), validPayload)
	if err != nil || !dup {
		t.Fatalf("replayed event expected duplicate=true, err=nil, got dup=%v, err=%v", dup, err)
	}
	if len(store.items) != 1 {
		t.Fatalf("expected exactly 1 persisted notification after replay, got %d", len(store.items))
	}

	// Malformed payload -> ErrInvalidEvent.
	_, err = proc.ProcessOrderCreated(context.Background(), []byte(`{"eventId":""}`))
	if !errors.Is(err, notifications.ErrInvalidEvent) {
		t.Fatalf("expected ErrInvalidEvent, got %v", err)
	}

	// Transient store failure -> propagates error for redelivery.
	store.saveErr = errors.New("connection reset")
	_, err = proc.ProcessOrderCreated(context.Background(), []byte(`{"eventId":"evt-002","orderId":"ord-002","customerEmail":"a@b.com","totalCents":100}`))
	if err == nil {
		t.Fatal("expected store error to propagate")
	}
}

func TestNotificationsHTTPEndpoints(t *testing.T) {
	store := newMemoryStore()
	_, _ = store.SaveIdempotent(context.Background(), notifications.Notification{
		ID:            "n-1",
		EventID:       "evt-1",
		OrderID:       "ord-1",
		CustomerEmail: "a@b.com",
		Message:       "confirmed",
		Status:        "SENT",
	})

	natsErr := error(nil)
	h := notifications.NewMux(store, func(context.Context) error { return natsErr }, discardLogger())

	req := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body struct {
		Notifications []notifications.Notification `json:"notifications"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(body.Notifications) != 1 || body.Notifications[0].EventID != "evt-1" {
		t.Fatalf("unexpected notifications response: %+v", body.Notifications)
	}

	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for healthy /readyz, got %d", rec.Code)
	}

	natsErr = errors.New("nats disconnected")
	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when nats down, got %d", rec.Code)
	}
}

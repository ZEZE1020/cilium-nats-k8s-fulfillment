package orders_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ogembo/prod-k8s-eda/services/orders-api/internal/orders"
)

type stubStore struct {
	orders  []orders.Order
	pingErr error
	saveErr error
}

func (s *stubStore) CreateOrder(_ context.Context, req orders.CreateOrderRequest, orderID string) (orders.Order, error) {
	if s.saveErr != nil {
		return orders.Order{}, s.saveErr
	}
	var total int64
	items := make([]orders.OrderItem, 0, len(req.Items))
	for _, it := range req.Items {
		price := it.UnitPriceCents
		if price == 0 {
			price = 1200
		}
		total += price * int64(it.Qty)
		items = append(items, orders.OrderItem{
			SKU:            it.SKU,
			Qty:            it.Qty,
			UnitPriceCents: price,
		})
	}
	order := orders.Order{
		ID:            orderID,
		CustomerEmail: req.CustomerEmail,
		TotalCents:    total,
		Status:        "CREATED",
		Items:         items,
		CreatedAt:     time.Now().UTC(),
	}
	s.orders = append(s.orders, order)
	return order, nil
}

func (s *stubStore) ListOrders(_ context.Context) ([]orders.Order, error) {
	return s.orders, nil
}

func (s *stubStore) Ping(_ context.Context) error {
	return s.pingErr
}

type stubPublisher struct {
	events  []orders.OrderCreatedEvent
	pubErr  error
	pingErr error
}

func (p *stubPublisher) PublishOrderCreated(_ context.Context, evt orders.OrderCreatedEvent) error {
	if p.pubErr != nil {
		return p.pubErr
	}
	p.events = append(p.events, evt)
	return nil
}

func (p *stubPublisher) Ping(_ context.Context) error {
	return p.pingErr
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestValidateOrderRequest(t *testing.T) {
	cases := []struct {
		name    string
		req     orders.CreateOrderRequest
		wantErr bool
	}{
		{
			name: "valid request",
			req: orders.CreateOrderRequest{
				CustomerEmail: "alice@example.com",
				Items:         []orders.OrderItemRequest{{SKU: "SKU-1", Qty: 2, UnitPriceCents: 1200}},
			},
			wantErr: false,
		},
		{
			name: "invalid email",
			req: orders.CreateOrderRequest{
				CustomerEmail: "not-an-email",
				Items:         []orders.OrderItemRequest{{SKU: "SKU-1", Qty: 1}},
			},
			wantErr: true,
		},
		{
			name: "empty items",
			req: orders.CreateOrderRequest{
				CustomerEmail: "alice@example.com",
				Items:         nil,
			},
			wantErr: true,
		},
		{
			name: "non-positive qty",
			req: orders.CreateOrderRequest{
				CustomerEmail: "alice@example.com",
				Items:         []orders.OrderItemRequest{{SKU: "SKU-1", Qty: 0}},
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := orders.ValidateAndNormalize(&tc.req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestCreateOrderAndEventPublishing(t *testing.T) {
	store := &stubStore{}
	pub := &stubPublisher{}
	h := orders.NewMux(store, pub, discardLogger())

	payload := `{"customerEmail":"buyer@example.com","eventId":"evt-custom-123","items":[{"sku":"SKU-1","qty":2,"unitPriceCents":1200}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/orders", bytes.NewBufferString(payload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OrderID    string `json:"orderId"`
		EventID    string `json:"eventId"`
		TotalCents int64  `json:"totalCents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.EventID != "evt-custom-123" {
		t.Fatalf("expected custom eventId preserved, got %q", resp.EventID)
	}
	if resp.TotalCents != 2400 {
		t.Fatalf("expected totalCents=2400, got %d", resp.TotalCents)
	}
	if len(pub.events) != 1 || pub.events[0].EventType != "orders.created" || pub.events[0].EventVersion != 1 {
		t.Fatalf("unexpected published event: %+v", pub.events)
	}

	// Verify GET /api/orders returns created order.
	listReq := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /api/orders, got %d", listRec.Code)
	}
}

func TestCreateOrderErrorsAndReadiness(t *testing.T) {
	store := &stubStore{}
	pub := &stubPublisher{pubErr: errors.New("nats down")}
	h := orders.NewMux(store, pub, discardLogger())

	payload := `{"customerEmail":"buyer@example.com","items":[{"sku":"SKU-1","qty":1,"unitPriceCents":500}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/orders", bytes.NewBufferString(payload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when publish fails, got %d", rec.Code)
	}

	pub.pingErr = errors.New("nats disconnected")
	rReq := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rRec := httptest.NewRecorder()
	h.ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on /readyz when nats down, got %d", rRec.Code)
	}
}

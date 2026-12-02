package catalog_test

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

	"github.com/ogembo/prod-k8s-eda/services/catalog-api/internal/catalog"
)

type stubStore struct {
	products []catalog.Product
	listErr  error
	pingErr  error
}

func (s *stubStore) ListProducts(_ context.Context) ([]catalog.Product, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.products, nil
}

func (s *stubStore) GetBySKU(_ context.Context, sku string) (catalog.Product, error) {
	if s.listErr != nil {
		return catalog.Product{}, s.listErr
	}
	for _, p := range s.products {
		if p.SKU == sku {
			return p, nil
		}
	}
	return catalog.Product{}, catalog.ErrNotFound
}

func (s *stubStore) Ping(_ context.Context) error {
	return s.pingErr
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestHealthAndReadyEndpoints(t *testing.T) {
	store := &stubStore{}
	h := catalog.NewMux(store, discardLogger())

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /healthz, got %d", rec.Code)
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("expected X-Request-Id header to be populated")
	}

	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for healthy /readyz, got %d", rec.Code)
	}

	store.pingErr = errors.New("db unreachable")
	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when db unreachable, got %d", rec.Code)
	}
}

func TestListAndGetProducts(t *testing.T) {
	store := &stubStore{
		products: []catalog.Product{
			{
				ID:         "11111111-1111-1111-1111-111111111111",
				SKU:        "SKU-1",
				Name:       "Cilium Hoodie",
				PriceCents: 4500,
				Stock:      12,
				CreatedAt:  time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
			},
		},
	}
	h := catalog.NewMux(store, discardLogger())

	for _, path := range []string{"/api/products", "/api/catalog"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Request-Id", "req-test-123")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", path, rec.Code)
		}
		if rec.Header().Get("X-Request-Id") != "req-test-123" {
			t.Fatalf("expected X-Request-Id to echo req-test-123, got %q", rec.Header().Get("X-Request-Id"))
		}
		var body struct {
			Products []catalog.Product `json:"products"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if len(body.Products) != 1 || body.Products[0].SKU != "SKU-1" {
			t.Fatalf("unexpected products payload: %+v", body.Products)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/products/SKU-1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for existing SKU, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/products/MISSING", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing SKU, got %d", rec.Code)
	}

	store.listErr = errors.New("query failed")
	req = httptest.NewRequest(http.MethodGet, "/api/products", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on store error, got %d", rec.Code)
	}
}

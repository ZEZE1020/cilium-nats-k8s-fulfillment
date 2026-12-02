package web_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ogembo/prod-k8s-eda/services/frontend/internal/web"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestFrontendRoutesAndSecurityHeaders(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>prod-k8s-eda</body></html>")},
	}
	h, err := web.NewMux(assets, web.BackendConfig{}, discardLogger())
	if err != nil {
		t.Fatalf("NewMux failed: %v", err)
	}

	for _, tc := range []struct {
		path string
		code int
		want string
	}{
		{"/healthz", http.StatusOK, `"status":"ok"`},
		{"/readyz", http.StatusOK, `"status":"ready"`},
		{"/", http.StatusOK, "prod-k8s-eda"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("GET %s expected %d, got %d", tc.path, tc.code, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s body %q missing %q", tc.path, rec.Body.String(), tc.want)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing X-Content-Type-Options header")
		}
		if rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("missing X-Frame-Options header")
		}
	}
}

func TestReverseProxyForwardsRequestID(t *testing.T) {
	var seenReqID string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReqID = r.Header.Get("X-Request-Id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"products":[]}`))
	}))
	defer backend.Close()

	assets := fstest.MapFS{"index.html": {Data: []byte("ok")}}
	h, err := web.NewMux(assets, web.BackendConfig{CatalogURL: backend.URL}, discardLogger())
	if err != nil {
		t.Fatalf("NewMux failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/products", nil)
	req.Header.Set("X-Request-Id", "req-proxy-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from proxied /api/products, got %d", rec.Code)
	}
	if seenReqID != "req-proxy-1" {
		t.Fatalf("expected X-Request-Id forwarded to backend, got %q", seenReqID)
	}
}

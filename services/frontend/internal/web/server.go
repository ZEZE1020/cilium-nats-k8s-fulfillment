package web

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/ogembo/prod-k8s-eda/services/frontend/internal/httpx"
)

const serviceName = "frontend"

// BackendConfig optionally enables reverse-proxying /api/* when not behind Ingress.
type BackendConfig struct {
	CatalogURL       string
	OrdersURL        string
	NotificationsURL string
}

// NewMux configures the frontend HTTP routes and optional API proxies.
func NewMux(assets fs.FS, cfg BackendConfig, logger *slog.Logger) (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": serviceName,
		})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{
			"status":  "ready",
			"service": serviceName,
		})
	})

	if err := mountProxy(mux, "/api/products", cfg.CatalogURL); err != nil {
		return nil, err
	}
	if err := mountProxy(mux, "/api/catalog", cfg.CatalogURL); err != nil {
		return nil, err
	}
	if err := mountProxy(mux, "/api/orders", cfg.OrdersURL); err != nil {
		return nil, err
	}
	if err := mountProxy(mux, "/api/notifications", cfg.NotificationsURL); err != nil {
		return nil, err
	}

	fileServer := http.FileServerFS(assets)
	mux.Handle("/", fileServer)

	return httpx.WithRequestID(logger, mux), nil
}

// SubStatic returns the embedded static/ subtree.
func SubStatic(embedded embed.FS) (fs.FS, error) {
	return fs.Sub(embedded, "static")
}

func mountProxy(mux *http.ServeMux, pathPrefix, rawTarget string) error {
	rawTarget = strings.TrimSpace(rawTarget)
	if rawTarget == "" {
		return nil
	}
	target, err := url.Parse(rawTarget)
	if err != nil {
		return err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		if reqID := httpx.RequestIDFromContext(req.Context()); reqID != "" {
			req.Header.Set("X-Request-Id", reqID)
		}
	}
	mux.Handle(pathPrefix, proxy)
	mux.Handle(pathPrefix+"/", proxy)
	return nil
}

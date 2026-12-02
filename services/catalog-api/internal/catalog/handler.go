package catalog

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ogembo/prod-k8s-eda/services/catalog-api/internal/httpx"
)

const serviceName = "catalog-api"

// NewMux wires HTTP routes for catalog-api.
func NewMux(store Store, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", httpx.HealthzHandler(serviceName))
	mux.HandleFunc("GET /readyz", httpx.ReadyzHandler(serviceName, store.Ping))
	mux.HandleFunc("GET /api/products", listProductsHandler(store, logger))
	mux.HandleFunc("GET /api/catalog", listProductsHandler(store, logger))
	mux.HandleFunc("GET /api/products/{sku}", getProductHandler(store, logger))
	return httpx.WithRequestID(logger, mux)
}

func listProductsHandler(store Store, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		products, err := store.ListProducts(r.Context())
		if err != nil {
			logger.Error("failed to list products",
				"request_id", httpx.RequestIDFromContext(r.Context()),
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load catalog"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"products": products,
		})
	}
}

func getProductHandler(store Store, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sku := strings.TrimSpace(r.PathValue("sku"))
		if sku == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "sku is required"})
			return
		}
		product, err := store.GetBySKU(r.Context(), sku)
		if errors.Is(err, ErrNotFound) {
			httpx.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "product not found"})
			return
		}
		if err != nil {
			logger.Error("failed to fetch product",
				"request_id", httpx.RequestIDFromContext(r.Context()),
				"sku", sku,
				"error", err.Error(),
			)
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to fetch product"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, product)
	}
}

package catalog

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrNotFound = errors.New("product not found")

// Product represents an item in the product catalog.
type Product struct {
	ID         string    `json:"id"`
	SKU        string    `json:"sku"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"priceCents"`
	Stock      int       `json:"stock"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Store defines persistence operations for catalog-api.
type Store interface {
	ListProducts(ctx context.Context) ([]Product, error)
	GetBySKU(ctx context.Context, sku string) (Product, error)
	Ping(ctx context.Context) error
}

// PostgresStore implements Store against PostgreSQL.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a Postgres-backed catalog store.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) ListProducts(ctx context.Context) ([]Product, error) {
	const q = `
		SELECT id::text, sku, name, price_cents, stock, created_at
		FROM catalog.products
		ORDER BY sku ASC`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := make([]Product, 0)
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock, &p.CreatedAt); err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

func (s *PostgresStore) GetBySKU(ctx context.Context, sku string) (Product, error) {
	const q = `
		SELECT id::text, sku, name, price_cents, stock, created_at
		FROM catalog.products
		WHERE sku = $1`
	var p Product
	err := s.db.QueryRowContext(ctx, q, sku).Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return p, err
}

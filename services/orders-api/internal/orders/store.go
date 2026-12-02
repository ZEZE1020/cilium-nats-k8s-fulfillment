package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Store defines persistence operations for orders-api.
type Store interface {
	CreateOrder(ctx context.Context, req CreateOrderRequest, orderID string) (Order, error)
	ListOrders(ctx context.Context) ([]Order, error)
	Ping(ctx context.Context) error
}

// PostgresStore implements Store against PostgreSQL.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a Postgres-backed orders store.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) CreateOrder(ctx context.Context, req CreateOrderRequest, orderID string) (Order, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	resolvedItems := make([]OrderItem, 0, len(req.Items))
	var totalCents int64

	for _, item := range req.Items {
		unitPrice := item.UnitPriceCents
		if unitPrice == 0 {
			err := tx.QueryRowContext(ctx, `SELECT price_cents FROM catalog.products WHERE sku = $1`, item.SKU).Scan(&unitPrice)
			if errors.Is(err, sql.ErrNoRows) {
				return Order{}, fmt.Errorf("%w: %s", ErrUnknownSKU, item.SKU)
			}
			if err != nil {
				return Order{}, err
			}
		}
		totalCents += unitPrice * int64(item.Qty)
		resolvedItems = append(resolvedItems, OrderItem{
			SKU:            item.SKU,
			Qty:            item.Qty,
			UnitPriceCents: unitPrice,
		})
	}

	var order Order
	order.Items = resolvedItems
	err = tx.QueryRowContext(ctx, `
		INSERT INTO orders.orders (id, customer_email, total_cents, status)
		VALUES ($1::uuid, $2, $3, 'CREATED')
		RETURNING id::text, customer_email, total_cents, status, created_at`,
		orderID, req.CustomerEmail, totalCents,
	).Scan(&order.ID, &order.CustomerEmail, &order.TotalCents, &order.Status, &order.CreatedAt)
	if err != nil {
		return Order{}, err
	}

	for _, item := range resolvedItems {
		itemID, idErr := NewUUIDv4()
		if idErr != nil {
			return Order{}, idErr
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO orders.order_items (id, order_id, sku, qty, unit_price_cents)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
			itemID, orderID, item.SKU, item.Qty, item.UnitPriceCents,
		)
		if err != nil {
			return Order{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *PostgresStore) ListOrders(ctx context.Context) ([]Order, error) {
	const q = `
		SELECT id::text, customer_email, total_cents, status, created_at
		FROM orders.orders
		ORDER BY created_at DESC
		LIMIT 50`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]Order, 0)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.CustomerEmail, &o.TotalCents, &o.Status, &o.CreatedAt); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

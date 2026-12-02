package notifications

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"time"
)

// Notification represents a persisted customer notification derived from an order event.
type Notification struct {
	ID            string    `json:"id"`
	EventID       string    `json:"eventId"`
	OrderID       string    `json:"orderId"`
	CustomerEmail string    `json:"customerEmail"`
	Message       string    `json:"message"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Store defines idempotent persistence operations for notifications-api.
type Store interface {
	SaveIdempotent(ctx context.Context, n Notification) (created bool, err error)
	ListNotifications(ctx context.Context) ([]Notification, error)
	Ping(ctx context.Context) error
}

// PostgresStore implements Store against PostgreSQL.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a Postgres-backed notifications store.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) SaveIdempotent(ctx context.Context, n Notification) (bool, error) {
	const q = `
		INSERT INTO notifications.notifications (id, event_id, order_id, customer_email, message, status)
		VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6)
		ON CONFLICT (event_id) DO NOTHING`
	res, err := s.db.ExecContext(ctx, q, n.ID, n.EventID, n.OrderID, n.CustomerEmail, n.Message, n.Status)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (s *PostgresStore) ListNotifications(ctx context.Context) ([]Notification, error) {
	const q = `
		SELECT id::text, event_id, order_id::text, customer_email, message, status, created_at
		FROM notifications.notifications
		ORDER BY created_at DESC
		LIMIT 50`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.EventID, &n.OrderID, &n.CustomerEmail, &n.Message, &n.Status, &n.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	return items, rows.Err()
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

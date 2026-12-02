package orders

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidOrder = errors.New("invalid order request")
	ErrUnknownSKU   = errors.New("unknown product sku")
)

// OrderItemRequest represents a single line item in an order creation request.
type OrderItemRequest struct {
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceCents int64  `json:"unitPriceCents,omitempty"`
}

// CreateOrderRequest is the JSON payload accepted by POST /api/orders.
type CreateOrderRequest struct {
	CustomerEmail string             `json:"customerEmail"`
	Items         []OrderItemRequest `json:"items"`
	EventID       string             `json:"eventId,omitempty"`
}

// OrderItem represents a persisted order item.
type OrderItem struct {
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceCents int64  `json:"unitPriceCents"`
}

// Order represents a persisted customer order.
type Order struct {
	ID            string      `json:"id"`
	CustomerEmail string      `json:"customerEmail"`
	TotalCents    int64       `json:"totalCents"`
	Status        string      `json:"status"`
	Items         []OrderItem `json:"items,omitempty"`
	CreatedAt     time.Time   `json:"createdAt"`
}

// OrderCreatedEvent matches the versioned orders.created JetStream contract.
type OrderCreatedEvent struct {
	EventID       string      `json:"eventId"`
	EventType     string      `json:"eventType"`
	EventVersion  int         `json:"eventVersion"`
	OccurredAt    time.Time   `json:"occurredAt"`
	Producer      string      `json:"producer"`
	OrderID       string      `json:"orderId"`
	CustomerEmail string      `json:"customerEmail"`
	Items         []OrderItem `json:"items"`
	TotalCents    int64       `json:"totalCents"`
}

// ValidateAndNormalize validates an incoming order request and normalizes whitespace.
func ValidateAndNormalize(req *CreateOrderRequest) error {
	req.CustomerEmail = strings.TrimSpace(req.CustomerEmail)
	req.EventID = strings.TrimSpace(req.EventID)

	atIdx := strings.IndexByte(req.CustomerEmail, '@')
	if atIdx <= 0 || atIdx == len(req.CustomerEmail)-1 {
		return fmt.Errorf("%w: valid customerEmail is required", ErrInvalidOrder)
	}
	domain := req.CustomerEmail[atIdx+1:]
	if !strings.Contains(domain, ".") {
		return fmt.Errorf("%w: valid customerEmail domain is required", ErrInvalidOrder)
	}

	if len(req.Items) == 0 {
		return fmt.Errorf("%w: at least one item is required", ErrInvalidOrder)
	}
	for i := range req.Items {
		req.Items[i].SKU = strings.TrimSpace(req.Items[i].SKU)
		if req.Items[i].SKU == "" {
			return fmt.Errorf("%w: item[%d].sku is required", ErrInvalidOrder, i)
		}
		if req.Items[i].Qty <= 0 {
			return fmt.Errorf("%w: item[%d].qty must be > 0", ErrInvalidOrder, i)
		}
		if req.Items[i].UnitPriceCents < 0 {
			return fmt.Errorf("%w: item[%d].unitPriceCents must be >= 0", ErrInvalidOrder, i)
		}
	}
	return nil
}

// NewUUIDv4 generates a random RFC 4122 UUID v4 string.
func NewUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

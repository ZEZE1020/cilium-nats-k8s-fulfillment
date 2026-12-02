package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	StreamName   = "ORDERS"
	ConsumerName = "notifications-api"
	OrderSubject = "orders.created"
	DLQSubject   = "orders.dlq"
	MaxDeliver   = 5
)

var ErrInvalidEvent = errors.New("invalid order event payload")

// OrderCreatedEvent represents the orders.created event schema.
type OrderCreatedEvent struct {
	EventID       string `json:"eventId"`
	EventType     string `json:"eventType"`
	EventVersion  int    `json:"eventVersion"`
	OrderID       string `json:"orderId"`
	CustomerEmail string `json:"customerEmail"`
	TotalCents    int64  `json:"totalCents"`
}

// Processor handles decoding and idempotent notification persistence.
type Processor struct {
	store  Store
	logger *slog.Logger
}

// NewProcessor creates an event processor backed by store.
func NewProcessor(store Store, logger *slog.Logger) *Processor {
	return &Processor{store: store, logger: logger}
}

// ProcessOrderCreated parses payload and persists a notification idempotently by eventId.
func (p *Processor) ProcessOrderCreated(ctx context.Context, payload []byte) (duplicate bool, err error) {
	var evt OrderCreatedEvent
	if err := json.Unmarshal(payload, &evt); err != nil {
		return false, fmt.Errorf("%w: %v", ErrInvalidEvent, err)
	}
	evt.EventID = strings.TrimSpace(evt.EventID)
	evt.OrderID = strings.TrimSpace(evt.OrderID)
	evt.CustomerEmail = strings.TrimSpace(evt.CustomerEmail)

	if evt.EventID == "" || evt.OrderID == "" || evt.CustomerEmail == "" {
		return false, fmt.Errorf("%w: eventId, orderId, and customerEmail are required", ErrInvalidEvent)
	}

	id, err := newUUIDv4()
	if err != nil {
		return false, err
	}
	msg := fmt.Sprintf("Order %s confirmed for %s ($%.2f)", evt.OrderID, evt.CustomerEmail, float64(evt.TotalCents)/100.0)

	created, err := p.store.SaveIdempotent(ctx, Notification{
		ID:            id,
		EventID:       evt.EventID,
		OrderID:       evt.OrderID,
		CustomerEmail: evt.CustomerEmail,
		Message:       msg,
		Status:        "SENT",
	})
	if err != nil {
		return false, err
	}
	if !created {
		p.logger.Info("duplicate event ignored",
			"event_id", evt.EventID,
			"order_id", evt.OrderID,
		)
		return true, nil
	}

	p.logger.Info("notification created",
		"event_id", evt.EventID,
		"order_id", evt.OrderID,
		"customer_email", evt.CustomerEmail,
	)
	return false, nil
}

// StartConsumer ensures the ORDERS stream and durable consumer exist and processes messages until ctx is canceled.
func StartConsumer(ctx context.Context, nc *nats.Conn, proc *Processor, logger *slog.Logger) (func(), error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("init jetstream: %w", err)
	}

	if _, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       StreamName,
		Subjects:   []string{"orders.*"},
		Retention:  jetstream.LimitsPolicy,
		Storage:    jetstream.FileStorage,
		MaxAge:     24 * time.Hour,
		Duplicates: 2 * time.Minute,
	}); err != nil {
		return nil, fmt.Errorf("ensure ORDERS stream: %w", err)
	}

	cons, err := js.CreateOrUpdateConsumer(ctx, StreamName, jetstream.ConsumerConfig{
		Durable:       ConsumerName,
		FilterSubject: OrderSubject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    MaxDeliver,
		AckWait:       30 * time.Second,
		BackOff: []time.Duration{
			time.Second,
			3 * time.Second,
			10 * time.Second,
			30 * time.Second,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("ensure durable consumer: %w", err)
	}

	cc, err := cons.Consume(func(msg jetstream.Msg) {
		handleCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		_, procErr := proc.ProcessOrderCreated(handleCtx, msg.Data())
		if procErr == nil {
			if ackErr := msg.Ack(); ackErr != nil {
				logger.Error("failed to ack message", "error", ackErr.Error())
			}
			return
		}

		if errors.Is(procErr, ErrInvalidEvent) {
			logger.Error("terminating malformed event and forwarding to DLQ", "error", procErr.Error())
			_, _ = js.Publish(handleCtx, DLQSubject, msg.Data())
			_ = msg.Term()
			return
		}

		meta, metaErr := msg.Metadata()
		if metaErr == nil && int(meta.NumDelivered) >= MaxDeliver {
			logger.Error("max deliveries exhausted, forwarding to DLQ",
				"num_delivered", meta.NumDelivered,
				"error", procErr.Error(),
			)
			_, _ = js.Publish(handleCtx, DLQSubject, msg.Data())
			_ = msg.Ack()
			return
		}

		logger.Warn("transient failure processing event, requesting redelivery", "error", procErr.Error())
		_ = msg.NakWithDelay(2 * time.Second)
	})
	if err != nil {
		return nil, fmt.Errorf("start consume: %w", err)
	}

	return cc.Drain, nil
}

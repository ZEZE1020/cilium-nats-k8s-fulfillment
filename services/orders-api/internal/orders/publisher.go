package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	StreamName   = "ORDERS"
	OrderSubject = "orders.created"
)

// EventPublisher publishes domain events to the event bus.
type EventPublisher interface {
	PublishOrderCreated(ctx context.Context, evt OrderCreatedEvent) error
	Ping(ctx context.Context) error
}

// JetStreamPublisher publishes OrderCreatedEvent to NATS JetStream.
type JetStreamPublisher struct {
	nc *nats.Conn
	js jetstream.JetStream
}

// NewJetStreamPublisher connects to NATS, initializes JetStream, and ensures ORDERS stream exists.
func NewJetStreamPublisher(ctx context.Context, nc *nats.Conn) (*JetStreamPublisher, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("init jetstream: %w", err)
	}
	_, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       StreamName,
		Subjects:   []string{"orders.*"},
		Retention:  jetstream.LimitsPolicy,
		Storage:    jetstream.FileStorage,
		MaxAge:     24 * time.Hour,
		Duplicates: 2 * time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("ensure ORDERS stream: %w", err)
	}
	return &JetStreamPublisher{nc: nc, js: js}, nil
}

func (p *JetStreamPublisher) PublishOrderCreated(ctx context.Context, evt OrderCreatedEvent) error {
	payload, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	_, err = p.js.Publish(ctx, OrderSubject, payload, jetstream.WithMsgID(evt.EventID))
	return err
}

func (p *JetStreamPublisher) Ping(_ context.Context) error {
	if p.nc == nil || !p.nc.IsConnected() {
		return errors.New("nats connection not ready")
	}
	return nil
}

// Package nats wraps the NATS JetStream connection used for durable events.
package nats

import (
	"context"
	"errors"
	"fmt"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/backend/internal/config"
)

type Client struct {
	Conn   *natsgo.Conn
	JS     jetstream.JetStream
	Stream string
}

func New(ctx context.Context, cfg config.NATS, name string) (*Client, error) {
	nc, err := natsgo.Connect(cfg.URL,
		natsgo.Name(name),
		natsgo.MaxReconnects(-1),
		natsgo.ReconnectWait(2*time.Second),
		natsgo.Timeout(5*time.Second),
		natsgo.DrainTimeout(10*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("nats: connect: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("nats: jetstream: %w", err)
	}
	c := &Client{Conn: nc, JS: js, Stream: cfg.StreamName}
	_, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       cfg.StreamName,
		Subjects:   cfg.Subjects,
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.LimitsPolicy,
		MaxAge:     30 * 24 * time.Hour,
		Duplicates: 24 * time.Hour, // Nats-Msg-Id de-duplication window (outbox relay retries)
	})
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("nats: ensure stream %q: %w", cfg.StreamName, err)
	}
	return c, nil
}

// Publish publishes with Nats-Msg-Id = msgID so outbox retries are de-duplicated
// by the server inside the stream's duplicate window.
func (c *Client) Publish(ctx context.Context, subject, msgID string, data []byte) error {
	_, err := c.JS.Publish(ctx, subject, data, jetstream.WithMsgID(msgID))
	if err != nil {
		return fmt.Errorf("nats: publish %s: %w", subject, err)
	}
	return nil
}

// Consume attaches a durable pull consumer and invokes handle for every message.
// handle returning nil acks; an error naks with delay (redelivery up to maxDeliver).
func (c *Client) Consume(ctx context.Context, durable string, filter []string, maxDeliver int, handle func(context.Context, jetstream.Msg) error) (jetstream.ConsumeContext, error) {
	cons, err := c.JS.CreateOrUpdateConsumer(ctx, c.Stream, jetstream.ConsumerConfig{
		Durable:        durable,
		FilterSubjects: filter,
		AckPolicy:      jetstream.AckExplicitPolicy,
		AckWait:        30 * time.Second,
		MaxDeliver:     maxDeliver,
		BackOff:        []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute},
	})
	if err != nil {
		return nil, fmt.Errorf("nats: consumer %s: %w", durable, err)
	}
	cc, err := cons.Consume(func(m jetstream.Msg) {
		if err := handle(ctx, m); err != nil {
			var term *TermError
			if errors.As(err, &term) {
				_ = m.Term()
				return
			}
			_ = m.Nak()
			return
		}
		_ = m.Ack()
	})
	if err != nil {
		return nil, fmt.Errorf("nats: consume %s: %w", durable, err)
	}
	return cc, nil
}

// TermError marks a message as permanently unprocessable (no redelivery).
type TermError struct{ Err error }

func (e *TermError) Error() string { return e.Err.Error() }
func (e *TermError) Unwrap() error { return e.Err }

// Drain flushes in-flight messages and closes the connection.
func (c *Client) Drain() error { return c.Conn.Drain() }

func (c *Client) Healthy() bool { return c.Conn.Status() == natsgo.CONNECTED }

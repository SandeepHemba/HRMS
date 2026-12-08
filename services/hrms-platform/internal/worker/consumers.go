package worker

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/notification"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
)

// Consumer binds one durable JetStream consumer to a notification handler.
type Consumer struct {
	Durable string
	Filter  string
	Handler notification.Handler
}

// Consumers lists the durable consumers. Names and filters are part of the deployed JetStream
// state and must not change.
func Consumers(h Handlers) []Consumer {
	return []Consumer{
		{"notify-company", events.ConsumerFilter, h.Company},
		{"notify-attendance", events.AttendanceFilter, h.Attendance},
		{"notify-leave", events.LeaveFilter, h.Leave},
		{"notify-payroll", events.PayrollFilter, h.Payroll},
		{"notify-auth", events.AuthFilter, h.Auth},
	}
}

// Handlers are the notification handlers, one per event family.
type Handlers struct {
	Company, Attendance, Leave, Payroll, Auth notification.Handler
}

// Adapt converts a transport-free notification handler to a JetStream message handler;
// permanent failures become TermErrors so the message is not redelivered.
func Adapt(h notification.Handler) func(context.Context, jetstream.Msg) error {
	return func(ctx context.Context, m jetstream.Msg) error {
		err := h.Handle(ctx, notification.Message{Subject: m.Subject(), Data: m.Data()})
		var perm *notification.PermanentError
		if errors.As(err, &perm) {
			return &nats.TermError{Err: perm.Err}
		}
		return err
	}
}

// StartConsumers attaches every consumer; the returned stop function halts delivery.
func StartConsumers(ctx context.Context, bus *nats.Client, cs []Consumer) (stop func(), err error) {
	var stops []jetstream.ConsumeContext
	stop = func() {
		for _, s := range stops {
			s.Stop()
		}
	}
	for _, c := range cs {
		cc, e := bus.Consume(ctx, c.Durable, []string{c.Filter}, 8, Adapt(c.Handler))
		if e != nil {
			stop()
			return func() {}, e
		}
		stops = append(stops, cc)
	}
	return stop, nil
}

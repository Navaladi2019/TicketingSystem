// Package mail is the port for outgoing mail (ADR-017 D15) and the bounded
// queue that sends it after the request is answered. The one adapter is
// internal/mail/smtp. A message still queued when the process stops is lost:
// an emailed code lives ten minutes and its reader asks again.
package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Defaults of QueueOptions.
const (
	DefaultSize        = 1000
	DefaultWorkers     = 4
	DefaultSendTimeout = 20 * time.Second
	DefaultAlertPerDay = 20000
)

// MessagesMetric counts mails by result: sent, failed or dropped.
const MessagesMetric = "nava.mail.messages"

// Message is one plain-text mail to one address.
type Message struct {
	TenantID          uuid.UUID
	To, Subject, Body string
	// ID is the Message-ID without the sender's domain, and Date the Date
	// header. With both set, every try is the same mail. Empty: a random ID and
	// the time of sending.
	ID   string
	Date time.Time
}

// Outcome is what is known about a message after one try.
type Outcome string

// The outcomes. Only OutcomeRetry may be tried again: after OutcomeUnknown the
// relay may have the message.
const (
	OutcomeAccepted Outcome = "accepted" // the relay took it
	OutcomeRetry    Outcome = "retry"    // not sent; a later try may work
	OutcomeRefused  Outcome = "refused"  // not sent, and the relay said never
	OutcomeUnknown  Outcome = "unknown"  // ended, with no clear answer
)

// Sender hands one message to the relay. Its error must not hold the address,
// the text, or anything the relay said: it is logged.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// QueueOptions configures a Queue. Log and Meter are required; a zero number
// takes its default, and Now may be nil (time.Now).
type QueueOptions struct {
	Size        int
	Workers     int
	SendTimeout time.Duration
	// AlertPerDay is how many mails this process sends in a UTC day before it
	// warns, once. It is not a limit.
	AlertPerDay int
	Log         *slog.Logger
	Meter       metric.MeterProvider
	Now         func() time.Time
}

// Queue sends messages in the background.
type Queue struct {
	s        Sender
	o        QueueOptions
	ch       chan Message
	messages metric.Int64Counter

	mu    sync.Mutex
	day   string
	count int
}

// NewQueue returns a Queue. Nothing is sent before Run.
func NewQueue(s Sender, o QueueOptions) (*Queue, error) {
	if s == nil || o.Log == nil || o.Meter == nil {
		return nil, errors.New("mail: a sender, a logger and a meter provider are required")
	}
	if o.Size <= 0 {
		o.Size = DefaultSize
	}
	if o.Workers <= 0 {
		o.Workers = DefaultWorkers
	}
	if o.SendTimeout <= 0 {
		o.SendTimeout = DefaultSendTimeout
	}
	if o.AlertPerDay <= 0 {
		o.AlertPerDay = DefaultAlertPerDay
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	c, err := o.Meter.Meter("github.com/Navaladi2019/TicketingSystem/internal/mail").Int64Counter(MessagesMetric,
		metric.WithDescription("Mails by result: sent, failed at the relay, or dropped because the queue was full. No tenant label."),
		metric.WithUnit("{message}"))
	if err != nil {
		return nil, fmt.Errorf("mail: %s: %w", MessagesMetric, err)
	}
	q := &Queue{s: s, o: o, ch: make(chan Message, o.Size), messages: c}
	for _, result := range []string{"sent", "failed", "dropped"} {
		q.add(context.Background(), result, 0)
	}
	return q, nil
}

func (q *Queue) add(ctx context.Context, result string, n int64) {
	q.messages.Add(ctx, n, metric.WithAttributes(attribute.String("result", result)))
}

// Enqueue takes m and never waits. False means the queue was full and m is
// dropped.
func (q *Queue) Enqueue(ctx context.Context, m Message) bool {
	select {
	case q.ch <- m:
		return true
	default:
		q.add(ctx, "dropped", 1)
		q.o.Log.ErrorContext(ctx, "mail dropped: the queue is full", slog.String("tenant_id", m.TenantID.String()))
		return false
	}
}

// Run sends until ctx ends, and drops what is left.
func (q *Queue) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range q.o.Workers {
		wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case m := <-q.ch:
					q.send(ctx, m)
				}
			}
		})
	}
	wg.Wait()
}

func (q *Queue) send(ctx context.Context, m Message) {
	q.countDay(ctx)
	sendCtx, cancel := context.WithTimeout(ctx, q.o.SendTimeout)
	defer cancel()
	if err := q.s.Send(sendCtx, m); err != nil {
		q.add(ctx, "failed", 1)
		q.o.Log.ErrorContext(ctx, "mail not sent", slog.String("tenant_id", m.TenantID.String()), slog.Any("err", err))
		return
	}
	q.add(ctx, "sent", 1)
}

func (q *Queue) countDay(ctx context.Context) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if day := q.o.Now().UTC().Format(time.DateOnly); day != q.day {
		q.day, q.count = day, 0
	}
	q.count++
	if q.count == q.o.AlertPerDay+1 {
		q.o.Log.WarnContext(ctx, "more mails today than the alert level", slog.Int("alert_per_day", q.o.AlertPerDay))
	}
}

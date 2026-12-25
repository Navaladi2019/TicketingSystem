package mail_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
)

type sender struct {
	mu   sync.Mutex
	sent []mail.Message
	err  error
	hold chan struct{}
}

func (s *sender) Send(ctx context.Context, m mail.Message) error {
	if s.hold != nil {
		select {
		case <-s.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	return s.err
}

func (s *sender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

func queue(t *testing.T, s mail.Sender, log *bytes.Buffer, o mail.QueueOptions) *mail.Queue {
	t.Helper()
	o.Log, o.Meter = slog.New(slog.NewJSONHandler(log, nil)), noop.NewMeterProvider()
	q, err := mail.NewQueue(s, o)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func message() mail.Message {
	return mail.Message{TenantID: uuid.New(), To: "ana@acme.example", Subject: "Your code", Body: "7KQ4M2XR"}
}

func TestQueueSends(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		s, m := &sender{}, message()
		q := queue(t, s, &log, mail.QueueOptions{})
		ctx, cancel := context.WithCancel(t.Context())
		go q.Run(ctx)
		if !q.Enqueue(ctx, m) {
			t.Fatal("refused")
		}
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(s.sent) != 1 || s.sent[0] != m || log.Len() != 0 {
			t.Errorf("sent %+v, log %s", s.sent, log.String())
		}
	})
}

// A failed or dropped mail is logged with its tenant, never its address or code.
func TestQueueLogsAFailureWithoutTheAddress(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		s, m := &sender{err: errors.New("smtp: connect")}, message()
		q := queue(t, s, &log, mail.QueueOptions{})
		ctx, cancel := context.WithCancel(t.Context())
		go q.Run(ctx)
		q.Enqueue(ctx, m)
		synctest.Wait()
		cancel()
		synctest.Wait()
		out := log.String()
		if !strings.Contains(out, `"level":"ERROR"`) || !strings.Contains(out, m.TenantID.String()) || !strings.Contains(out, "smtp: connect") {
			t.Errorf("log = %s, want an error with the tenant and the cause", out)
		}
		if strings.Contains(out, "ana") || strings.Contains(out, m.Body) {
			t.Errorf("log holds the address or the code: %s", out)
		}
	})
}

// A slow relay never blocks a request: past its size the queue drops.
func TestQueueIsBounded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		s := &sender{hold: make(chan struct{})}
		q := queue(t, s, &log, mail.QueueOptions{Size: 2, Workers: 1})
		ctx, cancel := context.WithCancel(t.Context())
		go q.Run(ctx)
		q.Enqueue(ctx, message())
		synctest.Wait() // the worker holds the first
		for range 2 {
			if !q.Enqueue(ctx, message()) {
				t.Error("refused with room left")
			}
		}
		if q.Enqueue(ctx, message()) {
			t.Error("took a mail past its size")
		}
		if out := log.String(); !strings.Contains(out, `"level":"ERROR"`) || strings.Contains(out, "ana") {
			t.Errorf("log = %s, want an error without the address", out)
		}
		cancel()
		synctest.Wait()
	})
}

func TestQueueGivesUpOnASlowRelay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		q := queue(t, &sender{hold: make(chan struct{})}, &log, mail.QueueOptions{Workers: 1, SendTimeout: 5 * time.Second})
		ctx, cancel := context.WithCancel(t.Context())
		go q.Run(ctx)
		q.Enqueue(ctx, message())
		time.Sleep(6 * time.Second) // synthetic time
		synctest.Wait()
		cancel()
		synctest.Wait()
		if !strings.Contains(log.String(), "deadline") {
			t.Errorf("log = %q, want the deadline", log.String())
		}
	})
}

// Past the alert the queue still sends, and warns once a day.
func TestQueueWarnsPastTheDailyAlert(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		s := &sender{}
		q := queue(t, s, &log, mail.QueueOptions{AlertPerDay: 3})
		ctx, cancel := context.WithCancel(t.Context())
		go q.Run(ctx)
		send := func(n int) {
			for range n {
				q.Enqueue(ctx, message())
				synctest.Wait()
			}
		}
		warnings := func() int { return strings.Count(log.String(), `"level":"WARN"`) }
		send(3)
		if warnings() != 0 {
			t.Errorf("warned at the limit: %s", log.String())
		}
		send(3)
		if warnings() != 1 || s.count() != 6 {
			t.Errorf("%d warnings and %d sent, want 1 and 6", warnings(), s.count())
		}
		time.Sleep(24 * time.Hour) // synthetic time
		send(4)
		if warnings() != 2 {
			t.Errorf("%d warnings on the second day, want 2 in all", warnings())
		}
		cancel()
		synctest.Wait()
	})
}

func TestNewQueueRefusesAMissingPart(t *testing.T) {
	t.Parallel()
	log, meter := slog.New(slog.DiscardHandler), noop.NewMeterProvider()
	for name, c := range map[string]struct {
		s mail.Sender
		o mail.QueueOptions
	}{
		"no sender": {nil, mail.QueueOptions{Log: log, Meter: meter}},
		"no logger": {&sender{}, mail.QueueOptions{Meter: meter}},
		"no meter":  {&sender{}, mail.QueueOptions{Log: log}},
	} {
		if q, err := mail.NewQueue(c.s, c.o); err == nil || q != nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

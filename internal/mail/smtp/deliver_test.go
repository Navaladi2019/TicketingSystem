package smtp_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/mail/smtp"
)

// piped returns a Sender whose every connection is a new scripted relay in
// memory, for a synctest bubble.
func piped(t *testing.T, tls string, refuse map[string]string) (s *smtp.Sender, data, lines chan string) {
	t.Helper()
	s = sender(t, "127.0.0.1:25", tls)
	data, lines = make(chan string, 8), make(chan string, 64)
	smtp.SetDial(s, func(context.Context) (net.Conn, error) {
		client, server := net.Pipe()
		go serve(server, refuse, data, lines)
		return client, nil
	})
	return s, data, lines
}

func drain(c chan string) []string {
	var all []string
	for {
		select {
		case s := <-c:
			all = append(all, s)
		default:
			return all
		}
	}
}

func notice() mail.Message {
	return mail.Message{To: "ana@acme.example", Subject: "Update", Body: "text", ID: "0199-a", Date: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
}

// Every way one try can end, and what the caller may do next.
func TestDeliverOutcome(t *testing.T) {
	t.Parallel()
	const (
		before = time.Minute      // the limit up to beforeCommit
		reply  = 10 * time.Minute // the limit of the last reply
	)
	offer := "250-relay.example\r\n250 STARTTLS"
	for name, c := range map[string]struct {
		tls    string
		login  bool
		refuse map[string]string
		want   mail.Outcome
		took   time.Duration
		asked  bool // beforeCommit was called
	}{
		"greeting 4xx":         {refuse: map[string]string{greeted: "421 busy"}, want: mail.OutcomeRetry},
		"greeting 5xx":         {refuse: map[string]string{greeted: "554 go away"}, want: mail.OutcomeRetry},
		"greeting silent":      {refuse: map[string]string{greeted: silent}, want: mail.OutcomeRetry, took: before},
		"hello 5xx":            {refuse: map[string]string{"EHLO": "550 no", "HELO": "550 no"}, want: mail.OutcomeRetry},
		"starttls not offered": {tls: smtp.TLSStartTLS, want: mail.OutcomeRetry},
		"starttls 5xx":         {tls: smtp.TLSStartTLS, refuse: map[string]string{"EHLO": offer, "STARTTLS": "554 no"}, want: mail.OutcomeRetry},
		"starttls handshake":   {tls: smtp.TLSStartTLS, refuse: map[string]string{"EHLO": offer, "STARTTLS": "220 go\r\nno TLS here"}, want: mail.OutcomeRetry},
		"login 4xx":            {login: true, refuse: map[string]string{"AUTH": "454 later"}, want: mail.OutcomeRetry},
		"login 5xx":            {login: true, refuse: map[string]string{"AUTH": "535 wrong password"}, want: mail.OutcomeRetry},
		"sender 4xx":           {refuse: map[string]string{"MAIL": "451 later"}, want: mail.OutcomeRetry},
		"sender 5xx":           {refuse: map[string]string{"MAIL": "553 no"}, want: mail.OutcomeRefused},
		"sender silent":        {refuse: map[string]string{"MAIL": silent}, want: mail.OutcomeRetry, took: before},
		"address 4xx":          {refuse: map[string]string{"RCPT": "450 later"}, want: mail.OutcomeRetry},
		"address 5xx":          {refuse: map[string]string{"RCPT": "550 no such user"}, want: mail.OutcomeRefused},
		"address dropped":      {refuse: map[string]string{"RCPT": drop}, want: mail.OutcomeRetry},
		"data 4xx":             {refuse: map[string]string{"DATA": "451 later"}, want: mail.OutcomeRetry},
		"data 5xx":             {refuse: map[string]string{"DATA": "554 no"}, want: mail.OutcomeRefused},
		"text dropped":         {refuse: map[string]string{inBody: drop}, want: mail.OutcomeRetry},
		"end 2xx":              {want: mail.OutcomeAccepted, asked: true},
		"end other 2xx":        {refuse: map[string]string{".": "252 taken"}, want: mail.OutcomeAccepted, asked: true},
		"end 3xx":              {refuse: map[string]string{".": "354 what"}, want: mail.OutcomeUnknown, asked: true},
		"end 4xx":              {refuse: map[string]string{".": "451 later"}, want: mail.OutcomeRetry, asked: true},
		"end 5xx":              {refuse: map[string]string{".": "554 spam"}, want: mail.OutcomeRefused, asked: true},
		"end no reply code":    {refuse: map[string]string{".": "what"}, want: mail.OutcomeUnknown, asked: true},
		"end silent":           {refuse: map[string]string{".": silent}, want: mail.OutcomeUnknown, took: reply, asked: true},
		"end dropped":          {refuse: map[string]string{".": drop}, want: mail.OutcomeUnknown, asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				if c.tls == "" {
					c.tls = smtp.TLSNone
				}
				s, _, lines := piped(t, c.tls, c.refuse)
				if c.login {
					smtp.SetLogin(s, "u", "secret-p")
				}
				asked, start := false, time.Now()
				got, err := s.Deliver(t.Context(), notice(), func(context.Context) error { asked = true; return nil })
				if got != c.want || (err == nil) != (c.want == mail.OutcomeAccepted) {
					t.Errorf("got %q, %v, want %q", got, err, c.want)
				}
				if err != nil && (strings.Contains(err.Error(), "ana") || strings.Contains(err.Error(), "secret-p")) {
					t.Errorf("err = %v holds the address or the password", err)
				}
				if took := time.Since(start); took != c.took {
					t.Errorf("took %v, want %v", took, c.took)
				}
				synctest.Wait()
				if end := slices.Contains(drain(lines), ended); asked != c.asked || end != c.asked {
					t.Errorf("beforeCommit called %v, message ended %v, want both %v", asked, end, c.asked)
				}
			})
		})
	}
}

func TestDeliverCannotConnect(t *testing.T) {
	t.Parallel()
	got, err := sender(t, "127.0.0.1:1", smtp.TLSNone).Deliver(t.Context(), notice(), nil)
	if got != mail.OutcomeRetry || err == nil {
		t.Errorf("refused: got %q, %v, want a retry", got, err)
	}
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := piped(t, smtp.TLSNone, nil)
		smtp.SetDial(s, func(ctx context.Context) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() })
		start := time.Now()
		if got, err := s.Deliver(t.Context(), notice(), nil); got != mail.OutcomeRetry || err == nil || time.Since(start) != time.Minute {
			t.Errorf("no answer: got %q, %v after %v, want a retry after a minute", got, err, time.Since(start))
		}
	})
}

// The caller may refuse at the last moment. The relay then has the text but
// never its end, so it must drop the message.
func TestDeliverBeforeCommitFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, data, lines := piped(t, smtp.TLSNone, nil)
		got, err := s.Deliver(t.Context(), notice(), func(context.Context) error { return errors.New("no lease for ana@acme.example") })
		if got != mail.OutcomeRetry || err == nil || strings.Contains(err.Error(), "ana") {
			t.Errorf("got %q, %v, want a retry without the address", got, err)
		}
		synctest.Wait()
		if all := drain(lines); slices.Contains(all, ended) || !slices.Contains(all, cutOff) || slices.Contains(all, "QUIT") || len(data) != 0 {
			t.Errorf("the relay saw %q, want the connection cut inside the message", all)
		}
	})
}

// A relay that answers after nine minutes has still taken the mail, however
// long the steps before took. One that never answers QUIT holds nobody up.
func TestDeliverWaitsForASlowRelay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := sender(t, "127.0.0.1:25", smtp.TLSNone)
		data, lines := make(chan string, 1), make(chan string, 32)
		smtp.SetDial(s, func(context.Context) (net.Conn, error) {
			client, server := net.Pipe()
			go serve(slowEnd{server}, map[string]string{"QUIT": silent}, data, lines)
			return client, nil
		})
		start := time.Now()
		got, err := s.Deliver(t.Context(), notice(), func(context.Context) error { time.Sleep(50 * time.Second); return nil })
		if got != mail.OutcomeAccepted || err != nil {
			t.Errorf("got %q, %v, want accepted", got, err)
		}
		if took := time.Since(start); took < 9*time.Minute || took > 10*time.Minute {
			t.Errorf("took %v, want the nine minutes and little more", took)
		}
	})
}

// slowEnd is a relay's connection that takes nine minutes to say "taken".
type slowEnd struct {
	net.Conn
}

func (c slowEnd) Write(b []byte) (int, error) {
	if bytes.HasPrefix(b, []byte("250 taken")) {
		time.Sleep(9 * time.Minute)
	}
	return c.Conn.Write(b)
}

// The caller's own deadline or cancellation wins over the limits of Deliver.
func TestDeliverContextEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		at   string
		want mail.Outcome
	}{
		"before the end": {"RCPT", mail.OutcomeRetry},
		"after the end":  {".", mail.OutcomeUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, _, _ := piped(t, smtp.TLSNone, map[string]string{c.at: silent})
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				start := time.Now()
				got, err := s.Deliver(ctx, notice(), nil)
				if got != c.want || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 20*time.Second {
					t.Errorf("deadline: got %q, %v after %v, want %q after 20s", got, err, time.Since(start), c.want)
				}
				ctx, cancel = context.WithCancel(t.Context())
				time.AfterFunc(time.Second, cancel)
				if got, err := s.Deliver(ctx, notice(), nil); got != c.want || !errors.Is(err, context.Canceled) {
					t.Errorf("cancelled: got %q, %v, want %q", got, err, c.want)
				}
			})
		})
	}
}

// Two tries of one message are the same mail, byte for byte.
func TestDeliverMessageID(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, data, _ := piped(t, smtp.TLSNone, nil)
		deliver := func(m mail.Message) string {
			t.Helper()
			if got, err := s.Deliver(t.Context(), m, nil); got != mail.OutcomeAccepted || err != nil {
				t.Fatalf("got %q, %v", got, err)
			}
			return <-data
		}
		first := deliver(notice())
		time.Sleep(time.Hour) // synthetic time
		if again := deliver(notice()); again != first {
			t.Errorf("the second try differs:\n%s\n%s", first, again)
		}
		for _, h := range []string{"Message-ID: <0199-a@portal.example>\r\n", "Date: Sat, 26 Dec 2026 10:00:00 +0000\r\n"} {
			if !strings.Contains(first, h) {
				t.Errorf("no %q in\n%s", h, first)
			}
		}
		other := notice()
		other.ID = "0199-b\r\nBcc: x@evil.example"
		if got := deliver(other); strings.Contains(got, "\r\nBcc:") || !strings.Contains(got, "Message-ID: <0199-b") {
			t.Errorf("another ID gave\n%s", got)
		}
		random := func() string {
			m := notice()
			m.ID = ""
			_, id, _ := strings.Cut(deliver(m), "Message-ID: ")
			id, _, _ = strings.Cut(id, "\r\n")
			return id
		}
		if a, b := random(), random(); a == b || strings.HasPrefix(a, "<@") {
			t.Errorf("without an ID: %s and %s, want two random ones", a, b)
		}
	})
}

// Sign-in codes go through mail.Queue: 20 seconds a mail, counted and logged.
func TestQueueSendsThroughTheRelay(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		refuse map[string]string
		result string
		took   time.Duration
		log    string
	}{
		"taken":   {nil, "sent", 0, ""},
		"refused": {map[string]string{"RCPT": "550 <ana@acme.example> no"}, "failed", 0, "rcpt to: the relay answered 550"},
		"slow":    {map[string]string{".": silent}, "failed", mail.DefaultSendTimeout, "deadline"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var log bytes.Buffer
				reader := sdkmetric.NewManualReader()
				s, _, lines := piped(t, smtp.TLSNone, c.refuse)
				q, err := mail.NewQueue(s, mail.QueueOptions{Log: slog.New(slog.NewJSONHandler(&log, nil)), Meter: sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))})
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				go q.Run(ctx)
				q.Enqueue(ctx, mail.Message{To: "ana@acme.example", Subject: "Your code", Body: "7KQ4M2XR"})
				if c.took > 0 {
					time.Sleep(c.took - time.Second)
					synctest.Wait()
					if counted(t, reader, c.result) != 0 { // not the log: the queue writes to it later, unsynchronised
						t.Error("gave up early")
					}
					time.Sleep(time.Second)
				}
				synctest.Wait()
				if n := counted(t, reader, c.result); n != 1 {
					t.Errorf("%s = %d, want 1", c.result, n)
				}
				if out := log.String(); !strings.Contains(out, c.log) || (c.log == "") != (out == "") || strings.Contains(out, "ana") {
					t.Errorf("log = %q, want %q and no address", out, c.log)
				}
				if n := strings.Count(strings.Join(drain(lines), "\n"), "MAIL"); n != 1 {
					t.Errorf("%d tries, want 1", n)
				}
				cancel()
				synctest.Wait()
			})
		})
	}
}

func counted(t *testing.T, r *sdkmetric.ManualReader, result string) int64 {
	t.Helper()
	var all metricdata.ResourceMetrics
	if err := r.Collect(t.Context(), &all); err != nil {
		t.Fatal(err)
	}
	for _, scope := range all.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != mail.MessagesMetric || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				if v, _ := p.Attributes.Value(attribute.Key("result")); v.AsString() == result {
					return p.Value
				}
			}
		}
	}
	return 0
}

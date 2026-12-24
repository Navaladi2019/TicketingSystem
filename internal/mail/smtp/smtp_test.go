package smtp_test

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/mail/smtp"
)

// relay is a scripted SMTP server for one connection. refuse maps a command to
// the reply it gets instead of success. It sends what it was told on lines and
// the message on data.
func relay(t *testing.T, refuse map[string]string) (addr string, data chan string, lines chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a test listener
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	data, lines = make(chan string, 1), make(chan string, 32)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
		say("220 relay.example")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			lines <- line
			verb, _, _ := strings.Cut(line, " ")
			verb, _, _ = strings.Cut(verb, ":")
			if reply, ok := refuse[verb]; ok {
				say(reply)
				continue
			}
			switch verb {
			case "EHLO":
				say("250 relay.example")
			case "DATA":
				say("354 go on")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					b.WriteString(strings.TrimPrefix(l, ".")) // undo dot-stuffing
				}
				data <- b.String()
				say("250 taken")
			case "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return l.Addr().String(), data, lines
}

func sender(t *testing.T, addr, tls string) *smtp.Sender {
	t.Helper()
	s, err := smtp.New(smtp.Config{Addr: addr, TLS: tls, From: "Support <no-reply@portal.example>"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSendWritesTheMessage(t *testing.T) {
	t.Parallel()
	addr, data, _ := relay(t, nil)
	m := mail.Message{TenantID: uuid.New(), To: "ana@acme.example", Subject: "B\u00fccher\r\nBcc: x@evil.example", Body: "Code: 7KQ4M2XR\nB\u00fccher\n.\nend\n"}
	if err := sender(t, addr, smtp.TLSNone).Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	var raw string
	select {
	case raw = <-data:
	default:
		t.Fatal("the relay got no message")
	}
	msg, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Error("the subject added a header")
	}
	if got, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject")); got != "B\u00fccher Bcc: x@evil.example" {
		t.Errorf("subject = %q", got)
	}
	if got := msg.Header.Get("To"); got != "<ana@acme.example>" {
		t.Errorf("to = %q", got)
	}
	if msg.Header.Get("Date") == "" || msg.Header.Get("Message-Id") == "" || msg.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Errorf("headers = %v", msg.Header)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || strings.ReplaceAll(string(body), "\r\n", "\n") != m.Body {
		t.Errorf("body = %q, %v, want %q", body, err, m.Body)
	}
}

// A relay often repeats the address in its refusal. The error is logged, so it
// holds the stage and the code only.
func TestSendErrorHoldsNoAddressOrRelayText(t *testing.T) {
	t.Parallel()
	addr, _, _ := relay(t, map[string]string{"RCPT": "550 <ana@acme.example> no such user"})
	err := sender(t, addr, smtp.TLSNone).Send(t.Context(), mail.Message{To: "ana@acme.example", Subject: "s", Body: "7KQ4M2XR"})
	if err == nil || !strings.Contains(err.Error(), "550") || strings.Contains(err.Error(), "ana") || strings.Contains(err.Error(), "no such user") {
		t.Errorf("err = %v, want the stage and 550 only", err)
	}
}

// With the default mode nothing is said to a relay that offers no TLS.
func TestSendRefusesARelayWithoutTLS(t *testing.T) {
	t.Parallel()
	addr, _, lines := relay(t, nil)
	if err := sender(t, addr, "").Send(t.Context(), mail.Message{To: "ana@acme.example", Subject: "s", Body: "b"}); err == nil {
		t.Error("sent in clear text")
	}
	for {
		select {
		case l := <-lines:
			if strings.HasPrefix(l, "MAIL") || strings.HasPrefix(l, "RCPT") || strings.HasPrefix(l, "AUTH") {
				t.Errorf("said %q in clear text", l)
			}
		default:
			return
		}
	}
}

func TestSendUnreachableAndSlow(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a test listener
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }() // accepts nothing, so no greeting ever comes
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := sender(t, l.Addr().String(), smtp.TLSNone).Send(ctx, mail.Message{To: "ana@acme.example"}); err == nil {
		t.Error("no error from a relay that never answers")
	}
	if err := sender(t, "127.0.0.1:1", smtp.TLSNone).Send(t.Context(), mail.Message{To: "ana@acme.example"}); err == nil || strings.Contains(err.Error(), "ana") {
		t.Errorf("err = %v, want one without the address", err)
	}
}

func TestNewRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]smtp.Config{
		"no address":              {From: "a@b.example"},
		"no sender":               {Addr: "relay.example:587"},
		"bad sender":              {Addr: "relay.example:587", From: "nobody"},
		"bad mode":                {Addr: "relay.example:587", From: "a@b.example", TLS: "maybe"},
		"password in clear text":  {Addr: "relay.example:587", From: "a@b.example", TLS: smtp.TLSNone, Username: "u", Password: "secret-p"},
		"user without a password": {Addr: "relay.example:587", From: "a@b.example", Username: "u"},
	} {
		if _, err := smtp.New(c); err == nil || strings.Contains(err.Error(), "secret-p") {
			t.Errorf("%s: err = %v, want one without the password", name, err)
		}
	}
}

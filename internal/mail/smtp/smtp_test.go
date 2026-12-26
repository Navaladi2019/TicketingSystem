package smtp_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/mail/smtp"
)

// Replies of a scripted relay that are no reply: it says nothing more, or
// closes the connection.
const (
	silent = "silent"
	drop   = "drop"
)

// What the relay puts on lines when a message ends, and when the connection
// ends inside one.
const (
	ended   = "<message ended>"
	cutOff  = "<connection ended inside the message>"
	inBody  = "body" // the refuse key for the message text
	greeted = "greeting"
)

// relay is a scripted SMTP server for one connection. refuse maps a command to
// the reply it gets instead of success, "." being the end of the message. It sends what it was told on lines and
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
		serve(c, refuse, data, lines)
	}()
	return l.Addr().String(), data, lines
}

// serve is relay's side of one connection.
func serve(c net.Conn, refuse map[string]string, data, lines chan string) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	// say answers a step, and is false when the connection is over.
	say := func(step, reply string) bool {
		if instead, ok := refuse[step]; ok {
			reply = instead
		}
		switch reply {
		case silent:
			_, _ = io.Copy(io.Discard, r)
			return false
		case drop:
			return false
		}
		_, err := io.WriteString(c, reply+"\r\n")
		return err == nil
	}
	if !say(greeted, "220 relay.example") {
		return
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		lines <- line
		verb, _, _ := strings.Cut(line, " ")
		verb, _, _ = strings.Cut(verb, ":")
		if _, ok := refuse[verb]; ok || verb != "DATA" {
			reply := "250 ok"
			if verb == "QUIT" {
				reply = "221 bye"
			}
			if !say(verb, reply) || verb == "QUIT" {
				return
			}
			continue
		}
		if !say(verb, "354 go on") {
			return
		}
		if _, ok := refuse[inBody]; ok {
			say(inBody, "")
			return
		}
		var b strings.Builder
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				lines <- cutOff
				return
			}
			if l == ".\r\n" {
				break
			}
			b.WriteString(strings.TrimPrefix(l, ".")) // undo dot-stuffing
		}
		lines <- ended
		if _, ok := refuse["."]; !ok {
			data <- b.String()
		}
		if !say(".", "250 taken") {
			return
		}
	}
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

// Each step the relay can refuse ends the sending with that step and the code.
func TestSendReportsTheRefusedStep(t *testing.T) {
	t.Parallel()
	offer := "250-relay.example\r\n250 STARTTLS"
	for name, c := range map[string]struct {
		tls    string
		refuse map[string]string
		want   string
	}{
		"greeting reply": {smtp.TLSNone, map[string]string{"EHLO": "421 busy", "HELO": "421 busy"}, "421"},
		"starttls":       {smtp.TLSStartTLS, map[string]string{"EHLO": offer, "STARTTLS": "454 no ana@acme.example"}, "starttls: the relay answered 454"},
		"sender":         {smtp.TLSNone, map[string]string{"MAIL": "553 no"}, "mail from: the relay answered 553"},
		"data":           {smtp.TLSNone, map[string]string{"DATA": "451 no"}, "data: the relay answered 451"},
		"message":        {smtp.TLSNone, map[string]string{".": "554 spam from ana@acme.example"}, "data: the relay answered 554"},
	} {
		addr, data, _ := relay(t, c.refuse)
		err := sender(t, addr, c.tls).Send(t.Context(), mail.Message{To: "ana@acme.example", Subject: "s", Body: "b"})
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "ana") {
			t.Errorf("%s: err = %v, want %q and no address", name, err, c.want)
		}
		if len(data) != 0 {
			t.Errorf("%s: the relay took the message", name)
		}
	}
}

// Nothing is sent to a relay whose certificate nobody vouches for, or to one
// that speaks no TLS where TLS comes first.
func TestSendChecksTheRelaysCertificate(t *testing.T) {
	t.Parallel()
	s := httptest.NewUnstartedServer(http.NotFoundHandler())
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // an HTTPS server sends no greeting
	defer cancel()
	err := sender(t, s.Listener.Addr().String(), smtp.TLSImplicit).Send(ctx, mail.Message{To: "ana@acme.example"})
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); !ok {
		t.Errorf("err = %v, want the certificate refused", err)
	}
	addr, _, lines := relay(t, nil)
	if err := sender(t, addr, smtp.TLSImplicit).Send(t.Context(), mail.Message{To: "ana@acme.example"}); err == nil || strings.Contains(err.Error(), "ana") {
		t.Errorf("err = %v, want a refusal without the address", err)
	}
	for len(lines) > 0 {
		if l := <-lines; strings.HasPrefix(l, "MAIL") {
			t.Errorf("said %q in clear text", l)
		}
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

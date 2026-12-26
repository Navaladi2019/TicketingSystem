// Package smtp sends mail through one SMTP relay. It is the only adapter of
// internal/mail.
package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
)

// TLS modes. The default is TLSStartTLS: a relay that does not offer it is
// refused, never spoken to in clear text.
const (
	TLSStartTLS = "starttls"
	TLSImplicit = "tls"
	TLSNone     = "none"
)

// Config is the relay. Username and Password are both set or both empty.
type Config struct {
	Addr               string // host:port
	Username, Password string
	TLS                string
	From               string // an address, with or without a name
}

// Sender sends each message on its own connection.
type Sender struct {
	cfg  Config
	host string
	from *netmail.Address
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// New checks cfg. It does not connect.
func New(cfg Config) (*Sender, error) {
	if cfg.TLS == "" {
		cfg.TLS = TLSStartTLS
	}
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil || host == "" {
		return nil, errors.New("smtp: the relay must be host:port")
	}
	from, err := netmail.ParseAddress(cfg.From)
	if err != nil {
		return nil, errors.New("smtp: the sender is not a mail address")
	}
	switch cfg.TLS {
	case TLSStartTLS, TLSImplicit, TLSNone:
	default:
		return nil, errors.New("smtp: want starttls, tls or none")
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errors.New("smtp: a username needs a password, and the other way round")
	}
	if cfg.Username != "" && cfg.TLS == TLSNone {
		return nil, errors.New("smtp: a password is never sent without TLS")
	}
	return &Sender{cfg: cfg, host: host, from: from, dial: new(net.Dialer).DialContext}, nil
}

// Send implements mail.Sender. Its error names the step and the relay's reply
// code, never the reply: relays repeat the address in it.
func (s *Sender) Send(ctx context.Context, m mail.Message) error {
	conn, err := s.dial(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return safe(ctx, "connect", err)
	}
	// The SMTP client knows no context: closing the connection ends any step.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	defer func() { _ = conn.Close() }()

	tlsConfig := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	if s.cfg.TLS == TLSImplicit {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return safe(ctx, "greeting", err)
	}
	defer func() { _ = c.Close() }()
	if s.cfg.TLS == TLSStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("smtp: the relay does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return safe(ctx, "starttls", err)
		}
	}
	if s.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.host)); err != nil {
			return safe(ctx, "auth", err)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return safe(ctx, "mail from", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return safe(ctx, "rcpt to", err)
	}
	w, err := c.Data()
	if err != nil {
		return safe(ctx, "data", err)
	}
	if _, err := w.Write(s.render(m)); err != nil {
		return safe(ctx, "data", err)
	}
	if err := w.Close(); err != nil {
		return safe(ctx, "data", err)
	}
	_ = c.Quit() // the relay has taken the message
	return nil
}

// Deliver is a stub.
func (s *Sender) Deliver(ctx context.Context, m mail.Message, _ func(context.Context) error) (mail.Outcome, error) {
	return "", s.Send(ctx, m)
}

func (s *Sender) render(m mail.Message) []byte {
	_, domain, _ := strings.Cut(s.from.Address, "@")
	subject := strings.Join(strings.Fields(m.Subject), " ")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", s.from.String()},
		{"To", (&netmail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(m.Body)) // a bytes.Buffer never fails
	_ = q.Close()
	return b.Bytes()
}

// safe keeps of err only what cannot hold an address: the relay's reply code,
// a network or certificate error, or the error's type.
func safe(ctx context.Context, step string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("smtp: %s: %w", step, ctx.Err())
	}
	if e, ok := errors.AsType[*textproto.Error](err); ok {
		return fmt.Errorf("smtp: %s: the relay answered %d", step, e.Code)
	}
	if e, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Errorf("smtp: %s: %w", step, e)
	}
	if e, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fmt.Errorf("smtp: %s: %w", step, e)
	}
	return fmt.Errorf("smtp: %s: %T", step, err)
}

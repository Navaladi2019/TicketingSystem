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
	"io"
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

// Limits of one try; a shorter deadline on the context wins. The relay may take
// ten minutes to answer the end of a message (RFC 5321 section 4.5.3.2.6).
const (
	prepareTimeout = time.Minute
	replyTimeout   = 10 * time.Minute
	quitTimeout    = 5 * time.Second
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
	_, err := s.Deliver(ctx, m, nil)
	return err
}

// Deliver tries m once and says what is known about it afterwards. The error is
// Send's, nil only for mail.OutcomeAccepted.
//
// beforeCommit, which may be nil, is called when the relay has the whole text
// but not its end, the last moment at which the message can still be held back.
// If it fails, the message is not sent.
func (s *Sender) Deliver(ctx context.Context, m mail.Message, beforeCommit func(context.Context) error) (mail.Outcome, error) {
	deadline := time.Now().Add(prepareTimeout)
	dialCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	conn, err := s.dial(dialCtx, "tcp", s.cfg.Addr)
	if err != nil {
		return mail.OutcomeRetry, safe(ctx, "connect", err)
	}
	// The SMTP client knows no context: closing the connection ends any step.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(deadline) // fails only on a closed connection, as the next step then does

	c, err := s.open(ctx, conn)
	if err != nil {
		// Whatever the code: the installation is wrong here, not the address.
		return mail.OutcomeRetry, err
	}
	text, step, err := s.write(c, m)
	if err != nil {
		outcome := mail.OutcomeRetry
		if replyClass(err) == 5 {
			outcome = mail.OutcomeRefused
		}
		return outcome, safe(ctx, step, err)
	}
	if beforeCommit != nil {
		if err := beforeCommit(ctx); err != nil {
			// Only closing the connection holds the message back: any further
			// command, QUIT too, makes the client end it first.
			return mail.OutcomeRetry, safe(ctx, "before the end", err)
		}
	}
	_ = conn.SetDeadline(time.Now().Add(replyTimeout))
	if err := text.Close(); err != nil {
		switch replyClass(err) {
		case 2: // the client knows 250 only
		case 4:
			return mail.OutcomeRetry, safe(ctx, "data", err)
		case 5:
			return mail.OutcomeRefused, safe(ctx, "data", err)
		default:
			return mail.OutcomeUnknown, safe(ctx, "data", err)
		}
	}
	_ = conn.SetDeadline(time.Now().Add(quitTimeout))
	_ = c.Quit() // the relay has taken the message
	return mail.OutcomeAccepted, nil
}

// open greets the relay on conn, turns TLS on and signs in.
func (s *Sender) open(ctx context.Context, conn net.Conn) (*smtp.Client, error) {
	tlsConfig := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	if s.cfg.TLS == TLSImplicit {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return nil, safe(ctx, "greeting", err)
	}
	// Said here, or the client says it within MAIL and a refusal looks like one
	// of the message.
	if err := c.Hello("localhost"); err != nil {
		return nil, safe(ctx, "greeting", err)
	}
	if s.cfg.TLS == TLSStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return nil, errors.New("smtp: the relay does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return nil, safe(ctx, "starttls", err)
		}
	}
	if s.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.host)); err != nil {
			return nil, safe(ctx, "auth", err)
		}
	}
	return c, nil
}

// write gives the relay m without its end, which is closing text. An error
// comes with the step it belongs to.
func (s *Sender) write(c *smtp.Client, m mail.Message) (text io.WriteCloser, step string, err error) {
	if err = c.Mail(s.from.Address); err != nil {
		return nil, "mail from", err
	}
	if err = c.Rcpt(m.To); err != nil {
		return nil, "rcpt to", err
	}
	if text, err = c.Data(); err != nil {
		return nil, "data", err
	}
	if _, err = text.Write(s.render(m)); err != nil {
		return nil, "data", err
	}
	// Write only fills a buffer. Without this a broken connection would show
	// after beforeCommit, as unknown.
	return text, "data", c.Text.W.Flush()
}

// replyClass is the first digit of the relay's reply code in err, 0 without one.
func replyClass(err error) int {
	if e, ok := errors.AsType[*textproto.Error](err); ok {
		return e.Code / 100
	}
	return 0
}

func (s *Sender) render(m mail.Message) []byte {
	_, domain, _ := strings.Cut(s.from.Address, "@")
	subject := strings.Join(strings.Fields(m.Subject), " ")
	id := strings.Join(strings.Fields(m.ID), "") // no line break: it would start a header
	if id == "" {
		id = rand.Text()
	}
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", s.from.String()},
		{"To", (&netmail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", date.UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + id + "@" + domain + ">"},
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

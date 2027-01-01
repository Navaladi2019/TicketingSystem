package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"
)

// PortalService is the nava-portal configuration (ADR-017 D4 to D7, D10, D15,
// D18).
type PortalService struct {
	Addr      string // NAVA_PORTAL_ADDR: the listener behind the proxy
	AdminAddr string // NAVA_ADMIN_ADDR: the admin listener (/metrics, /healthz, /readyz)
	Log       Log
	Telemetry Telemetry
	HTTP      HTTP

	// DatabaseURL is NAVA_PORTAL_DATABASE_URL, connecting as nava_portal. It
	// holds a password: never logged, never echoed in an error.
	DatabaseURL string

	// Portal is what nava-core reads too. Its domain is required here.
	Portal Portal

	// CodeKey (NAVA_PORTAL_CODE_KEY, the same in nava-core) signs puzzles and
	// keys the codes: 32 bytes in base64, and not the session key.
	CodeKey string

	PuzzleBits      int // NAVA_PORTAL_PUZZLE_BITS
	NewCodesPerDay  int // NAVA_PORTAL_NEW_CODES_PER_DAY: per tenant, to addresses not yet known
	MailAlertPerDay int // NAVA_PORTAL_MAIL_ALERT_PER_DAY: warn past this many, per process

	// The relay. The password is never logged or echoed.
	SMTPAddr     string // NAVA_PORTAL_SMTP_ADDR
	SMTPUsername string // NAVA_PORTAL_SMTP_USERNAME
	SMTPPassword string // NAVA_PORTAL_SMTP_PASSWORD
	SMTPTLS      string // NAVA_PORTAL_SMTP_TLS: starttls, tls or none
	MailFrom     string // NAVA_PORTAL_MAIL_FROM

	// ClientSecretsDir is NAVA_PORTAL_CLIENT_SECRETS_DIR: the client secrets of
	// company connections, in <dir>/<tenant id>/<name>. Empty means none.
	ClientSecretsDir string
	// DevIdPHosts is NAVA_PORTAL_DEV_IDP_HOSTS, for the local stack's stand-in
	// company only: it is refused unless the pages themselves are http.
	DevIdPHosts []DevIdPHost
}

// DevIdPHost is one host[:port]=dial address entry: requests for Host go to
// Dial.
type DevIdPHost struct{ Host, Dial string }

// MaxPuzzleBits is about an hour of one core; past it nobody could sign in.
const MaxPuzzleBits = 32

// LoadPortalService reads the nava-portal configuration through lookup, with the same
// rules as Load.
func LoadPortalService(lookup LookupFunc) (PortalService, error) {
	r := reader{lookup: lookup}
	cfg := PortalService{
		Addr:      r.addr("NAVA_PORTAL_ADDR", ":8082"),
		AdminAddr: r.addr("NAVA_ADMIN_ADDR", ":9090"),
		Log: Log{
			Level:  r.level("NAVA_LOG_LEVEL", slog.LevelInfo),
			Format: r.oneOf("NAVA_LOG_FORMAT", FormatJSON, FormatJSON, FormatText),
		},
		Telemetry: r.telemetry(),
		HTTP: HTTP{
			ReadHeaderTimeout: r.duration("NAVA_HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
			ReadTimeout:       r.duration("NAVA_HTTP_READ_TIMEOUT", 15*time.Second),
			WriteTimeout:      r.duration("NAVA_HTTP_WRITE_TIMEOUT", 30*time.Second),
			IdleTimeout:       r.duration("NAVA_HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout:   r.duration("NAVA_HTTP_SHUTDOWN_TIMEOUT", 15*time.Second),
		},
		DatabaseURL:     r.databaseURL("NAVA_PORTAL_DATABASE_URL"),
		Portal:          r.portal(),
		CodeKey:         r.key32("NAVA_PORTAL_CODE_KEY"),
		PuzzleBits:      r.posInt("NAVA_PORTAL_PUZZLE_BITS", 18),
		NewCodesPerDay:  r.posInt("NAVA_PORTAL_NEW_CODES_PER_DAY", 2000),
		MailAlertPerDay: r.posInt("NAVA_PORTAL_MAIL_ALERT_PER_DAY", 20000),
		SMTPAddr:        r.hostPort("NAVA_PORTAL_SMTP_ADDR"),
		SMTPUsername:    r.str("NAVA_PORTAL_SMTP_USERNAME"),
		SMTPPassword:    r.str("NAVA_PORTAL_SMTP_PASSWORD"),
		SMTPTLS:         r.oneOf("NAVA_PORTAL_SMTP_TLS", "starttls", "starttls", "tls", "none"),
		MailFrom:        r.str("NAVA_PORTAL_MAIL_FROM"),

		ClientSecretsDir: r.str("NAVA_PORTAL_CLIENT_SECRETS_DIR"),
		DevIdPHosts:      r.devIdPHosts("NAVA_PORTAL_DEV_IDP_HOSTS"),
	}
	fail := func(bad bool, msg string) {
		if bad {
			r.errs = append(r.errs, errors.New(msg))
		}
	}
	for _, required := range []struct {
		key   string
		empty bool
	}{
		{"NAVA_PORTAL_DATABASE_URL", cfg.DatabaseURL == ""},
		{"NAVA_PORTAL_DOMAIN", cfg.Portal.Rules.Domain == ""},
		{"NAVA_PORTAL_CODE_KEY", cfg.CodeKey == ""},
		{"NAVA_PORTAL_SMTP_ADDR", cfg.SMTPAddr == ""},
		{"NAVA_PORTAL_MAIL_FROM", cfg.MailFrom == ""},
	} {
		fail(required.empty, required.key+": required")
	}
	fail(r.sameKey("NAVA_PORTAL_SESSION_KEY", "NAVA_PORTAL_CODE_KEY"), sameKeyMsg)
	fail(cfg.PuzzleBits > MaxPuzzleBits, fmt.Sprintf("NAVA_PORTAL_PUZZLE_BITS: want 1 to %d", MaxPuzzleBits))
	fail(len(cfg.DevIdPHosts) > 0 && cfg.Portal.Rules.OriginScheme != "http",
		"NAVA_PORTAL_DEV_IDP_HOSTS: for development only; it needs NAVA_PORTAL_ORIGIN_SCHEME=http")
	fail(cfg.Addr == cfg.AdminAddr, "NAVA_ADMIN_ADDR: must differ from NAVA_PORTAL_ADDR")
	if err := errors.Join(r.errs...); err != nil {
		return PortalService{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// devIdPHosts reads comma-separated host[:port]=dial address entries. A dial
// address is host:port.
func (r *reader) devIdPHosts(key string) []DevIdPHost {
	v := r.str(key)
	if v == "" {
		return nil
	}
	var out []DevIdPHost
	for entry := range strings.SplitSeq(v, ",") {
		name, dial, ok := strings.Cut(entry, "=")
		hosts, err := parseDevIdPHosts(name)
		dials, dialErr := parseDevIdPHosts(dial)
		if _, port, splitErr := net.SplitHostPort(strings.TrimSpace(dial)); !ok || err != nil || dialErr != nil || splitErr != nil || port == "" || len(hosts) != 1 || len(dials) != 1 {
			r.errs = append(r.errs, fmt.Errorf("%s: want comma-separated host[:port]=host:port entries", key))
			return nil
		}
		out = append(out, DevIdPHost{Host: hosts[0], Dial: dials[0]})
	}
	return out
}

const sameKeyMsg = "NAVA_PORTAL_CODE_KEY: must differ from NAVA_PORTAL_SESSION_KEY"

// sameKey compares the decoded bytes: base64 can spell one key in two ways.
func (r *reader) sameKey(a, b string) bool {
	ka, errA := base64.StdEncoding.DecodeString(r.set(a))
	kb, errB := base64.StdEncoding.DecodeString(r.set(b))
	return errA == nil && errB == nil && len(ka) > 0 && bytes.Equal(ka, kb)
}

// key32 checks key is 32 bytes in standard base64. It never echoes the value.
func (r *reader) key32(key string) string {
	v, _ := r.lookup(key)
	if v == "" {
		return ""
	}
	if raw, err := base64.StdEncoding.DecodeString(v); err != nil || len(raw) != 32 {
		r.errs = append(r.errs, fmt.Errorf("%s: want 32 bytes in base64 (openssl rand -base64 32)", key))
		return ""
	}
	return v
}

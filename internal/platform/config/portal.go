package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Portal is the nava-portal configuration (ADR-017 D4 to D7, D10, D15, D18).
type Portal struct {
	Addr      string // NAVA_PORTAL_ADDR: the listener behind the proxy
	AdminAddr string // NAVA_ADMIN_ADDR: the admin listener (/metrics, /healthz, /readyz)
	Log       Log
	Telemetry Telemetry
	HTTP      HTTP

	// DatabaseURL is NAVA_PORTAL_DATABASE_URL, connecting as nava_portal. It
	// holds a password: never logged, never echoed in an error.
	DatabaseURL string

	// Domain is NAVA_PORTAL_DOMAIN: every support address is one label under
	// it. TrustedProxies is NAVA_TRUSTED_PROXIES, the peers whose Host and
	// X-Real-IP are believed. nava-core reads the same four settings.
	Domain         string
	TrustedProxies []netip.Prefix
	OriginScheme   string // NAVA_PORTAL_ORIGIN_SCHEME, https; http is for development
	OriginPort     string // NAVA_PORTAL_ORIGIN_PORT, empty; for development

	// SessionKey (NAVA_PORTAL_SESSION_KEY, shared with nava-core) signs the
	// session cookie. CodeKey (NAVA_PORTAL_CODE_KEY, nava-portal only) signs
	// puzzles and keys the codes. Each is 32 bytes in base64, and they differ.
	SessionKey, CodeKey string

	PuzzleBits      int // NAVA_PORTAL_PUZZLE_BITS
	NewCodesPerDay  int // NAVA_PORTAL_NEW_CODES_PER_DAY: per tenant, to addresses not yet known
	MailAlertPerDay int // NAVA_PORTAL_MAIL_ALERT_PER_DAY: warn past this many, per process

	// The relay. The password is never logged or echoed.
	SMTPAddr     string // NAVA_PORTAL_SMTP_ADDR
	SMTPUsername string // NAVA_PORTAL_SMTP_USERNAME
	SMTPPassword string // NAVA_PORTAL_SMTP_PASSWORD
	SMTPTLS      string // NAVA_PORTAL_SMTP_TLS: starttls, tls or none
	MailFrom     string // NAVA_PORTAL_MAIL_FROM
}

// MaxPuzzleBits is about an hour of one core; past it nobody could sign in.
const MaxPuzzleBits = 32

var portalDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`) //nolint:gochecknoglobals // immutable

// LoadPortal reads the nava-portal configuration through lookup, with the same
// rules as Load.
func LoadPortal(lookup LookupFunc) (Portal, error) {
	r := reader{lookup: lookup}
	cfg := Portal{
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
		Domain:          r.str("NAVA_PORTAL_DOMAIN"),
		TrustedProxies:  r.proxies("NAVA_TRUSTED_PROXIES"),
		OriginScheme:    r.oneOf("NAVA_PORTAL_ORIGIN_SCHEME", "https", "https", "http"),
		OriginPort:      r.port("NAVA_PORTAL_ORIGIN_PORT"),
		SessionKey:      r.key32("NAVA_PORTAL_SESSION_KEY"),
		CodeKey:         r.key32("NAVA_PORTAL_CODE_KEY"),
		PuzzleBits:      r.posInt("NAVA_PORTAL_PUZZLE_BITS", 18),
		NewCodesPerDay:  r.posInt("NAVA_PORTAL_NEW_CODES_PER_DAY", 2000),
		MailAlertPerDay: r.posInt("NAVA_PORTAL_MAIL_ALERT_PER_DAY", 20000),
		SMTPAddr:        r.hostPort("NAVA_PORTAL_SMTP_ADDR"),
		SMTPUsername:    r.str("NAVA_PORTAL_SMTP_USERNAME"),
		SMTPPassword:    r.str("NAVA_PORTAL_SMTP_PASSWORD"),
		SMTPTLS:         r.oneOf("NAVA_PORTAL_SMTP_TLS", "starttls", "starttls", "tls", "none"),
		MailFrom:        r.str("NAVA_PORTAL_MAIL_FROM"),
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
		{"NAVA_PORTAL_DOMAIN", cfg.Domain == ""},
		{"NAVA_TRUSTED_PROXIES", len(cfg.TrustedProxies) == 0},
		{"NAVA_PORTAL_SESSION_KEY", cfg.SessionKey == ""},
		{"NAVA_PORTAL_CODE_KEY", cfg.CodeKey == ""},
		{"NAVA_PORTAL_SMTP_ADDR", cfg.SMTPAddr == ""},
		{"NAVA_PORTAL_MAIL_FROM", cfg.MailFrom == ""},
	} {
		fail(required.empty, required.key+": required")
	}
	fail(cfg.Domain != "" && !portalDomainPattern.MatchString(cfg.Domain), "NAVA_PORTAL_DOMAIN: want a lower-case domain such as portal.example.com")
	fail(cfg.SessionKey != "" && cfg.SessionKey == cfg.CodeKey, "NAVA_PORTAL_CODE_KEY: must differ from NAVA_PORTAL_SESSION_KEY")
	fail(cfg.PuzzleBits > MaxPuzzleBits, fmt.Sprintf("NAVA_PORTAL_PUZZLE_BITS: want 1 to %d", MaxPuzzleBits))
	fail(cfg.Addr == cfg.AdminAddr, "NAVA_ADMIN_ADDR: must differ from NAVA_PORTAL_ADDR")
	if err := errors.Join(r.errs...); err != nil {
		return Portal{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// proxies reads a comma-separated list of addresses and networks. A network
// with host bits set is refused, and so is one that holds every address: then
// any peer could name its own client address.
func (r *reader) proxies(key string) []netip.Prefix {
	v, _ := r.lookup(key)
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []netip.Prefix
	for s := range strings.SplitSeq(v, ",") {
		s = strings.TrimSpace(s)
		p, err := netip.ParsePrefix(s)
		if a, aerr := netip.ParseAddr(s); aerr == nil && a.Zone() == "" {
			p, err = netip.PrefixFrom(a, a.BitLen()), nil
		}
		if err != nil || p.Bits() == 0 || p != p.Masked() {
			r.errs = append(r.errs, fmt.Errorf("%s: want comma-separated addresses or networks such as 10.0.0.0/8, not every address", key))
			return nil
		}
		out = append(out, p)
	}
	return out
}

func (r *reader) port(key string) string {
	v, _ := r.lookup(key)
	if v == "" {
		return ""
	}
	if n, err := strconv.ParseUint(v, 10, 16); err != nil || n == 0 {
		r.errs = append(r.errs, fmt.Errorf("%s: want a port number", key))
		return ""
	}
	return v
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

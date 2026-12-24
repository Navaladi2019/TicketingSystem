package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// OperatorEntry is one operator allow-list entry.
type OperatorEntry struct{ Issuer, Subject string }

// Onboard is the nava-onboard configuration (T21): the process that serves
// the operator routes. It is the only process that reads the onboarding
// service account's secret and the nava_onboard database URL; nava-core reads
// neither (the request path never loads them).
type Onboard struct {
	Addr      string // NAVA_ONBOARD_ADDR: the operator API listener
	AdminAddr string // NAVA_ADMIN_ADDR: the admin listener (/metrics, /healthz, /readyz)
	Log       Log
	Telemetry Telemetry
	HTTP      HTTP

	// DatabaseURL is NAVA_DATABASE_URL, connecting as nava_app (tenant-token
	// refusal and the invite's registry). OnboardDatabaseURL is
	// NAVA_ONBOARD_DATABASE_URL, connecting as nava_onboard. Both hold
	// passwords: never logged, never echoed in an error.
	DatabaseURL        string
	OnboardDatabaseURL string
	// TenantListDatabaseURL is NAVA_TENANT_LIST_DATABASE_URL, connecting as
	// nava_tenant_list (ADR-016 D1): the operator's tenant list and lookup
	// only, in read-only transactions. Required; nava-core never reads it.
	TenantListDatabaseURL string
	// OIDCIssuers is NAVA_OIDC_ISSUERS; Issuer is NAVA_ONBOARD_ISSUER, one of
	// them, written to the tenant binding.
	OIDCIssuers []string
	Issuer      string
	// OIDCFetchBaseURL is NAVA_OIDC_FETCH_BASE_URL, the optional back-channel
	// scheme://host[:port] for discovery and JWKS, as for nava-core. It never
	// widens the iss allow-list.
	OIDCFetchBaseURL string
	// Operators is NAVA_OPERATORS: comma-separated "issuer|subject" pairs
	// (AR-030). Required: empty would refuse every call.
	Operators []OperatorEntry
	// BuildID is NAVA_BUILD_ID, served in the operator web app's config.json
	// (ADR-016 D11). Optional.
	BuildID string

	KeycloakURL   string // NAVA_KEYCLOAK_URL
	KeycloakRealm string // NAVA_KEYCLOAK_REALM
	// RuntimeClientID/Secret invite the first admin (NAVA_DIRECTORY_CLIENT_ID,
	// NAVA_DIRECTORY_CLIENT_SECRET). OnboardClientID/Secret are the onboarding
	// service account (NAVA_ONBOARD_CLIENT_ID, NAVA_ONBOARD_CLIENT_SECRET).
	// Secrets are never logged or echoed.
	RuntimeClientID     string
	RuntimeClientSecret string
	OnboardClientID     string
	OnboardClientSecret string
	// FirstPartyClients is NAVA_FIRST_PARTY_CLIENTS, the value nava-core
	// reads: host-app registration refuses these client ids. Required, so the
	// refusal is never silently off.
	FirstPartyClients []string
	// InviteTTL is how long a pending admin invite stays valid
	// (NAVA_INVITE_TTL, default 168h). An invitee who has not signed in by
	// then needs a new onboarding call.
	InviteTTL time.Duration
	// DevIdPHosts is NAVA_ONBOARD_DEV_IDP_HOSTS: exact host[:port] entries
	// whose IdP URLs onboarding accepts although they are http or private.
	// Default off (empty). Set only in the local compose stack, for its
	// stand-in company IdP; never in a production config.
	DevIdPHosts []string
	// PortalDomain is NAVA_PORTAL_DOMAIN (ADR-017 D7): the operator's domain a
	// tenant's support address is a subdomain of, in lower case. Optional:
	// without it the support address routes answer 501.
	PortalDomain string
}

// portalDomainPattern is a host name of at least two labels, in lower case.
var portalDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// DefaultInviteTTL and MaxInviteTTL bound NAVA_INVITE_TTL.
const (
	DefaultInviteTTL = 7 * 24 * time.Hour
	MaxInviteTTL     = 30 * 24 * time.Hour
)

// LoadOnboard reads the nava-onboard configuration through lookup, with the
// same rules as Load.
func LoadOnboard(lookup LookupFunc) (Onboard, error) {
	r := reader{lookup: lookup}
	tel := r.telemetry()
	cfg := Onboard{
		Addr:      r.addr("NAVA_ONBOARD_ADDR", ":8081"),
		AdminAddr: r.addr("NAVA_ADMIN_ADDR", ":9090"),
		Log: Log{
			Level:  r.level("NAVA_LOG_LEVEL", slog.LevelInfo),
			Format: r.oneOf("NAVA_LOG_FORMAT", FormatJSON, FormatJSON, FormatText),
		},
		Telemetry: tel,
		HTTP: HTTP{
			ReadHeaderTimeout: r.duration("NAVA_HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
			ReadTimeout:       r.duration("NAVA_HTTP_READ_TIMEOUT", 15*time.Second),
			WriteTimeout:      r.duration("NAVA_ONBOARD_WRITE_TIMEOUT", 120*time.Second),
			IdleTimeout:       r.duration("NAVA_HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout:   r.duration("NAVA_HTTP_SHUTDOWN_TIMEOUT", 15*time.Second),
		},
		DatabaseURL:           r.databaseURL("NAVA_DATABASE_URL"),
		OnboardDatabaseURL:    r.databaseURL("NAVA_ONBOARD_DATABASE_URL"),
		TenantListDatabaseURL: r.databaseURL("NAVA_TENANT_LIST_DATABASE_URL"),
		OIDCIssuers:           r.urlList("NAVA_OIDC_ISSUERS"),
		Issuer:                r.str("NAVA_ONBOARD_ISSUER"),
		OIDCFetchBaseURL:      strings.TrimRight(r.baseURL("NAVA_OIDC_FETCH_BASE_URL"), "/"),
		Operators:             r.operators("NAVA_OPERATORS"),
		BuildID:               r.str("NAVA_BUILD_ID"),
		KeycloakURL:           r.baseURL("NAVA_KEYCLOAK_URL"),
		KeycloakRealm:         r.str("NAVA_KEYCLOAK_REALM"),
		RuntimeClientID:       r.str("NAVA_DIRECTORY_CLIENT_ID"),
		RuntimeClientSecret:   r.str("NAVA_DIRECTORY_CLIENT_SECRET"),
		OnboardClientID:       r.str("NAVA_ONBOARD_CLIENT_ID"),
		OnboardClientSecret:   r.str("NAVA_ONBOARD_CLIENT_SECRET"),
		InviteTTL:             r.duration("NAVA_INVITE_TTL", DefaultInviteTTL),
		FirstPartyClients:     r.clientIDList("NAVA_FIRST_PARTY_CLIENTS"),
	}
	if v, ok := r.lookup("NAVA_ONBOARD_DEV_IDP_HOSTS"); ok {
		hosts, err := parseDevIdPHosts(v)
		if err != nil {
			r.errs = append(r.errs, errors.New("NAVA_ONBOARD_DEV_IDP_HOSTS: "+err.Error()))
		}
		cfg.DevIdPHosts = hosts
	}
	if cfg.PortalDomain = r.str("NAVA_PORTAL_DOMAIN"); cfg.PortalDomain != "" &&
		(len(cfg.PortalDomain) > 253-64 || !portalDomainPattern.MatchString(cfg.PortalDomain)) {
		r.errs = append(r.errs, errors.New("NAVA_PORTAL_DOMAIN: want a lower-case host name of two labels or more, with no port"))
	}
	if cfg.KeycloakRealm == "" {
		cfg.KeycloakRealm = "nava"
	}
	for key, empty := range map[string]bool{
		"NAVA_DATABASE_URL":             cfg.DatabaseURL == "",
		"NAVA_ONBOARD_DATABASE_URL":     cfg.OnboardDatabaseURL == "",
		"NAVA_TENANT_LIST_DATABASE_URL": cfg.TenantListDatabaseURL == "",
		"NAVA_OIDC_ISSUERS":             len(cfg.OIDCIssuers) == 0,
		"NAVA_ONBOARD_ISSUER":           cfg.Issuer == "",
		"NAVA_OPERATORS":                len(cfg.Operators) == 0,
		"NAVA_KEYCLOAK_URL":             cfg.KeycloakURL == "",
		"NAVA_DIRECTORY_CLIENT_ID":      cfg.RuntimeClientID == "",
		"NAVA_DIRECTORY_CLIENT_SECRET":  cfg.RuntimeClientSecret == "",
		"NAVA_ONBOARD_CLIENT_ID":        cfg.OnboardClientID == "",
		"NAVA_ONBOARD_CLIENT_SECRET":    cfg.OnboardClientSecret == "",
		"NAVA_FIRST_PARTY_CLIENTS":      len(cfg.FirstPartyClients) == 0,
	} {
		if empty {
			r.errs = append(r.errs, fmt.Errorf("%s: required", key))
		}
	}
	if cfg.Issuer != "" && !slices.Contains(cfg.OIDCIssuers, cfg.Issuer) {
		r.errs = append(r.errs, errors.New("NAVA_ONBOARD_ISSUER: must be one of NAVA_OIDC_ISSUERS"))
	}
	for _, o := range cfg.Operators {
		if o.Issuer == cfg.Issuer {
			r.errs = append(r.errs, errors.New("NAVA_OPERATORS: an entry names NAVA_ONBOARD_ISSUER, the customers' issuer; operators sign in at their own realm"))
			break
		}
	}
	if cfg.InviteTTL <= 0 || cfg.InviteTTL > MaxInviteTTL {
		r.errs = append(r.errs, fmt.Errorf("NAVA_INVITE_TTL: must be positive and at most %s", MaxInviteTTL))
	}
	if cfg.Addr == cfg.AdminAddr {
		r.errs = append(r.errs, errors.New("NAVA_ADMIN_ADDR: must differ from NAVA_ONBOARD_ADDR"))
	}
	if err := errors.Join(r.errs...); err != nil {
		return Onboard{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// operators reads "issuer|subject" pairs. A malformed entry is an error that
// does not echo the value.
func (r *reader) operators(key string) []OperatorEntry {
	v, _ := r.lookup(key)
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []OperatorEntry
	for s := range strings.SplitSeq(v, ",") {
		iss, sub, ok := strings.Cut(strings.TrimSpace(s), "|")
		if !ok || !isBaseURL(iss) || strings.TrimSpace(sub) == "" {
			r.errs = append(r.errs, fmt.Errorf("%s: want comma-separated issuer|subject pairs", key))
			return nil
		}
		out = append(out, OperatorEntry{Issuer: iss, Subject: strings.TrimSpace(sub)})
	}
	return out
}

// parseDevIdPHosts reads a comma-separated list of exact host[:port] entries.
// It lower-cases them and refuses anything that is not one: a scheme, a path,
// userinfo, a wildcard, a CIDR range or a blank entry. An empty value is no
// list at all (the default).
func parseDevIdPHosts(v string) ([]string, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	var out []string
	for _, s := range strings.Split(v, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || strings.ContainsAny(s, "*/@?#\\ \t") || strings.Contains(s, "://") {
			return nil, errors.New("want comma-separated exact host or host:port entries")
		}
		u, err := url.Parse("http://" + s)
		if err != nil || u.Host != s || u.Hostname() == "" {
			return nil, errors.New("want comma-separated exact host or host:port entries")
		}
		out = append(out, s)
	}
	return out, nil
}

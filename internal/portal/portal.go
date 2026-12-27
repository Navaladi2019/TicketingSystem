// Package portal is the sign-in API of outside users, served by nava-portal
// under /portal on each tenant's support address (ADR-017 D4, D7, D10, D18;
// api/portal.openapi.yaml).
//
// The host chooses the tenant; every statement after that runs in that
// tenant's transaction, as nava_portal. Nothing a visitor sees, in a body, a
// header or a status, says whether an address is known here: what decides the
// mail is only in the log and the database.
package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/httpobs"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/portalapi"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const (
	// ADR-017 D18: requests a second from one network, over all operations.
	networkPerSecond = 20
	networkBurst     = 20

	maxBodyBytes  = 16 << 10
	maxPuzzleBits = 32
)

// Mailer takes a mail to send later and never waits. *mail.Queue is one.
type Mailer interface {
	Enqueue(ctx context.Context, m mail.Message) bool
}

// Options configures the handler. Everything but Now is required.
type Options struct {
	Pool       *pgxpool.Pool // connects as nava_portal
	Hosts      portalhost.Rules
	SessionKey portalcookie.Key
	CodeKey    CodeKey
	GuestKey   guestcode.Key // of guests' codes; the same secret as CodeKey
	PuzzleBits int           // 1 to 32
	// NewCodesPerDay is the operator's limit on codes a tenant sends in a UTC
	// day to addresses it does not know yet. A tenant's own setting can only
	// lower it.
	NewCodesPerDay int
	Mail           Mailer
	Companies      Companies
	Registry       *problem.Registry
	Log            *slog.Logger
	Telemetry      *telemetry.Telemetry
	Now            func() time.Time // the ceiling's clock; nil is time.Now
	// Page serves the support page under /portal/, behind the same host check
	// and ceiling as the API; nil serves the API alone.
	Page http.Handler

	lookups *lookupLimits // nil makes new ones; for tests
}

type handler struct {
	Options
	networks *ratelimit.Keyed[netip.Prefix]
	role     *roleGate
}

var _ portalapi.ServerInterface = (*handler)(nil)

// NewHandler returns the public handler of nava-portal.
func NewHandler(o Options) (http.Handler, error) {
	if o.Pool == nil || o.Hosts.Domain == "" || o.SessionKey.IsZero() || o.CodeKey.IsZero() || o.GuestKey.IsZero() || o.NewCodesPerDay < 1 ||
		o.Mail == nil || o.Companies == nil || o.Registry == nil || o.Log == nil || o.Telemetry == nil {
		return nil, errors.New("portal: a pool, a portal domain, three keys, a daily limit, a mailer, the companies, a registry, a logger and telemetry are required")
	}
	if o.PuzzleBits < 1 || o.PuzzleBits > maxPuzzleBits {
		return nil, fmt.Errorf("portal: want 1 to %d puzzle bits", maxPuzzleBits)
	}
	if o.lookups == nil {
		o.lookups = newLookupLimits(o.Now)
	}
	data, err := api.Files.ReadFile(api.PortalSpecFile)
	if err != nil {
		return nil, fmt.Errorf("portal: %w", err)
	}
	spec, err := apihttp.LoadSpec(data)
	if err != nil {
		return nil, fmt.Errorf("portal: %w", err)
	}
	h := &handler{Options: o, networks: ratelimit.NewKeyed[netip.Prefix](networkPerSecond, networkBurst, o.Now), role: &roleGate{db: o.Pool}}
	contract := apihttp.New(spec, o.Registry, o.Log, "")
	mux := http.NewServeMux()
	portalapi.HandlerWithOptions(h, portalapi.StdHTTPServerOptions{
		BaseRouter:       mux,
		Middlewares:      []portalapi.MiddlewareFunc{contract.Middleware()},
		ErrorHandlerFunc: contract.ErrorHandler,
	})
	return httpobs.Middleware(o.Log, o.Telemetry, h.edge(h.ssoReads(withPage(contract.Wrap(mux), o.Page, spec)))), nil
}

// pagePrefix is where the support page is, beside the API's own paths.
const pagePrefix = "/portal/"

// withPage gives page every read under /portal that is not a path of the API's
// contract, so the API keeps its own refusals on its own paths.
func withPage(rest, page http.Handler, spec *openapi3.T) http.Handler {
	if page == nil {
		return rest
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		switch {
		case read && p == strings.TrimSuffix(pagePrefix, "/"):
			r.Pattern = "GET " + pagePrefix
			http.Redirect(w, r, pagePrefix, http.StatusMovedPermanently)
		case read && strings.HasPrefix(p, pagePrefix) && path.Clean(p) == strings.TrimSuffix(p, "/") && spec.Paths.Value(p) == nil:
			r.Pattern = "GET " + pagePrefix // for the access log, as ServeMux would
			page.ServeHTTP(w, r)
		default:
			rest.ServeHTTP(w, r)
		}
	})
}

// edge refuses a host that is no portal address or a peer that is not our
// proxy (404), a network over the ceiling (429), everyone until the database
// role is confirmed (500), and a write from another page (403). It hands next the same *http.Request, which
// httpobs needs.
func (h *handler) edge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		host, portal := h.Hosts.Host(r)
		network, trusted := h.Hosts.Client(r)
		if !portal || !trusted {
			if portal {
				h.Log.WarnContext(r.Context(), "portal address named by a peer outside NAVA_TRUSTED_PROXIES")
			}
			h.Registry.Write(w, r, problem.NotFound)
			return
		}
		if d := h.networks.Allow(network); !d.Allowed {
			h.rateLimited(w, r, d.RetryAfter)
			return
		}
		if err := h.role.confirm(r.Context()); err != nil {
			h.Registry.WriteError(w, r, h.Log, problem.InternalError, err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !h.Hosts.SameOrigin(r, host) {
			h.Registry.Write(w, r, problem.OriginNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// The refusals a transaction can end in. It writes nothing then.
var (
	errNotFound = errors.New("portal: no portal at this address")
	errEmail    = errors.New("portal: not an email address")
	errProof    = errors.New("portal: bot proof refused")
	errConsent  = errors.New("portal: consent required")
	errCode     = errors.New("portal: code refused")
)

func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if over, ok := errors.AsType[*tooManyLookupsError](err); ok {
		h.rateLimited(w, r, over.after)
		return
	}
	switch {
	case errors.Is(err, errNotFound):
		h.Registry.Write(w, r, problem.NotFound)
	case errors.Is(err, errEmail):
		h.Registry.Write(w, r, problem.InvalidEmail)
	case errors.Is(err, errProof):
		h.Registry.Write(w, r, problem.BotProofRefused)
	case errors.Is(err, errConsent):
		h.Registry.Write(w, r, problem.ConsentRequired)
	case errors.Is(err, errCode):
		h.Registry.Write(w, r, problem.CodeRefused)
	case lockTimedOut(err):
		w.Header().Set("Retry-After", lockRetryAfter)
		h.Registry.WriteError(w, r, h.Log, problem.RetryLater, err, slog.String("route", r.Pattern))
	default:
		h.Registry.WriteError(w, r, h.Log, problem.InternalError, err, slog.String("route", r.Pattern))
	}
}

func (h *handler) rateLimited(w http.ResponseWriter, r *http.Request, after time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(after.Seconds())))))
	h.Registry.Write(w, r, problem.RateLimited)
}

// site is the tenant a request's host names, read in its own transaction.
type site struct {
	tenant   uuid.UUID
	name     string // may be empty
	now      time.Time
	settings externalaccess.Settings
}

// resolveSQL runs before any tenant is known. portal_address_lookup shows
// nava_portal the live hosts only.
const resolveSQL = `SELECT tenant_id FROM portal_address WHERE host = $1`

const (
	lockTimeoutSQL = `SET LOCAL lock_timeout = '2s'`
	lockRetryAfter = "2" // seconds
)

const siteSQL = `SELECT state = 'active', COALESCE(display_name, ''), now() FROM tenants WHERE id = $1`

// inSite runs fn in a transaction of the tenant the request's host names. No
// such tenant, one that is not active and one with outside access off are all
// errNotFound. With locked, the tenant's outside-access rules hold still from
// before they are read until the transaction ends, and lockTimeoutSQL bounds
// every wait for a lock in it: it holds one of a few database connections that
// all tenants share.
func (h *handler) inSite(r *http.Request, locked bool, fn func(ctx context.Context, tx pgx.Tx, s site) error) error {
	ctx := r.Context()
	host, _ := h.Hosts.Host(r)
	var s site
	switch err := h.Pool.QueryRow(ctx, resolveSQL, host).Scan(&s.tenant); {
	case errors.Is(err, pgx.ErrNoRows):
		return errNotFound
	case err != nil:
		return fmt.Errorf("portal: resolve address: %w", err)
	}
	return tenancy.InTenantTx(ctx, h.Pool, s.tenant, func(tx pgx.Tx) error {
		if locked {
			if _, err := tx.Exec(ctx, lockTimeoutSQL); err != nil {
				return fmt.Errorf("portal: bound lock waits: %w", err)
			}
			if err := externalaccess.LockShared(ctx, tx, s.tenant); err != nil {
				return err
			}
		}
		var active bool
		switch err := tx.QueryRow(ctx, siteSQL, s.tenant).Scan(&active, &s.name, &s.now); {
		case errors.Is(err, pgx.ErrNoRows):
			return errNotFound
		case err != nil:
			return fmt.Errorf("portal: read tenant: %w", err)
		}
		var err error
		if s.settings, err = externalaccess.Load(ctx, tx); err != nil {
			return err
		}
		if !active || !s.settings.Enabled {
			return errNotFound
		}
		return fn(ctx, tx, s)
	})
}

// GetPortalConfig implements GET /portal/config.
func (h *handler) GetPortalConfig(w http.ResponseWriter, r *http.Request) {
	var out portalapi.PortalConfig
	err := h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		listed, err := buttons(ctx, tx, s)
		if err != nil {
			return err
		}
		out = portalapi.PortalConfig{
			TenantName:     s.name,
			SupportContact: s.settings.Support.Contact,
			TermsUrl:       s.settings.TermsURL,
			PrivacyUrl:     s.settings.PrivacyURL,
			Consent:        portalapi.PortalConsent{Version: s.settings.Consent.Version, Text: s.settings.Consent.Text},
			Banner:         s.settings.Banner,
			EmailedCode:    s.settings.MethodOn(externalaccess.MethodEmail),
			CompanySignIn:  s.settings.MethodOn(externalaccess.MethodOIDC),
			Guest:          s.settings.MethodOn(externalaccess.MethodGuest),
			SignInButtons:  listed,
		}
		return nil
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// GetPortalPuzzle implements GET /portal/puzzle.
func (h *handler) GetPortalPuzzle(w http.ResponseWriter, r *http.Request) {
	out := portalapi.PortalPuzzle{Bits: h.PuzzleBits}
	err := h.inSite(r, false, func(_ context.Context, _ pgx.Tx, s site) error {
		out.Puzzle = h.CodeKey.newPuzzle(s.tenant, s.now.Add(puzzleTTL), h.PuzzleBits)
		return nil
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// RequestPortalCode implements POST /portal/code. An address whose domain leads
// to a company's own sign-in is told so, whoever it belongs to (ADR-017-E3
// E3-2). For every other address it runs the same statements, writes the same
// rows and gives the same answer. Only the mail differs, and it is queued after
// the answer is sent.
func (h *handler) RequestPortalCode(w http.ResponseWriter, r *http.Request) {
	var in portalapi.PortalCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.fail(w, r, fmt.Errorf("portal: decode a checked body: %w", err))
		return
	}
	browserValue, hash, ok := browserOf(r)
	if !ok {
		browserValue, hash = newToken()
	}
	var (
		message *mail.Message
		company uuid.UUID
	)
	err := h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		addr, ok := readAddress(in.Email)
		if !ok {
			return errEmail
		}
		p, ok := h.CodeKey.checkPuzzle(s.tenant, in.Puzzle, in.Solution)
		if !ok {
			return errProof
		}
		if err := spendProof(ctx, tx, s.tenant, p); err != nil {
			return err
		}
		var err error
		if company, err = connectionOf(ctx, tx, s, addr); err != nil || company != uuid.Nil {
			return err
		}
		code := newCode()
		send, err := h.challenge(ctx, tx, s, addr, hash, code)
		if send {
			message = codeMail(s, addr, code)
		}
		return err
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if company != uuid.Nil {
		reply(w, http.StatusOK, portalapi.PortalConnection{Connection: company.String()})
		return
	}
	http.SetCookie(w, browserCookie(browserValue))
	reply(w, http.StatusAccepted, struct{}{})
	if message != nil {
		_ = http.NewResponseController(w).Flush() // the length is set, so the visitor has the whole answer
		h.Mail.Enqueue(r.Context(), *message)
	}
}

func codeMail(s site, addr address, code string) *mail.Message {
	page := "the support page"
	subject := "Your sign-in code"
	if name := strings.Join(strings.Fields(s.name), " "); name != "" {
		page, subject = "the support page of "+name, subject+" for "+name
	}
	return &mail.Message{
		TenantID: s.tenant, To: addr.full, Subject: subject,
		Body: "Your code to sign in to " + page + ":\n\n" + code + "\n\n" +
			"It works for 10 minutes, once, in the browser you asked from.\n" +
			"If you did not ask for it, you can ignore this mail.\n",
	}
}

// VerifyPortalCode implements POST /portal/code/verify.
func (h *handler) VerifyPortalCode(w http.ResponseWriter, r *http.Request) {
	var in portalapi.PortalVerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.fail(w, r, fmt.Errorf("portal: decode a checked body: %w", err))
		return
	}
	var (
		out    signedIn
		tenant uuid.UUID
	)
	err := h.inSite(r, true, func(ctx context.Context, tx pgx.Tx, s site) error {
		tenant = s.tenant
		// Before anything about the address or the code, so it costs no try and
		// is the same for everyone (E1-10).
		if c := s.settings.Consent; c.Text != "" && (in.ConsentVersion == nil || *in.ConsentVersion != c.Version) {
			return errConsent
		}
		addr, okAddr := readAddress(in.Email)
		_, hash, okBrowser := browserOf(r)
		if !okAddr || !okBrowser {
			return errCode
		}
		var err error
		out, err = h.signIn(ctx, tx, s, addr, hash, readCode(in.Code))
		return err
	})
	if err == nil && out.refused {
		err = errCode // the try is counted, so the transaction had to commit
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if out.registered {
		h.logSignIn(r.Context(), "outside user registered", tenant, out.principal, externalaccess.MethodEmail, out.state)
	}
	status := portalapi.PortalSignIn{Status: portalapi.SignedIn}
	if out.session == "" {
		status.Status = portalapi.Pending
	} else {
		http.SetCookie(w, portalcookie.Cookie(out.session))
	}
	h.logSignIn(r.Context(), "outside user signed in", tenant, out.principal, externalaccess.MethodEmail, string(status.Status))
	reply(w, http.StatusOK, status)
}

// logSignIn writes the line of ADR-017-E2 E2-2: never an address, a code or a
// token.
func (h *handler) logSignIn(ctx context.Context, msg string, tenant, principal uuid.UUID, method, result string) {
	h.Log.InfoContext(ctx, msg,
		slog.String("tenant_id", tenant.String()), slog.String("principal_id", principal.String()),
		slog.String("method", method), slog.String("result", result))
}

// LogoutPortal implements POST /portal/logout. Without a session of this
// address there is nothing to end, and the answer is the same.
func (h *handler) LogoutPortal(w http.ResponseWriter, r *http.Request) {
	err := h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		cookies := r.CookiesNamed(portalcookie.Name)
		if len(cookies) != 1 {
			return nil
		}
		tok, ok := h.SessionKey.Parse(cookies[0].Value)
		if !ok || tok.TenantID != s.tenant {
			return nil
		}
		return endSession(ctx, tx, tok)
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.SetCookie(w, portalcookie.Expired())
	w.WriteHeader(http.StatusNoContent)
}

// browserOf reads the cookie that ties a code to a browser.
func browserOf(r *http.Request) (value string, hash [32]byte, ok bool) {
	cookies := r.CookiesNamed(browserCookieName)
	if len(cookies) != 1 {
		return "", hash, false
	}
	hash, ok = tokenHash(cookies[0].Value)
	return cookies[0].Value, hash, ok
}

func reply(w http.ResponseWriter, status int, body any) {
	b, err := json.Marshal(body)
	if err != nil { // the bodies are our own structs
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/portalapi"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

// Companies reaches the sign-in systems of the companies connected to tenants
// (ADR-017 D11). internal/portal/oidc is the one adapter. An error it returns
// never holds text a company sent. No call may be made with a database
// connection held (ADR-017-E3 E3-7).
type Companies interface {
	// SignInPage is the address of the company's sign-in page for one attempt.
	// Every error means the company can't be reached.
	SignInPage(ctx context.Context, c Company, a Attempt) (string, error)
	// Person exchanges the code an attempt came back with and returns who the
	// company says signed in. An error that is ErrCompanyUnreachable means it
	// could not be asked; any other means its answer was refused.
	Person(ctx context.Context, c Company, a Attempt, code string) (CompanyPerson, error)
}

var (
	// ErrCompanyUnreachable means the company's system could not be asked.
	ErrCompanyUnreachable = errors.New("portal: company unreachable")
	// ErrCompanySecret means the connection names a client secret that this
	// service cannot read.
	ErrCompanySecret = errors.New("portal: client secret unavailable")
)

// Company is one connection, as its sign-in system needs it.
type Company struct {
	TenantID  uuid.UUID
	ID        uuid.UUID
	Issuer    string
	ClientID  string
	SecretRef string // the secret's name; empty for a client without one
	OrgClaim  string // the ID token claim to return as Organization, or empty
}

// Attempt is one sign-in at a company.
type Attempt struct {
	RedirectURI string
	State       string // only on the way out
	Nonce       string
	Verifier    string // PKCE
}

// CompanyPerson is who a checked ID token names. Email and Organization are as
// the company wrote them, or empty.
type CompanyPerson struct{ Subject, Email, Organization string }

const (
	ssoStartPath    = "/portal/sso/start"
	ssoCallbackPath = "/portal/sso/callback"

	// The addresses a company sign-in ends at (E3-4). Each is fixed, so none
	// can say why someone was refused.
	pageDone        = "/portal/company/done"
	pagePending     = "/portal/company/pending"
	pageFailed      = "/portal/company/failed"
	pageConsent     = "/portal/company/consent"
	pageUnreachable = "/portal/company/unreachable"

	callbackTimeout = 10 * time.Second
)

// Why a company sign-in did not go through. Only the log says it.
const (
	reasonState         = "state"
	reasonCompanyError  = "company_error"
	reasonToken         = "token"
	reasonConnectionOff = "connection_off"
	reasonDomain        = "domain"
	reasonPerson        = "person"
	reasonConsent       = "consent"
	reasonUnreachable   = "unreachable"
)

// refusedError is a company sign-in refused for the reason it holds.
type refusedError string

func (e refusedError) Error() string { return "portal: company sign-in refused: " + string(e) }

// ssoReads answers the two GETs of a company sign-in before the contract check
// and the page see them. A browser sent here must never get a 400 or the page,
// whatever the id or the query looks like.
func (h *handler) ssoReads(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			next.ServeHTTP(w, r)
		case p == ssoStartPath:
			r.Pattern = "GET " + ssoStartPath // for the access log, as ServeMux would
			id, _ := only(r.URL.Query(), "connection")
			h.StartPortalCompanySignIn(w, r, portalapi.StartPortalCompanySignInParams{Connection: &id})
		case p == ssoCallbackPath || strings.HasPrefix(p, ssoCallbackPath+"/"):
			r.Pattern = "GET " + ssoCallbackPath + "/{connection_id}"
			h.FinishPortalCompanySignIn(w, r, strings.TrimPrefix(strings.TrimPrefix(p, ssoCallbackPath), "/"))
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// only is the one value of a query parameter, and false when it is missing or
// repeated: two values could be read differently by two readers.
func only(q url.Values, name string) (string, bool) {
	v := q[name]
	if len(v) != 1 {
		return "", false
	}
	return v[0], true
}

// connectionID reads an id in the one spelling a return address has. Anything
// else is uuid.Nil, which is no connection.
func connectionID(v string) uuid.UUID {
	id, err := uuid.Parse(v)
	if err != nil || id.String() != v {
		return uuid.Nil
	}
	return id
}

func redirect(w http.ResponseWriter, to string) {
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
}

func withConnection(page string, id uuid.UUID) string { return page + "?connection=" + id.String() }

func (h *handler) redirectURI(r *http.Request, id uuid.UUID) string {
	host, _ := h.Hosts.Host(r)
	return h.Hosts.Origin(host) + ssoCallbackPath + "/" + id.String()
}

// StartPortalCompanySignIn implements GET /portal/sso/start.
func (h *handler) StartPortalCompanySignIn(w http.ResponseWriter, r *http.Request, params portalapi.StartPortalCompanySignInParams) {
	var raw string
	if params.Connection != nil {
		raw = *params.Connection
	}
	to, err := h.toCompany(w, r, connectionID(raw), func(c externalaccess.Consent) (bool, error) { return c.Text == "", nil })
	if err != nil {
		h.fail(w, r, err)
		return
	}
	redirect(w, to)
}

// ContinuePortalCompanySignIn implements POST /portal/sso/start.
func (h *handler) ContinuePortalCompanySignIn(w http.ResponseWriter, r *http.Request) {
	var in portalapi.PortalCompanyStart
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.fail(w, r, fmt.Errorf("portal: decode a checked body: %w", err))
		return
	}
	var raw string
	if in.Connection != nil {
		raw = *in.Connection
	}
	to, err := h.toCompany(w, r, connectionID(raw), func(c externalaccess.Consent) (bool, error) {
		if c.Text != "" && (in.ConsentVersion == nil || *in.ConsentVersion != c.Version) {
			return false, errConsent
		}
		return true, nil
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, portalapi.PortalLocation{Location: to})
}

// toCompany returns where a browser that wants to sign in through connection id
// goes next. When that is the company's page it has written the attempt's row
// and set the browser cookie. agreed says whether the visitor has accepted the
// tenant's consent text; its error comes before anything about the connection,
// so it tells nothing about it.
func (h *handler) toCompany(w http.ResponseWriter, r *http.Request, id uuid.UUID, agreed func(externalaccess.Consent) (bool, error)) (string, error) {
	var (
		c        connection
		ok, yes  bool
		accepted *string
		tenant   uuid.UUID
	)
	err := h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		tenant = s.tenant
		var err error
		if yes, err = agreed(s.settings.Consent); err != nil {
			return err
		}
		if s.settings.Consent.Text != "" {
			accepted = &s.settings.Consent.Version
		}
		c, ok, err = usableConnection(ctx, tx, s, id)
		return err
	})
	switch {
	case err != nil:
		return "", err
	case !ok:
		h.logRefused(r.Context(), tenant, id, reasonConnectionOff, nil)
		return pageFailed, nil
	case !yes:
		return withConnection(pageConsent, id), nil
	}

	state, stateHash := newToken()
	nonce, _ := newToken()
	verifier, _ := newToken()
	page, err := h.Companies.SignInPage(r.Context(), c.Company, Attempt{RedirectURI: h.redirectURI(r, id), State: state, Nonce: nonce, Verifier: verifier})
	if err != nil {
		h.logRefused(r.Context(), tenant, id, reasonUnreachable, err)
		return withConnection(pageUnreachable, id), nil
	}
	browser, browserHash, ok := browserOf(r)
	if !ok {
		browser, browserHash = newToken()
	}
	err = h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		return startLogin(ctx, tx, s.tenant, id, stateHash, browserHash, login{nonce: nonce, verifier: verifier, consent: accepted})
	})
	if err != nil {
		return "", err
	}
	http.SetCookie(w, browserCookie(browser))
	return page, nil
}

// FinishPortalCompanySignIn implements GET /portal/sso/callback/{connection_id}.
func (h *handler) FinishPortalCompanySignIn(w http.ResponseWriter, r *http.Request, raw string) {
	ctx, cancel := context.WithTimeout(r.Context(), callbackTimeout)
	defer cancel()
	id := connectionID(raw)
	tenant, out, err := h.fromCompany(r.WithContext(ctx), id)

	var refused refusedError
	switch {
	case err == nil:
	case errors.As(err, &refused):
		h.logRefused(r.Context(), tenant, id, string(refused), err)
		redirect(w, pageFailed)
		return
	case errors.Is(err, errNotFound):
		h.fail(w, r, err)
		return
	case errors.Is(err, ErrCompanyUnreachable), lockTimedOut(err), errors.Is(ctx.Err(), context.DeadlineExceeded):
		h.logRefused(r.Context(), tenant, id, reasonUnreachable, err)
		redirect(w, withConnection(pageUnreachable, id))
		return
	default:
		h.fail(w, r, err)
		return
	}

	if out.registered {
		h.logSignIn(r.Context(), "outside user registered", tenant, out.principal, externalaccess.MethodOIDC, out.state)
	}
	result, to := portalapi.SignedIn, pageDone
	if out.session == "" {
		result, to = portalapi.Pending, pagePending
	} else {
		http.SetCookie(w, portalcookie.Cookie(out.session))
	}
	h.logSignIn(r.Context(), "outside user signed in", tenant, out.principal, externalaccess.MethodOIDC, string(result))
	redirect(w, to)
}

// fromCompany takes the four steps of E3-4, in their order.
func (h *handler) fromCompany(r *http.Request, id uuid.UUID) (tenant uuid.UUID, out signedIn, err error) {
	q := r.URL.Query()

	// 1. Use the attempt up, committed before anything is sent to a company.
	// Only the connection in the path can use its own attempts up: that stops
	// the mix-up of E3-5.
	var (
		c connection
		l login
	)
	state, _ := only(q, "state")
	stateHash, okState := tokenHash(state)
	_, browserHash, okBrowser := browserOf(r)
	err = h.inSite(r, false, func(ctx context.Context, tx pgx.Tx, s site) error {
		tenant = s.tenant
		if !okState || !okBrowser {
			return refusedError(reasonState)
		}
		var err error
		if l, err = useLogin(ctx, tx, s.tenant, id, stateHash, browserHash); err != nil {
			return err
		}
		c, _, err = findConnection(ctx, tx, s.tenant, id)
		return err
	})
	if err != nil {
		return tenant, signedIn{}, err
	}

	// 2. What the company says besides the code.
	if q.Has("error") {
		return tenant, signedIn{}, refusedError(reasonCompanyError)
	}
	if iss, ok := only(q, "iss"); q.Has("iss") && (!ok || iss != c.Issuer) {
		return tenant, signedIn{}, refusedError(reasonCompanyError)
	}

	// 3. Exchange the code. No database connection is held.
	code, _ := only(q, "code")
	if code == "" {
		return tenant, signedIn{}, refusedError(reasonToken)
	}
	p, err := h.Companies.Person(r.Context(), c.Company, Attempt{RedirectURI: h.redirectURI(r, id), Nonce: l.nonce, Verifier: l.verifier}, code)
	switch {
	case errors.Is(err, ErrCompanyUnreachable):
		return tenant, signedIn{}, err
	case err != nil:
		return tenant, signedIn{}, fmt.Errorf("%w: %w", refusedError(reasonToken), err)
	}

	// 4. Decide by the tenant's rules as they are now, held still by the lock.
	err = h.inSite(r, true, func(ctx context.Context, tx pgx.Tx, s site) error {
		var err error
		out, err = h.signInCompany(ctx, tx, s, c, l.consent, p)
		return err
	})
	return tenant, out, err
}

// logRefused says why a company sign-in ended. cause is an error of ours or of
// the adapter: neither holds anything a visitor or a company sent.
func (h *handler) logRefused(ctx context.Context, tenant, id uuid.UUID, reason string, cause error) {
	attrs := []slog.Attr{slog.String("tenant_id", tenant.String()), slog.String("connection_id", id.String())}
	if errors.Is(cause, ErrCompanySecret) {
		h.Log.LogAttrs(ctx, slog.LevelError, "the client secret of a company connection cannot be read", attrs...)
	}
	attrs = append(attrs, slog.String("reason", reason))
	if cause != nil {
		attrs = append(attrs, slog.String("cause", cause.Error()))
	}
	h.Log.LogAttrs(ctx, slog.LevelInfo, "company sign-in refused", attrs...)
}

// lockTimedOut reports a wait for a lock past the transaction's lock_timeout.
func lockTimedOut(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "55P03"
}

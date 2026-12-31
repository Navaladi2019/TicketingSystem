package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/portalapi"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

// Lookups of a code an hour, whether the code is right or wrong (ADR-017 D18).
const (
	networkLookupsPerHour = 10
	tenantLookupsPerHour  = 1000
)

const guestName = "Guest" // the display name of every guest

// lookupLimits counts lookups in this process.
type lookupLimits struct {
	networks *ratelimit.Window[netip.Prefix]
	tenants  *ratelimit.Window[uuid.UUID]
}

func newLookupLimits(now func() time.Time) *lookupLimits {
	return &lookupLimits{
		networks: ratelimit.NewWindow[netip.Prefix](networkLookupsPerHour, time.Hour, now),
		tenants:  ratelimit.NewWindow[uuid.UUID](tenantLookupsPerHour, time.Hour, now),
	}
}

// tooManyLookupsError is a lookup over a limit; one may run after that long.
type tooManyLookupsError struct{ after time.Duration }

func (*tooManyLookupsError) Error() string { return "portal: too many lookups of a guest's code" }

// take counts one lookup. undo takes it back. A lookup the tenant's limit
// refuses does not count against its network.
func (l *lookupLimits) take(network netip.Prefix, tenant uuid.UUID) (undo func(), err error) {
	d, undoNetwork := l.networks.Take(network)
	if !d.Allowed {
		return nil, &tooManyLookupsError{d.RetryAfter}
	}
	d, undoTenant := l.tenants.Take(tenant)
	if !d.Allowed {
		undoNetwork()
		return nil, &tooManyLookupsError{d.RetryAfter}
	}
	return func() { undoTenant(); undoNetwork() }, nil
}

// StartPortalGuest implements POST /portal/guest. The answer is the only place
// the code is ever shown: the database holds its keyed hash.
func (h *handler) StartPortalGuest(w http.ResponseWriter, r *http.Request) {
	var in portalapi.PortalGuestRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.fail(w, r, fmt.Errorf("portal: decode a checked body: %w", err))
		return
	}
	var (
		tenant, principal uuid.UUID
		session           string
		code              = guestcode.New()
	)
	err := h.inSite(r, true, func(ctx context.Context, tx pgx.Tx, s site) error {
		tenant = s.tenant
		if !s.settings.MethodOn(externalaccess.MethodGuest) {
			return errNotFound
		}
		if c := s.settings.Consent; c.Text != "" && (in.ConsentVersion == nil || *in.ConsentVersion != c.Version) {
			return errConsent
		}
		if err := h.spendPuzzle(ctx, tx, s.tenant, in.Puzzle, in.Solution); err != nil {
			return err
		}
		var (
			identity uuid.UUID
			err      error
		)
		principal, identity, err = createPerson(ctx, tx, s.tenant, address{}, person{
			method: externalaccess.MethodGuest, subject: h.GuestKey.Subject(s.tenant, code), state: stateUnused, name: guestName,
		})
		if err != nil {
			return err
		}
		if err := recordConsent(ctx, tx, s, identity); err != nil {
			return err
		}
		session, err = h.newSession(ctx, tx, s.tenant, identity, guestSession)
		return err
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.logSignIn(r.Context(), "outside user registered", tenant, principal, externalaccess.MethodGuest, stateUnused)
	http.SetCookie(w, portalcookie.Cookie(session))
	reply(w, http.StatusCreated, portalapi.PortalGuest{Code: code})
}

// LookUpPortalGuest implements POST /portal/guest/lookup. Every code that
// opens nothing gets the same answer, and its puzzle stays spent, or one
// puzzle would buy any number of guesses.
func (h *handler) LookUpPortalGuest(w http.ResponseWriter, r *http.Request) {
	var in portalapi.PortalGuestLookup
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.fail(w, r, fmt.Errorf("portal: decode a checked body: %w", err))
		return
	}
	network, _ := h.Hosts.Client(r) // edge let only trusted peers through
	var (
		tenant, principal uuid.UUID
		session           string
		undo              func()
	)
	err := h.inSite(r, true, func(ctx context.Context, tx pgx.Tx, s site) error {
		tenant = s.tenant
		if !s.settings.MethodOn(externalaccess.MethodGuest) {
			return errNotFound
		}
		if err := h.spendPuzzle(ctx, tx, s.tenant, in.Puzzle, in.Solution); err != nil {
			return err
		}
		var err error
		if undo, err = h.lookups.take(network, s.tenant); err != nil {
			return err // rolls the spent puzzle back
		}
		var identity uuid.UUID
		principal, identity, err = h.findGuest(ctx, tx, s.tenant, in.Code)
		if err != nil || identity == uuid.Nil {
			return err // no guest is no error here: the spent puzzle has to commit
		}
		session, err = h.sessionOfLiveCode(ctx, tx, s.tenant, identity, in.Code)
		return err
	})
	if err != nil && undo != nil {
		undo() // our failure, not a try
	}
	if err == nil && session == "" {
		err = errCode
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.logSignIn(r.Context(), "outside user signed in", tenant, principal, externalaccess.MethodGuest, string(portalapi.SignedIn))
	http.SetCookie(w, portalcookie.Cookie(session))
	reply(w, http.StatusOK, portalapi.PortalSignIn{Status: portalapi.SignedIn})
}

// stillGuestSQL reads the identity again by the code that was looked up.
const stillGuestSQL = `SELECT 1 FROM external_identity WHERE tenant_id = $1 AND id = $2 AND subject = $3 AND state = 'active'`

// sessionOfLiveCode opens a session for the guest a code was found for, or
// returns "" when the code was replaced, cancelled or claimed meanwhile
// (TICK-1726).
//
// The session's foreign key locks the identity's row, and a change of subject
// needs that row to itself because subject is in a unique constraint, so one
// waits for the other. If the change was first, the read below finds nothing.
// If this was, the change deletes the session in a later statement. FOR SHARE
// can't take the lock instead: nava_portal's update policy covers only company
// sign-ins, so it would find no guest.
func (h *handler) sessionOfLiveCode(ctx context.Context, tx pgx.Tx, tenant, identity uuid.UUID, typed string) (session string, err error) {
	code, _ := guestcode.Read(typed)
	sp, err := tx.Begin(ctx) // the spent puzzle has to commit without the session
	if err != nil {
		return "", fmt.Errorf("portal: savepoint: %w", err)
	}
	if session, err = h.newSession(ctx, sp, tenant, identity, guestSession); err != nil {
		return "", err
	}
	var one int
	switch err := sp.QueryRow(ctx, stillGuestSQL, tenant, identity, h.GuestKey.Subject(tenant, code)).Scan(&one); {
	case errors.Is(err, pgx.ErrNoRows):
		if err := sp.Rollback(ctx); err != nil {
			return "", fmt.Errorf("portal: drop session: %w", err)
		}
		return "", nil
	case err != nil:
		return "", fmt.Errorf("portal: read guest again: %w", err)
	}
	if err := sp.Commit(ctx); err != nil {
		return "", fmt.Errorf("portal: release savepoint: %w", err)
	}
	return session, nil
}

func (h *handler) spendPuzzle(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, puzzle, solution string) error {
	p, ok := h.CodeKey.checkPuzzle(tenant, puzzle, solution)
	if !ok {
		return errProof
	}
	return spendProof(ctx, tx, tenant, p)
}

// findGuestSQL accepts a guest who raised their ticket. Whether the ticket
// still opens is for nava-core's session check: this role can't read tickets.
const findGuestSQL = `
SELECT i.principal_id, i.id
FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
WHERE i.tenant_id = $1 AND i.method = 'guest' AND i.connection_id IS NULL AND i.subject = $2
  AND i.state = 'active' AND p.enabled AND p.deleted_at IS NULL`

// findGuest returns whom a typed code opens, or no ids. It asks the database
// for a code that can't be one too, so that it takes as long as a wrong one.
func (h *handler) findGuest(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typed string) (principal, identity uuid.UUID, err error) {
	code, ok := guestcode.Read(typed)
	err = tx.QueryRow(ctx, findGuestSQL, tenant, h.GuestKey.Subject(tenant, code)).Scan(&principal, &identity)
	switch {
	case errors.Is(err, pgx.ErrNoRows), err == nil && !ok:
		return uuid.Nil, uuid.Nil, nil
	case err != nil:
		return uuid.Nil, uuid.Nil, fmt.Errorf("portal: find guest: %w", err)
	}
	return principal, identity, nil
}

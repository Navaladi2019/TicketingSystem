package portalsession

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/guestticket"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Session is what the database says of one session on one host.
type Session struct {
	// TenantID is the row's own: it, not the cookie's, is the request's tenant.
	TenantID    uuid.UUID
	IdentityID  uuid.UUID
	PrincipalID uuid.UUID
	Method      string
	EmailDomain string // empty when the identity has none
	State       string // external_identity.state

	TenantState string
	AddressLive bool // the host is this tenant's live portal address
	// CustomerDisabled: a customer company that is off is the identity's own,
	// has its email domain, or owns the connection it came through.
	CustomerDisabled bool
	// ConnectionDisabled: it came through a company connection that is off.
	ConnectionDisabled bool
	// CompanyOnly: an emailed-code session at a domain of a customer company
	// whose people may only sign in through its own connection.
	CompanyOnly      bool
	PrincipalKind    string
	PrincipalEnabled bool
	Expired          bool // expires_at has passed
	Idle             bool // not used for 12 hours
	Stale            bool // idle_at is 5 minutes old
	Settings         externalaccess.Settings
	// GuestTicket is the one ticket of a guest who has raised it, else nil.
	GuestTicket *identity.GuestTicket
}

// refusal names the first recheck the session fails (ADR-017 D5), or "". The
// name is for the log; the caller gets one answer for all of them.
func (s Session) refusal() string {
	switch {
	case s.TenantState != identity.TenantStateActive:
		return "tenant not active"
	case !s.AddressLive:
		return "not this tenant's address"
	case !s.Settings.Enabled:
		return "outside access off"
	case !s.Settings.MethodOn(s.Method):
		return "sign-in method off"
	case s.EmailDomain != "" && s.Settings.DomainBlocked(s.EmailDomain):
		return "domain blocked"
	case s.CustomerDisabled:
		return "customer disabled"
	case s.ConnectionDisabled:
		return "connection disabled"
	case s.CompanyOnly:
		return "company sign-in only"
	case s.State != stateActive && !s.unusedGuest():
		return "identity not active"
	case s.PrincipalKind != identity.PrincipalKindExternal:
		return "principal not external"
	case !s.PrincipalEnabled:
		return "principal disabled"
	case s.Expired:
		return "session expired"
	case s.Idle:
		return "session idle"
	}
	return ""
}

const (
	stateActive = "active"
	stateUnused = "unused" // a guest who has not raised their ticket (ADR-017 D12)
)

func (s Session) unusedGuest() bool {
	return s.Method == externalaccess.MethodGuest && s.State == stateUnused
}

// Store finds a session and marks it used. Check returns the session of tok
// with the reason it is refused, "" when it holds; found is false when there
// is no such row. An error means it could not decide.
type Store interface {
	Check(ctx context.Context, tok portalcookie.Token, host string) (s Session, refusal string, found bool, err error)
}

// PGStore is the PostgreSQL Store, on the nava_app pool.
type PGStore struct{ Pool *pgxpool.Pool }

// checkSQL reads everything the recheck needs in one statement: tenant $1,
// token hash $2, host $3. Row-level security limits every table to the
// transaction's tenant; the joins on tenant_id hold it too. All times are the
// database's. A customer has at most one enabled connection
// (external_connection_one_enabled), so the last join adds no row.
const checkSQL = `SELECT s.tenant_id, i.id, i.principal_id, i.method, coalesce(i.email_domain, ''), i.state,
	t.state, a.host IS NOT NULL, (i.customer_id IS NOT NULL AND c.enabled IS NOT TRUE) OR dc.enabled IS FALSE
		OR (i.method = 'oidc' AND nc.enabled IS FALSE),
	i.method = 'oidc' AND n.enabled IS NOT TRUE, i.method = 'email' AND o.id IS NOT NULL,
	p.kind, p.enabled,
	s.expires_at <= now(), s.idle_at <= now() - interval '12 hours', s.idle_at <= now() - interval '5 minutes',
	x.doc
FROM external_session s
JOIN tenants t ON t.id = s.tenant_id
JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
LEFT JOIN portal_address a ON a.tenant_id = s.tenant_id AND a.host = $3 AND a.retired_at IS NULL
LEFT JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain
LEFT JOIN external_customer dc ON dc.tenant_id = d.tenant_id AND dc.id = d.customer_id
LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id
LEFT JOIN external_customer nc ON nc.tenant_id = n.tenant_id AND nc.id = n.customer_id
LEFT JOIN external_connection o ON o.tenant_id = d.tenant_id AND o.customer_id = d.customer_id AND o.enabled AND o.sso_only
LEFT JOIN external_access_settings x ON x.tenant_id = s.tenant_id
WHERE s.tenant_id = $1 AND s.token_hash = $2`

// touchSQL repeats the age test, so of two requests at once one writes.
const touchSQL = `UPDATE external_session SET idle_at = now()
WHERE tenant_id = $1 AND token_hash = $2 AND idle_at <= now() - interval '5 minutes'`

const endSQL = `DELETE FROM external_session WHERE tenant_id = $1 AND token_hash = $2`

// ticketGone refuses a guest whose ticket no longer opens (ADR-017-E2 E2-4).
const ticketGone = "guest ticket not live"

// Check implements Store. A refused session is not marked used. That of a
// guest whose ticket no longer opens is deleted too.
func (st PGStore) Check(ctx context.Context, tok portalcookie.Token, host string) (Session, string, bool, error) {
	var (
		s     Session
		why   string
		found bool
	)
	err := tenancy.InTenantTx(ctx, st.Pool, tok.TenantID, func(tx pgx.Tx) error {
		var doc []byte
		b := &pgx.Batch{}
		b.Queue(checkSQL, tok.TenantID, tok.TokenHash[:], host).QueryRow(func(row pgx.Row) error {
			err := row.Scan(&s.TenantID, &s.IdentityID, &s.PrincipalID, &s.Method, &s.EmailDomain, &s.State,
				&s.TenantState, &s.AddressLive, &s.CustomerDisabled, &s.ConnectionDisabled, &s.CompanyOnly, &s.PrincipalKind, &s.PrincipalEnabled,
				&s.Expired, &s.Idle, &s.Stale, &doc)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			found = err == nil
			return err
		})
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return fmt.Errorf("read session: %w", err)
		}
		if !found {
			return nil
		}
		var err error
		if s.Settings, err = externalaccess.ParseSettings(doc); err != nil {
			return err
		}
		if why = s.refusal(); why != "" {
			return nil
		}
		if s.Method == externalaccess.MethodGuest && s.State == stateActive {
			t, live, err := guestticket.Find(ctx, tx, s.PrincipalID, s.Settings.ExposedTypes())
			if err != nil {
				return err
			}
			if !live {
				why = ticketGone
				if _, err := tx.Exec(ctx, endSQL, s.TenantID, tok.TokenHash[:]); err != nil {
					return fmt.Errorf("end session: %w", err)
				}
				return nil // commits the delete
			}
			s.GuestTicket = &identity.GuestTicket{EntityType: t.EntityType, ID: t.ID, Number: t.Number}
		}
		if !s.Stale {
			return nil
		}
		if _, err := tx.Exec(ctx, touchSQL, s.TenantID, tok.TokenHash[:]); err != nil {
			return fmt.Errorf("mark session used: %w", err)
		}
		return nil
	}, tenancy.BeginInFirstBatch())
	if err != nil {
		return Session{}, "", false, fmt.Errorf("portalsession: %w", err)
	}
	return s, why, found, nil
}

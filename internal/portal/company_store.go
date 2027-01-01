package portal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/portalapi"
	"github.com/Navaladi2019/TicketingSystem/internal/sharedissuer"
)

// connection is a row of external_connection.
type connection struct {
	Company
	customer  *uuid.UUID // nil for the tenant's own sign-in
	admitsNew bool
	enabled   bool // it and its customer company, if it has one
}

const connectionSQL = `
SELECT n.issuer, n.client_id, COALESCE(n.client_secret_ref, ''), n.customer_id, COALESCE(n.admits_new_people, false),
       n.enabled AND COALESCE(c.enabled, true)
FROM external_connection n
LEFT JOIN external_customer c ON c.tenant_id = n.tenant_id AND c.id = n.customer_id
WHERE n.tenant_id = $1 AND n.id = $2`

func findConnection(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (connection, bool, error) {
	c := connection{Company: Company{TenantID: tenant, ID: id}}
	switch err := tx.QueryRow(ctx, connectionSQL, tenant, id).Scan(&c.Issuer, &c.ClientID, &c.SecretRef, &c.customer, &c.admitsNew, &c.enabled); {
	case errors.Is(err, pgx.ErrNoRows):
		return connection{}, false, nil
	case err != nil:
		return connection{}, false, fmt.Errorf("portal: read connection: %w", err)
	}
	c.OrgClaim, _ = sharedissuer.Lookup(c.Issuer)
	return c, true, nil
}

// usableConnection is the connection and whether people can sign in through it
// now (E3-1).
func usableConnection(ctx context.Context, tx pgx.Tx, s site, id uuid.UUID) (connection, bool, error) {
	c, found, err := findConnection(ctx, tx, s.tenant, id)
	return c, found && c.enabled && s.settings.MethodOn(externalaccess.MethodOIDC), err
}

// A customer company has at most one enabled connection
// (external_connection_one_enabled), so this finds at most one row.
const domainConnectionSQL = `
SELECT n.id
FROM external_customer_domain d
JOIN external_customer c ON c.tenant_id = d.tenant_id AND c.id = d.customer_id AND c.enabled
JOIN external_connection n ON n.tenant_id = d.tenant_id AND n.customer_id = d.customer_id AND n.enabled
WHERE d.tenant_id = $1 AND d.domain = $2`

// connectionOf is the connection the address's domain leads to, or uuid.Nil
// (E3-2). It runs its query for every address.
func connectionOf(ctx context.Context, tx pgx.Tx, s site, a address) (uuid.UUID, error) {
	var id uuid.UUID
	switch err := tx.QueryRow(ctx, domainConnectionSQL, s.tenant, a.domain).Scan(&id); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, nil
	case err != nil:
		return uuid.Nil, fmt.Errorf("portal: read the domain's connection: %w", err)
	}
	if !s.settings.MethodOn(externalaccess.MethodOIDC) || s.settings.DomainBlocked(a.domain) {
		return uuid.Nil, nil
	}
	return id, nil
}

const buttonsSQL = `SELECT id::text, label FROM external_connection WHERE tenant_id = $1 AND enabled AND listed ORDER BY label, id`

// buttons are the company sign-ins the page shows (E3-3).
func buttons(ctx context.Context, tx pgx.Tx, s site) ([]portalapi.PortalSignInButton, error) {
	out := []portalapi.PortalSignInButton{}
	if !s.settings.MethodOn(externalaccess.MethodOIDC) {
		return out, nil
	}
	rows, err := tx.Query(ctx, buttonsSQL, s.tenant)
	if err != nil {
		return nil, fmt.Errorf("portal: read sign-in buttons: %w", err)
	}
	var b portalapi.PortalSignInButton
	if _, err := pgx.ForEachRow(rows, []any{&b.Id, &b.Label}, func() error { out = append(out, b); return nil }); err != nil {
		return nil, fmt.Errorf("portal: read sign-in buttons: %w", err)
	}
	return out, nil
}

// login is what external_login_state keeps of one attempt.
type login struct {
	nonce, verifier string
	consent         *string // the version accepted; nil when there was no text
}

const (
	startLoginSQL = `
INSERT INTO external_login_state (tenant_id, connection_id, state_hash, browser_hash, nonce, code_verifier, consent_version, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, now() + interval '10 minutes')`

	// useLoginSQL is one conditional update, so of two callbacks at once the
	// second waits and changes no row.
	useLoginSQL = `
UPDATE external_login_state SET used_at = now()
WHERE tenant_id = $1 AND connection_id = $2 AND state_hash = $3 AND browser_hash = $4 AND used_at IS NULL AND expires_at > now()
RETURNING nonce, code_verifier, consent_version`
)

func startLogin(ctx context.Context, tx pgx.Tx, tenant, connection uuid.UUID, state, browser [sha256.Size]byte, l login) error {
	if _, err := tx.Exec(ctx, startLoginSQL, tenant, connection, state[:], browser[:], l.nonce, l.verifier, l.consent); err != nil {
		return fmt.Errorf("portal: write sign-in state: %w", err)
	}
	return nil
}

func useLogin(ctx context.Context, tx pgx.Tx, tenant, connection uuid.UUID, state, browser [sha256.Size]byte) (login, error) {
	var l login
	switch err := tx.QueryRow(ctx, useLoginSQL, tenant, connection, state[:], browser[:]).Scan(&l.nonce, &l.verifier, &l.consent); {
	case errors.Is(err, pgx.ErrNoRows):
		return login{}, refusedError(reasonState)
	case err != nil:
		return login{}, fmt.Errorf("portal: use sign-in state: %w", err)
	}
	return l, nil
}

const acceptedDomainSQL = `
SELECT EXISTS (SELECT 1 FROM external_customer_domain WHERE tenant_id = $1 AND customer_id = $2::uuid AND domain = $3),
       EXISTS (SELECT 1 FROM external_customer_domain WHERE tenant_id = $1 AND customer_id = $2::uuid AND domain = $4),
       EXISTS (SELECT 1 FROM external_customer_domain d JOIN external_customer c ON c.tenant_id = d.tenant_id AND c.id = d.customer_id
               WHERE d.tenant_id = $1 AND d.domain = $3 AND NOT c.enabled)`

// domainAccepted applies the rules about the address and the organisation that
// manages the account (E3-4 step 4, E3-8).
func domainAccepted(ctx context.Context, tx pgx.Tx, s site, c connection, a address, organization string) (bool, error) {
	org, err := externalaccess.NormalizeDomain(organization)
	if err != nil {
		org = "" // no accepted domain is empty, so it matches none
	}
	var own, managed, off bool
	if err := tx.QueryRow(ctx, acceptedDomainSQL, s.tenant, c.customer, a.domain, org).Scan(&own, &managed, &off); err != nil {
		return false, fmt.Errorf("portal: read accepted domains: %w", err)
	}
	if off || s.settings.DomainBlocked(a.domain) {
		return false, nil
	}
	if c.customer == nil {
		return true, nil
	}
	_, shared := sharedissuer.Lookup(c.Issuer)
	return own && (!shared || managed), nil
}

const companyPersonSQL = `
SELECT i.id, i.principal_id, i.state, COALESCE(p.enabled AND p.deleted_at IS NULL, false),
       COALESCE(p.email, ''), COALESCE(i.email_domain, '')
FROM external_identity i
LEFT JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
WHERE i.tenant_id = $1 AND i.method = 'oidc' AND i.connection_id = $2 AND i.subject = $3`

const (
	saveEmailSQL  = `UPDATE principals SET email = $3 WHERE tenant_id = $1 AND id = $2`
	saveDomainSQL = `UPDATE external_identity SET email_domain = $3 WHERE tenant_id = $1 AND id = $2`
)

// saveAddress replaces the saved address and domain by those of now, each only
// if it differs, and reports whether any did (ADR-017-E5 E5-1). The switches
// on a mail domain read what is saved here.
func saveAddress(ctx context.Context, tx pgx.Tx, tenant, principal, identity uuid.UUID, savedEmail, savedDomain string, now address) (bool, error) {
	changed := false
	for _, u := range []struct {
		sql, saved, now string
		id              uuid.UUID
	}{
		{saveEmailSQL, savedEmail, now.full, principal},
		{saveDomainSQL, savedDomain, now.domain, identity},
	} {
		if u.saved == u.now {
			continue
		}
		tag, err := tx.Exec(ctx, u.sql, tenant, u.id, u.now)
		if err != nil {
			return false, fmt.Errorf("portal: save changed address: %w", err)
		}
		// Row-level security hides a row without an error. The session would
		// then run under the old domain.
		if n := tag.RowsAffected(); n != 1 {
			return false, fmt.Errorf("portal: save changed address: %d rows updated, want 1", n)
		}
		changed = true
	}
	return changed, nil
}

// newPersonState is the state of someone new, or false when they are not let
// in (E3-8). An invitation to the same address counts for nothing: the address
// does not prove who they are.
func (c connection) newPersonState(s externalaccess.Settings) (string, bool) {
	switch {
	case c.customer != nil, c.admitsNew, s.Registration == externalaccess.RegistrationOpen:
		return stateActive, true
	case s.Registration == externalaccess.RegistrationApproval:
		return statePending, true
	}
	return "", false
}

// signInCompany signs in whom the company named, by the rules as they stand
// now, which the caller's lock holds still. asked is the connection as it was
// when the company was asked. A refusal is a refusedError and writes nothing.
func (h *handler) signInCompany(ctx context.Context, tx pgx.Tx, s site, asked connection, accepted *string, p CompanyPerson) (signedIn, error) {
	c, ok, err := usableConnection(ctx, tx, s, asked.ID)
	if err != nil {
		return signedIn{}, err
	}
	// Until someone has signed in, the operator may point a connection at
	// another issuer. What the old one said then counts for nothing.
	if !ok || c.Issuer != asked.Issuer || c.ClientID != asked.ClientID {
		return signedIn{}, refusedError(reasonConnectionOff)
	}
	a, ok := readAddress(p.Email)
	if ok {
		if ok, err = domainAccepted(ctx, tx, s, c, a, p.Organization); err != nil {
			return signedIn{}, err
		}
	}
	if !ok {
		return signedIn{}, refusedError(reasonDomain)
	}

	// Two first sign-ins at once make one person.
	if err := lock(ctx, tx, "portal_company_sign_in", s.tenant, c.ID.String()+":"+p.Subject); err != nil {
		return signedIn{}, err
	}
	var (
		out      signedIn
		identity uuid.UUID
		enabled  bool
		email    string // as saved, like domain
		domain   string
		moved    bool
	)
	switch err := tx.QueryRow(ctx, companyPersonSQL, s.tenant, c.ID, p.Subject).Scan(&identity, &out.principal, &out.state, &enabled, &email, &domain); {
	case errors.Is(err, pgx.ErrNoRows):
		if out.state, out.registered = c.newPersonState(s.settings); !out.registered {
			return signedIn{}, refusedError(reasonPerson)
		}
	case err != nil:
		return signedIn{}, fmt.Errorf("portal: read company person: %w", err)
	case !enabled || out.state != stateActive && out.state != statePending:
		return signedIn{}, refusedError(reasonPerson)
	}
	if t := s.settings.Consent; t.Text != "" && (accepted == nil || *accepted != t.Version) {
		return signedIn{}, refusedError(reasonConsent)
	}
	if out.registered {
		out.principal, identity, err = createPerson(ctx, tx, s.tenant, a, person{
			method: externalaccess.MethodOIDC, connection: &c.ID, subject: p.Subject, customer: c.customer, state: out.state,
		})
	} else {
		moved, err = saveAddress(ctx, tx, s.tenant, out.principal, identity, email, domain, a)
	}
	if err != nil {
		return signedIn{}, err
	}
	if out.session, err = h.startSession(ctx, tx, s, identity, out.state, companySession); err != nil {
		return signedIn{}, err
	}
	if moved {
		h.Log.LogAttrs(ctx, slog.LevelInfo, "outside user address changed",
			slog.String("tenant_id", s.tenant.String()), slog.String("connection_id", c.ID.String()), slog.String("principal_id", out.principal.String()))
	}
	return out, nil
}

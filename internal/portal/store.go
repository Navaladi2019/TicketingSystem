package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

// States of external_identity that a sign-in makes or accepts.
const (
	stateActive  = "active"
	statePending = "pending"
)

// RowQuerier is the part of a connection AssertRole needs.
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AssertRole refuses to run unless the connection is nava_portal without
// BYPASSRLS or SUPERUSER: the service faces the open internet, and row-level
// security is what keeps it out of everything else. Errors name the role,
// never the URL.
func AssertRole(ctx context.Context, db RowQuerier) error {
	var role string
	var ok bool
	err := db.QueryRow(ctx, `SELECT current_user::text,
		current_user = 'nava_portal' AND NOT rolbypassrls AND NOT rolsuper
		FROM pg_roles WHERE rolname = current_user`).Scan(&role, &ok)
	if err != nil {
		return errors.New("cannot verify the database role of nava-portal")
	}
	if !ok {
		return fmt.Errorf("nava-portal must connect as nava_portal without BYPASSRLS or SUPERUSER; connected as %q", role)
	}
	return nil
}

// spendProofSQL is one statement, so a puzzle cannot expire between the check
// and the insert, and of two uses at once one waits and inserts nothing. The
// row outlives the puzzle by five minutes: after nava-purge deletes it, the
// expiry refuses the puzzle. No conflict target and no RETURNING: both need
// SELECT, which nava_portal does not have.
const spendProofSQL = `
INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at)
SELECT $1::uuid, $2::bytea, $3::timestamptz + interval '5 minutes' WHERE now() < $3::timestamptz
ON CONFLICT DO NOTHING`

func spendProof(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, p proof) error {
	tag, err := tx.Exec(ctx, spendProofSQL, tenant, p.hash[:], p.expires)
	if err != nil {
		return fmt.Errorf("portal: spend bot proof: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errProof
	}
	return nil
}

// lockSQL makes requests about one address of one tenant take turns.
const lockSQL = `SELECT pg_advisory_xact_lock(hashtextextended($1::text || ':' || $2::text || ':' || $3::text, 0))`

func lock(ctx context.Context, tx pgx.Tx, what string, tenant uuid.UUID, address string) error {
	if _, err := tx.Exec(ctx, lockSQL, what, tenant.String(), address); err != nil {
		return fmt.Errorf("portal: lock address: %w", err)
	}
	return nil
}

// visitor is what the tenant's rows say about one address.
type visitor struct {
	identity  *uuid.UUID
	principal *uuid.UUID
	state     string
	disabled  bool // the person or their customer is switched off

	invitation *uuid.UUID // a live one
	customer   *uuid.UUID // the identity's; for a new person the invitation's, else the domain's
	accepted   bool       // the domain belongs to a customer
}

const visitorSQL = `
SELECT i.id, i.principal_id, COALESCE(i.state, ''),
       COALESCE(NOT p.enabled OR p.deleted_at IS NOT NULL, i.id IS NOT NULL) OR COALESCE(NOT c.enabled, false),
       v.id, c.id, d.domain IS NOT NULL
FROM (SELECT $1::uuid AS tenant_id) t
LEFT JOIN external_identity i ON i.tenant_id = t.tenant_id AND i.method = 'email' AND i.connection_id IS NULL AND i.subject = $2
LEFT JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
LEFT JOIN external_invitation v ON v.tenant_id = t.tenant_id AND v.email = $2
      AND v.used_at IS NULL AND v.withdrawn_at IS NULL AND v.expires_at > now()
LEFT JOIN external_customer_domain d ON d.tenant_id = t.tenant_id AND d.domain = $3
LEFT JOIN external_customer c ON c.tenant_id = t.tenant_id
      AND c.id = CASE WHEN i.id IS NOT NULL THEN i.customer_id ELSE COALESCE(v.customer_id, d.customer_id) END`

func findVisitor(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, a address) (visitor, error) {
	var v visitor
	if err := tx.QueryRow(ctx, visitorSQL, tenant, a.full, a.domain).Scan(
		&v.identity, &v.principal, &v.state, &v.disabled, &v.invitation, &v.customer, &v.accepted); err != nil {
		return visitor{}, fmt.Errorf("portal: read address: %w", err)
	}
	return v, nil
}

// admitted applies the table of who gets a code, which is also who may sign in
// (ADR-017 D10, RFC-039 section 7). known people have no daily cap.
func (v visitor) admitted(s externalaccess.Settings, a address) (ok, known bool) {
	switch {
	case !s.MethodOn(externalaccess.MethodEmail), s.DomainBlocked(a.domain), v.disabled:
		return false, false
	case v.identity != nil && v.state != stateActive && v.state != statePending:
		return false, false // retired: nothing here brings it back
	case v.state == stateActive, v.invitation != nil:
		return true, true
	}
	return v.accepted || s.Registration == externalaccess.RegistrationApproval || s.Registration == externalaccess.RegistrationOpen, false
}

// recentSQL counts by the database's clock, which also dates the rows, so the
// purge never deletes one that still counts. Requests over the limit do not
// count.
const recentSQL = `
SELECT count(*) FILTER (WHERE created_at > now() - interval '1 minute') >= 1 OR count(*) >= 10
FROM external_challenge
WHERE tenant_id = $1 AND address_key = $2 AND NOT over_limit AND created_at > now() - interval '24 hours'`

const challengeSQL = `
INSERT INTO external_challenge (tenant_id, id, address_key, code_hmac, browser_hash, over_limit, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, now() + interval '10 minutes')`

const (
	dayInsertSQL = `INSERT INTO external_code_day (tenant_id, day) VALUES ($1, (now() AT TIME ZONE 'UTC')::date) ON CONFLICT DO NOTHING`
	dayLockSQL   = `SELECT new_codes FROM external_code_day WHERE tenant_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date FOR UPDATE`
	dayUpdateSQL = `UPDATE external_code_day SET new_codes = new_codes + $2, all_codes = all_codes + $3 WHERE tenant_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date`
)

// challenge writes the row of one request for a code and reports whether the
// code is to be mailed. It runs every statement for every address.
func (h *handler) challenge(ctx context.Context, tx pgx.Tx, s site, a address, browser [sha256.Size]byte, code string) (bool, error) {
	if err := lock(ctx, tx, "portal_code", s.tenant, a.key); err != nil {
		return false, err
	}
	var over bool
	if err := tx.QueryRow(ctx, recentSQL, s.tenant, a.key).Scan(&over); err != nil {
		return false, fmt.Errorf("portal: count codes: %w", err)
	}
	v, err := findVisitor(ctx, tx, s.tenant, a)
	if err != nil {
		return false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, fmt.Errorf("portal: challenge id: %w", err)
	}
	mac := h.CodeKey.codeHMAC(s.tenant, id, a.full, code)
	if _, err := tx.Exec(ctx, challengeSQL, s.tenant, id, a.key, mac[:], browser[:], over); err != nil {
		return false, fmt.Errorf("portal: write challenge: %w", err)
	}

	// Last, because everyone at this tenant shares the row.
	if _, err := tx.Exec(ctx, dayInsertSQL, s.tenant); err != nil {
		return false, fmt.Errorf("portal: open the day: %w", err)
	}
	var used int
	if err := tx.QueryRow(ctx, dayLockSQL, s.tenant).Scan(&used); err != nil {
		return false, fmt.Errorf("portal: read the day: %w", err)
	}
	limit := h.NewCodesPerDay
	if own := s.settings.NewCodesPerDay; own != nil {
		limit = min(limit, *own)
	}
	ok, known := v.admitted(s.settings, a)
	send := ok && !over && (known || used < limit)
	newCodes, allCodes := 0, 0
	if send {
		allCodes = 1
		if !known {
			newCodes = 1
		}
	}
	if _, err := tx.Exec(ctx, dayUpdateSQL, s.tenant, newCodes, allCodes); err != nil {
		return false, fmt.Errorf("portal: count the code: %w", err)
	}
	return send, nil
}

// signedIn is what a verification did. refused means the code was wrong and
// the try is counted; every other refusal is an error and writes nothing.
type signedIn struct {
	refused    bool
	registered bool
	principal  uuid.UUID
	state      string
	session    string // the cookie's value; empty while pending
}

// trySQL takes one try, at the newest code this browser asked for at this
// address. The row lock makes simultaneous tries take turns, and the WHERE is
// checked again after the wait, so a sixth is refused.
const trySQL = `
UPDATE external_challenge SET attempts = attempts + 1
WHERE tenant_id = $1 AND id = (
        SELECT id FROM external_challenge
        WHERE tenant_id = $1 AND address_key = $2 AND browser_hash = $3 AND NOT over_limit
        ORDER BY created_at DESC, id DESC LIMIT 1)
  AND attempts < 5 AND used_at IS NULL AND expires_at > now()
RETURNING id, code_hmac`

const (
	useCodeSQL       = `UPDATE external_challenge SET used_at = now() WHERE tenant_id = $1 AND id = $2`
	useInvitationSQL = `UPDATE external_invitation SET used_at = now() WHERE tenant_id = $1 AND id = $2`
	principalSQL     = `INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, $2, 'external', $3, true, now())`
	identitySQL      = `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
VALUES ($1, $2, $3, 'email', $4, $5, $6, $7)`
	consentSQL    = `INSERT INTO external_consent (tenant_id, identity_id, version) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	sessionSQL    = `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at) VALUES ($1, $2, $3, now() + interval '168 hours', now())`
	endSessionSQL = `DELETE FROM external_session WHERE tenant_id = $1 AND token_hash = $2`
)

// signIn checks code, and decides again whether the address may sign in by the
// rules as they stand now, which the caller's lock holds still. s.settings
// must have been read under it.
func (h *handler) signIn(ctx context.Context, tx pgx.Tx, s site, a address, browser [sha256.Size]byte, code string) (signedIn, error) {
	// Two first sign-ins at once make one person.
	if err := lock(ctx, tx, "portal_sign_in", s.tenant, a.full); err != nil {
		return signedIn{}, err
	}
	v, err := findVisitor(ctx, tx, s.tenant, a)
	if err != nil {
		return signedIn{}, err
	}
	var (
		challenge uuid.UUID
		want      []byte
	)
	switch err := tx.QueryRow(ctx, trySQL, s.tenant, a.key, browser[:]).Scan(&challenge, &want); {
	case errors.Is(err, pgx.ErrNoRows):
		return signedIn{}, errCode
	case err != nil:
		return signedIn{}, fmt.Errorf("portal: take a try: %w", err)
	}
	if ok, _ := v.admitted(s.settings, a); !ok {
		return signedIn{}, errCode // after the try, so the work is alike; the rollback takes the try back
	}
	if got := h.CodeKey.codeHMAC(s.tenant, challenge, a.full, code); !hmac.Equal(got[:], want) {
		return signedIn{refused: true}, nil
	}
	if _, err := tx.Exec(ctx, useCodeSQL, s.tenant, challenge); err != nil {
		return signedIn{}, fmt.Errorf("portal: use the code: %w", err)
	}

	out := signedIn{state: v.state}
	if v.identity == nil {
		if err := register(ctx, tx, s, a, &v); err != nil {
			return signedIn{}, err
		}
		out.registered, out.state = true, v.state
	}
	out.principal = *v.principal
	if s.settings.Consent.Text != "" {
		if _, err := tx.Exec(ctx, consentSQL, s.tenant, *v.identity, s.settings.Consent.Version); err != nil {
			return signedIn{}, fmt.Errorf("portal: record consent: %w", err)
		}
	}
	if out.state != stateActive {
		return out, nil
	}
	value, tok, err := h.SessionKey.New(s.tenant)
	if err != nil {
		return signedIn{}, err
	}
	if _, err := tx.Exec(ctx, sessionSQL, s.tenant, tok.TokenHash[:], *v.identity); err != nil {
		return signedIn{}, fmt.Errorf("portal: start session: %w", err)
	}
	out.session = value
	return out, nil
}

// register makes the principal and identity of an admitted new person and sets
// them in v. They wait for approval only when that is the one thing that lets
// them in.
func register(ctx context.Context, tx pgx.Tx, s site, a address, v *visitor) error {
	v.state = stateActive
	if v.invitation == nil && !v.accepted && s.settings.Registration == externalaccess.RegistrationApproval {
		v.state = statePending
	}
	principal, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("portal: principal id: %w", err)
	}
	identity, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("portal: identity id: %w", err)
	}
	if _, err := tx.Exec(ctx, principalSQL, s.tenant, principal, a.full); err != nil {
		return fmt.Errorf("portal: create principal: %w", err)
	}
	if _, err := tx.Exec(ctx, identitySQL, s.tenant, identity, principal, a.full, v.customer, a.domain, v.state); err != nil {
		return fmt.Errorf("portal: create identity: %w", err)
	}
	if v.invitation != nil {
		if _, err := tx.Exec(ctx, useInvitationSQL, s.tenant, *v.invitation); err != nil {
			return fmt.Errorf("portal: use invitation: %w", err)
		}
	}
	v.principal, v.identity = &principal, &identity
	return nil
}

func endSession(ctx context.Context, tx pgx.Tx, tok portalcookie.Token) error {
	if _, err := tx.Exec(ctx, endSessionSQL, tok.TenantID, tok.TokenHash[:]); err != nil {
		return fmt.Errorf("portal: end session: %w", err)
	}
	return nil
}

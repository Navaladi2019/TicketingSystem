package externalaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
)

// invitationHours is how long an invitation lives when the request does not
// say: 14 days.
const invitationHours = 14 * 24

// Invitation is one invitation. State is computed by the database's clock:
// live, used, expired or withdrawn.
type Invitation struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	CustomerID  *uuid.UUID `json:"customer_id"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UsedAt      *time.Time `json:"used_at"`
	WithdrawnAt *time.Time `json:"withdrawn_at"`
}

const invitationColumns = `id, email, customer_id,
    CASE WHEN withdrawn_at IS NOT NULL THEN 'withdrawn' WHEN used_at IS NOT NULL THEN 'used'
         WHEN expires_at > statement_timestamp() THEN 'live' ELSE 'expired' END,
    created_at, expires_at, used_at, withdrawn_at`

const stateLive = "live"

func scanInvitation(row pgx.CollectableRow) (Invitation, error) {
	var v Invitation
	err := row.Scan(&v.ID, &v.Email, &v.CustomerID, &v.State, &v.CreatedAt, &v.ExpiresAt, &v.UsedAt, &v.WithdrawnAt)
	v.CreatedAt, v.ExpiresAt = v.CreatedAt.UTC(), v.ExpiresAt.UTC()
	for _, t := range []*time.Time{v.UsedAt, v.WithdrawnAt} {
		if t != nil {
			*t = t.UTC()
		}
	}
	return v, err
}

// ListInvitations returns up to limit invitations, newest first, after the
// one with the id after (uuid.Nil for the first page).
func ListInvitations(ctx context.Context, tx pgx.Tx, tenant, after uuid.UUID, limit int) ([]Invitation, error) {
	rows, err := tx.Query(ctx, `SELECT `+invitationColumns+` FROM external_invitation
WHERE tenant_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, tenant, nullable(after), limit)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: list invitations: %w", err)
	}
	return collect(rows, scanInvitation, "list invitations")
}

// InvitationInput is the body of an invitation's POST.
type InvitationInput struct {
	Email      string // normalised
	CustomerID *uuid.UUID
	ExpiresAt  *time.Time
}

// DecodeInvitation reads {email, customer_id?, expires_at?}. A refusal is an
// *InvalidError.
func DecodeInvitation(raw json.RawMessage) (InvitationInput, error) {
	var in InvitationInput
	d := &decoder{}
	m := d.object(raw, "", "email", "customer_id", "expires_at")
	var email string
	switch {
	case m == nil:
	case m["email"] == nil:
		d.bad("/email", "required")
	case d.value(m, "email", "", &email):
		var err error
		if in.Email, _, err = NormalizeEmail(email); err != nil {
			d.bad("/email", "email")
		}
	}
	if v, ok := m["customer_id"]; ok && string(v) != "null" {
		in.CustomerID = d.id(v, "/customer_id")
	}
	if v, ok := m["expires_at"]; ok && string(v) != "null" {
		var text string
		at, err := time.Time{}, json.Unmarshal(v, &text)
		if err == nil {
			at, err = time.Parse(time.RFC3339, text)
		}
		if err != nil {
			d.bad("/expires_at", "date-time")
		} else {
			in.ExpiresAt = &at
		}
	}
	if len(d.problems) > 0 {
		slices.SortFunc(d.problems, compareProblems)
		return InvitationInput{}, &InvalidError{Problems: d.problems}
	}
	return in, nil
}

// auditedInvitation is an invitation as an entry shows it: no address.
type auditedInvitation struct {
	CustomerID *uuid.UUID `json:"customer_id"`
	ExpiresAt  time.Time  `json:"expires_at"`
	Used       bool       `json:"used"`
	Withdrawn  bool       `json:"withdrawn"`
}

func (v Invitation) audited() auditedInvitation {
	return auditedInvitation{v.CustomerID, v.ExpiresAt, v.UsedAt != nil, v.WithdrawnAt != nil}
}

// Invite invites an address, and audits it. An expired invitation to it is
// withdrawn first; a live one is ErrAlreadyInvited. When someone already signs
// in with exactly that address, the invitation is used at once, and if they
// are waiting for approval this approves them, with its own entry. It never
// enables a disabled person, and it sends no mail (S73).
func Invite(ctx context.Context, tx pgx.Tx, tenant, by uuid.UUID, in InvitationInput) (Invitation, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return Invitation{}, err
	}
	if err := checkInvitation(ctx, tx, tenant, in); err != nil {
		return Invitation{}, err
	}
	if err := withdrawExpired(ctx, tx, tenant, by, in.Email); err != nil {
		return Invitation{}, err
	}
	var (
		identity, person uuid.UUID
		state            string
	)
	err := tx.QueryRow(ctx, `SELECT id, principal_id, state FROM external_identity WHERE tenant_id = $1 AND method = 'email' AND subject = $2`,
		tenant, in.Email).Scan(&identity, &person, &state)
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, fmt.Errorf("externalaccess: read identity: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Invitation{}, fmt.Errorf("externalaccess: mint id: %w", err)
	}
	rows, err := tx.Query(ctx, `
INSERT INTO external_invitation (tenant_id, id, email, customer_id, expires_at, used_at)
VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz, statement_timestamp() + make_interval(hours => $6)), CASE WHEN $7::boolean THEN statement_timestamp() END)
RETURNING `+invitationColumns, tenant, id, in.Email, in.CustomerID, in.ExpiresAt, invitationHours, known)
	if err != nil {
		return Invitation{}, fmt.Errorf("externalaccess: insert invitation: %w", err)
	}
	v, err := one(rows, scanInvitation, "insert invitation")
	if err != nil {
		return Invitation{}, err
	}
	if err := (change{
		action: audit.ActionCreate, subject: audit.SubjectExternalInvitation, id: v.ID, by: by,
		before: struct{}{}, after: v.audited(),
	}).append(ctx, tx); err != nil {
		return Invitation{}, err
	}
	if !known || state != StatePending {
		return v, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE external_identity SET state = 'active' WHERE tenant_id = $1 AND id = $2`, tenant, identity); err != nil {
		return Invitation{}, fmt.Errorf("externalaccess: approve invited person: %w", err)
	}
	return v, auditApproval(ctx, tx, by, person)
}

// checkInvitation refuses a customer the tenant does not have and an end that
// is not in the future by the database's clock.
func checkInvitation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, in InvitationInput) error {
	var customer, future bool
	if err := tx.QueryRow(ctx, `
SELECT $2::uuid IS NULL OR EXISTS (SELECT 1 FROM external_customer WHERE tenant_id = $1 AND id = $2),
       $3::timestamptz IS NULL OR $3 > statement_timestamp()`, tenant, in.CustomerID, in.ExpiresAt).Scan(&customer, &future); err != nil {
		return fmt.Errorf("externalaccess: check invitation: %w", err)
	}
	var bad InvalidError
	if !customer {
		bad.Problems = append(bad.Problems, Problem{"/customer_id", "unknown_customer"})
	}
	if !future {
		bad.Problems = append(bad.Problems, Problem{"/expires_at", "future"})
	}
	if len(bad.Problems) > 0 {
		return &bad
	}
	return nil
}

// withdrawExpired clears the way for a new invitation to email: at most one is
// open (external_invitation_one_open).
func withdrawExpired(ctx context.Context, tx pgx.Tx, tenant, by uuid.UUID, email string) error {
	rows, err := tx.Query(ctx, `SELECT `+invitationColumns+` FROM external_invitation
WHERE tenant_id = $1 AND email = $2 AND used_at IS NULL AND withdrawn_at IS NULL`, tenant, email)
	if err != nil {
		return fmt.Errorf("externalaccess: read open invitation: %w", err)
	}
	open, err := one(rows, scanInvitation, "read open invitation")
	switch {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	case open.State == stateLive:
		return ErrAlreadyInvited
	}
	return withdraw(ctx, tx, tenant, by, open)
}

// Withdraw withdraws an invitation, and audits it. One already withdrawn is
// left as it is, with no entry. It ends no session.
func Withdraw(ctx context.Context, tx pgx.Tx, tenant, by, id uuid.UUID) error {
	if err := Lock(ctx, tx, tenant); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT `+invitationColumns+` FROM external_invitation WHERE tenant_id = $1 AND id = $2`, tenant, id)
	if err != nil {
		return fmt.Errorf("externalaccess: read invitation: %w", err)
	}
	v, err := one(rows, scanInvitation, "read invitation")
	if err != nil || v.WithdrawnAt != nil {
		return err
	}
	return withdraw(ctx, tx, tenant, by, v)
}

func withdraw(ctx context.Context, tx pgx.Tx, tenant, by uuid.UUID, v Invitation) error {
	if _, err := tx.Exec(ctx, `UPDATE external_invitation SET withdrawn_at = statement_timestamp() WHERE tenant_id = $1 AND id = $2`, tenant, v.ID); err != nil {
		return fmt.Errorf("externalaccess: withdraw invitation: %w", err)
	}
	before, after := v.audited(), v.audited()
	after.Withdrawn = true
	return change{
		action: audit.ActionUpdate, subject: audit.SubjectExternalInvitation, id: v.ID, by: by, before: before, after: after,
	}.append(ctx, tx)
}

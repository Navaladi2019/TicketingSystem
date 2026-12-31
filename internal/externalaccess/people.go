package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
)

// The states of an identity (external_identity.state).
const (
	StatePending = "pending"
	StateActive  = "active"
	StateRetired = "retired" // a guest whose ticket was moved into an account
)

// Person is one outside user: a principal of kind external and the ways they
// sign in.
type Person struct {
	ID          uuid.UUID  `json:"id"`
	Email       *string    `json:"email"`
	DisplayName *string    `json:"display_name"`
	Enabled     bool       `json:"enabled"`
	Identities  []Identity `json:"identities"`
}

// Identity is one way a person signs in.
type Identity struct {
	Method     string     `json:"method"`
	State      string     `json:"state"`
	CustomerID *uuid.UUID `json:"customer_id"`
	CreatedAt  time.Time  `json:"created_at"`
}

// personSQL joins the kind, so a staff principal is never returned.
const personSQL = `
SELECT p.id, p.email, p.display_name, p.enabled, i.method, i.state, i.customer_id, i.created_at
FROM principals p
JOIN external_identity i ON i.tenant_id = p.tenant_id AND i.principal_id = p.id
WHERE p.tenant_id = $1 AND p.kind = 'external' `

// people folds personSQL's rows, one per identity and ordered by person.
func people(rows pgx.Rows) ([]Person, error) {
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var (
			p Person
			i Identity
		)
		if err := rows.Scan(&p.ID, &p.Email, &p.DisplayName, &p.Enabled, &i.Method, &i.State, &i.CustomerID, &i.CreatedAt); err != nil {
			return nil, fmt.Errorf("externalaccess: read people: %w", err)
		}
		i.CreatedAt = i.CreatedAt.UTC()
		if len(out) == 0 || out[len(out)-1].ID != p.ID {
			out = append(out, p)
		}
		last := &out[len(out)-1]
		last.Identities = append(last.Identities, i)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("externalaccess: read people: %w", err)
	}
	return out, nil
}

// ListPeople returns up to limit outside users, newest first, after the person
// with the id after (uuid.Nil for the first page).
func ListPeople(ctx context.Context, tx pgx.Tx, tenant, after uuid.UUID, limit int) ([]Person, error) {
	rows, err := tx.Query(ctx, personSQL+`AND p.id IN (
    SELECT DISTINCT x.principal_id FROM external_identity x
    WHERE x.tenant_id = $1 AND ($2::uuid IS NULL OR x.principal_id < $2)
    ORDER BY x.principal_id DESC LIMIT $3)
ORDER BY p.id DESC, i.created_at, i.id`, tenant, nullable(after), limit)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: list people: %w", err)
	}
	return people(rows)
}

func getPerson(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (Person, error) {
	rows, err := tx.Query(ctx, personSQL+`AND p.id = $2 ORDER BY i.created_at, i.id`, tenant, id)
	if err != nil {
		return Person{}, fmt.Errorf("externalaccess: read person: %w", err)
	}
	found, err := people(rows)
	if err != nil {
		return Person{}, err
	}
	if len(found) == 0 {
		return Person{}, ErrNotFound
	}
	return found[0], nil
}

// auditedPerson is a person as an entry shows them: no address, no name.
type auditedPerson struct {
	Enabled *bool  `json:"enabled,omitempty"`
	State   string `json:"state,omitempty"`
	// GuestCode says what happened to a guest's code, never the code.
	GuestCode string `json:"guest_code,omitempty"`
}

// SetPersonEnabled enables or disables an outside user, and audits it.
// Disabling ends every session they have. A person who already is what is
// asked gets no entry. A staff id is ErrNotFound.
func SetPersonEnabled(ctx context.Context, tx pgx.Tx, tenant, by, id uuid.UUID, enabled bool) (Person, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return Person{}, err
	}
	p, err := getPerson(ctx, tx, tenant, id)
	if err != nil {
		return Person{}, err
	}
	if !enabled {
		if _, err := tx.Exec(ctx, `
DELETE FROM external_session s USING external_identity i
WHERE s.tenant_id = $1 AND i.tenant_id = $1 AND i.id = s.identity_id AND i.principal_id = $2`, tenant, id); err != nil {
			return Person{}, fmt.Errorf("externalaccess: end a person's sessions: %w", err)
		}
	}
	if p.Enabled == enabled {
		return p, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE principals SET enabled = $3 WHERE tenant_id = $1 AND id = $2 AND kind = 'external'`, tenant, id, enabled)
	if err != nil {
		return Person{}, fmt.Errorf("externalaccess: update person: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return Person{}, errors.New("externalaccess: update person: no row changed")
	}
	before := p.Enabled
	p.Enabled = enabled
	action := audit.ActionDisable
	if enabled {
		action = audit.ActionEnable
	}
	return p, change{
		action: action, subject: audit.SubjectExternalUser, id: id, by: by,
		before: auditedPerson{Enabled: &before}, after: auditedPerson{Enabled: &enabled},
	}.append(ctx, tx)
}

// ApprovePerson moves every pending identity of an outside user to active,
// and audits it. It never enables a disabled person. Nothing pending is
// ErrNotPending.
func ApprovePerson(ctx context.Context, tx pgx.Tx, tenant, by, id uuid.UUID) (Person, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return Person{}, err
	}
	if _, err := getPerson(ctx, tx, tenant, id); err != nil {
		return Person{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE external_identity SET state = 'active' WHERE tenant_id = $1 AND principal_id = $2 AND state = 'pending'`, tenant, id)
	if err != nil {
		return Person{}, fmt.Errorf("externalaccess: approve person: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Person{}, ErrNotPending
	}
	if err := auditApproval(ctx, tx, by, id); err != nil {
		return Person{}, err
	}
	return getPerson(ctx, tx, tenant, id)
}

func auditApproval(ctx context.Context, tx pgx.Tx, by, person uuid.UUID) error {
	return change{
		action: audit.ActionStateChange, subject: audit.SubjectExternalUser, id: person, by: by,
		before: auditedPerson{State: StatePending}, after: auditedPerson{State: StateActive},
	}.append(ctx, tx)
}

package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
)

// Customer is one customer company of a tenant. Domains are the accepted mail
// domains, sorted.
type Customer struct {
	ID      uuid.UUID
	Name    string
	Enabled bool
	Domains []string
	Version int64
}

const customerSQL = `
SELECT c.id, c.name, c.enabled, c.version,
       ARRAY(SELECT d.domain FROM external_customer_domain d WHERE d.tenant_id = c.tenant_id AND d.customer_id = c.id ORDER BY d.domain)
FROM external_customer c
WHERE c.tenant_id = $1 `

func scanCustomer(row pgx.CollectableRow) (Customer, error) {
	var c Customer
	err := row.Scan(&c.ID, &c.Name, &c.Enabled, &c.Version, &c.Domains)
	slices.Sort(c.Domains) // byte order, whatever the database's collation
	return c, err
}

// ListCustomers returns up to limit customers, newest first, after the
// customer with the id after (uuid.Nil for the first page).
func ListCustomers(ctx context.Context, tx pgx.Tx, tenant, after uuid.UUID, limit int) ([]Customer, error) {
	rows, err := tx.Query(ctx, customerSQL+`AND ($2::uuid IS NULL OR c.id < $2) ORDER BY c.id DESC LIMIT $3`, tenant, nullable(after), limit)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: list customers: %w", err)
	}
	return collect(rows, scanCustomer, "list customers")
}

// GetCustomer returns one customer, or ErrNotFound.
func GetCustomer(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (Customer, error) {
	rows, err := tx.Query(ctx, customerSQL+`AND c.id = $2`, tenant, id)
	if err != nil {
		return Customer{}, fmt.Errorf("externalaccess: read customer: %w", err)
	}
	return one(rows, scanCustomer, "read customer")
}

// auditedCustomer is a customer as an entry shows it. Cleared, People and
// Removed are on the after side of an entry that removed a domain: how many
// people no longer count as the customer's, how many went back to pending, and
// from which domains (the diff of a list does not say). No person is named.
// Removed sorts after the counts, so a cut entry keeps them.
type auditedCustomer struct {
	Name    string   `json:"name"`
	Enabled bool     `json:"enabled"`
	Domains []string `json:"domains"`
	Cleared *int     `json:"people_company_cleared,omitempty"`
	People  *int     `json:"people_moved_to_pending,omitempty"`
	Removed []string `json:"removed_domains,omitempty"`
}

func (c Customer) audited() auditedCustomer {
	return auditedCustomer{Name: c.Name, Enabled: c.Enabled, Domains: c.Domains}
}

// CreateCustomer adds a customer company and audits it.
func CreateCustomer(ctx context.Context, tx pgx.Tx, tenant, by uuid.UUID, in CustomerInput) (Customer, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return Customer{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Customer{}, fmt.Errorf("externalaccess: mint id: %w", err)
	}
	c := Customer{ID: id, Name: in.Name, Enabled: in.Enabled, Domains: in.Domains, Version: 1}
	if err := checkNewDomains(ctx, tx, tenant, in.Domains); err != nil {
		return Customer{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO external_customer (tenant_id, id, name, enabled, version) VALUES ($1, $2, $3, $4, 1)`,
		tenant, c.ID, c.Name, c.Enabled); err != nil {
		return Customer{}, fmt.Errorf("externalaccess: insert customer: %w", err)
	}
	if err := acceptDomains(ctx, tx, tenant, c.ID, c.Domains); err != nil {
		return Customer{}, err
	}
	return c, change{
		action: audit.ActionCreate, subject: audit.SubjectExternalCustomer, id: c.ID, by: by,
		before: struct{}{}, after: c.audited(), versionAfter: &c.Version,
	}.append(ctx, tx)
}

// UpdateCustomer replaces a customer's name, enabled and domains, and audits
// the change. A removed domain ends the sessions of everyone at it who has no
// personal invitation, and moves the active ones back to pending, in every
// registration mode. The customer's people at it no longer count as the
// customer's, unless such an invitation names the customer. Accepting it again
// changes nobody. An unchanged customer writes nothing.
func UpdateCustomer(ctx context.Context, tx pgx.Tx, tenant, by, id uuid.UUID, in CustomerInput, match Match) (Customer, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return Customer{}, err
	}
	cur, err := GetCustomer(ctx, tx, tenant, id)
	if err != nil {
		return Customer{}, err
	}
	if err := match.check(cur.Version); err != nil {
		return Customer{}, err
	}
	added, removed := missingFrom(in.Domains, cur.Domains), missingFrom(cur.Domains, in.Domains)
	if cur.Name == in.Name && cur.Enabled == in.Enabled && len(added)+len(removed) == 0 {
		return cur, nil
	}
	if err := checkNewDomains(ctx, tx, tenant, added); err != nil {
		return Customer{}, err
	}
	next := Customer{ID: id, Name: in.Name, Enabled: in.Enabled, Domains: in.Domains, Version: cur.Version + 1}
	if _, err := tx.Exec(ctx, `UPDATE external_customer SET name = $3, enabled = $4, version = $5 WHERE tenant_id = $1 AND id = $2`,
		tenant, id, next.Name, next.Enabled, next.Version); err != nil {
		return Customer{}, fmt.Errorf("externalaccess: update customer: %w", err)
	}
	after := next.audited()
	if len(removed) > 0 {
		moved, cleared, err := removeDomains(ctx, tx, tenant, id, removed)
		if err != nil {
			return Customer{}, err
		}
		after.People, after.Cleared, after.Removed = &moved, &cleared, removed
	}
	if err := acceptDomains(ctx, tx, tenant, id, added); err != nil {
		return Customer{}, err
	}
	return next, change{
		action: audit.ActionUpdate, subject: audit.SubjectExternalCustomer, id: id, by: by,
		before: cur.audited(), after: after, versionBefore: &cur.Version, versionAfter: &next.Version,
	}.append(ctx, tx)
}

// checkNewDomains refuses a public mail domain while public_domains is false,
// and a domain another customer has. The caller holds the lock.
func checkNewDomains(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, added []string) error {
	if len(added) == 0 {
		return nil
	}
	s, err := LoadStored(ctx, tx, tenant)
	if err != nil {
		return err
	}
	if !s.Settings.PublicDomains && slices.ContainsFunc(added, PublicMailDomain) {
		return ErrPublicDomain
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM external_customer_domain WHERE tenant_id = $1 AND domain = ANY($2::text[]))`, tenant, added).Scan(&taken); err != nil {
		return fmt.Errorf("externalaccess: read domains: %w", err)
	}
	if taken {
		return ErrDomainTaken
	}
	return nil
}

func acceptDomains(ctx context.Context, tx pgx.Tx, tenant, customer uuid.UUID, domains []string) error {
	if len(domains) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO external_customer_domain (tenant_id, domain, customer_id) SELECT $1, d, $2 FROM unnest($3::text[]) AS d`, tenant, customer, domains); err != nil {
		return fmt.Errorf("externalaccess: accept domains: %w", err)
	}
	return nil
}

// personalInvitationSQL selects the personal invitations v of identity i with
// principal p. An invitation is personal while it is live, and for good once
// it was used, unless it was withdrawn. It is matched by the exact address: the
// one the person proved for the email method, else the one their identity
// provider gave.
const personalInvitationSQL = `
          SELECT 1 FROM external_invitation v
          WHERE v.tenant_id = i.tenant_id
            AND v.email = CASE WHEN i.method = 'email' THEN i.subject ELSE lower(p.email) END
            AND v.withdrawn_at IS NULL
            AND (v.used_at IS NOT NULL OR v.expires_at > statement_timestamp())`

// removedDomainSQL ends the sessions of everyone at the domains $2 with no
// personal invitation, moves the active ones to pending, and counts those
// people.
const removedDomainSQL = `
WITH hit AS (
    SELECT i.id
    FROM external_identity i
    JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
    WHERE i.tenant_id = $1 AND i.email_domain = ANY($2::text[])
      AND NOT EXISTS (` + personalInvitationSQL + `)
), ended AS (
    DELETE FROM external_session s USING hit WHERE s.tenant_id = $1 AND s.identity_id = hit.id
), moved AS (
    UPDATE external_identity i SET state = 'pending' FROM hit
    WHERE i.tenant_id = $1 AND i.id = hit.id AND i.state = 'active'
    RETURNING i.principal_id
)
SELECT count(DISTINCT principal_id) FROM moved`

// clearedCompanySQL takes customer $3 from its people at the domains $2, in
// any state and by any sign-in method, unless a personal invitation names that
// customer, and counts those people.
const clearedCompanySQL = `
WITH cleared AS (
    UPDATE external_identity i SET customer_id = NULL
    FROM principals p
    WHERE i.tenant_id = $1 AND i.email_domain = ANY($2::text[]) AND i.customer_id = $3
      AND p.tenant_id = i.tenant_id AND p.id = i.principal_id
      AND NOT EXISTS (` + personalInvitationSQL + ` AND v.customer_id = $3)
    RETURNING i.principal_id
)
SELECT count(DISTINCT principal_id) FROM cleared`

// removeDomains clears the company last: an invitation that expires between
// the two statements then costs someone the company, and never leaves it to
// someone who was moved to pending.
func removeDomains(ctx context.Context, tx pgx.Tx, tenant, customer uuid.UUID, domains []string) (moved, cleared int, err error) {
	if _, err := tx.Exec(ctx, `DELETE FROM external_customer_domain WHERE tenant_id = $1 AND customer_id = $2 AND domain = ANY($3::text[])`, tenant, customer, domains); err != nil {
		return 0, 0, fmt.Errorf("externalaccess: remove domains: %w", err)
	}
	if err := tx.QueryRow(ctx, removedDomainSQL, tenant, domains).Scan(&moved); err != nil {
		return 0, 0, fmt.Errorf("externalaccess: people of removed domains: %w", err)
	}
	if err := tx.QueryRow(ctx, clearedCompanySQL, tenant, domains, customer).Scan(&cleared); err != nil {
		return 0, 0, fmt.Errorf("externalaccess: clear the company of removed domains: %w", err)
	}
	return moved, cleared, nil
}

// nullable is nil for uuid.Nil, a query's "no value".
func nullable(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func collect[T any](rows pgx.Rows, scan pgx.RowToFunc[T], what string) ([]T, error) {
	out, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: %s: %w", what, err)
	}
	return out, nil
}

// one reads the only row, or answers ErrNotFound.
func one[T any](rows pgx.Rows, scan pgx.RowToFunc[T], what string) (T, error) {
	out, err := pgx.CollectOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, fmt.Errorf("externalaccess: %s: %w", what, err)
	}
	return out, nil
}

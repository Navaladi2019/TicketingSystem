// Package portaladdress gives a tenant its support address and retires it
// (ADR-017 D7). Only cmd/nava-onboard writes the table: every function runs in
// a transaction of its nava_onboard pool opened for the target tenant
// (tenancy.InTenantTx), so row-level security shows it that tenant's rows only.
// A host belongs to one tenant for ever; retired, nobody gets it again.
//
// A change writes one entry to the platform audit log in the same transaction.
package portaladdress

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

var (
	// ErrUnknownTenant means there is no such tenant, or its setup was
	// cancelled.
	ErrUnknownTenant = errors.New("portaladdress: unknown tenant")
	// ErrNotFound means the tenant never had the host.
	ErrNotFound = errors.New("portaladdress: not an address of the tenant")
	// ErrHostTaken means the host is, or once was, given out. It does not say
	// to whom.
	ErrHostTaken = errors.New("portaladdress: host taken")
	// ErrTenantHasAddress means the tenant has another live address.
	ErrTenantHasAddress = errors.New("portaladdress: tenant has an address")
	// ErrInvalidSlug means the slug is not one lower-case host name label.
	ErrInvalidSlug = errors.New("portaladdress: invalid slug")
)

// Address is one support address. RetiredAt is nil while it is live.
type Address struct {
	Host      string
	RetiredAt *time.Time
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Host is the address of slug under the operator's portal domain. A punycode
// label (xn--) is refused: it could be drawn like another tenant's address.
func Host(slug, domain string) (string, error) {
	if !slugPattern.MatchString(slug) || strings.HasPrefix(slug, "xn--") || len(slug)+1+len(domain) > 253 {
		return "", ErrInvalidSlug
	}
	return slug + "." + domain, nil
}

// List returns the tenant's addresses, the live one first.
func List(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Address, error) {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1)`, tenant).Scan(&ok); err != nil {
		return nil, fmt.Errorf("portaladdress: read tenant: %w", err)
	}
	if !ok {
		return nil, ErrUnknownTenant
	}
	return read(ctx, tx, tenant)
}

// Live returns the tenant's live address, or "" when it has none.
func Live(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (string, error) {
	all, err := read(ctx, tx, tenant)
	if err != nil || len(all) == 0 || all[0].RetiredAt != nil {
		return "", err
	}
	return all[0].Host, nil // the live one is first
}

func read(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Address, error) {
	rows, err := tx.Query(ctx, `SELECT host, retired_at FROM portal_address WHERE tenant_id = $1 ORDER BY retired_at DESC NULLS FIRST, host`, tenant)
	if err != nil {
		return nil, fmt.Errorf("portaladdress: read addresses: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Address, error) {
		var a Address
		err := row.Scan(&a.Host, &a.RetiredAt)
		if a.RetiredAt != nil {
			t := a.RetiredAt.UTC()
			a.RetiredAt = &t
		}
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("portaladdress: read addresses: %w", err)
	}
	return out, nil
}

// lockTenant holds the tenant's row, so two changes to one tenant's addresses
// are one after the other. No update policy covers an abandoned tenant, so it
// reads as unknown.
func lockTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM tenants WHERE id = $1 AND state <> 'abandoned' FOR UPDATE`, tenant).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownTenant
	}
	if err != nil {
		return fmt.Errorf("portaladdress: lock tenant: %w", err)
	}
	return nil
}

// Create gives the tenant host. created is false, and nothing is written, when
// host already is its live address.
func Create(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, actor platform.Actor, host string) (a Address, created bool, err error) {
	if err := lockTenant(ctx, tx, tenant); err != nil {
		return Address{}, false, err
	}
	have, err := read(ctx, tx, tenant)
	if err != nil {
		return Address{}, false, err
	}
	for _, h := range have {
		switch {
		case h.Host == host && h.RetiredAt == nil:
			return h, false, nil
		case h.Host == host:
			return Address{}, false, ErrHostTaken
		case h.RetiredAt == nil:
			return Address{}, false, ErrTenantHasAddress
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO portal_address (host, tenant_id) VALUES ($1, $2)`, host, tenant); err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "portal_address_pkey" {
			return Address{}, false, ErrHostTaken // another tenant's: row-level security hides it from read
		}
		return Address{}, false, fmt.Errorf("portaladdress: insert: %w", err)
	}
	return Address{Host: host}, true, record(ctx, tx, tenant, actor, platform.TenantDetail{}, platform.TenantDetail{PortalAddress: host})
}

// Retire ends the tenant's use of host. It is never given out again. One
// already retired is returned as it is, and retired is false.
func Retire(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, actor platform.Actor, host string) (a Address, retired bool, err error) {
	if err := lockTenant(ctx, tx, tenant); err != nil {
		return Address{}, false, err
	}
	have, err := read(ctx, tx, tenant)
	if err != nil {
		return Address{}, false, err
	}
	for _, a := range have {
		if a.Host != host {
			continue
		}
		if a.RetiredAt != nil {
			return a, false, nil
		}
		var at time.Time
		if err := tx.QueryRow(ctx, `UPDATE portal_address SET retired_at = statement_timestamp() WHERE host = $1 AND tenant_id = $2 RETURNING retired_at`, host, tenant).Scan(&at); err != nil {
			return Address{}, false, fmt.Errorf("portaladdress: retire: %w", err)
		}
		at = at.UTC()
		return Address{Host: host, RetiredAt: &at}, true, record(ctx, tx, tenant, actor, platform.TenantDetail{PortalAddress: host}, platform.TenantDetail{RetiredPortalAddress: host})
	}
	return Address{}, false, ErrNotFound
}

func record(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, actor platform.Actor, before, after platform.TenantDetail) error {
	if _, err := platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
		Actor: actor, Action: platform.ActionUpdate, SubjectType: subjects.PlatformTenant, SubjectKey: tenant.String(),
		Source: platform.SourceSystem, RequestID: requestid.FromContext(ctx), Detail: platform.Change{Before: before, After: after},
	}); err != nil {
		return fmt.Errorf("portaladdress: audit: %w", err)
	}
	return nil
}

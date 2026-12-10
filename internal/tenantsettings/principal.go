package tenantsettings

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// ErrNotUserPrincipal means the caller is not a user principal of its tenant:
// principal_preferences' foreign key (tenant_id, principal_id, 'user') found
// no such principal, as for an integration principal (ADR-013-A1 A1-2d).
var ErrNotUserPrincipal = errors.New("tenantsettings: caller is not a user principal")

// PrincipalTimeZone returns the caller's own time zone; nil is none. No row
// and a NULL value are the same answer. Only p.TenantID and p.PrincipalID are
// used: the row is never named by anything a request carries.
func (Store) PrincipalTimeZone(ctx context.Context, tx pgx.Tx, p identity.Principal) (*string, error) {
	var tz *string
	err := tx.QueryRow(ctx,
		`SELECT time_zone FROM principal_preferences WHERE tenant_id = $1 AND principal_id = $2`,
		p.TenantID, p.PrincipalID).Scan(&tz)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: read principal time zone: %w", err)
	}
	return tz, nil
}

// SetPrincipalTimeZone sets (zone) or clears (nil) the caller's own time zone.
// ifMatch holds the digests the caller sent (ParseIfMatch). A non-nil zone must
// pass CheckTimeZone. The check and the write are one compare-and-set, never a
// lock and then a write (ADR-013-A1 A1-2c): the value is read without a lock,
// its ETag compared, and the write names the value it read, so a change in
// between makes it touch no row and the answer is a *ConflictError with the
// current ETag. It returns the value now stored.
func (s Store) SetPrincipalTimeZone(ctx context.Context, tx pgx.Tx, p identity.Principal, zone *string, ifMatch []string) (*string, error) {
	if zone != nil {
		if err := CheckTimeZone(*zone); err != nil {
			return nil, err
		}
	}
	read, err := s.PrincipalTimeZone(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	cur, err := PrincipalTimeZoneETag(read)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ifMatch, trimQuotes(cur)) {
		return nil, &ConflictError{CurrentETag: cur}
	}
	var stored *string
	if read == nil {
		// First write, or a row cleared to NULL: only a NULL row may be replaced.
		err = tx.QueryRow(ctx, `INSERT INTO principal_preferences (tenant_id, principal_id, time_zone)
			VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, principal_id) DO UPDATE
			SET time_zone = EXCLUDED.time_zone, updated_at = now()
			WHERE principal_preferences.time_zone IS NULL
			RETURNING time_zone`, p.TenantID, p.PrincipalID, zone).Scan(&stored)
	} else {
		err = tx.QueryRow(ctx, `UPDATE principal_preferences SET time_zone = $3, updated_at = now()
			WHERE tenant_id = $1 AND principal_id = $2 AND time_zone = $4
			RETURNING time_zone`, p.TenantID, p.PrincipalID, zone, *read).Scan(&stored)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Another write got in between: answer with the value now stored.
		now, rerr := s.PrincipalTimeZone(ctx, tx, p)
		if rerr != nil {
			return nil, rerr
		}
		e, eerr := PrincipalTimeZoneETag(now)
		if eerr != nil {
			return nil, eerr
		}
		return nil, &ConflictError{CurrentETag: e}
	case err != nil:
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23503" {
			return nil, ErrNotUserPrincipal // the driver's text holds the row: drop it
		}
		return nil, fmt.Errorf("tenantsettings: set principal time zone: %w", err)
	}
	return stored, nil
}

func trimQuotes(etag string) string { return etag[1 : len(etag)-1] }

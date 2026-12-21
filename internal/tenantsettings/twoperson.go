package tenantsettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The two-person setting (ADR-012-A1 A1-12, TICK-1422). This package only
// turns it on. Turning it off takes an approved change request
// (authz.ApproveChangeRequest), and the database refuses anything else.

// ErrNeedsApproval refuses turning the two-person rule off: that needs a
// second admin.
var ErrNeedsApproval = errors.New("tenantsettings: turning the two-person rule off needs an approved change request")

const settingAccessTwoPerson = "access_two_person"

// accessTwoPersonDoc is the setting's canonical JSON document, the one its
// audit entry and its ETag are made from.
func accessTwoPersonDoc(on bool) ([]byte, error) {
	b, err := json.Marshal(map[string]bool{settingAccessTwoPerson: on})
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: encode: %w", err)
	}
	return b, nil
}

func accessTwoPersonDigest(on bool) (string, error) {
	doc, err := accessTwoPersonDoc(on)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(doc)
	return hex.EncodeToString(sum[:]), nil
}

// AccessTwoPersonETag is the ETag of the two-person setting.
func AccessTwoPersonETag(on bool) (string, error) {
	d, err := accessTwoPersonDigest(on)
	return quoted(d), err
}

// AccessTwoPerson returns whether widening access changes need a second admin.
func (Store) AccessTwoPerson(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (bool, error) {
	var on bool
	err := tx.QueryRow(ctx, `SELECT access_two_person FROM tenants WHERE id = $1`, tenantID).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("tenantsettings: read access_two_person: %w", err)
	}
	return on, nil
}

// SetAccessTwoPerson turns the setting on, with its audit entry. A stale
// ETag is a *ConflictError, the value already stored writes nothing, and
// turning it off is ErrNeedsApproval.
func (Store) SetAccessTwoPerson(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, on bool, by uuid.UUID, ifMatch []string) error {
	if by == uuid.Nil {
		return ErrNoActor
	}
	var before bool
	err := tx.QueryRow(ctx, `SELECT access_two_person FROM tenants WHERE id = $1 FOR UPDATE`, tenantID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("tenantsettings: lock access_two_person: %w", err)
	}
	cur, err := accessTwoPersonDigest(before)
	if err != nil {
		return err
	}
	if !slices.Contains(ifMatch, cur) {
		return &ConflictError{CurrentETag: quoted(cur)}
	}
	if before == on {
		return nil
	}
	if !on {
		return ErrNeedsApproval
	}
	tag, err := tx.Exec(ctx, `UPDATE tenants SET access_two_person = $2 WHERE id = $1`, tenantID, on)
	if err != nil {
		return fmt.Errorf("tenantsettings: set access_two_person: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	b, err := accessTwoPersonDoc(before)
	if err != nil {
		return err
	}
	a, err := accessTwoPersonDoc(on)
	if err != nil {
		return err
	}
	return auditDocs(ctx, tx, tenantID, settingAccessTwoPerson, b, a, by)
}

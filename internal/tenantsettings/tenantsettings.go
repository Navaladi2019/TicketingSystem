// Package tenantsettings reads and writes the tenant-level settings that live
// as columns on tenants. Today that is time_zone (ADR-005 §3.6, TICK-672): the
// IANA zone the date parts of a record number are read in. A change affects
// future scope keys only.
//
// Every function takes the caller's transaction, opened by
// tenancy.InTenantTx, so row-level security lets it see and change its own
// tenant's row and no other. A change writes one config audit entry under the
// tenant_setting subject (TICK-854) in the same transaction.
package tenantsettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // zones validate the same on every host, with or without a zoneinfo database

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

var (
	// ErrNotFound means the caller's tenant row is not visible.
	ErrNotFound = errors.New("tenantsettings: tenant not found")
	// ErrInvalidTimeZone means the name is not an IANA zone this build knows.
	ErrInvalidTimeZone = errors.New("tenantsettings: not an IANA time zone")
	// ErrNoActor means a write named no principal: the audit actor is never
	// taken from the request.
	ErrNoActor = errors.New("tenantsettings: write needs a principal")
	// ErrVersionConflict means the If-Match did not name the setting's
	// current ETag. The error is a *ConflictError carrying the current one.
	ErrVersionConflict = errors.New("tenantsettings: stale ETag")
)

// ConflictError is the stale-ETag refusal. Nothing was written or audited.
type ConflictError struct{ CurrentETag string }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// The closed set of settings that share one write path (ADR-013-E1 E1-7).
// The column name is never taken from a caller.
const (
	settingTimeZone    = "time_zone"
	settingDisplayName = "display_name"
)

// settingDoc is the canonical JSON document {"<setting>": value}: the one the
// tenant_setting audit entry hashes as content_sha256 and the ETag digests.
// A nil value is JSON null.
func settingDoc(setting string, v *string) ([]byte, error) {
	b, err := json.Marshal(map[string]*string{setting: v})
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: encode: %w", err)
	}
	return b, nil
}

func etagDigest(setting string, v *string) (string, error) {
	doc, err := settingDoc(setting, v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(doc)
	return hex.EncodeToString(sum[:]), nil
}

func quoted(digest string) string { return `"` + digest + `"` }

// TimeZoneETag is the ETag of a time-zone value.
func TimeZoneETag(zone string) (string, error) {
	d, err := etagDigest(settingTimeZone, &zone)
	return quoted(d), err
}

// DisplayNameETag is the ETag of a display name; nil is no name.
func DisplayNameETag(name *string) (string, error) {
	d, err := etagDigest(settingDisplayName, name)
	return quoted(d), err
}

// ParseIfMatch reads an If-Match header: a comma-separated list, each member
// stripped of W/ and quotes. Empty, absent or * is not ok (428).
func ParseIfMatch(v *string) (digests []string, ok bool) {
	if v == nil || strings.TrimSpace(*v) == "" || strings.TrimSpace(*v) == "*" {
		return nil, false
	}
	for m := range strings.SplitSeq(*v, ",") {
		m = strings.TrimPrefix(strings.TrimSpace(m), "W/")
		digests = append(digests, strings.Trim(m, `"`))
	}
	return digests, true
}

// maxTimeZoneBytes matches the shape CHECK on tenants.time_zone.
const maxTimeZoneBytes = 64

// CheckTimeZone accepts an IANA name time.LoadLocation knows. "" and "Local"
// are refused: neither names a zone, and "Local" is the server's, not a
// tenant's.
func CheckTimeZone(name string) error {
	if name == "" || name == "Local" || len(name) > maxTimeZoneBytes || strings.TrimSpace(name) != name {
		return ErrInvalidTimeZone
	}
	if _, err := time.LoadLocation(name); err != nil {
		return ErrInvalidTimeZone
	}
	return nil
}

// Store reads and writes tenant settings. It holds no state.
type Store struct{}

// TimeZone returns the tenant's time zone.
func (Store) TimeZone(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (string, error) {
	var tz string
	err := tx.QueryRow(ctx, `SELECT time_zone FROM tenants WHERE id = $1`, tenantID).Scan(&tz)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("tenantsettings: read time zone: %w", err)
	}
	return tz, nil
}

// DisplayName returns the tenant's display name; nil is no name.
func (Store) DisplayName(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (*string, error) {
	var name *string
	err := tx.QueryRow(ctx, `SELECT display_name FROM tenants WHERE id = $1`, tenantID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: read display name: %w", err)
	}
	return name, nil
}

// lock reads the setting with the row locked until the transaction ends. The
// statements are constants: the column comes from the closed set above.
func (Store) lock(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, setting string) (*string, error) {
	q := `SELECT time_zone FROM tenants WHERE id = $1 FOR UPDATE`
	if setting == settingDisplayName {
		q = `SELECT display_name FROM tenants WHERE id = $1 FOR UPDATE`
	}
	var v *string
	err := tx.QueryRow(ctx, q, tenantID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: lock %s: %w", setting, err)
	}
	return v, nil
}

func sameValue(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// put is the one write path of every setting (ADR-013-E1 E1-7): lock the
// row, compare the ETag, update, audit. A stale ETag is a *ConflictError and
// writes nothing. The value it already has writes nothing and no audit
// entry. It returns the value now stored.
func (s Store) put(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, setting string, value *string, by uuid.UUID, ifMatch []string) (*string, error) {
	// The old value is read with the row locked, so a concurrent change waits
	// here and then sees the committed value: the ETag compared and the audit
	// diff are always against the real current value (C12).
	before, err := s.lock(ctx, tx, tenantID, setting)
	if err != nil {
		return nil, err
	}
	cur, err := etagDigest(setting, before)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ifMatch, cur) {
		return nil, &ConflictError{CurrentETag: quoted(cur)}
	}
	if sameValue(before, value) {
		return before, nil
	}
	q := `UPDATE tenants SET time_zone = $2 WHERE id = $1`
	if setting == settingDisplayName {
		q = `UPDATE tenants SET display_name = $2 WHERE id = $1`
	}
	tag, err := tx.Exec(ctx, q, tenantID, value)
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: set %s: %w", setting, wrapNoDetail(err))
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrNotFound
	}
	if err := auditSetting(ctx, tx, tenantID, setting, before, value, by); err != nil {
		return nil, err
	}
	return value, nil
}

// SetTimeZone sets the tenant's time zone after CheckTimeZone, and audits the
// change. ifMatch holds the digests the caller sent (ParseIfMatch). It
// returns the value now stored.
func (s Store) SetTimeZone(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, name string, by uuid.UUID, ifMatch []string) (string, error) {
	if by == uuid.Nil {
		return "", ErrNoActor
	}
	if err := CheckTimeZone(name); err != nil {
		return "", err
	}
	v, err := s.put(ctx, tx, tenantID, settingTimeZone, &name, by, ifMatch)
	if err != nil {
		return "", err
	}
	return *v, nil
}

// SetDisplayName sets (name) or clears (nil) the tenant's display name after
// the content policy (NormalizeDisplayName), and audits the change. It
// returns the value now stored.
func (s Store) SetDisplayName(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, name *string, by uuid.UUID, ifMatch []string) (*string, error) {
	if by == uuid.Nil {
		return nil, ErrNoActor
	}
	if name != nil {
		n, err := NormalizeDisplayName(*name)
		if err != nil {
			return nil, err
		}
		name = &n
	}
	return s.put(ctx, tx, tenantID, settingDisplayName, name, by, ifMatch)
}

// ErrDisplayNameCheck is a 23514 on tenants_display_name_check: the CHECK
// backstop refused a value the Go policy let through. It carries no detail:
// the driver's message holds the row (E1-11b).
var ErrDisplayNameCheck = errors.New("tenantsettings: display name refused by the database CHECK")

// wrapNoDetail maps a CHECK violation to ErrDisplayNameCheck by constraint
// name and drops the driver error, whose text contains the row.
func wrapNoDetail(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		if pe.Code == "23514" && pe.ConstraintName == "tenants_display_name_check" {
			return ErrDisplayNameCheck
		}
		return fmt.Errorf("sqlstate %s", pe.Code)
	}
	return err
}

// auditSetting writes the config update entry of a setting change. The diff
// is {"<setting>": before} to {"<setting>": after}; content_sha256 (R3)
// hashes the after document. No version moves, so both version fields are
// NULL. Actor and source come from the resolved principal.
func auditSetting(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, setting string, before, after *string, by uuid.UUID) error {
	b, err := settingDoc(setting, before)
	if err != nil {
		return err
	}
	a, err := settingDoc(setting, after)
	if err != nil {
		return err
	}
	return auditDocs(ctx, tx, tenantID, setting, b, a, by)
}

// auditDocs appends the tenant_setting entry for a change from the before
// document to the after document; name is the setting, for error text only.
func auditDocs(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, name string, before, after []byte, by uuid.UUID) error {
	diff, err := jsondiff.Diff(before, after)
	if err != nil {
		return fmt.Errorf("tenantsettings: diff %s: %w", name, err)
	}
	sum := sha256.Sum256(after)
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        audit.ActionUpdate,
		SubjectType:   audit.SubjectTenantSetting,
		SubjectID:     tenantID,
		Actor:         audit.Actor{PrincipalID: &by},
		Source:        audit.SourceUser,
		ContentSHA256: &sum,
		Diff:          diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("tenantsettings: audit %s: %w", name, err)
	}
	return nil
}

// PrincipalTimeZoneETag is the ETag of a person's own time zone (ADR-013-A1):
// the quoted hex SHA-256 of {"principal_time_zone": <value or null>}. The key
// differs from every tenant setting's, so a tenant-settings ETag never
// matches it. No row and a NULL value are one state with one ETag.
func PrincipalTimeZoneETag(zone *string) (string, error) {
	d, err := etagDigest("principal_time_zone", zone)
	return quoted(d), err
}

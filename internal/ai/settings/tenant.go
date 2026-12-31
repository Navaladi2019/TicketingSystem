package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const (
	defaultRetentionDays = 30    // tenant_ai_settings' default
	maxRetentionDays     = 36500 // as tenant_ai_settings allows
)

// Tenant is what a tenant decided about AI.
type Tenant struct {
	OptIn bool
	// Residency is the one region AI may run in. Empty is no restriction.
	Residency         string
	TextRetentionDays int
}

// ReadTenant returns the tenant's settings and their version, which is 0 for a
// tenant that never changed them: AI is then off.
func ReadTenant(ctx context.Context, tx pgx.Tx) (Tenant, int64, error) {
	return readTenant(ctx, tx, "")
}

func readTenant(ctx context.Context, tx pgx.Tx, lock string) (Tenant, int64, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Tenant{}, 0, err
	}
	var s Tenant
	var version int64
	err = tx.QueryRow(ctx, `SELECT opt_in, COALESCE(residency, ''), turn_text_retention_days, row_version FROM tenant_ai_settings WHERE tenant_id = $1`+lock, tenant).
		Scan(&s.OptIn, &s.Residency, &s.TextRetentionDays, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{TextRetentionDays: defaultRetentionDays}, 0, nil
	}
	if err != nil {
		return Tenant{}, 0, fmt.Errorf("ai settings: read tenant_ai_settings: %w", err)
	}
	return s, version, nil
}

// PutTenant stores the settings with their audit entry and returns their new
// version. It returns ErrHostApp, a *ConflictError or an *InputError and then
// writes nothing. A host app may switch AI off, and change nothing else. A stored region that the installation dropped may stay while
// AI is off, so that switching off always works.
func (in *Installation) PutTenant(ctx context.Context, tx pgx.Tx, match func(int64) bool, s Tenant, by uuid.UUID) (int64, error) {
	if s.TextRetentionDays < 0 {
		return 0, &InputError{ProblemInvalid, "/turn_text_retention_days", "minimum"}
	}
	if s.TextRetentionDays > maxRetentionDays {
		return 0, &InputError{ProblemInvalid, "/turn_text_retention_days", "maximum"}
	}
	was, version, err := readTenant(ctx, tx, " FOR UPDATE")
	if err != nil {
		return 0, err
	}
	if s.Residency != "" && !slices.Contains(in.regions, s.Residency) && (s.OptIn || s.Residency != was.Residency) {
		return 0, &InputError{ProblemUnknownRegion, "/residency", "enum"}
	}
	if s.OptIn && !was.OptIn || s.Residency != was.Residency || s.TextRetentionDays != was.TextRetentionDays {
		if err := RefuseHostApp(ctx); err != nil {
			return 0, err
		}
	}
	if !match(version) {
		return 0, &ConflictError{Current: version}
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	sql := `INSERT INTO tenant_ai_settings (tenant_id, opt_in, residency, turn_text_retention_days)
VALUES ($1, $2, NULLIF($3, ''), $4) ON CONFLICT (tenant_id) DO NOTHING RETURNING row_version`
	if version > 0 {
		sql = `UPDATE tenant_ai_settings SET opt_in = $2, residency = NULLIF($3, ''), turn_text_retention_days = $4, row_version = row_version + 1
WHERE tenant_id = $1 RETURNING row_version`
	}
	c := change{subject: audit.SubjectTenantAISettings, id: tenant, before: was.document(), after: s.document(), versionBefore: version, by: by}
	err = tx.QueryRow(ctx, sql, tenant, s.OptIn, s.Residency, s.TextRetentionDays).Scan(&c.versionAfter)
	if errors.Is(err, pgx.ErrNoRows) { // another transaction stored the first row
		if _, version, err = ReadTenant(ctx, tx); err == nil {
			err = &ConflictError{Current: version}
		}
		return 0, err
	}
	if err != nil {
		return 0, fmt.Errorf("ai settings: write tenant_ai_settings: %w", err)
	}
	switch {
	case s.OptIn && !was.OptIn:
		c.action = audit.ActionEnable
	case !s.OptIn && was.OptIn:
		c.action = audit.ActionDisable
	default:
		c.action = audit.ActionUpdate
	}
	return c.versionAfter, c.append(ctx, tx)
}

// document is the audited content of the settings.
func (s Tenant) document() any {
	var residency *string
	if s.Residency != "" {
		residency = &s.Residency
	}
	return map[string]any{"opt_in": s.OptIn, "residency": residency, "turn_text_retention_days": s.TextRetentionDays}
}

package onboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The operator override of the two-person rule (ADR-012-A1 A1-12, OQ1;
// TICK-1422): a tenant with one admin has nobody to approve a widening change,
// so a platform operator may turn the rule off for it.

// ErrNotOneAdmin refuses a tenant that does not have exactly one human admin,
// an unknown tenant among them.
var ErrNotOneAdmin = errors.New("onboard: the tenant does not have exactly one admin user")

const maxReasonRunes = 500

// countAdminUsersSQL counts the people in the tenant's admin group. An
// integration in the group approves nothing, so it is not counted.
const countAdminUsersSQL = `
SELECT count(*)
FROM tenant_admin_group ag
JOIN group_members gm ON gm.tenant_id = ag.tenant_id AND gm.group_id = ag.group_id
JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id
WHERE ag.tenant_id = $1 AND p.kind = 'user'`

const twoPersonOffSQL = `UPDATE tenants SET access_two_person = false WHERE id = $1`

// TwoPersonOff is one override.
type TwoPersonOff struct {
	Tenant   uuid.UUID
	Operator identity.Operator
	Reason   string
}

// DisableTwoPerson turns the two-person rule off for o.Tenant and writes the
// platform audit entry with it. appPool (nava_app) counts the admins, which
// nava_onboard cannot read; onboardPool (nava_onboard) writes. An admin added
// between the two transactions is missed, an accepted risk. An active tenant
// must have exactly one admin user; anything but one updated row is an error.
func DisableTwoPerson(ctx context.Context, appPool, onboardPool *pgxpool.Pool, o TwoPersonOff) error {
	reason := strings.TrimSpace(o.Reason)
	switch {
	case o.Tenant == uuid.Nil:
		return errors.New("onboard: a tenant id is required")
	case reason == "":
		return errors.New("onboard: a reason is required")
	case !utf8.ValidString(reason), utf8.RuneCountInString(reason) > maxReasonRunes, strings.IndexFunc(reason, unicode.IsControl) >= 0:
		return fmt.Errorf("onboard: the reason must be one line of at most %d characters", maxReasonRunes)
	}
	actor, err := platform.OperatorActor(o.Operator)
	if err != nil {
		return fmt.Errorf("onboard: %w", err)
	}
	var admins int
	if err := tenancy.InTenantTx(ctx, appPool, o.Tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, countAdminUsersSQL, o.Tenant).Scan(&admins)
	}); err != nil {
		return fmt.Errorf("onboard: count admins: %w", err)
	}
	if admins != 1 {
		return fmt.Errorf("%w: it has %d", ErrNotOneAdmin, admins)
	}
	return tenancy.InTenantTx(ctx, onboardPool, o.Tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, twoPersonOffSQL, o.Tenant)
		if err != nil {
			return fmt.Errorf("onboard: turn the two-person rule off: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("onboard: turn the two-person rule off: %d rows changed, want 1 (is the tenant active?)", tag.RowsAffected())
		}
		off := false
		if _, err := platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
			Actor: actor, Action: platform.ActionUpdate, SubjectType: subjects.PlatformTenant,
			SubjectKey: o.Tenant.String(), Source: platform.SourceSystem,
			// The patch is from "no statement" to the override: the earlier
			// value is not readable here and does not change its meaning.
			Detail: platform.Change{After: platform.TenantDetail{AccessTwoPerson: &off, Reason: reason}},
		}); err != nil {
			return fmt.Errorf("onboard: audit the override: %w", err)
		}
		return nil
	})
}

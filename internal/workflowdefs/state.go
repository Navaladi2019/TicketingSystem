package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// SetEnabled switches the workflow on or off (ADR-024 D5) and writes one
// enable or disable entry; changed is false, and nothing is written, when it
// has that state already. A key that was never published is ErrNotFound.
//
// A date.due workflow that is switched on again gets a live sweep chain, and
// its sweep state is reset to the tenant's today, so records that came due
// while it was off do not start. The state is left alone when the workflow
// was switched off earlier the same tenant day, so the rest of that day's
// records still start, and while it is unswept (swept_through NULL), so an
// include_already_due nobody has swept yet is not lost.
func (Store) SetEnabled(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, enabled bool, by uuid.UUID) (changed bool, err error) {
	if by == uuid.Nil {
		return false, ErrNoPublisher
	}
	// The lock is its own statement: a publish that held the row may have
	// moved current_version, and the join below must see that.
	var (
		id    uuid.UUID
		was   bool
		offAt *time.Time
		now   time.Time
	)
	err = tx.QueryRow(ctx, `
SELECT id, enabled, switched_off_at, now() FROM workflow_definitions WHERE tenant_id = $1 AND key = $2 FOR UPDATE`, tenantID, key).Scan(&id, &was, &offAt, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("workflowdefs: lock definition: %w", err)
	}
	if was == enabled {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
UPDATE workflow_definitions SET enabled = $3, switched_off_at = CASE WHEN $3 THEN NULL ELSE now() END, updated_at = now()
WHERE tenant_id = $1 AND id = $2`, tenantID, id, enabled); err != nil {
		return false, fmt.Errorf("workflowdefs: switch definition: %w", err)
	}
	var (
		on, zone string
		sum      []byte
	)
	if err := tx.QueryRow(ctx, `
SELECT v.trigger_on, v.body_sha256, t.time_zone
FROM workflow_definitions d
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
JOIN tenants t ON t.id = d.tenant_id
WHERE d.tenant_id = $1 AND d.id = $2`, tenantID, id).Scan(&on, &sum, &zone); err != nil {
		return false, fmt.Errorf("workflowdefs: read current version: %w", err)
	}
	if err := auditSwitch(ctx, tx, id, enabled, [32]byte(sum), by); err != nil {
		return false, err
	}
	if !enabled {
		return true, nil // a chain with nothing left to sweep ends by itself
	}
	if on == def.OnDateDue {
		if err := resumeSweep(ctx, tx, tenantID, id, offAt, now, zone); err != nil {
			return false, err
		}
	}
	// After the sweep, as in a publish: both take date_sweep_head before the
	// check's outbox key, so the two cannot deadlock.
	if err := runcheck.EnsureChain(ctx, tx); err != nil {
		return false, fmt.Errorf("workflowdefs: %w", err)
	}
	return true, nil
}

// resumeSweep gives a date.due workflow that is switched on again a live sweep
// chain, and resets its sweep state as SetEnabled says.
func resumeSweep(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID, offAt *time.Time, now time.Time, zone string) error {
	today, err := datesweep.Today(now, zone)
	if err != nil {
		return err
	}
	if missed, err := offSinceEarlierDay(offAt, today, zone); err != nil {
		return err
	} else if missed {
		// last_completed_at moves too: a sweep that read the old state finds
		// it changed and does not finish over the reset, as in dateState.
		if _, err := tx.Exec(ctx, `
UPDATE date_sweep_state SET sweep_from = $3::date, swept_through = $3::date, last_completed_at = now()
WHERE tenant_id = $1 AND definition_id = $2 AND swept_through IS NOT NULL`, tenantID, id, today); err != nil {
			return fmt.Errorf("workflowdefs: reset date sweep state: %w", err)
		}
	}
	if err := datesweep.EnsureChain(ctx, tx, tenantID); err != nil {
		return fmt.Errorf("workflowdefs: ensure date sweep chain: %w", err)
	}
	return nil
}

// offSinceEarlierDay reports whether the switch-off was on another date than
// today in the tenant's zone.
func offSinceEarlierDay(offAt *time.Time, today time.Time, zone string) (bool, error) {
	if offAt == nil {
		return true, nil // the table's CHECK rules it out
	}
	day, err := datesweep.Today(*offAt, zone)
	return !day.Equal(today), err
}

// auditSwitch writes the config-domain entry of a switch. The content hash is
// the current version's, the configuration that was switched.
func auditSwitch(ctx context.Context, tx pgx.Tx, defID uuid.UUID, enabled bool, sum [32]byte, by uuid.UUID) error {
	state := func(b bool) json.RawMessage { return fmt.Appendf(nil, `{"enabled":%t}`, b) }
	diff, err := jsondiff.Diff(state(!enabled), state(enabled))
	if err != nil {
		return fmt.Errorf("workflowdefs: diff state: %w", err)
	}
	action := audit.ActionDisable
	if enabled {
		action = audit.ActionEnable
	}
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        action,
		SubjectType:   audit.SubjectWorkflowDefinition,
		SubjectID:     defID,
		Actor:         audit.Actor{PrincipalID: &by},
		Source:        audit.SourceUser,
		ContentSHA256: &sum,
		Diff:          diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("workflowdefs: audit: %w", err)
	}
	return nil
}

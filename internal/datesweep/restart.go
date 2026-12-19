package datesweep

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
)

// RestartResult is a completed admin restart.
type RestartResult struct {
	// RestartID is the id of the config/restart audit entry.
	RestartID uuid.UUID
	// OutboxID is the new run's start row, now date_sweep_head.next_outbox_id.
	OutboxID uuid.UUID
}

// oldNextAtSQL reads the head's next_at under its lock. The caller holds the
// lock already, so this takes no second one.
const oldNextAtSQL = `SELECT next_at FROM date_sweep_head WHERE tenant_id = $1 FOR UPDATE`

// RestartAudited is the restart route's body (ADR-019 D11, annex 2): Restart,
// then one audit entry in the same transaction. tx must come from
// tenancy.InTenantTx for tenant (the validated token's tenant) and principal
// is the admin. A refusal (ErrAlive, ErrNoChain, ErrTenantMismatch) writes
// nothing. The entry is domain config, action restart, subject type
// date_sweep, subject id the tenant's id; its diff holds the old next_at and
// the new outbox id. On any error the caller rolls tx back.
func RestartAudited(ctx context.Context, tx pgx.Tx, tenant, principal uuid.UUID) (RestartResult, error) {
	if err := sameTenant(ctx, tx, tenant); err != nil {
		return RestartResult{}, err
	}
	// Lock first, so the next_at read is the one Restart judges and replaces.
	// No head (or an ended chain) is Restart's ErrNoChain, below.
	var old *time.Time
	if err := tx.QueryRow(ctx, oldNextAtSQL, tenant).Scan(&old); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return RestartResult{}, fmt.Errorf("datesweep: read next_at: %w", err)
	}
	id, err := Restart(ctx, tx, tenant)
	if err != nil {
		return RestartResult{}, err
	}
	res := RestartResult{OutboxID: id}
	if res.RestartID, err = uuid.NewV7(); err != nil {
		return RestartResult{}, fmt.Errorf("datesweep: mint restart id: %w", err)
	}
	// Restart refused a head with no next_at, so old is set here; the nil
	// case would write null, never panic.
	diff, err := json.Marshal([]any{
		map[string]any{"op": "test", "path": "/next_at", "value": old},
		map[string]any{"op": "replace", "path": "/next_outbox_id", "value": id},
	})
	if err != nil {
		return RestartResult{}, fmt.Errorf("datesweep: encode diff: %w", err)
	}
	// A restart has no config version, so the diff's hash stands in for ContentSHA256.
	sum := sha256.Sum256(diff)
	if _, err := audit.Append(ctx, tx, audit.Entry{
		ID: res.RestartID, Domain: audit.DomainConfig, Action: audit.ActionRestart,
		SubjectType: audit.SubjectDateSweep, SubjectID: tenant,
		Actor:         audit.Actor{PrincipalID: &principal},
		Source:        audit.SourceUser,
		ContentSHA256: &sum,
		Diff:          diff,
	}); err != nil {
		return RestartResult{}, fmt.Errorf("datesweep: write restart entry: %w", err)
	}
	return res, nil
}

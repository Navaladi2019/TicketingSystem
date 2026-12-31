package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

const (
	retryOfIndex = "workflow_ref_retry_of"
	// The chain of starters is the failed run's, NULL ("not recorded") included.
	insertRetryRefSQL = `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, position_tracked, definition_version_id,
    starter_version_ids, starter_step_ids, retry_of, write_key_run_id, start_step_id, ai_applied)
VALUES ($1, $2, $3, '` + InterpreterKind + `', $4, true, $5, $6::uuid[], $7::uuid[], $8, $9, $10, $11::jsonb)`
)

// EnqueueRetryStart is the only way to enqueue the start of a run that retries a
// failed one (ADR-024 D9). c comes from cascade.ClaimRetryStart in tx; without a
// claim it is ErrInvalidEntry. It returns the new run's id, c.OutboxID().
//
// It writes the rows EnqueueStart writes: the outbox row, workflow_ref and
// workflow_cause. The payload has a third key, StartStepKey, with the same step
// as workflow_ref.start_step_id. Everything comes from the claim, which read it
// from the failed run.
//
// If another run retries the same one, the unique index workflow_ref_retry_of
// refuses the row and the error is cascade.ErrAlreadyRetried.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueRetryStart(ctx context.Context, tx pgx.Tx, c cascade.RetryClaim) (uuid.UUID, error) {
	if !c.Claimed() {
		return uuid.Nil, fmt.Errorf("%w: the retry is not claimed", ErrInvalidEntry)
	}
	payload, err := json.Marshal(map[string]uuid.UUID{
		"definition_version_id": c.VersionID(), "record_id": c.RecordID(), StartStepKey: c.StartStep(),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: encode payload: %w", err)
	}
	origin, depth := c.Causation()
	id, _, err := enqueue(ctx, tx, Entry{
		Kind: InterpreterKind, KindVersion: 1, DedupeKey: "workflow.retry:" + c.OutboxID().String(), RecordID: c.RecordID(),
		Target: TargetStart{Kind: InterpreterKind}, Causation: Causation{OriginID: origin, Depth: depth}, Payload: payload,
	}, enqueueOpts{id: c.OutboxID(), cause: true, retry: &c}, func() (uuid.UUID, int64, error) {
		return lockRecord(ctx, tx, lockRecordSQL, c.RecordID())
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == retryOfIndex {
		return uuid.Nil, cascade.ErrAlreadyRetried
	}
	return id, err
}

func insertRetryRef(ctx context.Context, tx pgx.Tx, c cascade.RetryClaim) error {
	versions, steps := c.Starters()
	var applied any // NULL: the failed run knows of no AI step
	if a := c.AIApplied(); len(a) > 0 {
		raw, err := json.Marshal(a)
		if err != nil {
			return fmt.Errorf("outbox: encode ai_applied: %w", err)
		}
		applied = string(raw)
	}
	_, err := tx.Exec(ctx, insertRetryRefSQL, c.TenantID(), c.OutboxID(), c.RecordID(), c.DefinitionID(), c.VersionID(),
		uuidArray(versions), uuidArray(steps), c.FailedRun(), c.WriteKeyRun(), c.StartStep(), applied)
	return err
}

// uuidArray is ids as a parameter for a ::uuid[] cast, where nil stays NULL.
func uuidArray(ids []uuid.UUID) any {
	if ids == nil {
		return nil
	}
	return authz.UUIDTexts(ids)
}

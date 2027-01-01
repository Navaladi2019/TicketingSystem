package read

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// subjectActionRun is the subject type of the entry of one run of an action
// on a record (ADR-019 D12). Its subject id is the record's id.
const subjectActionRun = "action_run"

// actionRunsSQL reads through audit_log_subject (tenant_id, subject_type,
// subject_id, occurred_at DESC). The subject type is a literal so that the
// planner knows it.
const actionRunsSQL = `SELECT ` + columns + `
FROM audit_log
WHERE tenant_id = $1 AND subject_type = '` + subjectActionRun + `' AND subject_id = $2
  AND ($3::uuid IS NULL OR (occurred_at, id) < ($4::timestamptz, $3::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT $5`

// RawActionRuns returns up to limit action_run entries of one record, newest
// first (occurred_at, then id, both descending), older than after when after
// is not nil. An erased entry has a nil Diff.
//
// The diffs are NOT masked, and they hold the inputs of the actions. Only
// listRecordDecisions may call this: it hides each input the reader may not
// see (ADR-019 D12). TestOnlyDecisionsReadsRawActionRuns keeps it so. The
// caller has already checked, in its own nava_app transaction, that the
// reader may read the record (ADR-004-A1 A1-7).
func (r *Reader) RawActionRuns(ctx context.Context, tenantID, recordID uuid.UUID, after *Position, limit int) ([]Entry, error) {
	var (
		afterAt any
		afterID *uuid.UUID
		out     []Entry
	)
	if after != nil {
		afterAt, afterID = after.At, &after.ID
	}
	err := r.inTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, actionRunsSQL, tenantID, recordID, afterID, afterAt, limit)
		if err != nil {
			return fmt.Errorf("audit/read: action runs: %w", err)
		}
		out, err = scan(rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].DiffSalt = nil // no reader checks the hash of a masked diff
	}
	return out, nil
}

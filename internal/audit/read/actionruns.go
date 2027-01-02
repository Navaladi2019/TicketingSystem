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

// ActionRunFilter says which entries of workflows and AI agents RawActionRuns
// returns (ADR-012-A3, ADR-019-E3 E3-4). Those of people it always returns. The
// zero value returns the fewest.
type ActionRunFilter struct {
	// Workflow: those of workflows.
	Workflow bool
	// AIRuns: those of these AI runs. An entry belongs to an AI run if its source
	// is ai or it has an ai_run_id, which an action that a person accepted has.
	AIRuns []uuid.UUID
	// Erased: those whose diff was erased, whosever they are. They have lost
	// their ai_run_id.
	Erased bool
}

// actionRunsSQL reads through audit_log_subject (tenant_id, subject_type,
// subject_id, occurred_at DESC). The subject type is a literal so that the
// planner knows it. ai_run_id is in the first op, which a cut diff keeps too. An
// entry with the source ai and no id is left out: the CASE is then NULL. Workflow
// entries that f leaves out go first, because #>> parses the whole diff, which
// can be 64 KB.
const actionRunsSQL = `SELECT ` + columns + `
FROM audit_log
WHERE tenant_id = $1 AND subject_type = '` + subjectActionRun + `' AND subject_id = $2
  AND CASE
    WHEN diff IS NULL THEN $6::boolean
    WHEN source = 'workflow' AND NOT $8::boolean THEN false
    WHEN source = 'ai' OR diff #>> '{0,value,ai_run_id}' IS NOT NULL THEN diff #>> '{0,value,ai_run_id}' = ANY($7::text[])
    WHEN source = 'workflow' THEN $8::boolean
    ELSE true END
  AND ($3::uuid IS NULL OR (occurred_at, id) < ($4::timestamptz, $3::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT $5`

// RawActionRuns returns up to limit action_run entries of one record, newest
// first (occurred_at, then id, both descending), older than after when after
// is not nil. An erased entry has a nil Diff. What f leaves out is not counted
// and makes no page short.
//
// The diffs are NOT masked, and they hold the inputs of the actions. Only
// listRecordDecisions may call this: it hides each input the reader may not
// see (ADR-019 D12). TestOnlyDecisionsReadsRawActionRuns keeps it so. The
// caller has already checked, in its own nava_app transaction, that the
// reader may read the record (ADR-004-A1 A1-7).
func (r *Reader) RawActionRuns(ctx context.Context, tenantID, recordID uuid.UUID, f ActionRunFilter, after *Position, limit int) ([]Entry, error) {
	var (
		afterAt any
		afterID *uuid.UUID
		out     []Entry
	)
	if after != nil {
		afterAt, afterID = after.At, &after.ID
	}
	aiRuns := make([]string, len(f.AIRuns))
	for i, id := range f.AIRuns {
		aiRuns[i] = id.String()
	}
	err := r.inTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, actionRunsSQL, tenantID, recordID, afterID, afterAt, limit,
			f.Erased, aiRuns, f.Workflow)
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

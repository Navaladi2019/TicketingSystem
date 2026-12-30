package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// actionRunMember is the one member of an action_run entry's diff.
const actionRunMember = "action_run"

// outcomeRan is the outcome of an action that saved the record.
const outcomeRan = "ran"

// ActionInput is an input given to an action, as its action_run entry holds
// it. Fields are the record's fields it sets, so that a reader's masks can be
// applied to the value without the old document (ADR-019 D12).
type ActionInput struct {
	Name   string
	Value  any
	Fields []string
}

// ActionRun is an action that ran.
type ActionRun struct {
	Action          string
	DocumentVersion int
	// Started and Refused are the keys of the workflows it started, and of
	// those it didn't: refused by the loop limit, or switched off.
	Started, Refused []string
	Inputs           []ActionInput
}

// patchAdd is an RFC 6902 add.
type patchAdd struct {
	Op    string            `json:"op"`
	Path  patchwalk.Pointer `json:"path"`
	Value any               `json:"value"`
}

func (in ActionInput) add() patchAdd {
	fields := in.Fields
	if fields == nil {
		fields = []string{}
	}
	return patchAdd{"add", patchwalk.FromSegments([]string{actionRunMember, "inputs", in.Name}), struct {
		Value  any      `json:"value"`
		Fields []string `json:"fields"`
	}{in.Value, fields}}
}

// Secret reports whether the audit log refuses the input's value as a secret
// (ADR-004 R6).
func (in ActionInput) Secret() (bool, error) {
	diff, err := json.Marshal([]patchAdd{in.add()})
	if err != nil {
		return false, fmt.Errorf("pipeline: encode action input: %w", err)
	}
	err = secrets.Check(diff, nil, secrets.DomainRecord)
	if _, secret := errors.AsType[*secrets.ErrSecretInDiff](err); secret {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("pipeline: check action input: %w", err)
	}
	return false, nil
}

// AuditActionRun writes the action_run entry of an action (ADR-019 D12) in
// tx, the transaction of the action's save. rec is the record as that save
// left it, and before its version until then: the entry carries the same
// versions and causation as the save's own.
//
// The diff's first op holds everything but the inputs, which follow one op
// each: the audit log cuts a long diff after a whole op, so what is lost is
// only ever an input.
func AuditActionRun(ctx context.Context, tx pgx.Tx, rec *Record, before int64, actorID uuid.UUID, source Source, run ActionRun) error {
	ops := make([]patchAdd, 0, 1+len(run.Inputs))
	ops = append(ops, patchAdd{"add", patchwalk.FromSegments([]string{actionRunMember}), struct {
		Action          string   `json:"action"`
		DocumentVersion int      `json:"document_version"`
		Outcome         string   `json:"outcome"`
		Started         []string `json:"started"`
		Refused         []string `json:"refused"`
		Inputs          struct{} `json:"inputs"`
	}{run.Action, run.DocumentVersion, outcomeRan, append([]string{}, run.Started...), append([]string{}, run.Refused...), struct{}{}}})
	for _, in := range run.Inputs {
		ops = append(ops, in.add())
	}
	diff, err := json.Marshal(ops)
	if err != nil {
		return fmt.Errorf("pipeline: encode action_run diff: %w", err)
	}
	defID, after := rec.EntityDefinitionID, rec.Version
	if _, err := audit.Append(ctx, tx, audit.Entry{
		Domain:             audit.DomainRecord,
		Action:             audit.ActionRun,
		SubjectType:        subjects.ActionRun,
		SubjectID:          rec.ID,
		EntityDefinitionID: &defID,
		VersionBefore:      &before,
		VersionAfter:       &after,
		Actor:              actor(actorID, source),
		Source:             audit.Source(source),
		CausationID:        rec.CausationOriginID,
		CausationDepth:     rec.CausationDepth,
		RequestID:          requestID(ctx),
		Diff:               diff,
	}); err != nil {
		return fmt.Errorf("pipeline: audit the action: %w", err)
	}
	return nil
}

// suppressedSQL looks for an entry of this very transaction. occurred_at is
// its now(), which leads the index audit_log's commit key has.
const suppressedSQL = `SELECT EXISTS (SELECT 1 FROM audit_log
WHERE tenant_id = $1 AND occurred_at = now() AND txid = pg_current_xact_id()
  AND subject_type = $2 AND subject_id = $3 AND version_after = $4)`

// AuditSuppressedOnce is AuditSuppressed for a caller that claims a start
// after a save has called the EventSink: when the save itself was already
// refused the same start, that entry stands for both, as a second one would
// end the transaction (audit.ErrDuplicateEntry).
func AuditSuppressedOnce(ctx context.Context, tx pgx.Tx, c cascade.Claim, ev Event) error {
	origin, _ := c.Causation()
	var written bool
	err := tx.QueryRow(ctx, suppressedSQL, c.TenantID(), string(audit.SubjectCascadeKey),
		audit.CascadeKey(c.TenantID(), origin, c.RecordID(), c.DefinitionID()), c.Version()).Scan(&written)
	if err != nil {
		return fmt.Errorf("pipeline: look for the suppressed start: %w", err)
	}
	if written {
		return nil
	}
	return AuditSuppressed(ctx, tx, c, ev)
}

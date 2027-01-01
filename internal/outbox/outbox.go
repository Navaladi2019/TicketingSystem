// Package outbox is the producer side of the transactional outbox (ADR-001
// I6, I9, Annex A.2 "Writing outbox rows"; PLAN-001 T29). EnqueueAtVersion and
// EnqueueStart write one outbox row in the caller's tenant transaction; the
// relay (T30a, T30b) is the only reader that dispatches it to Temporal.
//
// The package never writes the records table (PLAN-003 D-3-6, TICK-411): the
// record write pipeline's UPDATE is the one place records.version moves, and
// a producer enqueues at the version that write gave the record.
//
// The tenant is never an argument: every Enqueue function runs in a
// transaction opened by tenancy.InTenantTx and takes tenant_id from the row
// it locks (the records row, or for EnqueueSeal the tenant's
// audit_chain_head row), which it can see only for that transaction's
// tenant.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/propagation"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

var (
	// ErrCascadeTooDeep means the entry's causation depth is beyond
	// config.CascadeDepthLimit (I9). Nothing is written.
	ErrCascadeTooDeep = errors.New("outbox: cascade too deep")
	// ErrNoOpenWorkflow means a signal entry found no open workflow_ref of its kind
	// on the record.
	ErrNoOpenWorkflow = errors.New("outbox: no open workflow for signal")
	// ErrRecordNotFound means the transaction's tenant has no such record, or the
	// transaction has no tenant.
	ErrRecordNotFound = errors.New("outbox: record not found")
	// ErrInvalidEntry means the entry breaks the contract below. Nothing is written.
	ErrInvalidEntry = errors.New("outbox: invalid entry")
	// ErrVersionMismatch means EnqueueAtVersion was given a version the
	// record does not have in this transaction. Nothing is written.
	ErrVersionMismatch = errors.New("outbox: record version mismatch")
	// ErrHeadNotFound means the transaction's tenant has no audit_chain_head
	// row, or the transaction has no tenant. EnqueueSeal writes nothing.
	ErrHeadNotFound = errors.New("outbox: audit chain head not found")
)

// Target is where the relay delivers a row. It is sealed: only TargetStart
// and TargetSignal implement it.
type Target interface{ isTarget() }

// TargetStart starts a new workflow of Kind (the Temporal workflow type).
type TargetStart struct{ Kind string }

// TargetSignal signals the newest open workflow of Kind on the entry's
// record, found through workflow_ref.
type TargetSignal struct{ Kind, SignalName string }

func (TargetStart) isTarget()  {}
func (TargetSignal) isTarget() {}

// Causation is the cascade record every row carries (I9): the event that
// started the cascade, and how many writes deep this one is. Every row has an
// origin, depth 0 included: a depth-0 write mints a new one (ADR-001 A5-3),
// so a row with no origin cannot slip past the start key.
type Causation struct {
	OriginID uuid.UUID
	Depth    int16
}

// Entry is one outbox row to write.
//
// Kind is the name the relay dispatches to and is stored as outbox.kind: the
// workflow type for a start (it must equal TargetStart.Kind) and the signal
// name for a signal (it must equal TargetSignal.SignalName). The relay tells
// a start from a signal by target_key: only a start row's ends in its own id.
type Entry struct {
	Kind        string
	KindVersion int
	DedupeKey   string
	RecordID    uuid.UUID
	Target      Target
	Causation   Causation
	// Payload holds references only (CI-7): see ValidatePayload. Nil is {}.
	Payload json.RawMessage
}

// kindPattern bounds every kind and signal name, so a target_key
// (<kind>:<uuid>) can carry no free text and so no PII (TICK-94 item 3).
var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,99}$`)

// ValidKind reports whether s may be a kind, a target kind or a signal name.
// The relay checks every row it dispatches with it.
func ValidKind(s string) bool { return kindPattern.MatchString(s) }

// InterpreterKind is the workflow type of the workflow interpreter. Its
// starts go through EnqueueStart under a cascade.Claim (A5-6), or through
// EnqueueRetryStart under a cascade.RetryClaim (ADR-024 D9).
const InterpreterKind = "nava.interpreter"

// AgentKind is the workflow type of our own AI agent, a child of an interpreter
// run. Its workflow_ref row has outbox_id = agent_run.id and no outbox row
// (ADR-012-E4 E4-3).
const AgentKind = "nava.agent"

// AgentWakeKind is the signal that tells a waiting agent to read its rows
// again. It carries nothing, and goes through EnqueueAgentWake only.
const AgentWakeKind = "nava.agent.wake"

// InterpreterSignalKind is the one signal name the interpreter listens on
// (interp.SignalName, D-3-12). A signal to an interpreter run goes through
// EnqueueSignal only, so it always has its workflow_cause row (D-3-29).
const InterpreterSignalKind = "nava.interpreter.signal"

// SealKind is the workflow type of the audit sealer (ADR-004 R16). Its
// starts are not tied to a record and go through EnqueueSeal only
// (ADR-001 A6.3).
const SealKind = "audit.seal"

// FieldIndexBackfillKind is the workflow type of the field-index backfill
// (ADR-006 D10, P7-04). Its starts are not tied to a record and go through
// EnqueueFieldIndexBackfill only.
const FieldIndexBackfillKind = "field_index.backfill"

// SchemaBackfillKind is the workflow type of the schema backfill (ADR-009
// D1, D2; contract C3). Its starts are not tied to a record and go through
// EnqueueSchemaBackfill, or the rollout migration (D15), which writes the
// same row.
const SchemaBackfillKind = "schema.backfill"

// FieldIndexRemoveKind is the outbox kind of a field-index removal (ADR-006
// D11, TICK-750): like a backfill row, the relay delivers it as a signal to
// the tenant's coordinator, which runs FieldIndexRemove. Its rows go through
// EnqueueFieldIndexRemove only.
const FieldIndexRemoveKind = "field_index.remove"

// FieldIndexPromoteKind is the outbox kind of a field promotion
// (ADR-006-A3 A3-3, A3-5, TICK-1218): the operator's promote request writes
// it with the slot assignment and state promoting, and the T4 workflow
// FieldIndexPromote runs the sweep. Its rows go through
// EnqueueFieldIndexTransition only.
const FieldIndexPromoteKind = "field_index.promote"

// FieldIndexDemoteKind is the outbox kind of a field demotion (A3-5,
// TICK-1218), written with state demoting; T4's FieldIndexDemote runs it.
// Its rows go through EnqueueFieldIndexTransition only.
const FieldIndexDemoteKind = "field_index.demote"

// IsFieldIndexKind reports whether kind is one of the four field-index
// kinds (backfill, remove, promote, demote), which the relay delivers to the
// tenant's coordinator.
func IsFieldIndexKind(kind string) bool {
	switch kind {
	case FieldIndexBackfillKind, FieldIndexRemoveKind, FieldIndexPromoteKind, FieldIndexDemoteKind:
		return true
	}
	return false
}

// Delivery is the single argument the relay passes to Temporal for one row:
// the input of a started workflow, or the body of a signal. Like the row it
// comes from, it holds references only (CI-7). OutboxID is the id the
// workflow's signal handler dedupes on (I7, workerguard.AppliedSignals).
type Delivery struct {
	OutboxID       uuid.UUID       `json:"outbox_id"`
	KindVersion    int16           `json:"kind_version"`
	CausationID    *uuid.UUID      `json:"causation_id,omitempty"`
	CausationDepth int16           `json:"causation_depth"`
	Payload        json.RawMessage `json:"payload"`
}

const maxDedupeKeyLen = 200

const (
	// A duplicate retried after commit returns here, before the record lock;
	// the INSERT below catches the concurrent duplicate.
	dedupeLookupSQL = `SELECT id FROM outbox WHERE dedupe_key = $1`
	// The record lock. The write pipeline has already bumped the version in
	// this transaction (D-3-6), and its UPDATE holds the row lock, so this
	// only locks and reads. It comes before any workflow_ref lock (ADR-012
	// D11: record row first, then workflow_ref rows by id). It names the
	// transaction's tenant, so the scoping does not rest on RLS alone
	// (TICK-480).
	lockRecordSQL = `SELECT tenant_id, version FROM records WHERE id = $1 AND tenant_id = $2 FOR UPDATE`
	// The newest open ref of a kind on the record, locked, so that it is
	// still open when signalSeqSQL takes its number: a ref that closes while
	// this waits is passed over.
	openRefSQL = `SELECT outbox_id FROM workflow_ref
WHERE tenant_id = $1 AND record_id = $2 AND kind = $3 AND closed_at IS NULL
ORDER BY created_at DESC, outbox_id DESC LIMIT 1 FOR NO KEY UPDATE`
	// signalSeqSQL takes the next signal number of the ref outbox_id under
	// its row lock (ADR-012 D11): the target_seq of the signal. The ref must
	// be open, of its kind, on the entry's record. Never below the record's
	// version ($5): the release before signal_seq numbers signals with it and
	// leaves the counter alone, and the two run side by side during a deploy.
	signalSeqSQL = `UPDATE workflow_ref SET signal_seq = greatest(signal_seq + 1, $5)
WHERE tenant_id = $1 AND outbox_id = $2 AND record_id = $3 AND kind = $4 AND closed_at IS NULL
RETURNING signal_seq`
	insertSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING
RETURNING id`
	// signal_seq takes its default 0, the start row's own target_seq.
	// An interpreter run also names its definition ($5) and is marked as one
	// whose position is saved from its first step (ADR-021, TICK-1589). $8 is
	// the version its payload names (startVersion), so the API can tell what the
	// run may show before it walks. step_id stays NULL until the first save.
	//
	// Both starter columns are the chain of starters (ADR-024 D8, TICK-1946),
	// topmost first. $6 is the run whose write this start comes from: its own
	// chain with its version and saved step at the end, read from its row in
	// this statement and only in this tenant. If that row, its chain, its
	// version or its step is missing, both are NULL, "not recorded": never a
	// shorter chain, which array_append(NULL, x) would make. With no such run,
	// $7 (depth 0: a person's save or the date sweep) is an empty chain, and
	// anything deeper is NULL.
	insertRefSQL = `WITH parent AS (
    SELECT starter_version_ids || definition_version_id AS versions, starter_step_ids || step_id AS steps
    FROM workflow_ref
    WHERE tenant_id = $1 AND outbox_id = $6::uuid
      AND starter_version_ids IS NOT NULL AND starter_step_ids IS NOT NULL
      AND definition_version_id IS NOT NULL AND step_id IS NOT NULL)
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, position_tracked, definition_version_id,
    starter_version_ids, starter_step_ids)
VALUES ($1, $2, $3, $4, $5::uuid, $5::uuid IS NOT NULL, $8::uuid,
    CASE WHEN $6::uuid IS NOT NULL THEN (SELECT versions FROM parent) WHEN $7::boolean THEN '{}'::uuid[] END,
    CASE WHEN $6::uuid IS NOT NULL THEN (SELECT steps FROM parent) WHEN $7::boolean THEN '{}'::uuid[] END)`
	insertCauseSQL = `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth)
VALUES ($1, $2, $3, $4, $5)`
)

// EnqueueAtVersion writes e as an outbox row in tx and returns the row's id.
// The writer has already bumped the record's version in tx: the record write
// pipeline, whose UPDATE is the one place a write bumps it (PLAN-003 D-3-6).
// It locks the records row without bumping it again. version must be the
// record's version in tx, or it returns ErrVersionMismatch and writes nothing.
//
// A start row's target_key is <kind>:<its own id>, its target_seq is 0, and
// its workflow_ref row is inserted in tx with signal_seq 0. A signal row takes
// the target_key of the newest open workflow_ref of its kind on the record, or
// fails with ErrNoOpenWorkflow. Its target_seq is that row's next signal_seq,
// at least version, and the row stays locked until tx ends (ADR-012 D11).
//
// If the tenant already has a row with e.DedupeKey, it returns that row's id
// and a nil error and writes nothing, before it checks version: a nil error
// does not mean a row was written. Two signals to one workflow from one write
// get different numbers, in the order they were enqueued.
//
// The W3C traceparent of ctx's span, if any, is stored in trace_context so the
// relay can link the workflow to the request that wrote the row. tracestate
// and baggage never cross.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
//
// A start of InterpreterKind is ErrInvalidEntry: use EnqueueStart. So is a
// signal on InterpreterSignalKind, the one name an interpreter run acts on:
// use EnqueueSignal, which writes its workflow_cause row. (A signal of any
// other name to an InterpreterKind run is never received by the
// interpreter, so it resumes nothing; the S7 demo's stand-in body uses one.)
func EnqueueAtVersion(ctx context.Context, tx pgx.Tx, e Entry, version int64) (uuid.UUID, error) {
	if err := notOwnEntryPointStart(e); err != nil {
		return uuid.Nil, err
	}
	if e.Kind == InterpreterSignalKind {
		return uuid.Nil, fmt.Errorf("%w: a %s signal goes through EnqueueSignal", ErrInvalidEntry, InterpreterSignalKind)
	}
	if e.Kind == AgentWakeKind {
		return uuid.Nil, fmt.Errorf("%w: a %s signal goes through EnqueueAgentWake", ErrInvalidEntry, AgentWakeKind)
	}
	id, _, err := enqueue(ctx, tx, e, enqueueOpts{}, lockAtVersion(ctx, tx, e.RecordID, version))
	return id, err
}

// lockAtVersion is the record lock of EnqueueAtVersion and EnqueueSignal: it
// returns the record's version, which must be version.
func lockAtVersion(ctx context.Context, tx pgx.Tx, record uuid.UUID, version int64) func() (uuid.UUID, int64, error) {
	return func() (uuid.UUID, int64, error) {
		tenant, got, err := lockRecord(ctx, tx, lockRecordSQL, record)
		if err != nil {
			return uuid.Nil, 0, err
		}
		if got != version {
			return uuid.Nil, 0, fmt.Errorf("%w: have %d, given %d", ErrVersionMismatch, got, version)
		}
		return tenant, got, nil
	}
}

// EnqueueStart is the only way to enqueue a start of InterpreterKind (ADR-001
// A5-6) but the retry of a failed run (EnqueueRetryStart). c must be claimed (cascade.ClaimStart returned claimed = true) in
// tx; the row takes c.OutboxID() as its id, so the cascade_start row names
// it. e must be a start of InterpreterKind on c's record.
//
// The row's causation is the one stored on the record by the triggering
// write, read by ClaimStart under the tenant's RLS: e.Causation must be
// empty or equal to it. The depth limit applies as for EnqueueAtVersion.
//
// It locks the records row without bumping its version: the triggering
// write has already bumped it (D-3-6). A start's target_seq is 0, below every
// signal to its run. A dedupe key already in use is
// ErrInvalidEntry, because the claim's id would then name no row.
//
// The start's workflow_ref row names the claim's definition and the payload's
// version, and is marked position_tracked: the run saves its position from its
// first step (TICK-1589).
//
// by is the run whose own write this start comes from (its workflow_ref outbox
// id, pipeline.Event.WorkflowRef), or uuid.Nil for none. It gives the row its
// chain of starters (ADR-024 D8, TICK-1946), see insertRefSQL.
//
// In tx it also writes the start's workflow_cause row (D-3-29): its own
// outbox id, its own id as ref_outbox_id, and the row's origin and depth.
// The payload must be exactly {definition_version_id, record_id}
// (ValidateKindPayload, AR-041).
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueStart(ctx context.Context, tx pgx.Tx, c cascade.Claim, by uuid.UUID, e Entry) (uuid.UUID, error) {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalidEntry}, args...)...)
	}
	if !c.Claimed() {
		return uuid.Nil, invalid("the start key is not claimed")
	}
	if t, ok := e.Target.(TargetStart); !ok || t.Kind != InterpreterKind || e.Kind != InterpreterKind {
		return uuid.Nil, invalid("EnqueueStart enqueues only a start of %s", InterpreterKind)
	}
	if e.RecordID != c.RecordID() {
		return uuid.Nil, invalid("the entry's record is not the claim's")
	}
	origin, depth := c.Causation()
	claimed := Causation{OriginID: origin, Depth: depth}
	if e.Causation != (Causation{}) && e.Causation != claimed {
		return uuid.Nil, invalid("the entry's causation is not the one stored on the record")
	}
	e.Causation = claimed
	definition := c.DefinitionID()
	id, _, err := enqueue(ctx, tx, e, enqueueOpts{id: c.OutboxID(), definition: &definition, by: by, cause: true}, func() (uuid.UUID, int64, error) {
		tenant, version, err := lockRecord(ctx, tx, lockRecordSQL, e.RecordID)
		if err == nil && tenant != c.TenantID() {
			return uuid.Nil, 0, ErrRecordNotFound
		}
		return tenant, version, err
	})
	if err == nil && id != c.OutboxID() {
		return uuid.Nil, invalid("dedupe key already used by another row")
	}
	return id, err
}

// EnqueueSignal is the only way to enqueue a signal to a nava.interpreter
// run (D-3-14, D-3-29). ref is the run's workflow_ref outbox id (the id of
// its start row): it must be an open InterpreterKind ref on e's record in
// the transaction's tenant, or it returns ErrNoOpenWorkflow and writes
// nothing. e must be a signal on InterpreterSignalKind to InterpreterKind,
// with exactly the payload {signal} (ValidateKindPayload, AR-041).
//
// The row's target_key is nava.interpreter:<ref>, and its target_seq is the
// ref's next signal_seq, at least version, which must be the record's version
// in tx as for EnqueueAtVersion. The ref stays locked until tx ends, so a
// caller that signals several runs enqueues them in ascending ref order.
// In tx it also writes the signal's workflow_cause row:
// the new row's id, ref as ref_outbox_id, and e.Causation, the row's own
// origin and depth. A dedupe key already in use returns that row's id, a
// nil error, and writes nothing, as EnqueueAtVersion does.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueSignal(ctx context.Context, tx pgx.Tx, ref uuid.UUID, e Entry, version int64) (uuid.UUID, error) {
	t, ok := e.Target.(TargetSignal)
	if !ok || t.Kind != InterpreterKind || t.SignalName != InterpreterSignalKind || e.Kind != InterpreterSignalKind {
		return uuid.Nil, fmt.Errorf("%w: EnqueueSignal enqueues only a %s signal to %s", ErrInvalidEntry, InterpreterSignalKind, InterpreterKind)
	}
	if ref == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: no workflow_ref", ErrInvalidEntry)
	}
	id, _, err := enqueue(ctx, tx, e, enqueueOpts{ref: ref, cause: true}, lockAtVersion(ctx, tx, e.RecordID, version))
	return id, err
}

const agentRecordSQL = `SELECT record_id FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` + AgentKind + `' AND closed_at IS NULL`

// EnqueueAgentWake writes the signal that wakes the agent run after the
// decision on suggestion (ADR-012-E4). run must come from the suggestion's row,
// never from a request: agent.Decide is the caller. If the run isn't open it
// returns ErrNoOpenWorkflow and writes nothing.
//
// Unlike the other signals it doesn't lock the records row: the caller already
// holds the run's workflow_ref row, and a save locks the two the other way
// round. It starts no cascade, so it is its own cause at depth 0.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueAgentWake(ctx context.Context, tx pgx.Tx, run, suggestion uuid.UUID) (uuid.UUID, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: wake the agent: %w", err)
	}
	var record uuid.UUID
	switch err := tx.QueryRow(ctx, agentRecordSQL, tenant, run).Scan(&record); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrNoOpenWorkflow
	case err != nil:
		return uuid.Nil, fmt.Errorf("outbox: find the agent's run: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: new id: %w", err)
	}
	id, _, err = enqueue(ctx, tx, Entry{
		Kind: AgentWakeKind, KindVersion: 1, DedupeKey: AgentWakeKind + ":" + suggestion.String(), RecordID: record,
		Target: TargetSignal{Kind: AgentKind, SignalName: AgentWakeKind}, Causation: Causation{OriginID: id},
	}, enqueueOpts{id: id, ref: run}, func() (uuid.UUID, int64, error) { return tenant, 0, nil })
	return id, err
}

// notOwnEntryPointStart refuses, in EnqueueAtVersion, the starts that have
// their own entry point: InterpreterKind (EnqueueStart), SealKind
// (EnqueueSeal), SchemaBackfillKind (EnqueueSchemaBackfill), DateSweepKind
// (EnqueueDateSweep) and RunCheckKind (EnqueueRunCheck).
func notOwnEntryPointStart(e Entry) error {
	t, ok := e.Target.(TargetStart)
	if !ok {
		return nil
	}
	for _, k := range [...]struct{ kind, via string }{
		{InterpreterKind, "EnqueueStart"}, {SealKind, "EnqueueSeal"}, {SchemaBackfillKind, "EnqueueSchemaBackfill"},
		{DateSweepKind, "EnqueueDateSweep"}, {RunCheckKind, "EnqueueRunCheck"},
	} {
		if t.Kind == k.kind || e.Kind == k.kind {
			return fmt.Errorf("%w: a start of %s goes through %s", ErrInvalidEntry, k.kind, k.via)
		}
	}
	return nil
}

const (
	// The head lock (ADR-001 A6.3, ADR-004 R15). The predicate names the
	// transaction's tenant as well as RLS doing so, so a role that bypasses
	// RLS still locks only its own tenant's head. Taking a lock the caller
	// already holds is a no-op, so this is never a second lock.
	lockHeadSQL = `SELECT tenant_id, version FROM audit_chain_head WHERE tenant_id = $1 FOR UPDATE`
	// causation_id is the row's own id at depth 0: a seal run starts no
	// cascade and carries none forward (I9, A5-3).
	// Its column list is pinned: onboarding's seal insert (P5-33) and the
	// nava_onboard grant equal it (TestSealInsertMatchesOutbox), so the
	// no-option path never names available_at, which takes its default now().
	insertSealSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context)
VALUES ($1, $2, '` + SealKind + `', 1, $3, $4, $5, $1, 0, '{}', $6)
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING
RETURNING id`
	// insertDelayedSealSQL is insertSealSQL plus available_at, used only
	// when WithDelay is given (TICK-440). available_at is computed on the
	// database clock (now() is the transaction start), never the worker's:
	// $7 is the delay in seconds. TestDelayedSealInsertColumns pins its
	// columns to insertSealSQL's plus available_at.
	insertDelayedSealSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context, available_at)
VALUES ($1, $2, '` + SealKind + `', 1, $3, $4, $5, $1, 0, '{}', $6, now() + make_interval(secs => $7))
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING
RETURNING id`
	sealDedupeSQL = `SELECT id FROM outbox WHERE tenant_id = $1 AND dedupe_key = $2`
)

// SealOption tunes one EnqueueSeal call (PLAN-005 C5, as amended on
// TICK-440). The zero set of options is the original C5 behaviour.
type SealOption func(*sealOptions)

type sealOptions struct {
	delay   time.Duration
	delayed bool // WithDelay was given, even WithDelay(0)
}

// WithDelay makes the seal row available d after the transaction's start on
// the database clock: available_at = now() + d (ADR-004 R16, A1's
// seal_interval_s). A negative d makes EnqueueSeal return ErrInvalidEntry.
// Without it the row is available at once, as onboarding (P5-33) needs.
func WithDelay(d time.Duration) SealOption {
	return func(o *sealOptions) { o.delay, o.delayed = d, true }
}

// SealDedupeKey is the dedupe_key of the seal start row enqueued at
// headVersion (PLAN-005 C5).
func SealDedupeKey(headVersion int64) string {
	return fmt.Sprintf("%s%d", sealDedupePrefix, headVersion)
}

// sealDedupePrefix starts every seal row's dedupe key, and no other row's.
const sealDedupePrefix = SealKind + ":"

// EnqueueSeal writes the start row of one audit sealer run in tx and returns
// its id (PLAN-005 C5, ADR-001 A6.3). The row is not tied to a record:
//
//   - tenant_id is the tenant of tx (tenancy.TenantOf), never an argument;
//   - kind = SealKind, kind_version 1, payload {} (references only);
//   - target_key = audit.seal:<own id>, so the relay starts it as
//     t:<tenant>:audit.seal:<id> with REJECT_DUPLICATE;
//   - target_seq = headVersion, the tenant's audit_chain_head.version;
//   - dedupe_key = SealDedupeKey(headVersion);
//   - causation is the row's own id at depth 0;
//   - available_at = now() + the WithDelay duration, or now() without it;
//   - no workflow_ref row: workflow_ref.record_id references records, and a
//     seal run is never signalled.
//
// The caller holds the tenant's head row FOR UPDATE in tx and passes the
// version it read there (A1, after bumping it; chain:reseed reuses the
// version and goes through EnqueueReseed, because its dedupe key must
// differ). EnqueueSeal locks the head itself before it writes, so a row is never
// written without the head lock held in tx; if headVersion is not the
// head's version under that lock it returns ErrVersionMismatch and writes
// nothing. A tenant with no head, or tx with no tenant, is ErrHeadNotFound.
// The head is locked by the tenant of tx, and the insert runs under the
// outbox RLS WITH CHECK, which refuses a row whose tenant_id is not the
// transaction's.
//
// If the tenant already has a row with this dedupe key, it returns that
// row's id and a nil error and writes nothing, whatever delay it was given.
// Only a seal row can hold it: every other producer refuses a dedupe key with
// the SealKind prefix.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueSeal(ctx context.Context, tx pgx.Tx, headVersion int64, opts ...SealOption) (uuid.UUID, error) {
	var o sealOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.delay < 0 {
		return uuid.Nil, fmt.Errorf("%w: negative seal delay", ErrInvalidEntry)
	}
	tenant, err := lockHead(ctx, tx, headVersion)
	if err != nil {
		return uuid.Nil, err
	}
	return insertSeal(ctx, tx, tenant, headVersion, SealDedupeKey(headVersion), o)
}

// ReseedDedupeKey is the dedupe_key of the seal start row chain:reseed
// enqueues at headVersion for the audit/reseed entry reseedID. It differs
// from SealDedupeKey(headVersion), which the dead lineage's row already
// holds, and from every other reseed's.
func ReseedDedupeKey(headVersion int64, reseedID uuid.UUID) string {
	return fmt.Sprintf("%s%d:reseed:%s", sealDedupePrefix, headVersion, reseedID)
}

// EnqueueReseed writes the start row of a new audit sealer lineage for
// chain:reseed (ADR-004 R17, PLAN-005 C5 as amended on TICK-439) and returns
// its id. It follows EnqueueSeal's rules: the tenant is the tenant of tx, the
// payload is {}, target_key = audit.seal:<own id>, target_seq = headVersion,
// no delay, and the head is locked here before the write, with
// ErrVersionMismatch and ErrHeadNotFound as there.
//
// The head's version is reused without bumping it, so the dead lineage's row
// already holds SealDedupeKey(headVersion). The key is ReseedDedupeKey
// instead: a reseed at an unchanged version gets a new row and so a new run,
// while a retry with the same reseedID, the id of the audit/reseed entry the
// same call writes, returns the row it wrote and nothing more.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueReseed(ctx context.Context, tx pgx.Tx, headVersion int64, reseedID uuid.UUID) (uuid.UUID, error) {
	if reseedID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: no reseed id", ErrInvalidEntry)
	}
	tenant, err := lockHead(ctx, tx, headVersion)
	if err != nil {
		return uuid.Nil, err
	}
	return insertSeal(ctx, tx, tenant, headVersion, ReseedDedupeKey(headVersion, reseedID), sealOptions{})
}

// lockHead locks the tx tenant's audit_chain_head row and checks that its
// version is headVersion. It returns the tenant read from that row.
func lockHead(ctx context.Context, tx pgx.Tx, headVersion int64) (uuid.UUID, error) {
	if headVersion < 1 {
		return uuid.Nil, fmt.Errorf("%w: head version %d is below 1", ErrInvalidEntry, headVersion)
	}
	txTenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return uuid.Nil, ErrHeadNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: %w", err)
	}
	var (
		tenant uuid.UUID
		got    int64
	)
	switch err := tx.QueryRow(ctx, lockHeadSQL, txTenant).Scan(&tenant, &got); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrHeadNotFound
	case err != nil:
		return uuid.Nil, fmt.Errorf("outbox: lock audit chain head: %w", err)
	}
	if got != headVersion {
		return uuid.Nil, fmt.Errorf("%w: head has %d, given %d", ErrVersionMismatch, got, headVersion)
	}
	return tenant, nil
}

// insertSeal inserts one seal start row under dedupe and returns its id, or
// the id of the tenant's row that already holds dedupe.
func insertSeal(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, headVersion int64, dedupe string, o sealOptions) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: new id: %w", err)
	}
	// RLS WITH CHECK refuses a row whose tenant_id is not app.tenant_id.
	var inserted uuid.UUID
	args := []any{id, tenant, dedupe, SealKind + ":" + id.String(), headVersion, traceparent(ctx)}
	sql := insertSealSQL
	if o.delayed {
		sql, args = insertDelayedSealSQL, append(args, o.delay.Seconds())
	}
	err = tx.QueryRow(ctx, sql, args...).Scan(&inserted)
	if err == nil {
		return inserted, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("outbox: insert seal row: %w", err)
	}
	var existing uuid.UUID
	if err := tx.QueryRow(ctx, sealDedupeSQL, tenant, dedupe).Scan(&existing); err != nil {
		return uuid.Nil, fmt.Errorf("outbox: dedupe lookup after conflict: %w", err)
	}
	return existing, nil
}

// lockRecord runs the record lock in the transaction's tenant and returns the
// record's tenant and version. A record of
// another tenant is ErrRecordNotFound, with RLS or without it, and so is any
// record in a transaction with no tenant.
func lockRecord(ctx context.Context, tx pgx.Tx, sql string, record uuid.UUID) (uuid.UUID, int64, error) {
	txTenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return uuid.Nil, 0, ErrRecordNotFound
	}
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("outbox: lock record: %w", err)
	}
	var (
		tenant  uuid.UUID
		version int64
	)
	switch err := tx.QueryRow(ctx, sql, record, txTenant).Scan(&tenant, &version); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, 0, ErrRecordNotFound
	case err != nil:
		return uuid.Nil, 0, fmt.Errorf("outbox: lock record: %w", err)
	}
	return tenant, version, nil
}

// takeSignalSeq locks a signal's target and takes its next number. ref is the
// workflow_ref it names, or uuid.Nil for the newest open one of kind on the
// record. No open ref is ErrNoOpenWorkflow, also when it closes while this
// waits for its row.
func takeSignalSeq(ctx context.Context, tx pgx.Tx, tenant, ref, record uuid.UUID, kind string, version int64) (uuid.UUID, int64, error) {
	if ref == uuid.Nil {
		switch err := tx.QueryRow(ctx, openRefSQL, tenant, record, kind).Scan(&ref); {
		case errors.Is(err, pgx.ErrNoRows):
			return uuid.Nil, 0, ErrNoOpenWorkflow
		case err != nil:
			return uuid.Nil, 0, fmt.Errorf("outbox: find open workflow: %w", err)
		}
	}
	var seq int64
	switch err := tx.QueryRow(ctx, signalSeqSQL, tenant, ref, record, kind, version).Scan(&seq); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, 0, ErrNoOpenWorkflow
	case err != nil:
		return uuid.Nil, 0, fmt.Errorf("outbox: take signal number: %w", err)
	}
	return ref, seq, nil
}

// enqueueOpts are what EnqueueStart and EnqueueSignal add to the common
// path. The zero value is EnqueueAtVersion's.
type enqueueOpts struct {
	// id is the row's id, or uuid.Nil to mint a UUIDv7.
	id uuid.UUID
	// ref names the open workflow_ref a signal targets; uuid.Nil targets
	// the newest open one of its kind.
	ref uuid.UUID
	// definition is the workflow definition an interpreter start runs; nil
	// for every other kind.
	definition *uuid.UUID
	// by is the run whose write a start comes from; uuid.Nil for none.
	by uuid.UUID
	// cause writes the row's workflow_cause row in tx (D-3-29).
	cause bool
	// retry is the claim of a start that retries a failed run; nil for every
	// other row. Only with it may the payload have StartStepKey.
	retry *cascade.RetryClaim
}

// enqueue is EnqueueAtVersion, EnqueueStart and EnqueueSignal; lock locks
// the record and returns its tenant and version. inserted is
// false when the dedupe key already named a row, whose id it returns.
func enqueue(ctx context.Context, tx pgx.Tx, e Entry, o enqueueOpts, lock func() (uuid.UUID, int64, error)) (_ uuid.UUID, inserted bool, _ error) {
	if e.Causation.Depth > config.CascadeDepthLimit {
		return uuid.Nil, false, fmt.Errorf("%w: depth %d, limit %d", ErrCascadeTooDeep, e.Causation.Depth, config.CascadeDepthLimit)
	}
	payload, err := validate(e, o.retry != nil)
	if err != nil {
		return uuid.Nil, false, err
	}

	var existing uuid.UUID
	switch err := tx.QueryRow(ctx, dedupeLookupSQL, e.DedupeKey).Scan(&existing); {
	case err == nil:
		return existing, false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, false, fmt.Errorf("outbox: dedupe lookup: %w", err)
	}

	tenant, version, err := lock()
	if err != nil {
		return uuid.Nil, false, err
	}

	id := o.id
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return uuid.Nil, false, fmt.Errorf("outbox: new id: %w", err)
		}
	}
	var (
		targetKey string
		seq       int64 // a start's is 0
		ref       = id
	)
	switch t := e.Target.(type) {
	case TargetStart:
		targetKey = t.Kind + ":" + id.String()
	case TargetSignal:
		if ref, seq, err = takeSignalSeq(ctx, tx, tenant, o.ref, e.RecordID, t.Kind, version); err != nil {
			return uuid.Nil, false, err
		}
		targetKey = t.Kind + ":" + ref.String()
	}

	var got uuid.UUID
	err = tx.QueryRow(ctx, insertSQL, id, tenant, e.Kind, e.KindVersion, e.DedupeKey, targetKey, seq,
		e.Causation.OriginID, e.Causation.Depth, payload, traceparent(ctx)).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.QueryRow(ctx, dedupeLookupSQL, e.DedupeKey).Scan(&existing); err != nil {
			return uuid.Nil, false, fmt.Errorf("outbox: dedupe lookup after conflict: %w", err)
		}
		return existing, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("outbox: insert: %w", err)
	}

	if t, ok := e.Target.(TargetStart); ok {
		var by *uuid.UUID
		if o.by != uuid.Nil {
			by = &o.by
		}
		runs, err := startVersion(t.Kind, payload)
		if err != nil {
			return uuid.Nil, false, err
		}
		if o.retry != nil {
			err = insertRetryRef(ctx, tx, *o.retry)
		} else {
			_, err = tx.Exec(ctx, insertRefSQL, tenant, id, e.RecordID, t.Kind, o.definition, by, e.Causation.Depth == 0, runs)
		}
		if err != nil {
			return uuid.Nil, false, fmt.Errorf("outbox: insert workflow_ref: %w", err)
		}
	}
	// The cause copies the row just written: its id, its ref, its origin
	// and depth. Never a Command field or a workflow input (D-3-29, the
	// P3-40 security conditions).
	if o.cause {
		if _, err := tx.Exec(ctx, insertCauseSQL, tenant, id, ref, e.Causation.OriginID, e.Causation.Depth); err != nil {
			return uuid.Nil, false, fmt.Errorf("outbox: insert workflow_cause: %w", err)
		}
	}
	return id, true, nil
}

// startVersion is the definition version the start's validated payload names,
// nil for every kind but InterpreterKind.
func startVersion(kind string, payload json.RawMessage) (*uuid.UUID, error) {
	if kind != InterpreterKind {
		return nil, nil
	}
	var p struct {
		Version *uuid.UUID `json:"definition_version_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.Version == nil {
		return nil, fmt.Errorf("%w: the start names no definition version", ErrInvalidEntry)
	}
	return p.Version, nil
}

// validate checks everything that needs no database, and returns the payload
// to store. retry says that e starts a retried run, whose payload names its start
// step; no other start's may.
func validate(e Entry, retry bool) (json.RawMessage, error) {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalidEntry}, args...)...)
	}
	if e.Causation.Depth < 0 {
		return nil, invalid("negative causation depth")
	}
	if e.Causation.OriginID == uuid.Nil {
		return nil, invalid("no causation origin (A5-3)")
	}
	if !kindPattern.MatchString(e.Kind) {
		return nil, invalid("kind must match %s", kindPattern)
	}
	if e.KindVersion < 1 || e.KindVersion > 32767 {
		return nil, invalid("kind version %d out of range", e.KindVersion)
	}
	if e.DedupeKey == "" || len(e.DedupeKey) > maxDedupeKeyLen {
		return nil, invalid("dedupe key must be 1 to %d bytes", maxDedupeKeyLen)
	}
	if strings.HasPrefix(e.DedupeKey, sealDedupePrefix) {
		return nil, invalid("dedupe keys starting %q are EnqueueSeal's", sealDedupePrefix)
	}
	if isDateSweepDedupeKey(e.DedupeKey) {
		return nil, invalid("dedupe keys starting %q are EnqueueDateSweep's", dateSweepDedupePrefix)
	}
	if isRunCheckDedupeKey(e.DedupeKey) {
		return nil, invalid("dedupe keys starting %q are EnqueueRunCheck's", runCheckDedupePrefix)
	}
	// A backfill is not tied to a record, so it has its own entry point. The
	// kind is guarded here, not in notOwnEntryPointStart, whose rows the
	// handbook build reads as the closed list of registered workflow kinds;
	// the worker registers this one in P7-05.
	switch e.Kind {
	case FieldIndexBackfillKind:
		return nil, invalid("a %s start goes through EnqueueFieldIndexBackfill", FieldIndexBackfillKind)
	case FieldIndexRemoveKind:
		return nil, invalid("a %s row goes through EnqueueFieldIndexRemove", FieldIndexRemoveKind)
	case FieldIndexPromoteKind, FieldIndexDemoteKind:
		return nil, invalid("a %s row goes through EnqueueFieldIndexTransition", e.Kind)
	}
	if e.RecordID == uuid.Nil {
		return nil, invalid("no record id")
	}
	switch t := e.Target.(type) {
	case TargetStart:
		if t.Kind != e.Kind {
			return nil, invalid("start target kind differs from entry kind")
		}
	case TargetSignal:
		if !kindPattern.MatchString(t.Kind) {
			return nil, invalid("signal target kind must match %s", kindPattern)
		}
		if t.SignalName != e.Kind {
			return nil, invalid("signal name differs from entry kind")
		}
	default:
		return nil, invalid("no target")
	}
	payload := e.Payload
	if payload == nil {
		payload = json.RawMessage("{}")
	}
	if err := ValidateKindPayload(e.Kind, payload); err != nil {
		return nil, err
	}
	if e.Kind == InterpreterKind {
		if _, step, err := SplitRetryStart(payload); err != nil || (step != uuid.Nil) != retry {
			return nil, invalid("the start of a retried run goes through EnqueueRetryStart, and only that names a start step")
		}
	}
	return payload, nil
}

// kindPayloadKeys is the per-kind payload key allow-list (AR-041, D-3-14):
// a row of a listed kind carries exactly these keys. A start's kind is its
// workflow type and a signal's its signal name, so the interpreter's start
// and its signal have an entry each. Every production kind is listed; a
// kind not listed (the demos, test kinds) keeps the pattern rule only.
//
//nolint:gochecknoglobals // fixed table, read only
var kindPayloadKeys = map[string][]string{
	InterpreterKind:        {"definition_version_id", "record_id"},
	InterpreterSignalKind:  {"signal"},
	AgentWakeKind:          {}, // the rows hold the decision
	SealKind:               {},
	DateSweepKind:          {},
	RunCheckKind:           {},
	FieldIndexBackfillKind: {"tenant_id", "field_id"},
	SchemaBackfillKind:     {"entity_definition_id"},
	FieldIndexRemoveKind:   {"tenant_id", "field_id"},
	FieldIndexPromoteKind:  {"tenant_id", "field_id"},
	FieldIndexDemoteKind:   {"tenant_id", "field_id"},
}

// StartStepKey is the third payload key of an InterpreterKind start that
// retries a failed run (ADR-024 D9): the id of the step the run starts at.
const StartStepKey = "start_step"

// SplitRetryStart takes StartStepKey out of an InterpreterKind start's payload:
// it returns the payload the interpreter decodes and the step. A payload without
// the key comes back as it is, with uuid.Nil. A step that is not one non-nil
// canonical UUID is ErrInvalidEntry.
func SplitRetryStart(p json.RawMessage) (json.RawMessage, uuid.UUID, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(p, &fields); err != nil {
		return nil, uuid.Nil, fmt.Errorf("%w: payload must be a JSON object", ErrInvalidEntry)
	}
	raw, ok := fields[StartStepKey]
	if !ok {
		return p, uuid.Nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || !canonicalUUID(s) || s == uuid.Nil.String() {
		return nil, uuid.Nil, fmt.Errorf("%w: the start step is not one step id", ErrInvalidEntry)
	}
	delete(fields, StartStepKey)
	rest, err := json.Marshal(fields)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("outbox: encode payload: %w", err)
	}
	return rest, uuid.MustParse(s), nil
}

// ValidateKindPayload is ValidatePayload plus the per-kind allow-list
// (AR-041): a row of a kind kindPayloadKeys lists carries exactly its keys,
// no more and no fewer. Every Enqueue function and the relay apply it. An
// InterpreterKind start may also carry StartStepKey, which only
// EnqueueRetryStart writes.
// Like ValidatePayload, the error names no key.
func ValidateKindPayload(kind string, p json.RawMessage) error {
	if err := ValidatePayload(p); err != nil {
		return err
	}
	want, ok := kindPayloadKeys[kind]
	if !ok {
		return nil
	}
	if kind == InterpreterKind {
		rest, _, err := SplitRetryStart(p)
		if err != nil {
			return err
		}
		p = rest
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(p, &fields); err != nil {
		return fmt.Errorf("%w: payload must be a JSON object", ErrInvalidEntry)
	}
	bad := fmt.Errorf("%w: payload keys are not the allow-list of the row's kind", ErrInvalidEntry)
	if len(fields) != len(want) {
		return bad
	}
	for _, k := range want {
		if _, ok := fields[k]; !ok {
			return bad
		}
	}
	return nil
}

// payloadKeyPattern bounds every payload key (TICK-240), so a key can carry
// no free text: no spaces, punctuation, digits first or capitals, and at most
// 32 characters. outbox_payload_check (db/migrations/00009) uses the same
// pattern. A per-kind key allow-list was not workable; see
// docs/data/outbox-payload-check.md.
var payloadKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ValidatePayload enforces references only (ADR-001 R1, CI-7): a JSON object
// whose every key matches payloadKeyPattern and whose every value is a
// canonical UUID string or an array of them. Record data never enters an
// outbox row, so it never reaches a Temporal history.
//
// The error never quotes the payload, not even a key: a refused key may be
// the record data the rule keeps out.
func ValidatePayload(p json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(p, &fields); err != nil || fields == nil {
		return fmt.Errorf("%w: payload must be a JSON object", ErrInvalidEntry)
	}
	for name, v := range fields {
		if !payloadKeyPattern.MatchString(name) {
			return fmt.Errorf("%w: payload key must match %s", ErrInvalidEntry, payloadKeyPattern)
		}
		if !isReference(v) {
			return fmt.Errorf("%w: payload value is not a canonical UUID or an array of them", ErrInvalidEntry)
		}
	}
	return nil
}

// isReference reports whether v is a canonical UUID string or an array
// (possibly empty) of them.
func isReference(v json.RawMessage) bool {
	var one string
	if json.Unmarshal(v, &one) == nil {
		return canonicalUUID(one)
	}
	var many []string
	if json.Unmarshal(v, &many) != nil {
		return false
	}
	for _, s := range many {
		if !canonicalUUID(s) {
			return false
		}
	}
	return true
}

// canonicalUUID reports whether s is a UUID in the one form uuid.UUID.String
// writes: 36 characters, lowercase hex, hyphenated. uuid.Parse alone also
// takes the URN, braced and 32-digit forms, and either case.
func canonicalUUID(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}

// traceparent is ctx's span context as a W3C traceparent, or nil (NULL) when
// ctx has no valid span. Only the TraceContext propagator runs, and only its
// traceparent key is kept.
func traceparent(ctx context.Context) *string {
	c := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, c)
	tp := c.Get("traceparent")
	if tp == "" {
		return nil
	}
	return &tp
}

// FieldIndexBackfillDedupeKey is the dedupe_key of the backfill start row for
// field fieldID asked for by entity definition version requestedVersion.
func FieldIndexBackfillDedupeKey(fieldID uuid.UUID, requestedVersion int) string {
	return fieldIndexDedupeKey(FieldIndexBackfillKind, fieldID, requestedVersion)
}

// FieldIndexRemoveDedupeKey is the dedupe_key of the removal row for field
// fieldID asked for by entity definition version requestedVersion.
func FieldIndexRemoveDedupeKey(fieldID uuid.UUID, requestedVersion int) string {
	return fieldIndexDedupeKey(FieldIndexRemoveKind, fieldID, requestedVersion)
}

func fieldIndexDedupeKey(kind string, fieldID uuid.UUID, requestedVersion int) string {
	return fmt.Sprintf("%s:%s:%d", kind, fieldID, requestedVersion)
}

// EnqueueFieldIndexBackfill writes the start row of a field-index backfill
// for the registry row fieldID in tx's tenant and returns its id (ADR-006
// D10, P7-04). The publish transaction calls it once per newly flagged field.
//
// The row is not tied to a record: it has no workflow_ref, target_key =
// field_index.backfill:<own id>, target_seq = requestedVersion, causation_id
// = its own id at depth 0 (a backfill starts no cascade), and the payload is
// {tenant_id, field_id}: references only. requestedVersion is not in the
// payload because outbox_payload_check admits only UUID values; the workflow
// reads it from the registry row, and it is part of the dedupe_key, so a
// retry of the same publish returns the row it wrote and nothing more.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueFieldIndexBackfill(ctx context.Context, tx pgx.Tx, fieldID uuid.UUID, requestedVersion int) (uuid.UUID, error) {
	return enqueueFieldIndex(ctx, tx, FieldIndexBackfillKind, fieldID, requestedVersion)
}

// EnqueueFieldIndexRemove writes the removal row of the registry row
// fieldID in tx's tenant and returns its id (ADR-006 D11, TICK-750). The
// publish transaction calls it once per field it flips to removing. The row
// has the shape of EnqueueFieldIndexBackfill's, under FieldIndexRemoveKind:
// payload {tenant_id, field_id}, requestedVersion in target_seq and in the
// dedupe_key, so a retry of the same publish writes nothing more.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueFieldIndexRemove(ctx context.Context, tx pgx.Tx, fieldID uuid.UUID, requestedVersion int) (uuid.UUID, error) {
	return enqueueFieldIndex(ctx, tx, FieldIndexRemoveKind, fieldID, requestedVersion)
}

// FieldIndexTransitionDedupeKey is the dedupe_key of a promote or demote row
// for field fieldID: <kind>:<field id>:<transition id>. A field may be
// promoted, demoted and promoted again at one definition version, so the
// version cannot tell the transitions apart; transitionID does.
func FieldIndexTransitionDedupeKey(kind string, fieldID, transitionID uuid.UUID) string {
	return kind + ":" + fieldID.String() + ":" + transitionID.String()
}

// EnqueueFieldIndexTransition writes the row of a promotion or demotion of
// the registry row fieldID in tx's tenant and returns its id (ADR-006-A3
// A3-3, A3-5, TICK-1218). kind is FieldIndexPromoteKind or
// FieldIndexDemoteKind. The row has the shape of EnqueueFieldIndexBackfill's:
// payload {tenant_id, field_id}, target_seq = requestedVersion (the registry
// row's). transitionID names the request in the dedupe_key, so a retry of the
// same request returns the row it wrote and writes nothing more; the operator
// route derives it from the operator and the Idempotency-Key.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueFieldIndexTransition(ctx context.Context, tx pgx.Tx, kind string, fieldID, transitionID uuid.UUID, requestedVersion int) (uuid.UUID, error) {
	if kind != FieldIndexPromoteKind && kind != FieldIndexDemoteKind {
		return uuid.Nil, fmt.Errorf("%w: %s is not a field-index transition kind", ErrInvalidEntry, kind)
	}
	if transitionID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: no transition id", ErrInvalidEntry)
	}
	return enqueueFieldIndexKeyed(ctx, tx, kind, fieldID, requestedVersion, FieldIndexTransitionDedupeKey(kind, fieldID, transitionID))
}

func enqueueFieldIndex(ctx context.Context, tx pgx.Tx, kind string, fieldID uuid.UUID, requestedVersion int) (uuid.UUID, error) {
	return enqueueFieldIndexKeyed(ctx, tx, kind, fieldID, requestedVersion, fieldIndexDedupeKey(kind, fieldID, requestedVersion))
}

func enqueueFieldIndexKeyed(ctx context.Context, tx pgx.Tx, kind string, fieldID uuid.UUID, requestedVersion int, dedupe string) (uuid.UUID, error) {
	if fieldID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: no field id", ErrInvalidEntry)
	}
	if requestedVersion < 1 || requestedVersion > 32767 {
		return uuid.Nil, fmt.Errorf("%w: requested version %d out of range", ErrInvalidEntry, requestedVersion)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: %w", err)
	}
	payload, err := json.Marshal(map[string]string{"tenant_id": tenant.String(), "field_id": fieldID.String()})
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: encode payload: %w", err)
	}
	if err := ValidateKindPayload(kind, payload); err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: new id: %w", err)
	}
	var got uuid.UUID
	err = tx.QueryRow(ctx, insertSQL, id, tenant, kind, 1, dedupe,
		kind+":"+id.String(), int64(requestedVersion), id, 0, string(payload), traceparent(ctx)).Scan(&got)
	if err == nil {
		return got, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("outbox: insert %s row: %w", kind, err)
	}
	var existing uuid.UUID
	if err := tx.QueryRow(ctx, dedupeLookupSQL, dedupe).Scan(&existing); err != nil {
		return uuid.Nil, fmt.Errorf("outbox: dedupe lookup after conflict: %w", err)
	}
	return existing, nil
}

// SchemaBackfillDedupeKey is the dedupe_key of the schema backfill start row
// for entity definition definitionID at targetVersion (ADR-009 D1):
// schema-backfill:<entity_definition_id>:<target_version>.
func SchemaBackfillDedupeKey(definitionID uuid.UUID, targetVersion int) string {
	return fmt.Sprintf("schema-backfill:%s:%d", definitionID, targetVersion)
}

// EnqueueSchemaBackfill writes the start row of the schema backfill of
// entity definition definitionID at targetVersion in tx's tenant and returns
// its id (ADR-009 D1, contract C3). The publish that adds a default calls it
// in the transaction that inserts the schema_backfills row.
//
// The row is the one the rollout migration writes (D15): no workflow_ref,
// target_key = schema.backfill:<own id>, target_seq = targetVersion,
// causation_id = its own id at depth 0, and payload {entity_definition_id}:
// references only. targetVersion is not in the payload because
// outbox_payload_check admits only UUID values. The relay builds the workflow
// id from the row's tenant, the payload's definition and target_seq. The
// job's causation (the publish audit entry) is on the schema_backfills row,
// which the workflow reads under RLS. A retry of the same publish returns the
// row it wrote and nothing more.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueSchemaBackfill(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, targetVersion int) (uuid.UUID, error) {
	if definitionID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: no entity definition id", ErrInvalidEntry)
	}
	if targetVersion < 1 || targetVersion > math.MaxInt32 {
		return uuid.Nil, fmt.Errorf("%w: target version %d out of range", ErrInvalidEntry, targetVersion)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: %w", err)
	}
	payload, err := json.Marshal(map[string]string{"entity_definition_id": definitionID.String()})
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: encode payload: %w", err)
	}
	if err := ValidateKindPayload(SchemaBackfillKind, payload); err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: new id: %w", err)
	}
	dedupe := SchemaBackfillDedupeKey(definitionID, targetVersion)
	var got uuid.UUID
	err = tx.QueryRow(ctx, insertSQL, id, tenant, SchemaBackfillKind, 1, dedupe,
		SchemaBackfillKind+":"+id.String(), int64(targetVersion), id, 0, string(payload), traceparent(ctx)).Scan(&got)
	if err == nil {
		return got, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("outbox: insert schema backfill row: %w", err)
	}
	var existing uuid.UUID
	if err := tx.QueryRow(ctx, dedupeLookupSQL, dedupe).Scan(&existing); err != nil {
		return uuid.Nil, fmt.Errorf("outbox: dedupe lookup after conflict: %w", err)
	}
	return existing, nil
}

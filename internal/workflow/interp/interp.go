// Package interp is the workflow interpreter, nava.interpreter (P3-22a,
// PLAN-003 D-3-11, D-3-12, D-3-13, D-3-15): one Temporal workflow type that
// runs any published v1 definition (internal/workflow/def).
//
// It is reference-only (ADR-001 R1, CI-7). Workflow code holds the
// definition version id, the record id, the current step id and the
// workerguard.Directive the NextStep activity returns; never the definition
// or a record value. Every read and write happens in two regular activities:
//
//   - NextStep loads the definition version and the record for the tenant of
//     the nava-tenant header, resolves condition and branch steps, and returns
//     the first step that needs the workflow (timer, wait_signal,
//     update_record, apply, end) as a Directive;
//   - ApplyStep performs an update_record step through RecordWriter, with the
//     idempotency key wf:<workflow id>:<step id> (D-3-13). For apply, an
//     update_record step with on_rejected, it also answers where the run goes
//     on (ApplyResult).
//
// What a step type does is in its own package below internal/workflow/steptype;
// this package finds it through steptype/registry (ADR-024 D13).
//
// Only NextStep builds a Directive, and every Directive value comes from the
// published definition and its step-id map, never from a record field.
//
// See docs/architecture/workflow-interpreter.md.
package interp

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// WorkflowType is the registered name of the interpreter workflow, on the
// nava-tq queue (D-3-11). It is the one workflow type the guard lets receive a
// workerguard.Directive (workerguard.DirectiveWorkflow, TICK-386).
const WorkflowType = workerguard.DirectiveWorkflow

// Activity names. NextStep is the one activity the guard lets record a
// workerguard.Directive (workerguard.DirectiveActivity).
const (
	NextStepActivity  = workerguard.DirectiveActivity
	ApplyStepActivity = "nava.interpreter.ApplyStep"
	// The activities of an AI step (agentstep.go).
	StartAgentActivity   = "nava.interpreter.StartAgent"
	AgentOutcomeActivity = "nava.interpreter.AgentOutcome"
	EndAgentActivity     = "nava.interpreter.EndAgent"
)

// SignalName is the one Temporal signal name the interpreter listens on
// (D-3-12). Its argument is the relay's outbox.Delivery, whose payload is
// {"signal": <signal id>}; the signal id is the "signal:<name>" entry of the
// version's step-id map.
const SignalName = outbox.InterpreterSignalKind

// StepRef is the one argument of NextStep and ApplyStep. It holds UUIDs only,
// so the worker guard records it (internal/workerguard/args.go). Step is
// uuid.Nil for the definition's start step. Signal is set only on the
// NextStep call that follows a delivered signal, and is omitted otherwise,
// never null.
//
// Cause is the outbox id of the delivery, start or signal, that last
// resumed the run (D-3-29). It is a reference only: a writer reads the
// workflow_cause row it names, under RLS, and refuses a row that is not this
// run's (workerguard.ResolveCause). Nothing trusts a value carried here.
//
// The last three are set only on a NextStep call, and only when there is
// something to say (TICK-1589). Taken is the outbox id of the last delivery
// waitSignal received since the previous NextStep, used or dropped, also when
// the wait then timed out. From is the step the run just left (Directive.Step)
// and FromExit the way it left it (workerguard.ExitID); the first NextStep of a
// run, and of a run that continued as new, has neither.
type StepRef struct {
	DefinitionVersionID uuid.UUID  `json:"definition_version_id"`
	RecordID            uuid.UUID  `json:"record_id"`
	Step                uuid.UUID  `json:"step"`
	Signal              *uuid.UUID `json:"signal,omitempty"`
	Cause               uuid.UUID  `json:"cause"`
	Taken               *uuid.UUID `json:"taken,omitempty"`
	From                *uuid.UUID `json:"from_step_id,omitempty"`
	FromExit            *uuid.UUID `json:"from_exit,omitempty"`
}

// ApplyResult is where a run goes on after an apply Directive (ADR-024 D14):
// the next step, and the way out that leads there (workerguard.ExitID). It holds
// UUIDs only, so the worker guard records it. For an update_record Directive
// ApplyStep returns none, and the run follows the Directive's Next.
type ApplyResult struct {
	Next uuid.UUID `json:"next"`
	Exit uuid.UUID `json:"exit"`
}

// RecordChangedSignal is the wait_signal name a run waits on to hear about a
// change to its record. While NextStep has the run waiting on it, the run's
// workflow_ref.record_changed_signal_id is that signal's id, and the records
// pipeline's EventSink signals the run on every write to the record but its
// own (D-3-14, D-3-29).
const RecordChangedSignal = "record_changed"

// Version is one published definition version: the parsed definition and
// the step-id map def.AssignStepIDs assigned at publish (D-3-15).
type Version struct {
	Definition *def.Definition
	StepIDs    map[string]uuid.UUID
}

// DefinitionStore loads a published definition version of tenant. It returns
// ErrNotFound when tenant has no such version. Activity side only; the real
// adapter reads in workerguard.InTenantTx (P3-22b).
type DefinitionStore interface {
	Load(ctx context.Context, tenantID, versionID uuid.UUID) (*Version, error)
}

// RecordReader reads a record of tenant as encoding/json decodes it, with the
// record's version at that read. It returns ErrNotFound when tenant has no
// such record. NextStep hands the version to WaitTracker, so a wait is never
// set on a record that changed after the walk read it. Activity side only;
// the real adapter reads in workerguard.InTenantTx.
type RecordReader interface {
	Read(ctx context.Context, tenantID, recordID uuid.UUID) (map[string]any, int64, error)
}

// RecordWriter applies an update_record step's set to a record of tenant,
// once per idempotencyKey: a second call with the same key returns the first
// result and changes nothing (D-3-13). The real adapter writes through the
// records pipeline as the workflow actor (P3-43). cause is StepRef.Cause, the
// workflow_cause row the adapter takes the write's causation from; it is the
// only causation input. Business rejections wrap
// ErrValidation, ErrIllegalTransition, ErrForbidden or ErrLoopLimit; a missing
// record wraps ErrNotFound; a run that is closed when the write would happen
// wraps ErrRunClosed.
//
// idempotencyKey is the run's own key for stepID. At the start step of a retried
// run the adapter uses the key of the first run that tried the step instead
// (ADR-024 D9), which only the database knows.
//
// Apply is Write for a step with on_rejected (ADR-024 D14). It returns the way
// out the run takes: ExitNext if the change was saved, ExitOnRejected if the
// record's own rules refused it. The way out is stored with the key, so a second
// call with the same key returns it and evaluates nothing, whatever became of
// the record since. Every other refusal is an error, as from Write.
type RecordWriter interface {
	Write(ctx context.Context, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) error
	Apply(ctx context.Context, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) (workerguard.Exit, error)
}

// Port errors. Adapters wrap them; the activities map each to a fixed
// workerguard.Rejection, so no adapter text reaches a history.
var (
	ErrNotFound          = errors.New("interp: not found")
	ErrValidation        = errors.New("interp: record write failed validation")
	ErrIllegalTransition = errors.New("interp: record write is an illegal transition")
	ErrForbidden         = errors.New("interp: record write is forbidden")
	// ErrLoopLimit: the write is past the depth limit of a chain of workflows
	// that set each other off (I9).
	ErrLoopLimit = errors.New("interp: record write is past the loop limit")
	// ErrRunClosed: the run's workflow_ref row is closed or gone, so the write
	// was refused and nothing was written (ADR-024 "Stop and retry").
	ErrRunClosed = errors.New("interp: the run is closed")
	// ErrStaleCause is the ErrForbidden of a write whose cause is not the
	// run's newest workflow_cause row and whose key never committed: a newer
	// delivery reached the run mid-step. ApplyStep retries it with the run's
	// newest cause (CauseSource); errors.Is(err, ErrForbidden) holds.
	ErrStaleCause = fmt.Errorf("%w: cause is older than the run's newest", ErrForbidden)
)

// CauseSource returns the outbox id of the calling run's newest
// workflow_cause row (TICK-784). The run is the one the workflow id names,
// never an argument; tenantID must be the activity's verified tenant. The id
// is a reference only: RecordWriter resolves it again under RLS and refuses
// it unless it is this run's newest row. The real adapter is
// workerguard.CauseTracker.
type CauseSource interface {
	NewestCause(ctx context.Context, tenantID uuid.UUID) (uuid.UUID, error)
}

// WaitTracker saves where the run the activity belongs to is, on its
// workflow_ref row: its position, and the record_changed signal id it waits on
// or nil when it waits on none. The run is the one the workflow id names, never
// an argument. A non-nil RecordChanged is set only if the record is still at
// p.RecordVersion, the one the walk read; otherwise the adapter returns
// workerguard.ErrRecordMoved and NextStep re-walks. An attempt that is late is
// refused and changes nothing (ADR-021-E1). The real adapter is
// workerguard.WaitTracker.
type WaitTracker interface {
	SavePosition(ctx context.Context, tenantID, recordID uuid.UUID, p workerguard.Position) error
}

// AppliedSource answers a condition on applied (ADR-012-A3 P15): whether at
// least one action of the AI step stepID ran in the calling run, or, for a
// retried run that starts behind the step, in the run it retries (P16). A step
// the run did not pass is false. A run whose answer is not known yet is an
// error, never false. The run is the one the workflow id names, never an
// argument. The real adapter is workerguard.AppliedActions.
type AppliedSource interface {
	Applied(ctx context.Context, tenantID, stepID uuid.UUID) (bool, error)
}

// IdempotencyKey is the key ApplyStep writes a step with (D-3-13). The
// workflow id stays the same across continue-as-new, so a step keeps its key.
func IdempotencyKey(workflowID string, step uuid.UUID) string {
	return "wf:" + workflowID + ":" + step.String()
}

// PolicyTest is one named-policy test of a condition step (ADR-010 D9): does
// the record's Who principal ("requester" or "assignee") hold Op ("read" or
// "write") on the record under the policy Name of EntityType. Every field is
// a literal of the definition or the run's record id; no record value.
type PolicyTest struct {
	RecordID   uuid.UUID
	EntityType string
	Policy     string
	Who        string
	Op         string
}

// PolicyTester answers a PolicyTest for tenant, in an activity (I6), against
// the entity type's current access version, so a policy narrowed after the run
// started applies at the next call. It returns false, never an error, for a
// missing entity type or policy, a voided policy, a record of another entity
// type, or no principal; it returns ErrNotFound for a record the tenant does
// not have. The real adapter reads in one tenant transaction keyed on the
// run's stored tenant (recordports.PolicyTester).
type PolicyTester interface {
	Test(ctx context.Context, tenantID uuid.UUID, t PolicyTest) (bool, error)
}

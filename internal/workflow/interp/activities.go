package interp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
)

// Activities are NextStep, ApplyStep, the three of an AI step (agentstep.go) and
// AwaitTenantActive (hold.go). Register
// them with Register: all are regular activities, never local, because the guard accepts a Directive
// only as a regular activity's result (internal/workerguard/results.go).
type Activities struct {
	Definitions DefinitionStore
	Records     RecordReader
	Writer      RecordWriter
	// Waits records the record_changed wait (D-3-29). Nil records nothing:
	// the run is then never signalled about its record.
	Waits WaitTracker
	// Causes finds the run's newest cause when a write's cause went stale
	// mid-step (TICK-784). Nil leaves a stale cause refused, as ErrForbidden.
	Causes CauseSource
	// Policies answers a condition step's named-policy test against the
	// entity type's current access version (ADR-010 D9, TICK-957). Nil makes
	// every such test false.
	Policies PolicyTester
	// Applied answers a condition step on applied (ADR-012-A3 P15). Nil refuses
	// such a step: "no" would let a fallback repeat what the AI did.
	Applied AppliedSource
	// Agents starts and ends the agent of an AI step (agentstep.go). Nil refuses
	// such a step.
	Agents Agents
	// Tenants reads the tenant's state, which every step checks first
	// (ADR-016 D6). Nil fails every step: it never runs unchecked.
	Tenants TenantStates
}

// Re-walk bounds (TICK-784). Each is the number of extra tries inside one
// activity attempt, so a record or a run that moves faster than the activity
// backoff does not use up ActivityMaxAttempts.
const (
	// MaxRecordMovedRewalks is how many times NextStep re-walks when the
	// record moved between the walk's read and the wait (ErrRecordMoved).
	MaxRecordMovedRewalks = 5
	// MaxStaleCauseRetries is how many times ApplyStep retries a write with
	// the run's newest cause after it was refused as ErrStaleCause.
	MaxStaleCauseRetries = 3
)

// Register adds the activities to r under their fixed names.
func (a *Activities) Register(r worker.ActivityRegistry) {
	r.RegisterActivityWithOptions(a.NextStep, activity.RegisterOptions{Name: NextStepActivity})
	r.RegisterActivityWithOptions(a.ApplyStep, activity.RegisterOptions{Name: ApplyStepActivity})
	r.RegisterActivityWithOptions(a.StartAgent, activity.RegisterOptions{Name: StartAgentActivity})
	r.RegisterActivityWithOptions(a.AgentOutcome, activity.RegisterOptions{Name: AgentOutcomeActivity})
	r.RegisterActivityWithOptions(a.EndAgent, activity.RegisterOptions{Name: EndAgentActivity})
	r.RegisterActivityWithOptions(a.AwaitTenantActive, activity.RegisterOptions{Name: AwaitTenantActiveActivity})
}

// errNoTenant: the guard did not put a verified tenant on the context. It is
// not one of the Rejections, so the guard withholds its text; it is
// non-retryable because a retry has the same header.
func errNoTenant() error {
	return temporal.NewNonRetryableApplicationError("interp: no verified tenant", "nava.interp.NoTenant", nil)
}

// rejection maps a port error to its fixed Rejection, or returns err as is
// (the guard then withholds it as ErrTypeOpaque, retryable).
func rejection(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return workerguard.Rejected(workerguard.RejectNotFound)
	case errors.Is(err, ErrValidation):
		return workerguard.Rejected(workerguard.RejectValidation)
	case errors.Is(err, ErrIllegalTransition):
		return workerguard.Rejected(workerguard.RejectTransition)
	case errors.Is(err, ErrForbidden):
		return workerguard.Rejected(workerguard.RejectForbidden)
	case errors.Is(err, ErrLoopLimit):
		return workerguard.Rejected(workerguard.RejectLoopLimit)
	case errors.Is(err, ErrRunClosed):
		return workerguard.Rejected(workerguard.RejectRunClosed)
	}
	return err
}

// loaded is a version with its step-id map inverted.
type loaded struct {
	*Version
	keyOf map[uuid.UUID]string
}

// load reads the version for the header tenant. The tenant comes only from
// the context the activity guard set from the nava-tenant header.
func (a *Activities) load(ctx context.Context, ref StepRef) (uuid.UUID, *loaded, error) {
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return uuid.Nil, nil, errNoTenant()
	}
	if ref.DefinitionVersionID == uuid.Nil || ref.RecordID == uuid.Nil {
		return uuid.Nil, nil, workerguard.Rejected(workerguard.RejectInput)
	}
	v, err := a.Definitions.Load(ctx, tenant, ref.DefinitionVersionID)
	if err != nil {
		return uuid.Nil, nil, rejection(err)
	}
	if v == nil || v.Definition == nil {
		return uuid.Nil, nil, workerguard.Rejected(workerguard.RejectNotFound)
	}
	l := &loaded{Version: v, keyOf: make(map[uuid.UUID]string, len(v.StepIDs))}
	for k, id := range v.StepIDs {
		l.keyOf[id] = k
	}
	return tenant, l, nil
}

// stepKey is the key of a step id; uuid.Nil is the start step. A signal id is
// not a step.
func (l *loaded) stepKey(id uuid.UUID) (string, bool) {
	if id == uuid.Nil {
		return l.Definition.Start, true
	}
	k, ok := l.keyOf[id]
	if !ok {
		return "", false
	}
	_, isStep := l.Definition.Step(k)
	return k, isStep
}

// id is the step-id map entry for key; a version whose map misses a key is
// treated as not found.
func (l *loaded) id(key string) (*uuid.UUID, error) {
	id, ok := l.StepIDs[key]
	if !ok || id == uuid.Nil {
		return nil, workerguard.Rejected(workerguard.RejectNotFound)
	}
	return &id, nil
}

// NextStep returns the Directive for ref.Step, or for the first step after it
// that needs the workflow: condition and branch steps are resolved here,
// against the record. The walk is bounded by def.MaxSteps (the graph is
// acyclic). ref.Signal, when set, must be one of the version's signal ids.
//
// A suspended tenant's step is refused before anything else is read or
// written (refuseSuspended, hold.go); ApplyStep does the same.
//
// Before it returns a Directive it saves the run's position through Waits
// (TICK-1589), with the run's record_changed wait: the RecordChangedSignal id
// when the Directive is a wait_signal on it, nil for any other Directive
// (D-3-29). When the record
// moved after the walk read it (workerguard.ErrRecordMoved), NextStep walks
// again against the new version, up to MaxRecordMovedRewalks times, and then
// fails the attempt retryably (TICK-784). Any other failure to save the
// position fails the attempt, which is retried unless the run is closed.
func (a *Activities) NextStep(ctx context.Context, ref StepRef) (workerguard.Directive, error) {
	if err := a.refuseSuspended(ctx); err != nil {
		return workerguard.Directive{}, err
	}
	tenant, l, err := a.load(ctx, ref)
	if err != nil {
		return workerguard.Directive{}, err
	}
	for walk := 0; ; walk++ {
		d, version, passed, err := a.nextStep(ctx, tenant, l, ref)
		if err != nil {
			return workerguard.Directive{}, err
		}
		if a.Waits == nil {
			return d, nil
		}
		p, err := l.position(ctx, ref, d, version, passed)
		if err != nil {
			return workerguard.Directive{}, err
		}
		err = a.Waits.SavePosition(ctx, tenant, ref.RecordID, p)
		if err == nil {
			return d, nil
		}
		if !errors.Is(err, workerguard.ErrRecordMoved) || walk >= MaxRecordMovedRewalks {
			return workerguard.Directive{}, err
		}
		if err := ctx.Err(); err != nil {
			return workerguard.Directive{}, err
		}
	}
}

// policyHolds evaluates a condition step's named-policy test through Policies,
// in this activity and never in workflow code (I6). With no Policies the test
// is false: it fails closed.
func (a *Activities) policyHolds(ctx context.Context, tenant, recordID uuid.UUID, s *def.Step) (bool, error) {
	if a.Policies == nil {
		return false, nil
	}
	ok, err := a.Policies.Test(ctx, tenant, PolicyTest{
		RecordID: recordID, EntityType: s.Policy.EntityType, Policy: s.Policy.Name, Who: s.Who, Op: string(s.Op),
	})
	if err != nil {
		return false, rejection(err)
	}
	return ok, nil
}

// applied asks Applied whether an action of the AI step that s names ran.
func (a *Activities) applied(ctx context.Context, tenant uuid.UUID, l *loaded, s *def.Step) (bool, error) {
	if a.Applied == nil {
		return false, workerguard.Rejected(workerguard.RejectStep)
	}
	step, err := l.id(s.Applied)
	if err != nil {
		return false, err
	}
	ran, err := a.Applied.Applied(ctx, tenant, *step)
	if err != nil {
		return false, rejection(err)
	}
	return ran, nil
}

// position is what this NextStep call saves when it returns d. passed is the
// keys of the steps it walked, from the one it began at to d's.
func (l *loaded) position(ctx context.Context, ref StepRef, d workerguard.Directive, version int64, passed []string) (workerguard.Position, error) {
	steps := make([]uuid.UUID, 0, len(passed))
	for _, key := range passed {
		id, err := l.id(key)
		if err != nil {
			return workerguard.Position{}, err
		}
		steps = append(steps, *id)
	}
	info := activity.GetInfo(ctx)
	return workerguard.Position{
		Directive:     d,
		RecordChanged: l.recordChangedWait(d),
		RecordVersion: version,
		Cause:         ref.Cause,
		Version:       ref.DefinitionVersionID,
		Taken:         ref.Taken,
		From:          ref.From,
		FromExit:      ref.FromExit,
		Steps:         steps,
		Walk:          workerguard.Walk{Step: steps[0], ScheduledAt: info.ScheduledTime, Attempt: info.Attempt},
	}, nil
}

// recordChangedWait is the signal id d waits on if it is the version's
// RecordChangedSignal, else nil.
func (l *loaded) recordChangedWait(d workerguard.Directive) *uuid.UUID {
	if d.Kind != workerguard.KindWaitSignal || d.Signal == nil {
		return nil
	}
	id, ok := l.StepIDs[def.SignalKey(RecordChangedSignal)]
	if !ok || id != *d.Signal {
		return nil
	}
	return &id
}

// nextStep is NextStep's walk. passed is the keys of the steps it walked: with
// no error, at least the one it began at.
func (a *Activities) nextStep(ctx context.Context, tenant uuid.UUID, l *loaded, ref StepRef) (_ workerguard.Directive, version int64, passed []string, _ error) {
	if ref.Signal != nil {
		if k, ok := l.keyOf[*ref.Signal]; !ok || len(k) <= len(def.SignalKeyPrefix) || k[:len(def.SignalKeyPrefix)] != def.SignalKeyPrefix {
			return workerguard.Directive{}, 0, nil, workerguard.Rejected(workerguard.RejectNotFound)
		}
	}
	// The record is read on every call, so a record the tenant does not have
	// fails at once, not at the first condition.
	record, version, err := a.Records.Read(ctx, tenant, ref.RecordID)
	if err != nil {
		return workerguard.Directive{}, 0, nil, rejection(err)
	}
	key, ok := l.stepKey(ref.Step)
	if !ok {
		return workerguard.Directive{}, 0, nil, workerguard.Rejected(workerguard.RejectNotFound)
	}
	for range def.MaxSteps + 1 {
		passed = append(passed, key)
		s, ok := l.Definition.Step(key)
		if !ok {
			return workerguard.Directive{}, 0, nil, workerguard.Rejected(workerguard.RejectNotFound)
		}
		t, ok := registry.ByName(s.Type)
		if !ok {
			return workerguard.Directive{}, 0, nil, workerguard.Rejected(workerguard.RejectStep)
		}
		if t.Decision == nil {
			d, err := t.Directive(s, l.id)
			return d, version, passed, err
		}
		answer := false
		switch {
		case s.Applied != "":
			answer, err = a.applied(ctx, tenant, l, s)
		case t.Reads(s).Policy != nil:
			answer, err = a.policyHolds(ctx, tenant, ref.RecordID, s)
		}
		if err != nil {
			return workerguard.Directive{}, 0, nil, err
		}
		key = t.Decide(s, record, answer)
	}
	// Unreachable for a definition Parse accepted.
	return workerguard.Directive{}, 0, nil, workerguard.Rejected(workerguard.RejectStep)
}

// ApplyStep performs the update_record step ref.Step: it loads the step's set
// itself and calls RecordWriter with IdempotencyKey(workflow id, step), which
// the writer replaces at the start step of a retried run (ADR-024 D9).
//
// For a step with on_rejected it returns where the run goes on: at next if the
// change was saved, at on_rejected if the record's own rules refused it. For a
// step without it it returns nil, and a refused change is an error.
//
// A business rejection is a non-retryable Rejection with fixed text, so the
// run fails instead of retrying forever; any other error is retried, and the
// guard withholds its text.
func (a *Activities) ApplyStep(ctx context.Context, ref StepRef) (*ApplyResult, error) {
	if err := a.refuseSuspended(ctx); err != nil {
		return nil, err
	}
	tenant, l, err := a.load(ctx, ref)
	if err != nil {
		return nil, err
	}
	key, ok := l.keyOf[ref.Step]
	if !ok {
		return nil, workerguard.Rejected(workerguard.RejectNotFound)
	}
	s, ok := l.Definition.Step(key)
	if !ok || s.Type != def.TypeUpdateRecord {
		return nil, workerguard.Rejected(workerguard.RejectStep)
	}
	set, err := decodeSet(s.Set)
	if err != nil {
		return nil, workerguard.Rejected(workerguard.RejectStep)
	}
	idem := IdempotencyKey(activity.GetInfo(ctx).WorkflowExecution.ID, ref.Step)
	exit, err := a.write(ctx, tenant, ref, idem, set, s.OnRejected != "")
	if err != nil {
		return nil, rejection(err)
	}
	afterCommit(ctx, idem)
	if s.OnRejected == "" {
		return nil, nil //nolint:nilnil // no result: the run follows the Directive's Next
	}
	to := s.Next
	switch exit {
	case workerguard.ExitNext:
	case workerguard.ExitOnRejected:
		to = s.OnRejected
	default:
		return nil, fmt.Errorf("interp: the writer answered the way out %q", exit)
	}
	next, err := l.id(to)
	if err != nil {
		return nil, err
	}
	return &ApplyResult{Next: *next, Exit: workerguard.ExitID(exit)}, nil
}

// write calls the Writer with ref.Cause: Apply for a step with on_rejected,
// else Write, whose way out is ExitNext. If a newer delivery reached the
// run mid-step, so the cause is stale and the key never committed
// (ErrStaleCause), it asks Causes for the run's newest cause and writes with
// that, up to MaxStaleCauseRetries times (TICK-784). The newest cause is a
// reference only: the writer resolves it again and applies every check, so
// it is never another run's or tenant's, and never depth 0 by fallback. With
// no Causes, no row of the run's own, or no row newer than the one refused,
// the refusal stands (ErrForbidden). If the newest cause keeps moving past
// MaxStaleCauseRetries the attempt fails retryably, and the retry looks the
// newest cause up again.
func (a *Activities) write(ctx context.Context, tenant uuid.UUID, ref StepRef, idem string, set map[string]any, onRejected bool) (workerguard.Exit, error) {
	cause := ref.Cause
	for try := 0; ; try++ {
		var err error
		exit := workerguard.ExitNext
		if onRejected {
			exit, err = a.Writer.Apply(ctx, tenant, ref.RecordID, ref.Step, cause, idem, set)
		} else {
			err = a.Writer.Write(ctx, tenant, ref.RecordID, ref.Step, cause, idem, set)
		}
		if !errors.Is(err, ErrStaleCause) || a.Causes == nil {
			return exit, err
		}
		if try >= MaxStaleCauseRetries {
			return "", errStaleCauseRetries
		}
		newest, nerr := a.Causes.NewestCause(ctx, tenant)
		if nerr != nil {
			if errors.Is(nerr, workerguard.ErrCauseNotFound) || errors.Is(nerr, workerguard.ErrForeignCause) {
				return "", err
			}
			return "", nerr
		}
		if newest == cause {
			// No newer row than the one refused: nothing to retry with.
			return "", err
		}
		cause = newest
	}
}

// errStaleCauseRetries: the run's newest cause kept moving through every
// retry. A plain error, so the attempt is retried (the guard withholds its
// text).
var errStaleCauseRetries = errors.New("interp: the run's newest cause kept moving")

// decodeSet decodes the step's literals, keeping numbers exact.
func decodeSet(raw map[string]json.RawMessage) (map[string]any, error) {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.UseNumber()
		var x any
		if err := dec.Decode(&x); err != nil {
			return nil, err
		}
		out[k] = x
	}
	return out, nil
}

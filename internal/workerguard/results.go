package workerguard

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// Results, side effects and failure text (TICK-245, Security triage rows 3 to
// 7). Like arguments, each is recorded in a cross-tenant, unencrypted history
// (ADR-001 R1), so the guard checks it before the SDK sends it.

// ErrTypeOpaque is the ApplicationError type of a failure the guard withheld:
// its message and details are replaced by fixed text, and the original goes to
// the worker log only.
const ErrTypeOpaque = "nava.Opaque"

// canceledMessage is the message the SDK gives a cancel error with none set.
const canceledMessage = "canceled"

const opaqueMessage = "error withheld from the history; the worker log has its shape"

// sideEffectDenied is what a denied SideEffect records in its marker instead
// of the value. It is not a UUID, a time, a number, a bool or an object, so
// no allowed value encodes to it, and a replay reads the deny back from the
// marker.
const sideEffectDenied = "\x00nava.TenantGuard: side effect withheld"

// resultOK reports whether an activity, workflow or update result may be
// recorded: nil (or a typed nil value, which records no data), or a value
// argOK accepts. With directive set (the result of an activity, not a local
// one), a Directive is accepted too if directiveOK passes its encoding, and a
// typed nil *Directive is refused: it goes to directiveResultOK, which fails
// closed, not to the null rule. Without directive set a Directive falls to the
// generic rule and fails, since its kind is not a UUID.
func resultOK(v any, directive bool) bool {
	if v == nil {
		return true
	}
	if directive && isDirective(v) {
		return directiveResultOK(v)
	}
	// Already encoded, as the SDK test environment hands a local activity's
	// result: each payload is checked as recorded, by the generic rule.
	if ps, ok := v.(*commonpb.Payloads); ok {
		for _, p := range ps.GetPayloads() {
			if isClaimEncoding(p) {
				return false
			}
			if string(p.GetMetadata()[converter.MetadataEncoding]) != converter.MetadataEncodingNil &&
				string(p.GetData()) != "null" && outbox.ValidatePayload(p.GetData()) != nil {
				return false
			}
		}
		return true
	}
	p, err := DataConverter().ToPayload(v)
	if err != nil {
		return false
	}
	// A nil pointer has an encoding of its own, with no data at all.
	return string(p.GetMetadata()[converter.MetadataEncoding]) == converter.MetadataEncodingNil ||
		string(p.GetData()) == "null" || argOK(v)
}

// sideEffectValueOK reports whether a SideEffect value may be recorded: nil,
// a canonical UUID (ChildWorkflowID draws one), an RFC3339 time, a number, a
// bool, or a value argOK accepts.
func sideEffectValueOK(v any) bool {
	if v == nil {
		return true
	}
	p, err := DataConverter().ToPayload(v)
	if err != nil {
		return false
	}
	switch string(p.GetMetadata()[converter.MetadataEncoding]) {
	case converter.MetadataEncodingNil:
		return true
	case converter.MetadataEncodingJSON:
	default:
		return false
	}
	var x any
	if json.Unmarshal(p.GetData(), &x) != nil {
		return false
	}
	switch x := x.(type) {
	case nil, bool, float64:
		return true
	case string:
		if u, err := uuid.Parse(x); err == nil && u.String() == x {
			return true
		}
		_, err := time.Parse(time.RFC3339Nano, x)
		return err == nil
	}
	return argOK(v)
}

// failureTypeAllowed lists the ApplicationError types whose message is
// recorded as is. Their messages are constants or ids (review rule, TICK-245):
// add a type here only with that review. The audit.seal types joined with
// TICK-585 (guard review there), ErrTypeTenantSuspended with TICK-1490 and
// ErrTypePositionRefused with TICK-1589. ErrTypeRunClosed (TICK-1353) says that
// an agent's run has ended.
func failureTypeAllowed(t string) bool {
	switch t {
	case ErrTypeTenantGuard, ErrTypeWorkflowRef, ErrTypeWorkflowRejected,
		ErrTypeAuditSealUnsealable, ErrTypeAuditSealHeadNotFound,
		ErrTypeTenantSuspended, ErrTypePositionRefused, ErrTypeRunClosed:
		return true
	}
	return false
}

// failureMessageAllowed: an allowed type keeps its message, except that an
// ErrTypeWorkflowRejected failure keeps only a message Rejected writes
// (P3-22a), and an ErrTypeTenantSuspended or ErrTypePositionRefused one only
// its fixed message, so one built elsewhere with other text is withheld. An
// ErrTypeRunClosed failure must be exactly what RunClosed builds.
func failureMessageAllowed(app *temporal.ApplicationError) bool {
	switch app.Type() {
	case ErrTypeWorkflowRejected:
		return rejectionMessageOK(app.Message())
	case ErrTypeTenantSuspended:
		return app.Message() == tenantSuspendedMessage
	case ErrTypePositionRefused:
		return app.Message() == positionRefusedMessage
	case ErrTypeRunClosed:
		return runClosedOK(app)
	}
	return true
}

// passesUnchanged: async completion, and the wrappers of an activity or child
// failure, which have no public constructor and whose cause the guard of the
// worker that ran it already checked. Only the top level counts: a wrapper
// built around one has workflow code's text. Cancel and timeout errors do have
// public constructors that take details and a cause, so recordable checks
// those (TICK-245 security review, finding 1).
func passesUnchanged(err error) bool {
	switch err.(type) { //nolint:errorlint // the top level only, as above
	case *temporal.ActivityError, *temporal.ChildWorkflowExecutionError, *workflow.ContinueAsNewError:
		return true
	}
	//nolint:errorlint // the top level only
	return err == activity.ErrResultPending || err == context.Canceled
}

// recordable returns whether the guard changed err, and err as it may be
// recorded in a history:
//   - SDK wrappers pass unchanged (passesUnchanged);
//   - a cancel error keeps only the details argOK accepts, and loses any
//     message or cause workflow code set; a timeout error
//     keeps its type, its cause as recordable leaves it, and only the last
//     heartbeat details argOK accepts;
//   - an ApplicationError of an allowed type with no cause keeps its message,
//     type and flags, and only the details argOK accepts;
//   - anything else becomes ErrTypeOpaque with fixed text and the same
//     non-retryable flag.
func recordable(err error) (changed bool, out error) {
	// Reading details uses reflection; a guard never panics, so a failure
	// here withholds the error.
	defer func() {
		if recover() != nil {
			changed, out = true, temporal.NewApplicationError(opaqueMessage, ErrTypeOpaque)
		}
	}()
	if err == nil || passesUnchanged(err) {
		return false, err
	}
	switch e := err.(type) { //nolint:errorlint // the top level is what the SDK records
	case *temporal.CanceledError:
		// NewCanceledErrorWithOptions sets a message and a cause too; only the
		// SDK's own "canceled" with no cause keeps them (finding 1b).
		kept, dropped := checkedDetails(e.HasDetails(), e.Details)
		if !dropped && e.Unwrap() == nil && e.Error() == canceledMessage {
			return false, err
		}
		return true, temporal.NewCanceledError(kept...)
	case *temporal.TimeoutError:
		causeChanged, cause := recordable(e.Unwrap())
		kept, dropped := checkedDetails(e.HasLastHeartbeatDetails(), e.LastHeartbeatDetails)
		if !causeChanged && !dropped {
			return false, err
		}
		return true, temporal.NewTimeoutError(e.TimeoutType(), cause, kept...)
	}
	app, isApp := err.(*temporal.ApplicationError) //nolint:errorlint // the top level is what the SDK records
	if isApp && failureTypeAllowed(app.Type()) && failureMessageAllowed(app) && app.Unwrap() == nil {
		kept, dropped := checkedDetails(app.HasDetails(), app.Details)
		if !dropped {
			return false, err
		}
		return true, temporal.NewApplicationErrorWithOptions(app.Message(), app.Type(), temporal.ApplicationErrorOptions{
			NonRetryable: app.NonRetryable(), Details: kept, NextRetryDelay: app.NextRetryDelay(), Category: app.Category(),
		})
	}
	return true, temporal.NewApplicationErrorWithOptions(opaqueMessage, ErrTypeOpaque, temporal.ApplicationErrorOptions{
		NonRetryable: isApp && app.NonRetryable(),
	})
}

// maxDetails bounds the details read from one error.
const maxDetails = 16

// checkedDetails returns the details get reads that argOK accepts, and whether
// any was dropped; has says whether there are any. The SDK has no count, so
// they are read one more at a time until it reports too many.
func checkedDetails(has bool, get func(...any) error) ([]any, bool) {
	if !has {
		return nil, false
	}
	var all []any
	for n := 1; n <= maxDetails; n++ {
		ptrs := make([]any, n)
		vals := make([]any, n)
		for i := range ptrs {
			ptrs[i] = &vals[i]
		}
		if get(ptrs...) != nil {
			break
		}
		all = vals
	}
	kept := make([]any, 0, len(all))
	for _, d := range all {
		if d != nil && argOK(d) {
			kept = append(kept, d)
		}
	}
	return kept, len(all) == 0 || len(kept) != len(all)
}

// withheld logs the shape of a failure the guard replaced: the Go types of
// its chain and any ApplicationError type, never its text, which is what the
// guard withheld (house rule: log ids and shapes, not contents). The alert is
// the deny line next to it.
func (r *recorder) withheld(guard string, err error, attrs ...slog.Attr) {
	defer func() { _ = recover() }()
	base := []slog.Attr{slog.String("guard", guard), slog.String("error_shape", errorShape(err))}
	r.log.LogAttrs(context.Background(), slog.LevelError, "worker tenant guard withheld a failure from the history", append(base, attrs...)...)
}

// failureTypeName is the shape of an ApplicationError type. It has no space, so
// a sentence isn't one.
var failureTypeName = regexp.MustCompile(`^[A-Za-z0-9_.:/*\[\]-]{0,200}$`)

// IsFailureTypeName reports whether t can be the name of an error type, which
// may be shown in plain, rather than a text.
func IsFailureTypeName(t string) bool { return failureTypeName.MatchString(t) }

// maxShape bounds the chain errorShape walks.
const maxShape = 8

// errorShape is the Go type of each error in err's chain, with the type of an
// ApplicationError in brackets: "*fmt.wrapError / *internal.ApplicationError[nava.TenantGuard]".
// Types are code, not data; an ApplicationError's type is any string, so one
// that could be a sentence is left out.
func errorShape(err error) string {
	var b strings.Builder
	for i := 0; err != nil && i < maxShape; i++ {
		if i > 0 {
			b.WriteString(" / ")
		}
		b.WriteString(reflect.TypeOf(err).String())
		if app, ok := err.(*temporal.ApplicationError); ok { //nolint:errorlint // one link at a time
			typ := app.Type()
			if !IsFailureTypeName(typ) {
				typ = "?"
			}
			b.WriteString("[" + typ + "]")
		}
		err = errors.Unwrap(err)
	}
	return b.String()
}

// --- workflow results and failures ----------------------------------------------

// workflowOutcome checks what a workflow run, or an update, ends with: a
// result that is not references only is replaced by the guard error, a
// failure by its recordable form. ContinueAsNewError is checked by the
// caller.
func (r *recorder) workflowOutcome(ctx workflow.Context, resultGuard, failureGuard string, result any, err error, attrs ...slog.Attr) (any, error) {
	if err != nil {
		record := recordable
		if isAgentWorkflow(ctx) {
			record = recordableAgent
		}
		changed, out := record(err)
		if changed && !workflow.IsReplaying(ctx) {
			r.withheld(failureGuard, err, append(workflowAttrs(ctx), attrs...)...)
			r.record(ctx, failureGuard, outcomeRecordData, attrs...)
		}
		return nil, out
	}
	outcome := check(func() string {
		if isAgentWorkflow(ctx) {
			return argsOK(ctx, []any{result})
		}
		if resultOK(result, false) {
			return outcomeAllow
		}
		return outcomeRecordData
	})
	r.record(ctx, resultGuard, outcome, attrs...)
	if outcome != outcomeAllow {
		return nil, guardError(resultGuard, outcome)
	}
	return result, nil
}

// --- activity results and failures ----------------------------------------------

// resultRule says which results an activity may return: a Directive too, or
// what the history of an agent of tenant accepts.
type resultRule struct {
	directive bool
	agent     bool
	tenant    uuid.UUID
}

// activityOutcome is workflowOutcome for an activity or local activity. A
// panic is recovered by the caller and arrives here as activityPanic, so its
// value and stack never reach the history. A Directive result is accepted only
// when rule.directive is set, which directiveAllowed sets for the regular (never
// local) DirectiveActivity alone (P3-26, D-P10 regression guard, TICK-367):
// any other activity that returns a Directive has it withheld.
func (r *recorder) activityOutcome(result any, err error, rule resultRule, attrs ...slog.Attr) (any, error) {
	if err != nil {
		record := recordable
		if rule.agent {
			record = recordableAgent
		}
		changed, out := record(err)
		if changed {
			r.withheld(guardActivityFailure, err, attrs...)
			r.deny(guardActivityFailure, outcomeRecordData, attrs...)
		}
		return nil, out
	}
	if check(func() string {
		if rule.agent && agentValueOK(result, rule.tenant, false) || !rule.agent && resultOK(result, rule.directive) {
			return outcomeAllow
		}
		return outcomeRecordData
	}) != outcomeAllow {
		r.deny(guardActivityResult, outcomeRecordData, attrs...)
		return nil, guardError(guardActivityResult, outcomeRecordData)
	}
	r.allow(guardActivityResult)
	return result, nil
}

// activityPanic stands for a recovered panic. The panic value may hold record
// data and is dropped, with the stack.
type activityPanic struct{}

func (activityPanic) Error() string { return "activity panic" }

// --- side effects ---------------------------------------------------------------

// sideEffectValue is the EncodedValue of a SideEffect: the recorded value,
// or, when its marker holds sideEffectDenied, the guard error.
type sideEffectValue struct{ converter.EncodedValue }

func (v sideEffectValue) denied() bool {
	var s string
	return v.EncodedValue != nil && v.EncodedValue.HasValue() && v.EncodedValue.Get(&s) == nil && s == sideEffectDenied
}

func (v sideEffectValue) HasValue() bool { return !v.denied() && v.EncodedValue.HasValue() }

func (v sideEffectValue) Get(valuePtr any) error {
	if v.denied() {
		return guardError(guardSideEffect, outcomeRecordData)
	}
	return v.EncodedValue.Get(valuePtr)
}

// deniedValue is the EncodedValue of a call the guard refused outright.
type deniedValue struct{ err error }

func (deniedValue) HasValue() bool  { return false }
func (d deniedValue) Get(any) error { return d.err }

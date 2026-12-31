package workerguard

import (
	"context"
	"errors"
	"log/slog"
	"reflect"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// What the guard accepts in the history of a nava.agent workflow (ADR-012-E4
// E4-1, E4-2; ADR-012-E6 E6-7). It replaces the references-only rule there, and
// applies nowhere else:
//
//   - an empty value;
//   - AgentInput, AgentResult, and an outbox.Delivery with an empty inner
//     payload, by Go type;
//   - a reference of the workflow's own tenant, already encoded, as a
//     converter.RawValue;
//   - the mark, during a replay only;
//   - the errors RunClosed and Opaque, each exactly as built here. Any other
//     error goes to the failure converter as an AgentError.

// agentSignals is the list of signals that may carry a plain body to a
// nava.agent workflow. An arriving signal has no Go type yet, so its name
// decides. TICK-1354 adds the wake-up signal.
func agentSignals() []string { return nil }

func isAgentWorkflow(ctx workflow.Context) bool {
	return workflow.GetInfo(ctx).WorkflowType.Name == AgentWorkflowType
}

//nolint:gochecknoglobals // fixed types the argument rule matches on
var (
	agentInputType  = reflect.TypeFor[AgentInput]()
	agentResultType = reflect.TypeFor[AgentResult]()
)

// PlainAgentBody reports whether v has one of the three plain types, as T or
// *T, and whether its content may be recorded.
func PlainAgentBody(v any) (plain, ok bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return false, false
	}
	switch rv.Type() {
	case agentInputType, agentResultType:
		return true, rv.Field(0).Interface() != any(uuid.Nil)
	case deliveryType:
		d, isDelivery := rv.Interface().(outbox.Delivery)
		return true, isDelivery && string(d.Payload) == "{}"
	}
	return false, false
}

// DecodePlainAgentBody decodes a plain body into ptr, a *T or **T of one of the
// three types, strictly. Any other target is refused.
func DecodePlainAgentBody(p *commonpb.Payload, ptr any) error {
	target := reflect.ValueOf(ptr)
	if target.Kind() != reflect.Pointer || target.IsNil() || !bareAs(p, converter.MetadataEncodingJSON) {
		return errPlainBody
	}
	t := target.Type().Elem()
	pointer := t.Kind() == reflect.Pointer
	if pointer {
		t = t.Elem()
	}
	if t != agentInputType && t != agentResultType && t != deliveryType {
		return errPlainBody
	}
	v := reflect.New(t)
	if strictJSON(p.GetData(), v.Interface()) != nil {
		return errPlainBody
	}
	if _, ok := PlainAgentBody(v.Interface()); !ok {
		return errPlainBody
	}
	if pointer {
		target.Elem().Set(v)
	} else {
		target.Elem().Set(v.Elem())
	}
	return nil
}

var errPlainBody = errors.New("workerguard: not a plain body of an agent workflow")

// IsNilValue reports whether v is nil or a typed nil.
func IsNilValue(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// agentPayloadOK: p is empty, a reference of tenant, or the mark in a replay.
func agentPayloadOK(p *commonpb.Payload, tenant uuid.UUID, replaying bool) bool {
	if IsEmptyPayload(p) || replaying && IsClaimMark(p) {
		return true
	}
	c, err := ParseClaim(p)
	return err == nil && c.Tenant == tenant
}

// agentValueOK reports whether the history of an agent of tenant may record v.
func agentValueOK(v any, tenant uuid.UUID, replaying bool) bool {
	if IsNilValue(v) {
		return true
	}
	switch v := v.(type) {
	case converter.RawValue:
		return agentPayloadOK(v.Payload(), tenant, replaying)
	case *commonpb.Payloads:
		// Already encoded, as the SDK test environment hands on a local
		// activity's result.
		for _, p := range v.GetPayloads() {
			if !agentPayloadOK(p, tenant, replaying) {
				return false
			}
		}
		return true
	}
	plain, ok := PlainAgentBody(v)
	return plain && ok
}

// argsOK is argsOutcome for the workflow on ctx, by its own rule.
func argsOK(ctx workflow.Context, args []any) string {
	if !isAgentWorkflow(ctx) {
		return argsOutcome(args)
	}
	tenant, err := ownTenant(ctx)
	if err != nil {
		return outcomeNoTenant
	}
	for _, a := range args {
		if !agentValueOK(a, tenant, workflow.IsReplaying(ctx)) {
			return outcomeRecordData
		}
	}
	return outcomeAllow
}

// agentCANOutcome checks a continue-as-new's input again when the workflow
// returns it. One built during a replay and returned after a wait would carry
// a mark into the next run (E6-7 (a)).
func agentCANOutcome(ctx workflow.Context, input *commonpb.Payloads) string {
	if !isAgentWorkflow(ctx) || workflow.IsReplaying(ctx) {
		return outcomeAllow
	}
	for _, p := range input.GetPayloads() {
		if IsClaimMark(p) {
			return outcomeRecordData
		}
	}
	return outcomeAllow
}

// agentSignalOutcome checks the raw body of a signal to an agent: references
// or nothing under any name, and one strict outbox.Delivery with an empty
// inner payload under a registered name.
func (g *Guard) agentSignalOutcome(ctx workflow.Context, name string, arg *commonpb.Payloads) string {
	tenant, err := ownTenant(ctx)
	if err != nil {
		return outcomeNoTenant
	}
	ps := arg.GetPayloads()
	if len(ps) == 1 && g.signals[name] {
		var d outbox.Delivery
		if DecodePlainAgentBody(ps[0], &d) == nil {
			return outcomeAllow
		}
	}
	for _, p := range ps {
		if !agentPayloadOK(p, tenant, false) {
			return outcomeRecordData
		}
	}
	return outcomeAllow
}

// AgentError carries an error of a nava.agent workflow or activity to the
// claim-check failure converter, which stores its text in agent_payload. Its
// own text is the error's shape, and errors.Unwrap finds nothing, so that no
// log, span or other failure converter gets the text. errors.Is and errors.As
// look inside.
type AgentError struct{ err error }

func (e *AgentError) Error() string { return opaqueMessage + ": " + errorShape(e.err) }

// Is implements the errors.Is interface.
func (e *AgentError) Is(target error) bool { return errors.Is(e.err, target) }

// As implements the errors.As interface.
func (e *AgentError) As(target any) bool { return errors.As(e.err, target) }

// Original returns the error with its text.
func (e *AgentError) Original() error { return e.err }

// agentPanic replaces the value of a panic in nava.agent workflow code: the SDK
// logs the value ("Workflow panic"), and it may hold the agent's text. The
// log's stack still shows where the panic was.
type agentPanic struct{ shape string }

func (p agentPanic) Error() string { return "panic: " + p.shape }

// sdkIllegalState is the SDK's own panic for a workflow that doesn't match its
// history. The SDK finds the cause of the failed task by this type, so it must
// pass as it is. Its text names commands and events, not their contents.
const sdkIllegalState = "internal.stateMachineIllegalStatePanic"

// hidePanic, deferred, panics again with the shape of a nava.agent workflow's
// panic. The stack is kept, because a deferred call runs on top of it.
func hidePanic(ctx workflow.Context) {
	if !isAgentWorkflow(ctx) {
		return
	}
	v := recover()
	if v == nil {
		return // no panic, or the SDK ends the coroutine (runtime.Goexit)
	}
	t := reflect.TypeOf(v).String()
	if _, hidden := v.(agentPanic); hidden || t == sdkIllegalState {
		panic(v)
	}
	if err, ok := v.(error); ok {
		t = errorShape(err)
	}
	panic(agentPanic{t})
}

// Opaque is the error that stands for one whose text may not be recorded.
func Opaque(nonRetryable bool) error {
	return temporal.NewApplicationErrorWithOptions(opaqueMessage, ErrTypeOpaque, temporal.ApplicationErrorOptions{
		NonRetryable: nonRetryable,
	})
}

// PlainAgentError reports whether err has the type of one of the two errors
// that an agent's history may hold in plain, and whether it is exactly that
// error. Only the top level counts.
func PlainAgentError(err error) (plain, ok bool) {
	app, isApp := err.(*temporal.ApplicationError) //nolint:errorlint // the top level is what the SDK records
	if !isApp {
		return false, false
	}
	switch app.Type() {
	case ErrTypeRunClosed:
		return true, runClosedOK(app)
	case ErrTypeOpaque:
		return true, app.Message() == opaqueMessage && bareError(app) &&
			app.Category() == temporal.ApplicationErrorCategoryUnspecified
	}
	return false, false
}

func runClosedOK(app *temporal.ApplicationError) bool {
	return app.Message() == runClosedMessage && app.NonRetryable() && bareError(app) &&
		app.Category() == temporal.ApplicationErrorCategoryBenign
}

// bareError: no cause, details or retry delay.
func bareError(app *temporal.ApplicationError) bool {
	return app.Unwrap() == nil && !app.HasDetails() && app.NextRetryDelay() == 0
}

// recordableAgent is recordable for a nava.agent workflow and its activities.
// changed asks for the alert.
func recordableAgent(err error) (changed bool, out error) {
	defer func() {
		if recover() != nil {
			changed, out = true, Opaque(false)
		}
	}()
	if err == nil || passesUnchanged(err) {
		return false, err
	}
	// The SDK answers a cancellation without the failure converter, so its
	// details would be recorded as they are.
	if _, ok := errors.AsType[*temporal.CanceledError](err); ok {
		return false, temporal.NewCanceledError()
	}
	if _, ok := errors.AsType[activityPanic](err); ok {
		return true, Opaque(false)
	}
	app, _ := err.(*temporal.ApplicationError) //nolint:errorlint // the top level is what the SDK records
	if plain, ok := PlainAgentError(err); plain {
		if ok {
			return false, err
		}
		return true, Opaque(app.NonRetryable())
	}
	return false, &AgentError{err}
}

// hideError is recordableAgent for an error that no history records.
func hideError(ctx workflow.Context, err error) error {
	if err == nil || !isAgentWorkflow(ctx) {
		return err
	}
	_, out := recordableAgent(err)
	return out
}

// Denials counts and alerts refusals made next to the guard, on the guard's own
// metric and log line.
type Denials struct{ rec *recorder }

// NewDenials returns Denials that log to log and count on mp.
func NewDenials(log *slog.Logger, mp metric.MeterProvider) (*Denials, error) {
	if log == nil || mp == nil {
		return nil, errors.New("workerguard: nil logger or meter provider")
	}
	rec, err := newRecorder(log, mp)
	if err != nil {
		return nil, err
	}
	return &Denials{rec}, nil
}

// Deny records one refusal. guard and outcome are constants, attrs ids only.
func (d *Denials) Deny(guard, outcome string, attrs ...slog.Attr) {
	d.rec.deny(guard, outcome, attrs...)
}

// The verified header, as the Propagator read it.
type headerTenantKey struct{}

// HeaderTenant is the tenant in the nava-tenant header that an activity
// arrived with. It is compared with the workflow id before use.
func HeaderTenant(ctx context.Context) (uuid.UUID, bool) {
	t, ok := ctx.Value(headerTenantKey{}).(uuid.UUID)
	return t, ok
}

// WorkflowHeaderTenant is HeaderTenant for a workflow's start.
func WorkflowHeaderTenant(ctx workflow.Context) (uuid.UUID, bool) {
	t, ok := ctx.Value(headerTenantKey{}).(uuid.UUID)
	return t, ok
}

func readTenantHeader(r workflow.HeaderReader) (uuid.UUID, bool) {
	p, ok := r.Get(TenantHeader)
	if !ok {
		return uuid.Nil, false
	}
	s, ok := payloadString(p)
	if !ok {
		return uuid.Nil, false
	}
	t, err := uuid.Parse(s)
	return t, err == nil && t != uuid.Nil && t.String() == s
}

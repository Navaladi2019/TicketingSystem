package claimcheck

import (
	"context"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

type (
	headerKey struct{}
	latchKey  struct{}
)

// HeaderTenant reads the nava-tenant header into the context, where the
// converter finds it. workerguard.Propagator only writes the header, and the
// guard reads it after the SDK has already decoded the inputs.
type HeaderTenant struct{}

var _ workflow.ContextPropagator = HeaderTenant{}

func read(r workflow.HeaderReader) (uuid.UUID, bool) {
	p, ok := r.Get(workerguard.TenantHeader)
	if !ok {
		return uuid.Nil, false
	}
	var s string
	if converter.NewJSONPayloadConverter().FromPayload(p, &s) != nil {
		return uuid.Nil, false
	}
	t, err := uuid.Parse(s)
	return t, err == nil && t != uuid.Nil && t.String() == s
}

// Extract implements workflow.ContextPropagator.
func (HeaderTenant) Extract(ctx context.Context, r workflow.HeaderReader) (context.Context, error) {
	if t, ok := read(r); ok {
		ctx = context.WithValue(ctx, headerKey{}, t)
	}
	return ctx, nil
}

// ExtractToWorkflow implements workflow.ContextPropagator.
func (HeaderTenant) ExtractToWorkflow(ctx workflow.Context, r workflow.HeaderReader) (workflow.Context, error) {
	if t, ok := read(r); ok {
		ctx = workflow.WithValue(ctx, headerKey{}, t)
	}
	return ctx, nil
}

// Inject writes nothing: workerguard.Propagator does.
func (HeaderTenant) Inject(context.Context, workflow.HeaderWriter) error { return nil }

// InjectFromWorkflow writes nothing.
func (HeaderTenant) InjectFromWorkflow(workflow.Context, workflow.HeaderWriter) error { return nil }

// Latch remembers a converter failure for the rest of the workflow task. ADK
// recovers a panic raised under an agent node and returns it as an ordinary
// error (from v2.9.0 a tool call's too, as text for the model), so a panic
// alone does not fail the task.
type Latch struct {
	err     error
	Disable bool // a test shows what happens without it
}

func (l *Latch) fail(err error) {
	if l.err == nil {
		l.err = err
	}
}

// Check panics if the converter has refused a payload in this workflow.
func (l *Latch) Check() {
	if l.err != nil && !l.Disable {
		panic(l.err)
	}
}

// Interceptor claim-checks values before the guard sees them, so the
// unmodified guard checks the encoded form (D3-ADK (2)). It must come after
// the guard in the interceptor list, that is closest to the workflow code.
type Interceptor struct {
	interceptor.WorkerInterceptorBase
	C            *Converter
	DisableLatch bool
}

// InterceptActivity implements interceptor.WorkerInterceptor.
func (i *Interceptor) InterceptActivity(_ context.Context, next interceptor.ActivityInboundInterceptor) interceptor.ActivityInboundInterceptor {
	a := &activityIn{c: i.C}
	a.Next = next
	return a
}

type activityIn struct {
	interceptor.ActivityInboundInterceptorBase
	c *Converter
}

func (a *activityIn) ExecuteActivity(ctx context.Context, in *interceptor.ExecuteActivityInput) (any, error) {
	res, err := a.Next.ExecuteActivity(ctx, in)
	if err != nil || res == nil {
		return res, err
	}
	return a.c.WithContext(ctx).(*Converter).Encode(res)
}

// InterceptWorkflow implements interceptor.WorkerInterceptor.
func (i *Interceptor) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	w := &workflowIn{c: i.C, latch: &Latch{Disable: i.DisableLatch}}
	w.Next = next
	return w
}

type workflowIn struct {
	interceptor.WorkflowInboundInterceptorBase
	c     *Converter
	latch *Latch
}

func (w *workflowIn) Init(out interceptor.WorkflowOutboundInterceptor) error {
	o := &workflowOut{c: w.c, latch: w.latch}
	o.Next = out
	return w.Next.Init(o)
}

func (w *workflowIn) ExecuteWorkflow(ctx workflow.Context, in *interceptor.ExecuteWorkflowInput) (any, error) {
	res, err := w.Next.ExecuteWorkflow(workflow.WithValue(ctx, latchKey{}, w.latch), in)
	w.latch.Check()
	return res, err
}

type workflowOut struct {
	interceptor.WorkflowOutboundInterceptorBase
	c     *Converter
	latch *Latch
}

func (o *workflowOut) encode(ctx workflow.Context, args []any) []any {
	o.latch.Check()
	h := &encodeHook{DataConverter: o.c, c: o.c.WithWorkflowContext(ctx).(*Converter)}
	// The SDK pauses its deadlock detector only around converter calls, so the
	// blob writes run inside one.
	dc := workflow.DataConverterWithoutDeadlockDetection(h).(workflow.ContextAware).WithWorkflowContext(ctx)
	if _, err := dc.ToPayloads(args...); err != nil {
		panic(err)
	}
	return h.out
}

type encodeHook struct {
	converter.DataConverter
	c   *Converter
	out []any
}

// WithWorkflowContext implements workflow.ContextAware; c already has it.
func (h *encodeHook) WithWorkflowContext(workflow.Context) converter.DataConverter { return h }

// WithContext implements workflow.ContextAware.
func (h *encodeHook) WithContext(context.Context) converter.DataConverter { return h }

// ToPayloads encodes args into out and returns no payload.
func (h *encodeHook) ToPayloads(args ...any) (*commonpb.Payloads, error) {
	h.out = make([]any, len(args))
	for i, a := range args {
		e, err := h.c.Encode(a)
		if err != nil {
			return nil, err
		}
		h.out[i] = e
	}
	return nil, nil //nolint:nilnil // the caller reads out
}

func (o *workflowOut) ExecuteActivity(ctx workflow.Context, name string, args ...any) workflow.Future {
	return o.Next.ExecuteActivity(ctx, name, o.encode(ctx, args)...)
}

func (o *workflowOut) NewContinueAsNewError(ctx workflow.Context, wfn any, args ...any) error {
	return o.Next.NewContinueAsNewError(ctx, wfn, o.encode(ctx, args)...)
}

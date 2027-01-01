package adkhost

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// Interceptor is the innermost interceptor of a worker that runs nava.agent
// (claimcheck.WorkerOptions). It encodes each value before the guard sees it,
// and ends the workflow quietly once its run has ended (ADR-024-E1 E1-6).
type Interceptor struct {
	interceptor.WorkerInterceptorBase
	Converter *claimcheck.Converter
	Pool      *pgxpool.Pool
}

// exempt are the activities that run for a suspended tenant (ADR-016 D6): the
// end of a run, and the wait itself. Every other one is held. They are declared
// in interp.ActivityHolds too.
func exempt(activity string) bool {
	return activity == FinishActivity || activity == interp.AwaitTenantActiveActivity
}

// InterceptActivity implements interceptor.WorkerInterceptor.
func (i *Interceptor) InterceptActivity(_ context.Context, next interceptor.ActivityInboundInterceptor) interceptor.ActivityInboundInterceptor {
	a := &activityInbound{i: i}
	a.Next = next
	return a
}

type activityInbound struct {
	interceptor.ActivityInboundInterceptorBase
	i *Interceptor
}

// ExecuteActivity starts nothing for a run that has ended. The check is here,
// because the add-on wraps the error of its model call and would retry it.
func (a *activityInbound) ExecuteActivity(ctx context.Context, in *interceptor.ExecuteActivityInput) (any, error) {
	info := activity.GetInfo(ctx)
	if info.WorkflowType == nil || info.WorkflowType.Name != workerguard.AgentWorkflowType {
		return a.Next.ExecuteActivity(ctx, in)
	}
	run, err := workerguard.AgentRunOf(info.WorkflowExecution.ID)
	if err != nil {
		return nil, err
	}
	// Finish finds the ended run itself: its first answer may have been lost.
	if info.ActivityType.Name != FinishActivity {
		if err := a.i.refuseEnded(ctx, run); err != nil {
			return nil, err
		}
	}
	if !exempt(info.ActivityType.Name) {
		state, err := workerguard.TenantStates{Pool: a.i.Pool}.State(ctx, run.Tenant)
		if err != nil {
			return nil, err
		}
		if state == interp.TenantSuspendedState {
			return nil, workerguard.TenantSuspended()
		}
	}
	out, err := a.Next.ExecuteActivity(ctx, in)
	switch {
	case workerguard.IsRunClosed(err):
		return nil, workerguard.RunClosed()
	case err != nil:
		return nil, err
	}
	return a.i.Converter.EncodeInActivity(ctx, out)
}

func (i *Interceptor) refuseEnded(ctx context.Context, run workerguard.AgentRun) error {
	var state claimcheck.RunState
	err := workerguard.InTenantTx(ctx, i.Pool, func(tx pgx.Tx) (err error) {
		state, err = claimcheck.ReadRunState(ctx, tx, run, false)
		return err
	})
	if err == nil && state == claimcheck.RunHasEnded {
		return workerguard.RunClosed()
	}
	return err
}

// InterceptWorkflow implements interceptor.WorkerInterceptor.
func (i *Interceptor) InterceptWorkflow(ctx workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	if workflow.GetInfo(ctx).WorkflowType.Name != workerguard.AgentWorkflowType {
		return next
	}
	w := &workflowInbound{c: i.Converter, h: i.Converter.NewHolder()}
	w.Next = next
	return w
}

type workflowInbound struct {
	interceptor.WorkflowInboundInterceptorBase
	c *claimcheck.Converter
	h *claimcheck.Holder
}

// Init implements interceptor.WorkflowInboundInterceptor.
func (w *workflowInbound) Init(out interceptor.WorkflowOutboundInterceptor) error {
	o := &workflowOutbound{c: w.c, h: w.h}
	o.Next = out
	return w.Next.Init(o)
}

// ExecuteWorkflow runs the agent's code beside the root, which waits for it or
// for the end of the run. So the workflow ends even if ADK swallows the error
// and waits for something else.
func (w *workflowInbound) ExecuteWorkflow(ctx workflow.Context, in *interceptor.ExecuteWorkflowInput) (res any, err error) {
	defer w.h.Clear()
	done := false
	workflow.Go(ctx, func(ctx workflow.Context) {
		res, err = w.Next.ExecuteWorkflow(claimcheck.WithHolder(ctx, w.h), in)
		done = true
	})
	if aerr := workflow.Await(ctx, func() bool { return done || w.h.RunEnded() }); aerr != nil && !done {
		return nil, aerr
	}
	if w.h.RunEnded() {
		return nil, nil
	}
	w.h.Check() // ADK turns a panic of the converter into an ordinary error
	return res, err
}

type workflowOutbound struct {
	interceptor.WorkflowOutboundInterceptorBase
	c *claimcheck.Converter
	h *claimcheck.Holder
}

func (o *workflowOutbound) ExecuteActivity(ctx workflow.Context, name string, args ...any) workflow.Future {
	args, err := o.c.EncodeInWorkflow(ctx, args...)
	if err != nil { // the run has ended: nothing is scheduled
		f, s := workflow.NewFuture(ctx)
		s.SetError(workerguard.RunClosed())
		return f
	}
	out, set := workflow.NewFuture(ctx)
	workflow.Go(ctx, func(ctx workflow.Context) {
		f := o.Next.ExecuteActivity(ctx, name, args...)
		err := f.Get(ctx, nil)
		// A refused activity did nothing. It runs again once the tenant is active,
		// as the interpreter's do, and ADK sees neither.
		for workerguard.IsTenantSuspended(err) {
			if err = o.awaitTenantActive(ctx); err != nil {
				break
			}
			f = o.Next.ExecuteActivity(ctx, name, args...)
			err = f.Get(ctx, nil)
		}
		if workerguard.IsRunClosed(err) {
			o.h.EndRun()
		}
		if err != nil {
			set.SetError(err)
			return
		}
		set.Chain(f)
	})
	return out
}

func (o *workflowOutbound) awaitTenantActive(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, interp.AwaitTenantActiveOptions())
	return o.Next.ExecuteActivity(ctx, interp.AwaitTenantActiveActivity).Get(ctx, nil)
}

func (o *workflowOutbound) SideEffect(ctx workflow.Context, f func(workflow.Context) any) converter.EncodedValue {
	return o.Next.SideEffect(ctx, func(ctx workflow.Context) any {
		out, err := o.c.EncodeInWorkflow(ctx, f(ctx))
		if err != nil {
			return nil
		}
		return out[0]
	})
}

func (o *workflowOutbound) NewContinueAsNewError(ctx workflow.Context, wfn any, args ...any) error {
	args, err := o.c.EncodeInWorkflow(ctx, args...)
	if err != nil {
		return err
	}
	return o.Next.NewContinueAsNewError(ctx, wfn, args...)
}

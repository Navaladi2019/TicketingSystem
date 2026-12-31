// Package claimcheck keeps an AI agent's texts out of Temporal's history
// (RFC-030 D37; ADR-012-E4, E6; ADR-024-E1 E1-6). In a nava.agent workflow and
// its activities every value goes to the table agent_payload, encoded by the
// SDK's default converter, and the history gets a reference {tenant, mac}. The
// only plain values are an empty one, AgentInput, AgentResult and
// outbox.Delivery. Every other workflow is encoded as before, byte for byte.
//
// Every failure is closed: it raises an alert, and no plain text passes. The
// one quiet case is a text or key that is missing because the run has ended.
package claimcheck

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The plain bodies this package defines (E4-1). The guard matches them by Go
// type too, so they are workerguard's.
type (
	AgentInput  = workerguard.AgentInput
	AgentResult = workerguard.AgentResult
)

// ErrRunEnded means that a text or the run's key is gone because the run has
// ended. It is not a fault and raises no alert: the workflow must end quietly.
// Every function here that returns it in a workflow has also noted it in the
// workflow's Holder.
var ErrRunEnded = errors.New("claimcheck: the agent run has ended")

// ErrKeyMissing is ReadRunKey's answer when the run has no key.
var ErrKeyMissing = errors.New("claimcheck: the agent run has no key")

// RunState is what an agent_run row says about its run.
type RunState int

// The states of a run. The converter treats a missing row as not ended; a
// write must treat it as closed (E1-6).
const (
	RunMissing RunState = iota
	RunOpen
	RunHasEnded // closed_at is set
)

// ReadRunState reads a run's own row by its id, in the caller's tenant
// transaction. forShare locks the row until the transaction ends, which every
// write for an agent needs (E1-6).
func ReadRunState(ctx context.Context, tx pgx.Tx, run workerguard.AgentRun, forShare bool) (RunState, error) {
	return RunMissing, errNotBuilt
}

// ReadRunKey reads a run's key in the caller's tenant transaction.
func ReadRunKey(ctx context.Context, tx pgx.Tx, run workerguard.AgentRun) (secret.Value, error) {
	return secret.Value{}, errNotBuilt
}

// Converter is the worker-wide data converter and failure converter.
type Converter struct{}

// New returns the converter. pool is the worker's nava_worker pool.
func New(pool *pgxpool.Pool, log *slog.Logger, mp metric.MeterProvider) (*Converter, error) {
	return nil, errNotBuilt
}

// ConfigureClient sets c as the data and failure converter of a worker's
// client. Call it after workerguard.ConfigureClient, on the worker's client
// only.
func (c *Converter) ConfigureClient(o *client.Options) {}

// WorkerOptions is workerguard.WorkerOptions for a worker that runs nava.agent:
// the guard, then inner, closest to the workflow and activity code, so that
// the guard sees what inner has encoded. It sets the panic policy that fails
// the workflow task, not the workflow.
func WorkerOptions(o worker.Options, g *workerguard.Guard, inner ...interceptor.WorkerInterceptor) worker.Options {
	return o
}

// Holder keeps, for one workflow execution in memory, the run's key, the texts
// read during a replay, and whether the converter has failed or found the run
// ended. The workflow's interceptor makes one when the workflow starts, puts it
// on the context with WithHolder and defers Clear.
type Holder struct{}

// NewHolder returns an empty holder.
func (c *Converter) NewHolder() *Holder { return &Holder{} }

// WithHolder returns ctx carrying h. The converter finds it there.
func WithHolder(ctx workflow.Context, h *Holder) workflow.Context { return ctx }

// EndRun notes that the run has ended. The interceptor calls it when an
// activity answers with RunClosed; the converter calls it itself. The first
// call per execution counts one quiet end.
func (h *Holder) EndRun() {}

// RunEnded reports whether the run was found to have ended. It is plain
// memory, so it can be the condition of a workflow.Await.
func (h *Holder) RunEnded() bool { return false }

// Check panics, which fails the workflow task, if the converter has refused a
// payload in this execution. The converter panics itself at the refusal, but a
// library in between can recover that.
func (h *Holder) Check() {}

// Clear forgets the key and the texts.
func (h *Holder) Clear() {}

// EncodeInWorkflow encodes args, in one transaction, for a command: an
// activity's or a side effect's value, a continue-as-new's input. A plain body
// and an empty value come back as they are, any other as a converter.RawValue
// holding a reference, or the mark during a replay. The outbound interceptor
// passes the result on to the guard and the SDK.
//
// If the run has ended and its key is gone, the error is ErrRunEnded, and the
// caller schedules nothing. A refusal panics (see Holder.Check).
func (c *Converter) EncodeInWorkflow(ctx workflow.Context, args ...any) ([]any, error) {
	return nil, errNotBuilt
}

// EncodeInActivity is EncodeInWorkflow for an activity's result, which the
// inbound interceptor passes on. If the run has ended and its key is gone, the
// error is workerguard.RunClosed. A refusal is an error.
func (c *Converter) EncodeInActivity(ctx context.Context, result any) (any, error) {
	return nil, errNotBuilt
}

// RunState reads the state of the run that the running activity belongs to, in
// a transaction of its own. The activity interceptor asks before it starts an
// activity (E1-6). An error has raised the alert.
func (c *Converter) RunState(ctx context.Context) (RunState, error) {
	return RunMissing, errNotBuilt
}

var errNotBuilt = errors.New("claimcheck: not built yet")

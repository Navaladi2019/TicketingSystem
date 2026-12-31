// Package claimcheck keeps an AI agent's texts out of Temporal's history
// (RFC-030 D37; ADR-012-E4, E6; ADR-024-E1 E1-6). In a nava.agent workflow and
// its activities every value goes to the table agent_payload, encoded by the
// SDK's default converter, and the history gets a reference {tenant, mac}. The
// only plain values are an empty one, AgentInput, AgentResult and
// outbox.Delivery. Every other workflow is encoded as before, byte for byte.
//
// Every failure is closed: it raises an alert, and no plain text passes. The
// one quiet case is a text or key that is missing because the run has ended.
//
// docs/architecture/claim-check.md has the diagram.
package claimcheck

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// Two of the plain bodies (E4-1). The guard matches them by Go type too, so
// they are workerguard's.
type (
	// AgentInput is the start input of a nava.agent workflow.
	AgentInput = workerguard.AgentInput
	// AgentResult is its result.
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

// QuietEndsMetric counts the workflows that ended because their run had ended
// and its text or key was gone, or because an activity said so. Without it,
// nobody would notice a purge that deletes texts too early (E1-6). Its one
// attribute, `where`, is "workflow" or "input".
const QuietEndsMetric = "nava.agent.quiet_ends"

// guardClaimCheck is the `guard` attribute of a refusal on
// workerguard.DecisionsMetric and in the alert line.
const guardClaimCheck = "claim_check"

// reason is why the converter refused a payload: the `outcome` attribute.
type reason string

const (
	reasonTenant    reason = "tenant"          // the workflow id isn't an agent run's, or the header is missing or another tenant's
	reasonShape     reason = "reference_shape" // not a reference as we write it
	reasonRefTenant reason = "reference_tenant"
	reasonMissing   reason = "missing"  // no key or no text, and the run hasn't ended
	reasonMAC       reason = "checksum" // the stored bytes don't match the reference
	reasonStore     reason = "store_unavailable"
	reasonPlain     reason = "plain_body"
	reasonRawValue  reason = "raw_value"
	reasonMark      reason = "mark"
	reasonCodec     reason = "codec" // the default converter failed
	reasonFailure   reason = "failure"
	reasonNoOwner   reason = "no_workflow" // a client finishes an activity, and the SDK doesn't say whose
)

// Denial is a refusal. Its alert has been raised, and its text is fixed.
type Denial struct{ reason reason }

func (d *Denial) Error() string { return "claimcheck: payload refused: " + string(d.reason) }

// retryable: only a database that can't be reached may answer another time.
func (d *Denial) retryable() bool { return d.reason == reasonStore }

// Converter is the worker-wide data converter and failure converter.
type Converter struct {
	store     store
	denials   *workerguard.Denials
	quietEnds metric.Int64Counter
}

// New returns the converter. pool is the worker's nava_worker pool.
func New(pool *pgxpool.Pool, log *slog.Logger, mp metric.MeterProvider) (*Converter, error) {
	if pool == nil {
		return nil, errors.New("claimcheck: nil pool")
	}
	return newConverter(pgStore{pool}, log, mp)
}

func newConverter(s store, log *slog.Logger, mp metric.MeterProvider) (*Converter, error) {
	denials, err := workerguard.NewDenials(log, mp)
	if err != nil {
		return nil, err
	}
	quietEnds, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck").Int64Counter(
		QuietEndsMetric,
		metric.WithDescription("Agent workflows that ended quietly because their run had ended, by where it was noticed."),
		metric.WithUnit("{workflow}"),
	)
	if err != nil {
		return nil, err
	}
	return &Converter{store: s, denials: denials, quietEnds: quietEnds}, nil
}

func (c *Converter) quietEnd(where string) {
	c.quietEnds.Add(context.Background(), 1, metric.WithAttributes(attribute.String("where", where)))
}

// ConfigureClient sets c as the data and failure converter of a worker's
// client. Call it after workerguard.ConfigureClient, on the worker's client
// only.
func (c *Converter) ConfigureClient(o *client.Options) {
	o.DataConverter = workflow.DataConverterWithoutDeadlockDetection(&dataConverter{c: c})
	o.FailureConverter = &failureConverter{c: c}
}

// WorkerOptions is workerguard.WorkerOptions for a worker that runs nava.agent:
// the guard, then inner, closest to the workflow and activity code, so that
// the guard sees what inner has encoded. It sets the panic policy that fails
// the workflow task, not the workflow.
func WorkerOptions(o worker.Options, g *workerguard.Guard, inner ...interceptor.WorkerInterceptor) worker.Options {
	o = workerguard.WorkerOptions(o, g)
	o.Interceptors = append(o.Interceptors, inner...)
	o.WorkflowPanicPolicy = worker.BlockWorkflow
	return o
}

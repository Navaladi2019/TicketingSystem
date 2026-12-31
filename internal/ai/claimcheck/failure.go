package claimcheck

import (
	"context"
	"errors"
	"regexp"

	commonpb "go.temporal.io/api/common/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// failureConverter keeps the texts of a nava.agent run's errors out of the
// history (E6-7 (c)): message, stack trace and details go to agent_payload, for
// the error and each of its causes. Exactly two errors are recorded in plain,
// workerguard.RunClosed and workerguard.Opaque. It never panics.
//
// The SDK gives it no workflow type and no header, only the workflow id. So the
// id's kind decides whether it applies, and tenant and run come from there.
//
// Reading resolves nothing: workflow code sees an error's type and flags, and
// "Encoded failure" as its text. With no workflow context there is no holder
// to read from, so every error in a replay would be a query of its own.
type failureConverter struct{ c *Converter }

var (
	_ converter.FailureConverter                         = (*failureConverter)(nil)
	_ converter.FailureConverterWithSerializationContext = (*failureConverter)(nil)
)

func plainFailures() converter.FailureConverter { return temporal.GetDefaultFailureConverter() }

// WithSerializationContext implements
// converter.FailureConverterWithSerializationContext.
func (f *failureConverter) WithSerializationContext(sc converter.SerializationContext) converter.FailureConverter {
	id := ""
	switch sc := sc.(type) {
	case converter.WorkflowSerializationContext:
		id = sc.WorkflowID
	case converter.ActivitySerializationContext:
		id = sc.WorkflowID
	}
	if !workerguard.IsAgentWorkflowID(id) {
		return plainFailures()
	}
	return &agentFailures{c: f.c, id: id}
}

// ErrorToFailure converts an error of which the SDK doesn't say whose it is: a
// failed workflow task (internal/internal_task_pollers.go:1064 in SDK
// v1.49.0). It may be a panic in an agent with ticket text in it, so no text
// passes. The worker's log has it.
func (f *failureConverter) ErrorToFailure(err error) *failurepb.Failure {
	if err == nil {
		return nil
	}
	return plainFailures().ErrorToFailure(workerguard.Opaque(false))
}

// FailureToError implements converter.FailureConverter.
func (f *failureConverter) FailureToError(p *failurepb.Failure) error {
	return plainFailures().FailureToError(p)
}

// agentFailures is the failure converter of one agent run.
type agentFailures struct {
	c  *Converter
	id string
}

// FailureToError implements converter.FailureConverter.
func (f *agentFailures) FailureToError(p *failurepb.Failure) error {
	return plainFailures().FailureToError(p)
}

// ErrorToFailure implements converter.FailureConverter.
func (f *agentFailures) ErrorToFailure(err error) (out *failurepb.Failure) {
	if err == nil {
		return nil
	}
	if e, ok := err.(*workerguard.AgentError); ok { //nolint:errorlint // the guard wraps the top level
		err = e.Original()
	}
	nonRetryable := false
	defer func() {
		if recover() != nil {
			out = f.opaque(reasonCodec, nonRetryable)
		}
	}()
	if app, ok := err.(*temporal.ApplicationError); ok { //nolint:errorlint // the top level is what the SDK records
		nonRetryable = app.NonRetryable()
	}
	if errors.Is(err, ErrRunEnded) {
		return runClosedFailure()
	}
	// A refusal has raised its alert already. It is never stored: the run in
	// the workflow id may not be the caller's.
	if d, ok := errors.AsType[*Denial](err); ok {
		return opaqueFailure(!d.retryable())
	}
	if isGuardDenial(err) {
		return opaqueFailure(nonRetryable)
	}
	if plain, ok := workerguard.PlainAgentError(err); plain {
		if !ok {
			return f.opaque(reasonFailure, nonRetryable)
		}
		return plainFailures().ErrorToFailure(err)
	}
	run, idErr := workerguard.AgentRunOf(f.id)
	if idErr != nil {
		return f.opaque(reasonTenant, nonRetryable)
	}
	return f.store(run, err, nonRetryable)
}

// store converts err with the SDK's converter, and moves all its texts to
// agent_payload in one transaction.
func (f *agentFailures) store(run workerguard.AgentRun, err error, nonRetryable bool) *failurepb.Failure {
	texts := &collector{DataConverter: base(), found: map[*commonpb.Payload]bool{}}
	failure := temporal.NewDefaultFailureConverter(temporal.DefaultFailureConverterOptions{
		DataConverter: texts, EncodeCommonAttributes: true,
	}).ErrorToFailure(err)
	if !texts.cover(failure, run) {
		return f.opaque(reasonFailure, nonRetryable)
	}
	if len(texts.payloads) == 0 {
		return failure
	}
	bodies := make([]text, len(texts.payloads))
	for i, p := range texts.payloads {
		bodies[i] = text{encoding: string(p.GetMetadata()[converter.MetadataEncoding]), bytes: p.GetData()}
	}
	macs, _, state, err := f.c.store.save(context.Background(), run, secret.Value{}, bodies)
	switch {
	case err != nil:
		return f.opaque(reasonStore, nonRetryable)
	case macs == nil && state == RunHasEnded:
		return runClosedFailure()
	case macs == nil:
		return f.opaque(reasonMissing, nonRetryable)
	}
	for i, p := range texts.payloads {
		ref, err := workerguard.Claim{Tenant: run.Tenant, MAC: macs[i]}.Payload()
		if err != nil {
			return f.opaque(reasonCodec, nonRetryable)
		}
		p.Metadata, p.Data = ref.GetMetadata(), ref.GetData()
	}
	return failure
}

func (f *agentFailures) opaque(why reason, nonRetryable bool) *failurepb.Failure {
	f.c.deny(f.id, why)
	return opaqueFailure(nonRetryable)
}

func opaqueFailure(nonRetryable bool) *failurepb.Failure {
	return plainFailures().ErrorToFailure(workerguard.Opaque(nonRetryable))
}

func runClosedFailure() *failurepb.Failure {
	return plainFailures().ErrorToFailure(workerguard.RunClosed())
}

func isGuardDenial(err error) bool {
	var app *temporal.ApplicationError
	for errors.As(err, &app) {
		if app.Type() == workerguard.ErrTypeTenantGuard {
			return true
		}
		err = app.Unwrap()
	}
	return false
}

// collector is the default converter, and remembers what it encoded.
type collector struct {
	converter.DataConverter
	payloads []*commonpb.Payload
	found    map[*commonpb.Payload]bool
}

// ToPayload implements converter.DataConverter.
func (c *collector) ToPayload(v any) (*commonpb.Payload, error) {
	p, err := c.DataConverter.ToPayload(v)
	if err != nil {
		return nil, err
	}
	if !workerguard.IsEmptyPayload(p) {
		c.payloads = append(c.payloads, p)
		c.found[p] = true
	}
	return p, nil
}

// ToPayloads implements converter.DataConverter.
func (c *collector) ToPayloads(vs ...any) (*commonpb.Payloads, error) {
	out := &commonpb.Payloads{}
	for _, v := range vs {
		p, err := c.ToPayload(v)
		if err != nil {
			return nil, err
		}
		out.Payloads = append(out.Payloads, p)
	}
	return out, nil
}

// failureTypePattern is the shape of an error type, which is recorded in plain,
// because retry policies name it. It has no space, so a sentence isn't one.
var failureTypePattern = regexp.MustCompile(`^[A-Za-z0-9_.:/*\[\]-]{0,200}$`)

// cover reports whether every text in failure is in c, or was a reference of
// this run's tenant or fixed text before. The SDK hands on an error that came
// out of a history as the failure it was there.
func (c *collector) cover(failure *failurepb.Failure, run workerguard.AgentRun) bool {
	for f := failure; f != nil; f = f.GetCause() {
		if f.GetEncodedAttributes() != nil {
			if !c.ok(f.GetEncodedAttributes(), run) || f.GetMessage() != "Encoded failure" || f.GetStackTrace() != "" {
				return false
			}
		} else if !plainFailureOK(f) {
			return false
		}
		if !failureTypePattern.MatchString(f.GetApplicationFailureInfo().GetType()) {
			return false
		}
		for _, details := range []*commonpb.Payloads{
			f.GetApplicationFailureInfo().GetDetails(), f.GetCanceledFailureInfo().GetDetails(),
			f.GetTimeoutFailureInfo().GetLastHeartbeatDetails(), f.GetResetWorkflowFailureInfo().GetLastHeartbeatDetails(),
		} {
			for _, p := range details.GetPayloads() {
				if !c.ok(p, run) {
					return false
				}
			}
		}
	}
	return true
}

func (c *collector) ok(p *commonpb.Payload, run workerguard.AgentRun) bool {
	if c.found[p] || workerguard.IsEmptyPayload(p) {
		return true
	}
	claim, err := workerguard.ParseClaim(p)
	return err == nil && claim.Tenant == run.Tenant
}

// plainFailureOK: a failure with a plain text is one of our two errors, or one
// that Temporal's server wrote.
func plainFailureOK(f *failurepb.Failure) bool {
	if f.GetTimeoutFailureInfo() != nil || f.GetTerminatedFailureInfo() != nil ||
		f.GetCanceledFailureInfo() != nil || f.GetServerFailureInfo() != nil {
		return true
	}
	_, ok := workerguard.PlainAgentError(plainFailures().FailureToError(f))
	return ok
}

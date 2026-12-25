// Package claimcheck is the SP-0 prototype of the RFC-030 D37 converter: for
// workflow type nava.agent it keeps payload bytes in agent_payload and puts
// only a reference in the history. Everything else passes through unchanged.
package claimcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// WorkflowType is the one type the converter encodes for.
const WorkflowType = "nava.agent"

// Encoding marks a claim-check reference.
const Encoding = "json/nava-claim-check"

// ErrClaimCheck is every converter failure. The text is fixed: it can reach a
// history as a workflow task failure.
var ErrClaimCheck = errors.New("nava.ClaimCheck: payload refused")

// storeTimeout bounds one store or load, below the workflow task timeout.
const storeTimeout = 5 * time.Second

// Ref is a claim-check reference. The hash is written as two UUID-shaped
// halves, so the unmodified guard's references-only rule accepts it.
type Ref struct {
	Tenant uuid.UUID    `json:"tenant"`
	SHA256 [2]uuid.UUID `json:"sha256"`
}

func (r Ref) sum() (s [32]byte) {
	copy(s[:16], r.SHA256[0][:])
	copy(s[16:], r.SHA256[1][:])
	return s
}

func refOf(tenant uuid.UUID, s [32]byte) Ref {
	return Ref{Tenant: tenant, SHA256: [2]uuid.UUID{uuid.UUID(s[:16]), uuid.UUID(s[16:])}}
}

// Converter is the worker-wide, context-aware data converter.
type Converter struct {
	base   converter.DataConverter
	db     *rows.DB
	alert  func(reason string)
	agent  bool
	tenant uuid.UUID // uuid.Nil in an agent context means no verified header
	inWF   bool
	latch  *Latch // workflow side only; nil while the run's own input is decoded
}

var (
	_ converter.DataConverter = (*Converter)(nil)
	_ workflow.ContextAware   = (*Converter)(nil)
)

// New returns the converter. alert is called for every refusal.
func New(db *rows.DB, alert func(reason string)) *Converter {
	return &Converter{base: workerguard.DataConverter(), db: db, alert: alert}
}

func (c *Converter) with(workflowType, workflowID string, header any) *Converter {
	d := *c
	d.agent, d.tenant = workflowType == WorkflowType, uuid.Nil
	// The header is the tenant (D37 (2)); the id must agree with it. This runs
	// before the guard: the SDK decodes inputs ahead of the interceptors.
	if h, ok := header.(uuid.UUID); ok {
		if id, err := workerguard.TenantOf(workflowID); err == nil && id == h {
			d.tenant = h
		}
	}
	return &d
}

// WithWorkflowContext implements workflow.ContextAware.
func (c *Converter) WithWorkflowContext(ctx workflow.Context) converter.DataConverter {
	info := workflow.GetInfo(ctx)
	d := c.with(info.WorkflowType.Name, info.WorkflowExecution.ID, ctx.Value(headerKey{}))
	d.inWF = true
	d.latch, _ = ctx.Value(latchKey{}).(*Latch)
	return d
}

// WithContext implements workflow.ContextAware for activities.
func (c *Converter) WithContext(ctx context.Context) converter.DataConverter {
	if !activity.IsActivity(ctx) {
		return c
	}
	info := activity.GetInfo(ctx)
	name := ""
	if info.WorkflowType != nil {
		name = info.WorkflowType.Name
	}
	return c.with(name, info.WorkflowExecution.ID, ctx.Value(headerKey{}))
}

// refuse alerts and fails closed. In workflow code it panics, which fails the
// workflow task and retries it; a returned error would instead fail the run
// (its own input) or reach ADK as an ordinary error. The latch keeps the
// failure if ADK recovers the panic.
func (c *Converter) refuse(reason string) error {
	c.alert(reason)
	err := fmt.Errorf("%w: %s", ErrClaimCheck, reason)
	if c.latch != nil {
		c.latch.fail(err)
	}
	if c.inWF {
		panic(err)
	}
	return err
}

// referencesOnly: the value the guard already lets into any history.
func referencesOnly(p *commonpb.Payload) bool {
	switch string(p.GetMetadata()[converter.MetadataEncoding]) {
	case converter.MetadataEncodingNil:
		return true
	case converter.MetadataEncodingJSON:
		return string(p.GetData()) == "null" || outbox.ValidatePayload(p.GetData()) == nil
	}
	return false
}

// Encode stores v and returns its reference; v itself if it is references only.
func (c *Converter) Encode(v any) (any, error) {
	if _, ok := v.(Ref); ok || !c.agent {
		return v, nil
	}
	p, err := c.base.ToPayload(v)
	if err != nil {
		return nil, c.refuse("encode")
	}
	if referencesOnly(p) {
		return v, nil
	}
	if c.tenant == uuid.Nil {
		return nil, c.refuse("no verified tenant")
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	sum, err := c.db.SavePayload(ctx, c.tenant, string(p.GetMetadata()[converter.MetadataEncoding]), p.GetData())
	if err != nil {
		return nil, c.refuse("store unavailable")
	}
	return refOf(c.tenant, sum), nil
}

// ToPayload implements converter.DataConverter.
func (c *Converter) ToPayload(v any) (*commonpb.Payload, error) {
	e, err := c.Encode(v)
	if err != nil {
		return nil, err
	}
	p, err := c.base.ToPayload(e)
	if _, ok := e.(Ref); ok && err == nil {
		p.Metadata[converter.MetadataEncoding] = []byte(Encoding)
	}
	return p, err
}

// FromPayload implements converter.DataConverter.
func (c *Converter) FromPayload(p *commonpb.Payload, ptr any) error {
	if !c.agent {
		return c.base.FromPayload(p, ptr)
	}
	if string(p.GetMetadata()[converter.MetadataEncoding]) != Encoding {
		if !referencesOnly(p) {
			return c.refuse("unexpected encoding")
		}
		return c.base.FromPayload(p, ptr)
	}
	if c.tenant == uuid.Nil {
		return c.refuse("no verified tenant")
	}
	var r Ref
	if json.Unmarshal(p.GetData(), &r) != nil || r.Tenant != c.tenant {
		return c.refuse("reference of another tenant")
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	enc, data, err := c.db.LoadPayload(ctx, c.tenant, r.sum())
	if err != nil {
		return c.refuse("blob missing or store unavailable")
	}
	if rows.PayloadHash(enc, data) != r.sum() {
		return c.refuse("hash mismatch")
	}
	inner := &commonpb.Payload{Metadata: map[string][]byte{converter.MetadataEncoding: []byte(enc)}, Data: data}
	if c.base.FromPayload(inner, ptr) != nil {
		return c.refuse("decode")
	}
	return nil
}

// ToPayloads implements converter.DataConverter.
func (c *Converter) ToPayloads(vs ...any) (*commonpb.Payloads, error) {
	if !c.agent {
		return c.base.ToPayloads(vs...)
	}
	if len(vs) == 0 {
		return nil, nil //nolint:nilnil // what the default converter returns
	}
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

// FromPayloads implements converter.DataConverter.
func (c *Converter) FromPayloads(ps *commonpb.Payloads, ptrs ...any) error {
	if !c.agent {
		return c.base.FromPayloads(ps, ptrs...)
	}
	for i, p := range ps.GetPayloads() {
		if i >= len(ptrs) {
			break
		}
		if err := c.FromPayload(p, ptrs[i]); err != nil {
			return err
		}
	}
	return nil
}

// ToString and ToStrings never resolve a reference (D37 (7)).
func (c *Converter) ToString(p *commonpb.Payload) string      { return c.base.ToString(p) }
func (c *Converter) ToStrings(ps *commonpb.Payloads) []string { return c.base.ToStrings(ps) }

// --- failures ---------------------------------------------------------------

// Failures claim-checks the message and stack of every nava.agent failure. The
// SDK gives a failure converter no workflow type for a workflow-level failure,
// only the workflow id, so the scope is read from the id's kind.
type Failures struct {
	c     *Converter
	inner converter.FailureConverter
}

// NewFailures returns the failure converter for c.
func NewFailures(c *Converter) *Failures {
	return &Failures{c: c, inner: temporal.GetDefaultFailureConverter()}
}

// AgentIDKind follows t:<tenant>: in the id of every nava.agent run.
const AgentIDKind = "nava.agent:"

// WithSerializationContext implements
// converter.FailureConverterWithSerializationContext.
func (f *Failures) WithSerializationContext(sc converter.SerializationContext) converter.FailureConverter {
	id := ""
	switch s := sc.(type) {
	case converter.WorkflowSerializationContext:
		id = s.WorkflowID
	case converter.ActivitySerializationContext:
		id = s.WorkflowID
	}
	tenant, err := workerguard.TenantOf(id)
	if err != nil || !strings.HasPrefix(id, "t:"+tenant.String()+":"+AgentIDKind) {
		return f.inner
	}
	d := *f.c
	d.agent, d.tenant = true, tenant
	return temporal.NewDefaultFailureConverter(temporal.DefaultFailureConverterOptions{
		DataConverter: &d, EncodeCommonAttributes: true,
	})
}

// ErrorToFailure implements converter.FailureConverter.
func (f *Failures) ErrorToFailure(err error) *failurepb.Failure { return f.inner.ErrorToFailure(err) }

// FailureToError implements converter.FailureConverter.
func (f *Failures) FailureToError(p *failurepb.Failure) error { return f.inner.FailureToError(p) }

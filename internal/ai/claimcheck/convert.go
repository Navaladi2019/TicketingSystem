package claimcheck

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// scope is the agent workflow or activity that a payload belongs to.
type scope struct {
	c     *Converter
	id    string // the workflow id
	run   workerguard.AgentRun
	runOK bool // the id names a run, and the header names its tenant

	ctx    context.Context  // for the store
	wf     workflow.Context // nil in an activity
	holder *Holder          // nil in an activity, and while a workflow's input is decoded
}

func (c *Converter) newScope(ctx context.Context, workflowID string, header uuid.UUID, hasHeader bool) *scope {
	s := &scope{c: c, id: workflowID, ctx: ctx}
	run, err := workerguard.AgentRunOf(workflowID)
	if err == nil && hasHeader && header == run.Tenant {
		s.run, s.runOK = run, true
	}
	return s
}

// workflowScope is nil outside nava.agent.
func (c *Converter) workflowScope(ctx workflow.Context) *scope {
	info := workflow.GetInfo(ctx)
	if info.WorkflowType.Name != workerguard.AgentWorkflowType {
		return nil
	}
	tenant, ok := workerguard.WorkflowHeaderTenant(ctx)
	s := c.newScope(context.Background(), info.WorkflowExecution.ID, tenant, ok)
	s.wf = ctx
	s.holder, _ = ctx.Value(holderKey{}).(*Holder)
	return s
}

// activityScope is nil outside the activities of nava.agent.
func (c *Converter) activityScope(ctx context.Context) *scope {
	if !activity.IsActivity(ctx) {
		return nil
	}
	info := activity.GetInfo(ctx)
	if info.WorkflowType == nil || info.WorkflowType.Name != workerguard.AgentWorkflowType {
		return nil
	}
	tenant, ok := workerguard.HeaderTenant(ctx)
	return c.newScope(ctx, info.WorkflowExecution.ID, tenant, ok)
}

func (s *scope) replaying() bool { return s.wf != nil && workflow.IsReplaying(s.wf) }

// refuse raises the alert and fails closed. In a workflow it panics, which
// fails the workflow task, so that Temporal retries it: a returned error would
// close the workflow, or reach a library as an ordinary one.
func (s *scope) refuse(why reason) error {
	d := s.c.deny(s.id, why)
	if s.holder != nil && s.holder.err == nil {
		s.holder.err = d
	}
	if s.wf != nil {
		panic(d)
	}
	return d
}

func (c *Converter) deny(workflowID string, why reason) *Denial {
	c.denials.Deny(guardClaimCheck, string(why), slog.String("workflow_id", workflowID))
	return &Denial{why}
}

// gone answers a missing key or text by the state of the run (E1-6).
func (s *scope) gone(state RunState) error {
	if state != RunHasEnded {
		return s.refuse(reasonMissing)
	}
	switch {
	case s.holder != nil:
		s.holder.EndRun()
	case s.wf != nil:
		s.c.quietEnd("input")
	}
	return ErrRunEnded
}

// base is the converter that writes the bytes in agent_payload, and everything
// outside nava.agent.
func base() converter.DataConverter { return workerguard.DataConverter() }

// encode returns the payloads for vs, storing in one transaction what may not
// be plain.
func (s *scope) encode(vs []any) ([]*commonpb.Payload, error) {
	if !s.runOK {
		return nil, s.refuse(reasonTenant)
	}
	out := make([]*commonpb.Payload, len(vs))
	var (
		texts []text
		at    []int
	)
	for i, v := range vs {
		p, t, err := s.encodeOne(v)
		if err != nil {
			return nil, err
		}
		if out[i] = p; p == nil {
			texts, at = append(texts, t), append(at, i)
		}
	}
	if len(texts) == 0 {
		return out, nil
	}
	refs, err := s.save(texts)
	if err != nil {
		return nil, err
	}
	for i, ref := range refs {
		out[at[i]] = ref
	}
	return out, nil
}

// encodeOne returns v's payload, or the text to store if there is none yet.
func (s *scope) encodeOne(v any) (*commonpb.Payload, text, error) {
	if workerguard.IsNilValue(v) {
		return s.plain(nil)
	}
	if raw, ok := v.(converter.RawValue); ok {
		p := raw.Payload()
		claim, err := workerguard.ParseClaim(p)
		if err == nil && claim.Tenant == s.run.Tenant || workerguard.IsEmptyPayload(p) ||
			workerguard.IsClaimMark(p) && s.replaying() {
			return p, text{}, nil
		}
		return nil, text{}, s.refuse(reasonRawValue)
	}
	if plain, ok := workerguard.PlainAgentBody(v); plain {
		if !ok || !s.ownRun(v) {
			return nil, text{}, s.refuse(reasonPlain)
		}
		return s.plain(v)
	}
	if s.replaying() {
		return workerguard.ClaimMark(), text{}, nil
	}
	p, err := base().ToPayload(v)
	if err != nil || p == nil {
		return nil, text{}, s.refuse(reasonCodec)
	}
	if workerguard.IsEmptyPayload(p) {
		return p, text{}, nil
	}
	return nil, text{encoding: string(p.GetMetadata()[converter.MetadataEncoding]), bytes: p.GetData()}, nil
}

func (s *scope) plain(v any) (*commonpb.Payload, text, error) {
	p, err := base().ToPayload(v)
	if err != nil {
		return nil, text{}, s.refuse(reasonCodec)
	}
	return p, text{}, nil
}

// ownRun reports whether v, if it names a run, names this one.
func (s *scope) ownRun(v any) bool {
	switch v := v.(type) {
	case AgentInput:
		return v.RunID == s.run.ID
	case *AgentInput:
		return v.RunID == s.run.ID
	case AgentResult:
		return v.RunID == s.run.ID
	case *AgentResult:
		return v.RunID == s.run.ID
	}
	return true
}

// save stores texts and returns their references.
func (s *scope) save(texts []text) ([]*commonpb.Payload, error) {
	key, _ := s.held(nil)
	macs, key, state, err := s.c.store.save(s.ctx, s.run, key, texts)
	if err != nil {
		return nil, s.refuse(reasonStore)
	}
	if macs == nil {
		return nil, s.gone(state)
	}
	if s.holder != nil {
		s.holder.keepKey(key)
	}
	out := make([]*commonpb.Payload, len(macs))
	for i, m := range macs {
		if out[i], err = (workerguard.Claim{Tenant: s.run.Tenant, MAC: m}).Payload(); err != nil {
			return nil, s.refuse(reasonCodec)
		}
	}
	return out, nil
}

// decode reads payloads into ptrs. The texts that several of them name are read
// together.
func (s *scope) decode(ps []*commonpb.Payload, ptrs []any) error {
	if !s.runOK {
		return s.refuse(reasonTenant)
	}
	ps = ps[:min(len(ps), len(ptrs))]
	claims := map[int]mac{}
	var macs []mac
	for i, p := range ps {
		if workerguard.IsEmptyPayload(p) {
			continue
		}
		switch string(p.GetMetadata()[converter.MetadataEncoding]) {
		case workerguard.ClaimEncoding:
			claim, err := workerguard.ParseClaim(p)
			if err != nil {
				return s.refuse(reasonShape)
			}
			if claim.Tenant != s.run.Tenant {
				return s.refuse(reasonRefTenant)
			}
			claims[i] = claim.MAC
			macs = append(macs, claim.MAC)
		case workerguard.ClaimMarkEncoding:
			return s.refuse(reasonMark)
		default:
			if workerguard.DecodePlainAgentBody(p, ptrs[i]) != nil || !s.ownRunAt(p) {
				return s.refuse(reasonPlain)
			}
		}
	}
	texts, err := s.load(macs)
	if err != nil {
		return err
	}
	for i, p := range ps {
		if m, ok := claims[i]; ok {
			t := texts[m]
			p = &commonpb.Payload{Metadata: map[string][]byte{converter.MetadataEncoding: []byte(t.encoding)}, Data: t.bytes}
		} else if !workerguard.IsEmptyPayload(p) {
			continue // a plain body, read above
		}
		if base().FromPayload(p, ptrs[i]) != nil {
			return s.refuse(reasonCodec)
		}
	}
	return nil
}

// ownRunAt is ownRun for a plain body that was decoded: an AgentInput and an
// AgentResult have the same bytes, and a Delivery names no run.
func (s *scope) ownRunAt(p *commonpb.Payload) bool {
	var in AgentInput
	return workerguard.DecodePlainAgentBody(p, &in) != nil || in.RunID == s.run.ID
}

// held returns what the holder has.
func (s *scope) held(macs []mac) (key secret.Value, texts map[mac]text) {
	if s.holder == nil {
		return secret.Value{}, map[mac]text{}
	}
	s.holder.enter(s.wf)
	return s.holder.find(macs)
}

// load returns the texts named by macs, each checked against its mac.
func (s *scope) load(macs []mac) (map[mac]text, error) {
	if len(macs) == 0 {
		return nil, nil //nolint:nilnil // nothing to read
	}
	key, texts := s.held(macs)
	var missing []mac
	for _, m := range macs {
		if _, ok := texts[m]; !ok {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		all := s.holder != nil && s.holder.readAll(s.replaying())
		got, err := s.c.store.load(s.ctx, s.run, key, missing, all)
		if err != nil {
			return nil, s.refuse(reasonStore)
		}
		key = got.key
		if !hasKey(key) {
			return nil, s.gone(got.state)
		}
		if s.holder != nil {
			s.holder.keepKey(key)
			if all {
				s.holder.keepTexts(got.texts)
			}
		}
		for _, m := range missing {
			t, ok := got.texts[m]
			if !ok {
				return nil, s.gone(got.state)
			}
			texts[m] = t
		}
	}
	for m, t := range texts {
		if sum, err := macOf(key, t); err != nil || sum != m {
			return nil, s.refuse(reasonMAC)
		}
	}
	return texts, nil
}

// --- the SDK's interface ------------------------------------------------------

// dataConverter is what the SDK calls. Without a scope it is the default
// converter.
type dataConverter struct {
	c *Converter
	s *scope

	// refuse: a client reports on an activity that is, or may be, an agent's
	// (WithSerializationContext). Nothing but an empty value is encoded.
	refuse     bool
	workflowID string
}

var (
	_ converter.DataConverter                         = (*dataConverter)(nil)
	_ converter.DataConverterWithSerializationContext = (*dataConverter)(nil)
	_ workflow.ContextAware                           = (*dataConverter)(nil)
)

// WithWorkflowContext implements workflow.ContextAware.
func (d *dataConverter) WithWorkflowContext(ctx workflow.Context) converter.DataConverter {
	return &dataConverter{c: d.c, s: d.c.workflowScope(ctx)}
}

// WithContext implements workflow.ContextAware for activities. A client call
// from elsewhere has no scope.
func (d *dataConverter) WithContext(ctx context.Context) converter.DataConverter {
	return &dataConverter{c: d.c, s: d.c.activityScope(ctx)}
}

// WithSerializationContext implements
// converter.DataConverterWithSerializationContext. It matters for an activity's
// result or heartbeat that a client sends (Client.CompleteActivity) outside the
// activity's context: with a task token the SDK names no workflow, so the text
// may be an agent's, and it fails closed. Everywhere else the SDK also calls
// WithContext or WithWorkflowContext, which decide.
func (d *dataConverter) WithSerializationContext(sc converter.SerializationContext) converter.DataConverter {
	a, ok := sc.(converter.ActivitySerializationContext)
	if !ok || d.s != nil || a.WorkflowID != "" && !workerguard.IsAgentWorkflowID(a.WorkflowID) {
		return d
	}
	return &dataConverter{c: d.c, refuse: true, workflowID: a.WorkflowID}
}

// ToPayload implements converter.DataConverter.
func (d *dataConverter) ToPayload(v any) (*commonpb.Payload, error) {
	if d.refuse && !workerguard.IsNilValue(v) {
		return nil, d.c.deny(d.workflowID, reasonNoOwner)
	}
	if d.s == nil {
		return base().ToPayload(v)
	}
	ps, err := d.s.encode([]any{v})
	if err != nil {
		return nil, err
	}
	return ps[0], nil
}

// ToPayloads implements converter.DataConverter.
func (d *dataConverter) ToPayloads(vs ...any) (*commonpb.Payloads, error) {
	if d.refuse {
		for _, v := range vs {
			if !workerguard.IsNilValue(v) {
				return nil, d.c.deny(d.workflowID, reasonNoOwner)
			}
		}
	}
	if d.s == nil || len(vs) == 0 {
		return base().ToPayloads(vs...)
	}
	ps, err := d.s.encode(vs)
	if err != nil {
		return nil, err
	}
	return &commonpb.Payloads{Payloads: ps}, nil
}

// FromPayload implements converter.DataConverter.
func (d *dataConverter) FromPayload(p *commonpb.Payload, ptr any) error {
	if d.s == nil {
		return base().FromPayload(p, ptr)
	}
	return d.s.decode([]*commonpb.Payload{p}, []any{ptr})
}

// FromPayloads implements converter.DataConverter.
func (d *dataConverter) FromPayloads(ps *commonpb.Payloads, ptrs ...any) error {
	if d.s == nil || len(ps.GetPayloads()) == 0 {
		return base().FromPayloads(ps, ptrs...)
	}
	return d.s.decode(ps.GetPayloads(), ptrs)
}

// ToString and ToStrings never resolve a reference (D37 (7)).
func (d *dataConverter) ToString(p *commonpb.Payload) string { return base().ToString(p) }

// ToStrings implements converter.DataConverter.
func (d *dataConverter) ToStrings(ps *commonpb.Payloads) []string { return base().ToStrings(ps) }

// --- for the interceptors -----------------------------------------------------

// EncodeInWorkflow encodes args, in one transaction, for a command: an
// activity's or a side effect's value, a continue-as-new's input. A plain body
// and an empty value come back as they are, any other as a converter.RawValue
// holding a reference, or the mark during a replay. The outbound interceptor
// passes the result on to the guard and the SDK.
//
// If the run has ended and its key is gone, the error is ErrRunEnded, and the
// caller schedules nothing. A refusal panics (see Holder.Check). Outside
// nava.agent, args come back unchanged.
func (c *Converter) EncodeInWorkflow(ctx workflow.Context, args ...any) ([]any, error) {
	s := c.workflowScope(ctx)
	if s == nil {
		return args, nil
	}
	// The SDK pauses its deadlock detector only around a converter's calls, so
	// this makes one.
	e := &encoder{s: s}
	paused := workflow.DataConverterWithoutDeadlockDetection(e).(workflow.ContextAware).WithWorkflowContext(ctx) //nolint:forcetypeassert // the SDK's own type
	if _, err := paused.ToPayloads(args...); err != nil {
		return nil, err
	}
	return rawValues(args, e.out), nil
}

// encoder keeps what the SDK's wrapper passes to it.
type encoder struct {
	converter.DataConverter
	s   *scope
	out []*commonpb.Payload
}

// ToPayloads encodes vs into out.
func (e *encoder) ToPayloads(vs ...any) (ps *commonpb.Payloads, err error) {
	e.out, err = e.s.encode(vs)
	return nil, err
}

// EncodeInActivity is EncodeInWorkflow for an activity's result, which the
// inbound interceptor passes on. If the run has ended and its key is gone, the
// error is workerguard.RunClosed. A refusal is an error.
func (c *Converter) EncodeInActivity(ctx context.Context, result any) (any, error) {
	s := c.activityScope(ctx)
	if s == nil {
		return result, nil
	}
	ps, err := s.encode([]any{result})
	if err == ErrRunEnded { //nolint:errorlint // encode returns it as it is
		return nil, workerguard.RunClosed()
	}
	if err != nil {
		return nil, err
	}
	return rawValues([]any{result}, ps)[0], nil
}

// rawValues replaces each value that isn't plain with its payload.
func rawValues(vs []any, ps []*commonpb.Payload) []any {
	out := make([]any, len(vs))
	for i, v := range vs {
		if plain, _ := workerguard.PlainAgentBody(v); plain || workerguard.IsNilValue(v) {
			out[i] = v
			continue
		}
		out[i] = converter.NewRawValue(ps[i])
	}
	return out
}

// RunState reads the state of the run that the running activity belongs to, in
// a transaction of its own. The activity interceptor asks before it starts an
// activity (E1-6). An error has raised the alert.
func (c *Converter) RunState(ctx context.Context) (RunState, error) {
	s := c.activityScope(ctx)
	if s == nil || !s.runOK {
		return RunMissing, c.deny(activity.GetInfo(ctx).WorkflowExecution.ID, reasonTenant)
	}
	state, err := c.store.state(ctx, s.run)
	if err != nil {
		return RunMissing, s.refuse(reasonStore)
	}
	return state, nil
}

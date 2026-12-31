package workerguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

const testWake = "test.wake"

func agentID(tenant uuid.UUID) string {
	return WorkflowID(tenant, AgentWorkflowType, uuid.New())
}

func claimOf(t *testing.T, tenant uuid.UUID) *commonpb.Payload {
	t.Helper()
	p, err := Claim{Tenant: tenant, MAC: [32]byte{1, 2, 3}}.Payload()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func raw(p *commonpb.Payload) converter.RawValue { return converter.NewRawValue(p) }

// runAgent runs fn as a nava.agent workflow of tenantA.
func runAgent(t *testing.T, h *harness, fn any, args ...any) {
	t.Helper()
	h.env.RegisterWorkflowWithOptions(fn, workflow.RegisterOptions{Name: AgentWorkflowType})
	h.env.ExecuteWorkflow(AgentWorkflowType, args...)
}

func TestAgentRunOf(t *testing.T) {
	run := uuid.New()
	id := WorkflowID(tenantA, AgentWorkflowType, run)
	if got, err := AgentRunOf(id); err != nil || got != (AgentRun{Tenant: tenantA, ID: run}) {
		t.Errorf("AgentRunOf(%s) = %v, %v", id, got, err)
	}
	for name, tc := range map[string]struct {
		id    string
		agent bool
	}{
		"other kind":     {idOf(tenantA), false},
		"no run id":      {"t:" + tenantA.String() + ":nava.agent:", true},
		"not a uuid":     {"t:" + tenantA.String() + ":nava.agent:x", true},
		"upper case":     {"t:" + tenantA.String() + ":nava.agent:" + strings.ToUpper("0192f3a0-0000-7000-8000-0000000000ab"), true},
		"nil run":        {WorkflowID(tenantA, AgentWorkflowType, uuid.Nil), true},
		"more segments":  {"t:" + tenantA.String() + ":nava.agent:x:" + run.String(), true},
		"kind prefix":    {"t:" + tenantA.String() + ":nava.agent.x:" + run.String(), false},
		"no tenant":      {"nava.agent:" + run.String(), false},
		"invalid tenant": {"t:x:nava.agent:" + run.String(), true},
	} {
		if got, err := AgentRunOf(tc.id); err == nil {
			t.Errorf("%s: AgentRunOf = %v, want an error", name, got)
		}
		if got := IsAgentWorkflowID(tc.id); got != tc.agent {
			t.Errorf("%s: IsAgentWorkflowID = %v, want %v", name, got, tc.agent)
		}
	}
}

func TestParseClaimIsStrict(t *testing.T) {
	p := claimOf(t, tenantA)
	mac := "0102030000000000000000000000000000000000000000000000000000000000"
	if want := `{"tenant":"` + tenantA.String() + `","mac":"` + mac + `"}`; string(p.GetData()) != want || payloadEncoding(p) != "json/nava-claim-check" {
		t.Errorf("payload = %s %s, want %s", payloadEncoding(p), p.GetData(), want)
	}
	if c, err := ParseClaim(p); err != nil || c != (Claim{Tenant: tenantA, MAC: [32]byte{1, 2, 3}}) {
		t.Errorf("ParseClaim = %v, %v", c, err)
	}
	ten := `"tenant":"` + tenantA.String() + `"`
	for name, body := range map[string]string{
		"extra field":     `{` + ten + `,"mac":"` + mac + `","x":1}`,
		"upper-case hex":  `{` + ten + `,"mac":"` + strings.Replace(mac, "01", "AB", 1) + `"}`,
		"short mac":       `{` + ten + `,"mac":"01"}`,
		"no mac":          `{` + ten + `}`,
		"no tenant":       `{"mac":"` + mac + `"}`,
		"repeated field":  `{` + ten + `,"mac":"` + mac + `","mac":"` + mac + `"}`,
		"spelled another": `{"Tenant":"` + tenantA.String() + `","mac":"` + mac + `"}`,
		"trailing data":   `{` + ten + `,"mac":"` + mac + `"} {}`,
		"two uuids":       `{` + ten + `,"sha256":["` + tenantA.String() + `","` + tenantA.String() + `"]}`,
		"empty":           ``,
		"null":            `null`,
	} {
		if _, err := ParseClaim(bare(ClaimEncoding, []byte(body))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	plain := bare(converter.MetadataEncodingJSON, p.GetData())
	if _, err := ParseClaim(plain); err == nil {
		t.Error("a reference under json/plain was accepted")
	}
	p.Metadata["note"] = []byte("customer text")
	if _, err := ParseClaim(p); err == nil {
		t.Error("a reference with more metadata was accepted")
	}
	mark := ClaimMark()
	if !IsClaimMark(mark) {
		t.Error("ClaimMark is not a mark")
	}
	mark.Data = []byte("x")
	if IsClaimMark(mark) {
		t.Error("a mark with a body was accepted")
	}
}

func delivery(payload string) outbox.Delivery {
	return outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: json.RawMessage(payload)}
}

// What an agent's workflow and activities may put in the history.
func TestAgentValues(t *testing.T) {
	in, d := AgentInput{RunID: uuid.New()}, delivery("{}")
	var typedNil *struct{ X int }
	for name, tc := range map[string]struct {
		v         any
		ok        bool
		replaying bool
	}{
		"nil":                      {v: nil, ok: true},
		"typed nil":                {v: typedNil, ok: true},
		"input":                    {v: in, ok: true},
		"pointer to input":         {v: &in, ok: true},
		"result":                   {v: AgentResult(in), ok: true},
		"delivery":                 {v: d, ok: true},
		"pointer to delivery":      {v: &d, ok: true},
		"reference":                {v: raw(claimOf(t, tenantA)), ok: true},
		"mark in a replay":         {v: raw(ClaimMark()), ok: true, replaying: true},
		"mark outside a replay":    {v: raw(ClaimMark())},
		"input without a run":      {v: AgentInput{}},
		"delivery with a payload":  {v: delivery(`{"id":"` + uuid.NewString() + `"}`)},
		"delivery, no payload":     {v: outbox.Delivery{OutboxID: uuid.New()}},
		"other tenant's reference": {v: raw(claimOf(t, tenantB))},
		"claim not encoded":        {v: Claim{Tenant: tenantA}},
		"same JSON, other type":    {v: struct{ RunID uuid.UUID }{uuid.New()}},
		"map of ids":               {v: map[string]string{"run_id": uuid.NewString()}},
		"text":                     {v: "customer text"},
		"raw plain":                {v: raw(stringPayload(t, "x"))},
		"raw plain input":          {v: raw(bare(converter.MetadataEncodingJSON, []byte(`{"run_id":"`+uuid.NewString()+`"}`)))},
		"raw empty":                {v: raw(bare(converter.MetadataEncodingNil, nil)), ok: true},
		"zero RawValue":            {v: converter.RawValue{}},
		"encoded references":       {v: &commonpb.Payloads{Payloads: []*commonpb.Payload{claimOf(t, tenantA)}}, ok: true},
		"encoded text":             {v: &commonpb.Payloads{Payloads: []*commonpb.Payload{stringPayload(t, "x")}}},
	} {
		if got := agentValueOK(tc.v, tenantA, tc.replaying); got != tc.ok {
			t.Errorf("%s: agentValueOK = %v, want %v", name, got, tc.ok)
		}
	}
	// Every other workflow keeps its rule: no reference and no mark, in any
	// form (E4-2).
	for name, v := range map[string]any{
		"reference": raw(claimOf(t, tenantA)), "mark": raw(ClaimMark()),
		"ids under the reference's encoding": raw(bare(ClaimEncoding, []byte(`{"tenant":"`+tenantA.String()+`"}`))),
	} {
		if argOK(v) || resultOK(v, false) || sideEffectValueOK(v) {
			t.Errorf("%s accepted outside nava.agent", name)
		}
		p := v.(converter.RawValue).Payload() //nolint:forcetypeassert // built above
		if resultOK(&commonpb.Payloads{Payloads: []*commonpb.Payload{p}}, false) {
			t.Errorf("%s, encoded, accepted outside nava.agent", name)
		}
	}
	if !argOK(in) || !resultOK(AgentResult(in), false) {
		t.Error("the parent's history may hold {run_id}")
	}
}

func TestDecodePlainAgentBody(t *testing.T) {
	run := uuid.New()
	body := func(s string) *commonpb.Payload { return bare(converter.MetadataEncodingJSON, []byte(s)) }
	good := body(`{"run_id":"` + run.String() + `"}`)
	var (
		in  AgentInput
		inp *AgentInput
		res AgentResult
		d   outbox.Delivery
	)
	if err := DecodePlainAgentBody(good, &in); err != nil || in.RunID != run {
		t.Errorf("into *AgentInput: %v, %v", in, err)
	}
	if err := DecodePlainAgentBody(good, &inp); err != nil || inp == nil || inp.RunID != run {
		t.Errorf("into **AgentInput: %v, %v", inp, err)
	}
	if err := DecodePlainAgentBody(good, &res); err != nil || res.RunID != run {
		t.Errorf("into *AgentResult: %v, %v", res, err)
	}
	sent := delivery("{}")
	sent.CausationID = &run
	p, err := DataConverter().ToPayload(sent) // as the relay encodes it
	if err != nil {
		t.Fatal(err)
	}
	if err := DecodePlainAgentBody(p, &d); err != nil || d.OutboxID != sent.OutboxID || *d.CausationID != run {
		t.Errorf("a relay's delivery: %+v, %v", d, err)
	}
	var (
		anyValue any
		rawJSON  json.RawMessage
		rawValue converter.RawValue
		m        map[string]string
		other    struct {
			RunID uuid.UUID `json:"run_id"`
		}
	)
	for name, ptr := range map[string]any{
		"any": &anyValue, "json.RawMessage": &rawJSON, "RawValue": &rawValue, "map": &m, "same shape": &other,
		"nil": nil, "not a pointer": in, "nil pointer": (*AgentInput)(nil),
	} {
		if DecodePlainAgentBody(good, ptr) == nil {
			t.Errorf("read into %s accepted", name)
		}
	}
	for name, p := range map[string]*commonpb.Payload{
		"extra field": body(`{"run_id":"` + run.String() + `","x":1}`), "no field": body(`{}`), "null": body("null"),
		"no run": body(`{"run_id":"` + uuid.Nil.String() + `"}`), "a reference": claimOf(t, tenantA),
	} {
		if DecodePlainAgentBody(p, &in) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	withPayload, _ := DataConverter().ToPayload(delivery(`{"id":"` + run.String() + `"}`))
	if DecodePlainAgentBody(withPayload, &d) == nil {
		t.Error("a delivery with an inner payload was accepted")
	}
}

func TestAgentCommands(t *testing.T) {
	for name, tc := range map[string]struct {
		arg any
		ok  bool
	}{
		"reference":       {raw(claimOf(t, tenantA)), true},
		"input":           {AgentInput{RunID: uuid.New()}, true},
		"only ids":        {map[string]string{"record_id": uuid.NewString()}, false},
		"text in a key":   {map[string]string{"customer_smith_is_bankrupt": uuid.NewString()}, false},
		"mark, no replay": {raw(ClaimMark()), false},
	} {
		t.Run(name, func(t *testing.T) {
			id := agentID(tenantA)
			h := newHarness(t, id)
			ran := false
			h.env.RegisterActivityWithOptions(func(context.Context, converter.RawValue) error {
				ran = true
				return nil
			}, activity.RegisterOptions{Name: "act"})
			runAgent(t, h, func(ctx workflow.Context) error {
				ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})
				err := workflow.ExecuteActivity(ctx, "act", tc.arg).Get(ctx, nil)
				if !tc.ok {
					wantGuardError(t, err, guardActivityArgs, outcomeRecordData)
					return nil
				}
				return err
			})
			if err := h.env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if ran != tc.ok {
				t.Errorf("activity ran = %v, want %v", ran, tc.ok)
			}
			if tc.ok {
				h.wantNoAlerts()
			} else {
				h.wantDenyAlert(guardActivityArgs, outcomeRecordData, id)
			}
		})
	}
}

// A result that no interceptor encoded is denied, not recorded.
func TestAgentResults(t *testing.T) {
	id := agentID(tenantA)
	h := newHarness(t, id)
	h.env.RegisterActivityWithOptions(func(context.Context) (map[string]string, error) {
		return map[string]string{"id": uuid.NewString()}, nil
	}, activity.RegisterOptions{Name: "act"})
	runAgent(t, h, func(ctx workflow.Context) (string, error) {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})
		if err := workflow.ExecuteActivity(ctx, "act").Get(ctx, nil); err == nil {
			t.Error("a plain activity result was accepted")
		}
		return "customer text", nil
	})
	h.wantDenyAlert(guardActivityResult, outcomeRecordData, id)
	h.wantDenyAlert(guardWorkflowResult, outcomeRecordData, id)
	if err := h.env.GetWorkflowError(); err == nil || strings.Contains(err.Error(), "customer") {
		t.Errorf("workflow error %v", err)
	}
}

func TestAgentSideEffect(t *testing.T) {
	id := agentID(tenantA)
	h := newHarness(t, id)
	runAgent(t, h, func(ctx workflow.Context) error {
		var got converter.RawValue
		if err := workflow.SideEffect(ctx, func(workflow.Context) any { return raw(claimOf(t, tenantA)) }).Get(&got); err != nil {
			return err
		}
		if _, err := ParseClaim(got.Payload()); err != nil {
			t.Errorf("recorded %v", got.Payload())
		}
		workflow.SideEffect(ctx, func(workflow.Context) any { return uuid.New() })
		t.Error("the workflow went on after a refused side effect")
		return nil
	})
	h.wantDenyAlert(guardSideEffect, outcomeRecordData, id)
	if h.env.GetWorkflowError() == nil {
		t.Error("a refused side effect didn't fail the task")
	}
}

func TestAgentSignals(t *testing.T) {
	body := func(v any) *commonpb.Payload {
		p, err := DataConverter().ToPayload(v)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	extra := body(delivery("{}"))
	extra.Data = append(extra.Data[:len(extra.Data)-1:len(extra.Data)-1], `,"note":"customer text"}`...)
	for name, tc := range map[string]struct {
		signal string
		arg    any
		ok     bool
	}{
		"delivery":                {testWake, delivery("{}"), true},
		"no body":                 {"other", nil, true},
		"reference":               {"other", raw(claimOf(t, tenantA)), true},
		"unregistered name":       {"other", delivery("{}"), false},
		"inner payload not empty": {testWake, delivery(`{"id":"` + uuid.NewString() + `"}`), false},
		"another type":            {testWake, AgentInput{RunID: uuid.New()}, false},
		"unknown field":           {testWake, raw(extra), false},
		"other tenant":            {testWake, raw(claimOf(t, tenantB)), false},
		"mark":                    {testWake, raw(ClaimMark()), false},
		"text":                    {testWake, "customer text", false},
	} {
		t.Run(name, func(t *testing.T) {
			id := agentID(tenantA)
			h := newHarness(t, id)
			h.guard.signals = map[string]bool{testWake: true}
			h.tr.setSignal(stringPayload(t, tenantA.String()))
			h.env.RegisterDelayedCallback(func() { h.env.SignalWorkflow(tc.signal, tc.arg) }, time.Second)
			got := false
			runAgent(t, h, func(ctx workflow.Context) error {
				got, _ = workflow.GetSignalChannel(ctx, tc.signal).ReceiveWithTimeout(ctx, time.Minute, nil)
				return nil
			})
			if err := h.env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if got != tc.ok {
				t.Errorf("signal arrived = %v, want %v", got, tc.ok)
			}
			if tc.ok {
				h.wantNoAlerts()
			} else {
				h.wantDenyAlert(guardSignal, outcomeRecordData, id)
			}
		})
	}
}

// What becomes of an agent's errors (E6-7 (c)): two may be plain, each only as
// built here; a cancellation loses its details; any other keeps its text for
// the converter, and shows it to nobody else.
func TestRecordableAgent(t *testing.T) {
	const text = "customer text"
	id := uuid.New()
	opt := func(typ, msg string, o temporal.ApplicationErrorOptions) error {
		return temporal.NewApplicationErrorWithOptions(msg, typ, o)
	}
	benign := temporal.ApplicationErrorCategoryBenign
	for name, tc := range map[string]struct {
		in      error
		alert   bool
		want    error // nil: an AgentError around in
		retried bool
	}{
		"RunClosed":              {in: RunClosed(), want: RunClosed()},
		"Opaque":                 {in: Opaque(false), want: Opaque(false)},
		"RunClosed, other text":  {in: opt(ErrTypeRunClosed, text, temporal.ApplicationErrorOptions{NonRetryable: true, Category: benign}), alert: true, want: Opaque(true)},
		"RunClosed, a cause":     {in: opt(ErrTypeRunClosed, runClosedMessage, temporal.ApplicationErrorOptions{NonRetryable: true, Category: benign, Cause: errors.New(text)}), alert: true, want: Opaque(true)},
		"RunClosed, a detail":    {in: opt(ErrTypeRunClosed, runClosedMessage, temporal.ApplicationErrorOptions{NonRetryable: true, Category: benign, Details: []any{id}}), alert: true, want: Opaque(true)},
		"RunClosed, retried":     {in: opt(ErrTypeRunClosed, runClosedMessage, temporal.ApplicationErrorOptions{Category: benign}), alert: true, want: Opaque(false)},
		"Opaque, other text":     {in: opt(ErrTypeOpaque, text, temporal.ApplicationErrorOptions{}), alert: true, want: Opaque(false)},
		"Opaque, a cause":        {in: opt(ErrTypeOpaque, opaqueMessage, temporal.ApplicationErrorOptions{Cause: errors.New(text)}), alert: true, want: Opaque(false)},
		"Opaque, a detail":       {in: opt(ErrTypeOpaque, opaqueMessage, temporal.ApplicationErrorOptions{Details: []any{id}}), alert: true, want: Opaque(false)},
		"panic":                  {in: activityPanic{}, alert: true, want: Opaque(false)},
		"cancelled with details": {in: temporal.NewCanceledError(text), want: temporal.NewCanceledError()},
		"wrapped cancellation":   {in: fmt.Errorf("%s: %w", text, temporal.NewCanceledError(text)), want: temporal.NewCanceledError()},
		"provider error":         {in: errors.New(text)},
		"typed provider error":   {in: opt("provider", text, temporal.ApplicationErrorOptions{NonRetryable: true, Details: []any{text}})},
	} {
		alert, out := recordableAgent(tc.in)
		if alert != tc.alert {
			t.Errorf("%s: alert = %v, want %v", name, alert, tc.alert)
		}
		if shown := fmt.Sprintf("%v %+v %s %q", out, out, out, out); strings.Contains(shown, text) {
			t.Errorf("%s: shows the text: %s", name, shown)
		}
		if tc.want == nil {
			e, ok := out.(*AgentError)                                     //nolint:errorlint // the exact value
			if !ok || e.Original() != tc.in || errors.Unwrap(out) != nil { //nolint:errorlint // the same error, not one that wraps it
				t.Errorf("%s: %#v, want an AgentError around it", name, out)
			}
			continue
		}
		if out.Error() != tc.want.Error() {
			t.Errorf("%s: %v, want %v", name, out, tc.want)
		}
		if c, ok := errors.AsType[*temporal.CanceledError](out); ok && c.HasDetails() {
			t.Errorf("%s: details kept", name)
		}
	}
	if app, ok := errors.AsType[*temporal.ApplicationError](error(&AgentError{opt("provider", text, temporal.ApplicationErrorOptions{NonRetryable: true})})); !ok || !app.NonRetryable() {
		t.Error("the SDK can't see the flags of an AgentError")
	}
	if !errors.Is(&AgentError{fmt.Errorf("x: %w", context.DeadlineExceeded)}, context.DeadlineExceeded) {
		t.Error("errors.Is doesn't look inside an AgentError")
	}
}

// An ordinary provider outage isn't a tenancy alert (SP-0 F5), and without the
// claim-check failure converter its text is still not recorded.
func TestAgentProviderErrorRaisesNoAlert(t *testing.T) {
	h := newHarness(t, agentID(tenantA))
	h.env.RegisterActivityWithOptions(func(context.Context) error {
		return temporal.NewNonRetryableApplicationError("customer text", "provider", errors.New("customer text"))
	}, activity.RegisterOptions{Name: "act"})
	runAgent(t, h, func(ctx workflow.Context) error {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
		return workflow.ExecuteActivity(ctx, "act").Get(ctx, nil)
	})
	if err := h.env.GetWorkflowError(); err == nil || strings.Contains(err.Error(), "customer") {
		t.Errorf("workflow error %v", err)
	}
	h.wantNoAlerts()
}

// RunClosed passes the guard in every workflow: a stopped parent's activities
// return it too.
func TestRunClosedPassesEverywhere(t *testing.T) {
	if changed, out := recordable(RunClosed()); changed || !IsRunClosed(out) {
		t.Errorf("recordable(RunClosed()) = %v, %v", changed, out)
	}
	other := temporal.NewNonRetryableApplicationError("customer text", ErrTypeRunClosed, nil)
	if changed, out := recordable(other); !changed || strings.Contains(out.Error(), "customer") {
		t.Errorf("another text = %v, %v; want it withheld", changed, out)
	}
	if !IsRunClosed(temporal.NewApplicationErrorWithOptions("x", "googleadk.ModelError", temporal.ApplicationErrorOptions{Cause: RunClosed()})) {
		t.Error("IsRunClosed doesn't look at causes")
	}
	if IsRunClosed(nil) || IsRunClosed(errors.New("run closed")) {
		t.Error("IsRunClosed accepts any error")
	}
}

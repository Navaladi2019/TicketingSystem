package workerguard

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// AgentWorkflowType is the workflow type, and the kind in the workflow id, of
// an agent run (ADR-012-E4 E4-3). Its history holds references to the agent's
// texts (package internal/ai/claimcheck), so the guard checks it by rules of
// its own.
const AgentWorkflowType = "nava.agent"

const (
	// AgentPin names the versions of the agent host that a run starts on, and
	// must finish on: the add-on's and ADK's (docs/pins.md).
	AgentPin = "gadk1.0.0-adk2.8.0"
	// AgentTaskQueue is this pin's queue. temporal-server/authz knows it.
	AgentTaskQueue = "nava-agent-" + AgentPin
)

// AgentWakeSignal tells a waiting agent to read its rows again. Its body is an
// outbox.Delivery with the payload {}.
const AgentWakeSignal = outbox.AgentWakeKind

// The encodings of the two payloads only the claim-check converter writes.
const (
	// ClaimEncoding marks a reference to a text in agent_payload.
	ClaimEncoding = "json/nava-claim-check"
	// ClaimMarkEncoding marks the constant that an encode returns during a
	// replay (ADR-012-E6 E6-7 (a)). It must never reach a history.
	ClaimMarkEncoding = "json/nava-claim-check-mark"
)

// AgentInput is the start input of a nava.agent workflow. It is one of the
// three plain bodies in its history (E4-1).
type AgentInput struct {
	RunID uuid.UUID `json:"run_id"`
}

// AgentResult is the result of a nava.agent workflow, another plain body. The
// parent reads the outcome from agent_run.
type AgentResult struct {
	RunID uuid.UUID `json:"run_id"`
}

// AgentRun names one agent run: what its workflow id says.
type AgentRun struct {
	Tenant uuid.UUID
	ID     uuid.UUID
}

var errNoAgentRun = errors.New("workerguard: workflow id is not t:<tenant>:nava.agent:<agent_run.id>")

// AgentRunOf parses the workflow id of an agent run, which WorkflowID built.
// It is the only place that does.
func AgentRunOf(workflowID string) (AgentRun, error) {
	tenant, err := TenantOf(workflowID)
	if err != nil {
		return AgentRun{}, err
	}
	kind, id, err := startRef(workflowID)
	if err != nil || kind != AgentWorkflowType || id == uuid.Nil || WorkflowID(tenant, kind, id) != workflowID {
		return AgentRun{}, errNoAgentRun
	}
	return AgentRun{Tenant: tenant, ID: id}, nil
}

// IsAgentWorkflowID reports whether the kind in workflowID is nava.agent, also
// if AgentRunOf can't read the rest of the id.
func IsAgentWorkflowID(workflowID string) bool {
	rest, ok := strings.CutPrefix(workflowID, workflowIDPrefix)
	if !ok {
		return false
	}
	_, rest, _ = strings.Cut(rest, ":")
	kind, _, _ := strings.Cut(rest, ":")
	return kind == AgentWorkflowType
}

// Claim is a reference to one text of an agent run.
type Claim struct {
	Tenant uuid.UUID
	MAC    [32]byte
}

// claimBody is the JSON of a reference.
type claimBody struct {
	Tenant uuid.UUID `json:"tenant"`
	MAC    string    `json:"mac"`
}

// Payload is the reference as the history holds it.
func (c Claim) Payload() (*commonpb.Payload, error) {
	data, err := json.Marshal(claimBody{Tenant: c.Tenant, MAC: hex.EncodeToString(c.MAC[:])})
	if err != nil {
		return nil, err
	}
	return bare(ClaimEncoding, data), nil
}

var errNoClaim = errors.New("workerguard: payload is not a claim-check reference")

// ParseClaim reads a reference strictly: the claim encoding and no other
// metadata, and exactly the bytes that Payload writes.
func ParseClaim(p *commonpb.Payload) (Claim, error) {
	var (
		body claimBody
		c    Claim
	)
	if !bareAs(p, ClaimEncoding) || strictJSON(p.GetData(), &body) != nil || body.Tenant == uuid.Nil {
		return Claim{}, errNoClaim
	}
	mac, err := hex.DecodeString(body.MAC)
	if err != nil || len(mac) != len(c.MAC) || hex.EncodeToString(mac) != body.MAC {
		return Claim{}, errNoClaim
	}
	c.Tenant = body.Tenant
	copy(c.MAC[:], mac)
	return c, nil
}

// ClaimMark is the constant an encode returns during a replay.
func ClaimMark() *commonpb.Payload { return bare(ClaimMarkEncoding, nil) }

// IsClaimMark reports whether p is exactly ClaimMark.
func IsClaimMark(p *commonpb.Payload) bool {
	return bareAs(p, ClaimMarkEncoding) && len(p.GetData()) == 0
}

// IsEmptyPayload reports whether p holds no value, or null.
func IsEmptyPayload(p *commonpb.Payload) bool {
	return bareAs(p, converter.MetadataEncodingNil) && len(p.GetData()) == 0 ||
		bareAs(p, converter.MetadataEncodingJSON) && string(p.GetData()) == "null"
}

// bare is a payload with an encoding and data, and nothing else.
func bare(encoding string, data []byte) *commonpb.Payload {
	return &commonpb.Payload{Metadata: map[string][]byte{converter.MetadataEncoding: []byte(encoding)}, Data: data}
}

// bareAs reports whether p is such a payload. Text could hide in any other
// metadata.
func bareAs(p *commonpb.Payload, encoding string) bool {
	return p != nil && len(p.GetMetadata()) == 1 && payloadEncoding(p) == encoding && len(p.GetExternalPayloads()) == 0
}

// strictJSON decodes data into v and accepts only the bytes that v encodes to.
// So there is no unknown, repeated or differently spelled field, and nothing
// after the value.
func strictJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	again, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if !bytes.Equal(again, data) {
		return errors.New("workerguard: not the canonical encoding")
	}
	return nil
}

// ErrTypeRunClosed is the ApplicationError type that says "this agent run has
// ended" (ADR-024-E1 E1-6). Only RunClosed builds it.
const ErrTypeRunClosed = "nava.RunClosed"

// runClosedMessage is the one message the guard records with
// ErrTypeRunClosed.
const runClosedMessage = "run closed"

// RunClosed is the failure of an activity whose agent run has ended: one fixed
// text, not retried, no details and no cause. It is benign, so the SDK neither
// logs nor counts it as a failure.
func RunClosed() error {
	return temporal.NewApplicationErrorWithOptions(runClosedMessage, ErrTypeRunClosed, temporal.ApplicationErrorOptions{
		NonRetryable: true, Category: temporal.ApplicationErrorCategoryBenign,
	})
}

// IsRunClosed reports whether err is, or wraps, a RunClosed error.
func IsRunClosed(err error) bool { return hasType(err, ErrTypeRunClosed) }

// IsTenantGuard reports whether err is, or wraps, a denial of the guard.
func IsTenantGuard(err error) bool { return hasType(err, ErrTypeTenantGuard) }

// NotThisRun is the denial of an activity or workflow that names a run it
// doesn't belong to: another tenant's, or none.
func NotThisRun() error { return guardError("agent_run", outcomeMismatch) }

// NoRow is the failure of an activity whose run has no row. It isn't retried.
func NoRow() error {
	return temporal.NewNonRetryableApplicationError("workflow_ref: no such agent run", ErrTypeWorkflowRef, nil)
}

// IsNoRow reports whether err is, or wraps, a NoRow error.
func IsNoRow(err error) bool { return hasType(err, ErrTypeWorkflowRef) }

func hasType(err error, typ string) bool {
	var app *temporal.ApplicationError
	for errors.As(err, &app) {
		if app.Type() == typ {
			return true
		}
		err = app.Unwrap()
	}
	return false
}

// isClaimEncoding reports whether p has one of the converter's encodings.
func isClaimEncoding(p *commonpb.Payload) bool {
	switch payloadEncoding(p) {
	case ClaimEncoding, ClaimMarkEncoding:
		return true
	}
	return false
}

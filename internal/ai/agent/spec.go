package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// ProposePrefix starts the name of every tool that proposes an action, and of
// no other tool.
const ProposePrefix = "propose_"

// Spec is agent_version.spec: what a published agent is.
type Spec struct {
	// ModelRole is the job whose model the agent uses.
	ModelRole string
	Prompt    string
	// Tools are the agent's reading tools. A propose_<action> tool comes from
	// the step's actions and is never listed here.
	Tools []string
	// OutputSchema is the JSON Schema of the final answer, nil for free text.
	OutputSchema json.RawMessage
	// MaxProposals is how many actions a run may propose, 1 to 10.
	MaxProposals int
}

// maxProposals is the highest Spec.MaxProposals (ADR-012-A3 P4).
const maxProposals = 10

// errSpec never quotes the spec, which is the customer's text.
var errSpec = errors.New("agent: not a valid agent spec")

// ParseSpec reads a spec strictly: an unknown key or a wrong value is an error.
func ParseSpec(raw []byte) (Spec, error) {
	var in struct {
		ModelRole    string          `json:"model_role"`
		Prompt       string          `json:"prompt"`
		Tools        *[]string       `json:"tools"`
		OutputSchema json.RawMessage `json:"output_schema"`
		MaxProposals *int            `json:"max_proposals"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil {
		return Spec{}, errSpec
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return Spec{}, errSpec
	}
	s := Spec{ModelRole: in.ModelRole, Prompt: in.Prompt, OutputSchema: in.OutputSchema, MaxProposals: 1}
	if in.MaxProposals != nil {
		s.MaxProposals = *in.MaxProposals
	}
	if in.Tools == nil || s.ModelRole == "" || strings.TrimSpace(s.Prompt) == "" || s.MaxProposals < 1 || s.MaxProposals > maxProposals {
		return Spec{}, errSpec
	}
	s.Tools = *in.Tools
	for i, t := range s.Tools {
		if t == "" || strings.HasPrefix(t, ProposePrefix) || slices.Contains(s.Tools[:i], t) {
			return Spec{}, errSpec
		}
	}
	if s.OutputSchema != nil && (model.ObjectOrNil(s.OutputSchema) == nil || model.CheckSchema(s.OutputSchema) != nil) {
		return Spec{}, errSpec
	}
	return s, nil
}

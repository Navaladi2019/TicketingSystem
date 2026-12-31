package def

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// The AI step types (ADR-012 D1). They have the same members and ways out.
// Publish refuses all four until each has a design (ADR-012-A3 P13).
const (
	TypeAIClassify StepType = "ai_classify"
	TypeAIDecide   StepType = "ai_decide"
	TypeAIDraft    StepType = "ai_draft"
	TypeAgent      StepType = "agent"
)

// AI reports whether t is an AI step type.
func (t StepType) AI() bool {
	switch t {
	case TypeAIClassify, TypeAIDecide, TypeAIDraft, TypeAgent:
		return true
	case TypeCondition, TypeBranch, TypeTimer, TypeWaitSignal, TypeUpdateRecord, TypeEnd:
	}
	return false
}

// AgentRef names a published agent version (agent_version). Parse does not
// check that it exists.
type AgentRef struct {
	Key     string `json:"key"`
	Version Whole  `json:"version"`
}

// Autonomy is what an AI step may do without a person.
type Autonomy string

// The autonomies, the most careful first.
const (
	AutonomySuggest Autonomy = "suggest"
	AutonomyApply   Autonomy = "apply"
	AutonomyAct     Autonomy = "act"
)

// Budget is an AI step's budget as written. Step.Limits is what applies.
type Budget struct {
	MaxTurns        *Whole `json:"max_turns,omitempty"`
	MaxToolCalls    *Whole `json:"max_tool_calls,omitempty"`
	MaxInputTokens  *Whole `json:"max_input_tokens,omitempty"`  // for each turn
	MaxOutputTokens *Whole `json:"max_output_tokens,omitempty"` // for each turn
	MaxCost         *Whole `json:"max_cost,omitempty"`
}

// The highest limits of an AI step (RFC-030 D34), also in schema.json. A limit
// the step does not set has this value.
const (
	MaxTurns        = 50
	MaxToolCalls    = 100
	MaxInputTokens  = model.MaxInputTokens
	MaxOutputTokens = model.MaxOutputTokens
)

// Limits is what an AI step may use.
type Limits struct {
	Turns, ToolCalls int
	// InputTokens and OutputTokens are for each turn.
	InputTokens, OutputTokens int
	// Cost is in the millionths that agent_turn.cost_micros has; nil is no
	// limit.
	Cost *int64
}

// ApplyActions lists the actions an AI step may propose (ADR-019 D13).
type ApplyActions struct {
	Actions []string `json:"actions"`
}

// AutonomyOrDefault is the step's autonomy, AutonomySuggest if it has none.
func (s *Step) AutonomyOrDefault() Autonomy {
	if s.Autonomy == "" {
		return AutonomySuggest
	}
	return s.Autonomy
}

// Limits is the step's budget with the highest value for each limit it lacks.
func (s *Step) Limits() Limits {
	var b Budget
	if s.Budget != nil {
		b = *s.Budget
	}
	or := func(v *Whole, highest int) int {
		if v == nil {
			return highest
		}
		return int(*v)
	}
	l := Limits{Turns: or(b.MaxTurns, MaxTurns), ToolCalls: or(b.MaxToolCalls, MaxToolCalls),
		InputTokens: or(b.MaxInputTokens, MaxInputTokens), OutputTokens: or(b.MaxOutputTokens, MaxOutputTokens)}
	if b.MaxCost != nil {
		cost := int64(*b.MaxCost)
		l.Cost = &cost
	}
	return l
}

// ApprovalSeconds is how long a suggestion of the AI step waits for a person:
// approval_timeout, or 30 days without one (ADR-012-E5 E5-1).
func (s *Step) ApprovalSeconds() int32 {
	if s.ApprovalTimeout == "" {
		return MaxWaitSeconds
	}
	return s.approvalSeconds
}

// Whole is a whole number. JSON Schema calls 3.0 and 5e1 integers too, which
// encoding/json does not decode into an int.
type Whole int64

// UnmarshalJSON reads any spelling of a whole number.
func (w *Whole) UnmarshalJSON(b []byte) error {
	if !isShort(string(b)) {
		return errNotWhole
	}
	r, ok := new(big.Rat).SetString(string(b))
	if !ok || !r.IsInt() || !r.Num().IsInt64() {
		return errNotWhole
	}
	*w = Whole(r.Num().Int64())
	return nil
}

var errNotWhole = errors.New("workflow definition: not a whole number")

// isShort reports whether the number is short enough to compare exactly:
// at most 40 characters and an exponent of at most two digits. No number an AI
// step may have needs more.
func isShort(num string) bool {
	if len(num) > 40 {
		return false
	}
	i := strings.IndexAny(num, "eE")
	if i < 0 {
		return true
	}
	exp, err := strconv.Atoi(num[i+1:])
	return err == nil && exp > -100 && exp < 100
}

// refuseHugeNumbers replaces each number of an AI step that the schema compares
// with a limit, but that is not short, by a value of the wrong type. The
// schema then refuses it at its place. The schema library itself panics on an
// exponent over a million.
func refuseHugeNumbers(step map[string]any) {
	refuse := func(in map[string]any, name string) {
		if n, ok := in[name].(json.Number); ok && !isShort(n.String()) {
			in[name] = false
		}
	}
	refuse(step, "threshold")
	if agent, ok := step["agent"].(map[string]any); ok {
		refuse(agent, "version")
	}
	if budget, ok := step["budget"].(map[string]any); ok {
		for name := range budget {
			refuse(budget, name)
		}
	}
}

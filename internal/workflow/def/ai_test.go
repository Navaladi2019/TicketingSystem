package def_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// aiTypes are the step types of ADR-012 D1. All four have the same members.
//
//nolint:gochecknoglobals // read only
var aiTypes = []def.StepType{def.TypeAIClassify, def.TypeAIDecide, def.TypeAIDraft, def.TypeAgent}

// aiStep is a step of type typ with only what is required, as "one".
func aiStep(typ def.StepType) map[string]any {
	return map[string]any{
		"key": "one", "type": string(typ),
		"agent": map[string]any{"key": "triage", "version": 1},
		"apply": map[string]any{"actions": []any{"triage"}},
		"next":  "two", "on_rejected": "two", "on_timeout": "three", "on_error": "three",
	}
}

const aiEnds = `{"key":"two","type":"end"},{"key":"three","type":"end"}`

// parseAI parses the step with raw put in place of the member name.
func parseAI(t *testing.T, step map[string]any, name, raw string) (*def.Definition, error) {
	t.Helper()
	step = maps.Clone(step)
	if name != "" {
		step[name] = json.RawMessage(raw)
	}
	b, err := json.Marshal(step)
	if err != nil {
		t.Fatal(err)
	}
	return parseSteps(t, string(b)+","+aiEnds)
}

func wantRule(t *testing.T, err error, path, rule string) {
	t.Helper()
	wantInvalidAt(t, err, path)
	if inv, ok := errors.AsType[*def.ErrInvalidDefinition](err); ok && inv.Rule(path) != rule {
		t.Errorf("%s: rule %q, want %q", path, inv.Rule(path), rule)
	}
}

func TestAIStep(t *testing.T) {
	for _, typ := range aiTypes {
		if !typ.AI() {
			t.Errorf("%s is no AI step", typ)
		}
		d, err := parseAI(t, aiStep(typ), "", "")
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		s, _ := d.Step("one")
		if want := []def.Edge{{Field: "/next", To: "two"}, {Field: "/on_rejected", To: "two"}, {Field: "/on_timeout", To: "three"}, {Field: "/on_error", To: "three"}}; !reflect.DeepEqual(s.Edges(), want) {
			t.Errorf("%s: edges %v, want %v", typ, s.Edges(), want)
		}
		if *s.Agent != (def.AgentRef{Key: "triage", Version: 1}) || !reflect.DeepEqual(s.Apply.Actions, []string{"triage"}) || s.Threshold != nil {
			t.Errorf("%s: agent %v, apply %v, threshold %v", typ, s.Agent, s.Apply, s.Threshold)
		}
		// What is missing has the safest autonomy and the widest limits.
		if s.AutonomyOrDefault() != def.AutonomySuggest || s.WaitSeconds() != 0 || s.ApprovalSeconds() != def.MaxWaitSeconds {
			t.Errorf("%s: autonomy %q, wait %d, approval %d", typ, s.AutonomyOrDefault(), s.WaitSeconds(), s.ApprovalSeconds())
		}
		if got, want := s.Limits(), (def.Limits{Turns: 50, ToolCalls: 100, InputTokens: 32000, OutputTokens: 4000}); got != want {
			t.Errorf("%s: limits %+v, want %+v", typ, got, want)
		}
	}
	for _, typ := range []def.StepType{def.TypeCondition, def.TypeBranch, def.TypeTimer, def.TypeWaitSignal, def.TypeUpdateRecord, def.TypeEnd} {
		if typ.AI() {
			t.Errorf("%s is an AI step", typ)
		}
	}
}

func TestAIStepWithEverything(t *testing.T) {
	step := aiStep(def.TypeAgent)
	maps.Copy(step, map[string]any{"autonomy": "act", "threshold": 0.75, "approval_timeout": "P5D",
		// 5e1 and 3.0 are whole numbers in JSON Schema.
		"budget": json.RawMessage(`{"max_turns":5e1,"max_tool_calls":3.0,"max_input_tokens":1000,"max_output_tokens":200,"max_cost":0}`)})
	d, err := parseAI(t, step, "", "")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := d.Step("one")
	cost := int64(0)
	if got, want := s.Limits(), (def.Limits{Turns: 50, ToolCalls: 3, InputTokens: 1000, OutputTokens: 200, Cost: &cost}); !reflect.DeepEqual(got, want) {
		t.Errorf("limits %+v, want %+v", got, want)
	}
	if s.AutonomyOrDefault() != def.AutonomyAct || *s.Threshold != 0.75 || s.ApprovalSeconds() != 5*24*60*60 || s.WaitSeconds() != 0 {
		t.Errorf("autonomy %q, threshold %v, approval %d, wait %d", s.AutonomyOrDefault(), *s.Threshold, s.ApprovalSeconds(), s.WaitSeconds())
	}
}

// ADR-012-A3 CI-1, the shape: each of the four paths is required and named,
// and no other path exists.
func TestADR012A3CI1FourPaths(t *testing.T) {
	for _, typ := range aiTypes {
		for _, path := range []string{"next", "on_rejected", "on_timeout", "on_error"} {
			step := aiStep(typ)
			delete(step, path)
			_, err := parseAI(t, step, "", "")
			wantRule(t, err, "/steps/0/"+path, def.RuleRequired)
			_, err = parseAI(t, aiStep(typ), path, `"ghost"`)
			inv, ok := errors.AsType[*def.ErrInvalidDefinition](err)
			if !ok || inv.Rule("/steps/0/"+path) != def.RuleMissingTarget {
				t.Errorf("%s: %s to a step that does not exist: %v", typ, path, err)
			}
			_, err = parseAI(t, aiStep(typ), path, `"one"`)
			inv, ok = errors.AsType[*def.ErrInvalidDefinition](err)
			if !ok || inv.Rule("/steps/0/"+path) != def.RuleLoop {
				t.Errorf("%s: %s back to the step: %v", typ, path, err)
			}
		}
		for _, name := range []string{"on_suggested", "on_needs_input"} {
			_, err := parseAI(t, aiStep(typ), name, `"two"`)
			wantRule(t, err, "/steps/0/"+name, "invalid")
		}
	}
}

// Every limit, on both sides.
func TestAIStepLimits(t *testing.T) {
	names := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(`"a%d"`, i))
		}
		return `{"actions":[` + strings.Join(out, ",") + `]}`
	}
	for _, tc := range []struct{ name, good, bad, at, rule string }{
		{"agent", `{"key":"a","version":2147483647}`, `{"key":"a","version":2147483648}`, "/agent/version", ""},
		{"agent", `{"key":"a","version":1}`, `{"key":"a","version":0}`, "/agent/version", ""},
		{"agent", `{"key":"a","version":2.0}`, `{"key":"a","version":1.5}`, "/agent/version", ""},
		{"agent", `{"key":"a.b-c_1","version":1}`, `{"key":"A","version":1}`, "/agent/key", ""},
		{"agent", `{"key":"a` + strings.Repeat("b", 127) + `","version":1}`, `{"key":"a` + strings.Repeat("b", 128) + `","version":1}`, "/agent/key", ""},
		{"agent", `{"key":"a","version":1}`, `{"key":"a"}`, "/agent/version", def.RuleRequired},
		{"agent", `{"key":"a","version":1}`, `{"version":1}`, "/agent/key", def.RuleRequired},
		{"agent", `{"key":"a","version":1}`, `{"key":"a","version":1,"x":1}`, "/agent/x", ""},
		{"autonomy", `"suggest"`, `"ask"`, "/autonomy", ""},
		{"autonomy", `"apply"`, `null`, "/autonomy", ""},
		{"autonomy", `"act"`, `""`, "/autonomy", ""},
		{"threshold", `0`, `-0.01`, "/threshold", ""},
		{"threshold", `1`, `1.01`, "/threshold", ""},
		{"threshold", `0.5`, `"0.5"`, "/threshold", ""},
		{"budget", `{}`, `[]`, "/budget", ""},
		{"budget", `{"max_turns":1}`, `{"max_turns":0}`, "/budget/max_turns", ""},
		{"budget", `{"max_turns":50}`, `{"max_turns":51}`, "/budget/max_turns", ""},
		{"budget", `{"max_tool_calls":0}`, `{"max_tool_calls":-1}`, "/budget/max_tool_calls", ""},
		{"budget", `{"max_tool_calls":100}`, `{"max_tool_calls":101}`, "/budget/max_tool_calls", ""},
		{"budget", `{"max_input_tokens":1}`, `{"max_input_tokens":0}`, "/budget/max_input_tokens", ""},
		{"budget", `{"max_input_tokens":32000}`, `{"max_input_tokens":32001}`, "/budget/max_input_tokens", ""},
		{"budget", `{"max_output_tokens":1}`, `{"max_output_tokens":0}`, "/budget/max_output_tokens", ""},
		{"budget", `{"max_output_tokens":4000}`, `{"max_output_tokens":4001}`, "/budget/max_output_tokens", ""},
		{"budget", `{"max_cost":0}`, `{"max_cost":-1}`, "/budget/max_cost", ""},
		{"budget", `{"max_cost":9007199254740991}`, `{"max_cost":9007199254740992}`, "/budget/max_cost", ""},
		{"budget", `{"max_cost":1}`, `{"max_cost":0.5}`, "/budget/max_cost", ""},
		{"budget", `{}`, `{"max_days":1}`, "/budget/max_days", ""},
		{"apply", names(1), names(0), "/apply/actions", ""},
		{"apply", names(20), names(21), "/apply/actions", ""},
		{"apply", names(2), `{"actions":["a","a"]}`, "/apply/actions", ""},
		{"apply", `{"actions":["a` + strings.Repeat("b", 47) + `"]}`, `{"actions":["a` + strings.Repeat("b", 48) + `"]}`, "/apply/actions/0", ""},
		{"apply", names(1), `{"actions":["Close"]}`, "/apply/actions/0", ""},
		{"apply", names(1), `{}`, "/apply/actions", def.RuleRequired},
		{"apply", names(1), `{"actions":["a"],"fields":["state"]}`, "/apply/fields", ""}, // ADR-019 D13
		{"approval_timeout", `"PT1S"`, `"PT0S"`, "/approval_timeout", def.RuleDurationOutOfRange},
		{"approval_timeout", `"P30D"`, `"P30DT1S"`, "/approval_timeout", def.RuleDurationOutOfRange},
		{"approval_timeout", `"P1D"`, `"soon"`, "/approval_timeout", ""},
		{"approval_timeout", `"P1D"`, `"P1DT"`, "/approval_timeout", ""},
		{"approval_timeout", `"P1D"`, `""`, "/approval_timeout", ""},
	} {
		t.Run(tc.name+" "+tc.bad[:min(len(tc.bad), 40)], func(t *testing.T) {
			for _, typ := range aiTypes {
				if _, err := parseAI(t, aiStep(typ), tc.name, tc.good); err != nil {
					t.Errorf("%s refuses %s: %v", typ, tc.good, err)
				}
				_, err := parseAI(t, aiStep(typ), tc.name, tc.bad)
				rule := tc.rule
				if rule == "" {
					rule = "invalid"
				}
				wantRule(t, err, "/steps/0"+tc.at, rule)
			}
		})
	}
	for _, name := range []string{"agent", "apply"} {
		step := aiStep(def.TypeAgent)
		delete(step, name)
		_, err := parseAI(t, step, "", "")
		wantRule(t, err, "/steps/0/"+name, def.RuleRequired)
	}
	_, err := parseAI(t, aiStep(def.TypeAgent), "set", `{"a":1}`)
	wantRule(t, err, "/steps/0/set", "invalid")
}

// The schema library panics when it compares a number with an exponent over a
// million, and is slow well below that. Check runs in the API process.
func TestAIStepWithAHugeExponent(t *testing.T) {
	for _, num := range []string{"1e9999999", "1e-9999999", "-1e9999999", "0e9999999", "1e999999", "1e-999999", "1E+99999999999999999999"} {
		for name, tc := range map[string]struct{ raw, at string }{
			"threshold": {num, "/threshold"},
			"agent":     {`{"key":"a","version":` + num + `}`, "/agent/version"},
			"budget":    {`{"max_turns":` + num + `}`, "/budget/max_turns"},
		} {
			start := time.Now()
			_, err := parseAI(t, aiStep(def.TypeAgent), name, tc.raw)
			wantRule(t, err, "/steps/0"+tc.at, "invalid")
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("%s %s took %s", name, num, took)
			}
		}
	}
}

// ADR-012-A3 P15: a condition may ask whether an AI step ran an action.
func TestConditionOnApplied(t *testing.T) {
	ai, err := json.Marshal(aiStep(def.TypeAgent))
	if err != nil {
		t.Fatal(err)
	}
	const wait = `{"key":"wait","type":"timer","duration":"PT1S","next":"end"}`
	parse := func(t *testing.T, members string) (*def.Definition, error) {
		t.Helper()
		return parseSteps(t, string(ai)+`,{"key":"two","type":"end"},{"key":"three","type":"condition",`+members+`,"then":"wait","else":"end"},`+wait+`,{"key":"end","type":"end"}`)
	}
	d, err := parse(t, `"applied":"one"`)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := d.Step("three"); s.Applied != "one" || len(s.Edges()) != 2 {
		t.Errorf("applied %q, edges %v", s.Applied, s.Edges())
	}
	for _, tc := range []struct{ members, at, rule string }{
		{`"applied":"ghost"`, "/applied", def.RuleMissingTarget},
		{`"applied":"wait"`, "/applied", "invalid"}, // a step, but no AI step
		{`"applied":"three"`, "/applied", "invalid"},
		{`"applied":"One"`, "/applied", "invalid"},
		{`"applied":null`, "/applied", "invalid"},
		{`"applied":"one","field":"/a"`, "/field", "invalid"},
		{`"applied":"one","op":"eq"`, "/op", "invalid"},
		{`"applied":"one","value":1`, "/value", "invalid"},
		{`"applied":"one","who":"assignee"`, "/who", "invalid"},
		{`"applied":"one","policy":{"entity_type":"incident","name":"p"}`, "/policy", "invalid"},
	} {
		_, err := parse(t, tc.members)
		wantRule(t, err, "/steps/2"+tc.at, tc.rule)
	}
	// An AI step of the wrong shape is still the step the condition names.
	bad := aiStep(def.TypeAgent)
	delete(bad, "agent")
	b, _ := json.Marshal(bad)
	_, err = parseSteps(t, string(b)+`,{"key":"two","type":"end"},{"key":"three","type":"condition","applied":"one","then":"two","else":"two"}`)
	wantInvalidAt(t, err, "/steps/0/agent")
}

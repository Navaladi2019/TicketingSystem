package def

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

func problemsOf(t *testing.T, d map[string]any) []condition.Problem {
	t.Helper()
	_, err := Parse(encode(t, d))
	inv, ok := errors.AsType[*ErrInvalidDefinition](err)
	if !ok {
		t.Fatalf("Parse error = %v, want *ErrInvalidDefinition", err)
	}
	out := make([]condition.Problem, len(inv.Paths))
	for i, p := range inv.Paths {
		out[i] = condition.Problem{Pointer: p, Rule: inv.Rule(p)}
	}
	return out
}

// ADR-024 D1 (TICK-1883): each kind of problem has its own code, and one
// problem does not hide another that could be found already.
func TestProblemCodes(t *testing.T) {
	type p = condition.Problem
	for _, tc := range []struct {
		name   string
		mutate func(d map[string]any)
		want   []p
	}{
		{"loop", func(d map[string]any) { step(d, 4)["next"] = "wait" }, []p{{Pointer: "/steps/4/next", Rule: RuleLoop}}},
		{"two loops are two problems", func(d map[string]any) {
			step(d, 1)["else"] = "wait"
			step(d, 4)["next"] = "route"
		}, []p{{Pointer: "/steps/1/else", Rule: RuleLoop}, {Pointer: "/steps/4/next", Rule: RuleLoop}}},
		{"unreachable", func(d map[string]any) { d["start"] = "check" }, []p{{Pointer: "/steps/0", Rule: RuleUnreachable}}},
		{"missing target", func(d map[string]any) { step(d, 1)["else"] = "nowhere" }, []p{{Pointer: "/steps/1/else", Rule: RuleMissingTarget}}},
		{"start names no step", func(d map[string]any) { d["start"] = "nowhere" }, []p{{Pointer: "/start", Rule: RuleMissingTarget}}},
		{"zero seconds", func(d map[string]any) { step(d, 0)["duration"] = "PT0S" }, []p{{Pointer: "/steps/0/duration", Rule: RuleDurationOutOfRange}}},
		{"a wait over 30 days", func(d map[string]any) { step(d, 3)["timeout"] = "P31D" }, []p{{Pointer: "/steps/3/timeout", Rule: RuleDurationOutOfRange}}},
		{"a duration without a number", func(d map[string]any) { step(d, 0)["duration"] = "P" }, []p{{Pointer: "/steps/0/duration", Rule: condition.RuleInvalid}}},
		{"a duration with an empty time part", func(d map[string]any) { step(d, 0)["duration"] = "P1DT" }, []p{{Pointer: "/steps/0/duration", Rule: condition.RuleInvalid}}},
		{"required", func(d map[string]any) { delete(step(d, 0), "duration") }, []p{{Pointer: "/steps/0/duration", Rule: RuleRequired}}},
		{"required at the top", func(d map[string]any) { delete(d, "start") }, []p{{Pointer: "/start", Rule: RuleRequired}}},
		{"required in the trigger", func(d map[string]any) {
			d["trigger"] = map[string]any{"on": "date.due", "entity": "ticket", "field": "due"}
		},
			[]p{{Pointer: "/trigger/offset", Rule: RuleRequired}}},
		{"invalid for the rest", func(d map[string]any) { step(d, 1)["op"] = "gt" }, []p{{Pointer: "/steps/1/op", Rule: condition.RuleInvalid}}},

		{"unreachable, zero seconds and missing target together", func(d map[string]any) {
			step(d, 0)["duration"] = "PT0S"
			step(d, 1)["else"] = "nowhere"
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "end"})
		}, []p{{Pointer: "/steps/0/duration", Rule: RuleDurationOutOfRange}, {Pointer: "/steps/1/else", Rule: RuleMissingTarget}, {Pointer: "/steps/6", Rule: RuleUnreachable}}},
		{"a duplicate key does not stop the duration checks", func(d map[string]any) {
			step(d, 0)["duration"] = "PT0S"
			step(d, 4)["key"] = "route"
		}, []p{{Pointer: "/steps/0/duration", Rule: RuleDurationOutOfRange}, {Pointer: "/steps/4/key", Rule: RuleDuplicateKey}}},
		{"a missing target does not stop the loop check", func(d map[string]any) {
			step(d, 1)["else"] = "nowhere"
			step(d, 4)["next"] = "check"
		}, []p{{Pointer: "/steps/1/else", Rule: RuleMissingTarget}, {Pointer: "/steps/4/next", Rule: RuleLoop}}},
		{"a step of the wrong shape does not stop the checks of the others", func(d map[string]any) {
			step(d, 0)["duration"] = "PT0S"
			step(d, 1)["else"] = "nowhere"
			delete(step(d, 2), "default")
		}, []p{{Pointer: "/steps/0/duration", Rule: RuleDurationOutOfRange}, {Pointer: "/steps/1/else", Rule: RuleMissingTarget}, {Pointer: "/steps/2/default", Rule: RuleRequired}}},
		{"nor of the trigger", func(d map[string]any) {
			delete(step(d, 2), "default")
			d["trigger"] = map[string]any{"on": "date.due", "entity": "ticket", "field": "due", "offset": "P9999D"}
		}, []p{{Pointer: "/steps/2/default", Rule: RuleRequired}, {Pointer: "/trigger/offset", Rule: condition.RuleInvalid}}},

		{"a mistake in the trigger does not hide an unreachable step", func(d map[string]any) {
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "end"})
			d["trigger"] = map[string]any{"on": "record.created"}
		}, []p{{Pointer: "/steps/6", Rule: RuleUnreachable}, {Pointer: "/trigger/entity", Rule: RuleRequired}}},
		{"nor does one in format", func(d map[string]any) {
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "end"})
			d["format"] = "nava.workflow/v0"
		}, []p{{Pointer: "/format", Rule: condition.RuleInvalid}, {Pointer: "/steps/6", Rule: RuleUnreachable}}},
		{"nor does a step of the wrong shape whose edges are known", func(d map[string]any) {
			delete(step(d, 0), "duration")
			step(d, 2)["cases"].([]any)[0].(map[string]any)["op"] = "gt"
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "timer", "next": "done"})
		}, []p{{Pointer: "/steps/0/duration", Rule: RuleRequired}, {Pointer: "/steps/2/cases/0/op", Rule: condition.RuleInvalid},
			{Pointer: "/steps/6", Rule: RuleUnreachable}, {Pointer: "/steps/6/duration", Rule: RuleRequired}}},
		{"the edges of a step of the wrong shape are checked", func(d map[string]any) {
			delete(step(d, 0), "duration")
			step(d, 0)["next"] = "nowhere"
			delete(step(d, 3), "timeout")
			step(d, 3)["next"] = "check"
		}, []p{{Pointer: "/steps/0/duration", Rule: RuleRequired}, {Pointer: "/steps/0/next", Rule: RuleMissingTarget},
			{Pointer: "/steps/1", Rule: RuleUnreachable}, {Pointer: "/steps/2", Rule: RuleUnreachable}, {Pointer: "/steps/3", Rule: RuleUnreachable},
			{Pointer: "/steps/3/next", Rule: RuleLoop}, {Pointer: "/steps/3/timeout", Rule: RuleRequired},
			{Pointer: "/steps/4", Rule: RuleUnreachable}, {Pointer: "/steps/5", Rule: RuleUnreachable}}},
		{"an unknown edge may lead to any step", func(d map[string]any) {
			step(d, 1)["else"] = 7
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "end"})
		}, []p{{Pointer: "/steps/1/else", Rule: condition.RuleInvalid}}},
		{"and so may a step of an unknown type", func(d map[string]any) {
			step(d, 0)["type"] = "nap"
			d["steps"] = append(d["steps"].([]any), map[string]any{"key": "orphan", "type": "end"})
		}, []p{{Pointer: "/steps/0/type", Rule: condition.RuleInvalid}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := base()
			tc.mutate(d)
			if got := problemsOf(t, d); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("problems\n%v\nwant\n%v", got, tc.want)
			}
		})
	}
}

// Check returns what has the right shape beside the problems, so a caller can
// go on with its own checks.
func TestCheckReturnsThePartsWithTheRightShape(t *testing.T) {
	d := base()
	delete(step(d, 0), "duration")
	step(d, 5)["key"] = "Done"
	got, problems, err := Check(encode(t, d))
	if err != nil || len(problems) != 2 {
		t.Fatalf("problems %v, %v; want two", problems, err)
	}
	var keys []string
	for _, s := range got.Steps {
		keys = append(keys, s.Key)
	}
	if want := []string{"check", "route", "approve", "apply"}; !reflect.DeepEqual(keys, want) || got.Trigger.Entity != "ticket" {
		t.Errorf("steps %v of %q, want %v of ticket", keys, got.Trigger.Entity, want)
	}

	d = base()
	d["trigger"] = map[string]any{"on": 7, "entity": "ticket", "when": map[string]any{"cmp": 1}}
	got, problems, err = Check(encode(t, d))
	if err != nil || got.Trigger.Entity != "ticket" || got.Trigger.On != "" || len(got.Steps) != 6 {
		t.Errorf("trigger %+v, %d steps, %v", got.Trigger, len(got.Steps), err)
	}
	if want := []condition.Problem{{Pointer: "/trigger/on", Rule: "invalid"}, {Pointer: "/trigger/when/cmp", Rule: "invalid"}}; !reflect.DeepEqual(problems, want) {
		t.Errorf("problems %v, want %v", problems, want)
	}

	for _, raw := range []string{`[]`, `null`, `{"format":`, `{}`, `{"steps":7,"trigger":[]}`, `{"steps":[7,null,{"key":7}]}`} {
		got, problems, err := Check([]byte(raw))
		if err != nil || got == nil || len(got.Steps) != 0 || len(problems) == 0 {
			t.Errorf("%s: %+v, %v, %v; want no step and a problem", raw, got, problems, err)
		}
	}
}

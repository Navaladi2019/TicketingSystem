package workerguard

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// applyResult has the shape of interp.ApplyResult, which this package cannot
// import; interp's own tests run the real one behind the guard.
type applyResult struct {
	Next uuid.UUID `json:"next"`
	Exit uuid.UUID `json:"exit"`
}

// What ApplyStep returns (ADR-024 D14): two UUIDs, or nothing for the
// instruction update_record. No text gets through.
func TestApplyResultGuard(t *testing.T) {
	good := applyResult{Next: uuid.New(), Exit: ExitID(ExitOnRejected)}
	if !resultOK(good, false) || !resultOK(&good, false) {
		t.Error("{next, exit} was refused")
	}
	if !resultOK((*applyResult)(nil), false) {
		t.Error("the nil result of an update_record step was refused")
	}
	for name, v := range map[string]any{
		"a text for exit": map[string]string{"next": uuid.NewString(), "exit": "on_rejected"},
		"a text for next": map[string]string{"next": recordData, "exit": uuid.NewString()},
		"an extra text":   map[string]string{"next": uuid.NewString(), "exit": uuid.NewString(), "why": recordData},
		"a bare text":     recordData,
	} {
		if resultOK(v, false) {
			t.Errorf("%s: accepted as an activity result", name)
		}
	}
}

// An apply directive carries its step and nothing else, not even a text under
// a key the guard does not know.
func TestApplyDirectiveBytes(t *testing.T) {
	step := uuid.NewString()
	if !directiveOK(json.RawMessage(`{"step":"` + step + `","kind":"apply","wait_seconds":0}`)) {
		t.Error("apply with its step alone was refused")
	}
	for _, extra := range []string{`"note":"text"`, `"next":"text"`, `"next":null`, `"wait_seconds":0`} {
		if directiveOK(json.RawMessage(`{"step":"` + step + `","kind":"apply","wait_seconds":0,` + extra + `}`)) {
			t.Errorf("apply with %s was accepted", extra)
		}
	}
}

func TestDirectiveKindsAreTheRulesOfTheGuard(t *testing.T) {
	got := DirectiveKinds()
	if len(got) != len(directiveRules) || !slices.IsSorted(got) {
		t.Errorf("DirectiveKinds() = %v, want the %d kinds of directiveRules, sorted", got, len(directiveRules))
	}
	for _, k := range got {
		if _, ok := directiveRules[k]; !ok {
			t.Errorf("DirectiveKinds() has %q, which the guard refuses", k)
		}
	}
}

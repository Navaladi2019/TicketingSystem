package workflowruns

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ADR-024 D8: the failure code of a hidden step is hidden. deep is hidden,
// because secret (reads /b) also leads to it; a walk from gate can fail there.
func TestAFailureThatCanBeOfAHiddenStepHasNoCode(t *testing.T) {
	v := versionOf(t, "gate", `
{"key":"gate","type":"condition","field":"/a","op":"eq","value":1,"then":"deep","else":"pause"},
{"key":"pause","type":"timer","duration":"PT1H","next":"secret"},
{"key":"secret","type":"condition","field":"/b","op":"eq","value":1,"then":"deep","else":"z"},
{"key":"deep","type":"update_record","set":{"c":1},"next":"z"},
{"key":"z","type":"end"}`)
	id := func(k string) *uuid.UUID { return ptr(v.StepIDs[k]) }
	vis := visible(v, Run{closedAt: ptr(at(9)), outcome: ptr(failed), failedStep: id("gate"), failureCode: ptr("directive_invalid")}, "b")
	if !vis.seen.StepHidden("deep") || vis.seen.HiddenChoice("deep") {
		t.Fatal("control: deep must be a hidden step and no hidden choice")
	}
	if p := page(vis); p.Failure != nil {
		t.Errorf("the code of a failure that can be of the hidden step is shown: %s", say(p))
	}
}

// ADR-012-A3 D8-b: a run that failed in the walk of a hidden choice and one that
// failed after it look the same, whoever closed the run. A run that fails while
// it decides a condition has no log row for it.
func TestAFailureInTheWalkOfAHiddenChoiceLooksLikeOneAfterIt(t *testing.T) {
	v := versionOf(t, "pause", `
{"key":"pause","type":"timer","duration":"PT1H","next":"secret"},
{"key":"secret","type":"condition","field":"/b","op":"eq","value":1,"then":"save","else":"z"},
{"key":"save","type":"update_record","set":{"c":1},"next":"z"},
{"key":"z","type":"end"}`)
	id := func(k string) *uuid.UUID { return ptr(v.StepIDs[k]) }
	first := walk(v, 1, "", "", "pause")
	second := walk(v, 2, "pause", workerguard.ExitNext, "secret", "save")
	closed := ptr(at(9))
	want := ""
	for _, c := range []struct {
		name  string
		run   Run
		walks []Walk
	}{
		{"after it", Run{step: id("save"), failedStep: id("save"), failureCode: ptr("validation")}, []Walk{first, second}},
		{"after it, closed by the hourly check", Run{step: id("save")}, []Walk{first, second}},
		{"deciding it", Run{step: id("pause"), failedStep: id("secret"), failureCode: ptr("step_invalid")}, []Walk{first}},
		{"deciding it, closed by the hourly check", Run{step: id("pause")}, []Walk{first}},
	} {
		c.run.closedAt, c.run.outcome = closed, ptr(failed)
		got := say(page(visible(v, c.run, "b"), c.walks...))
		if want == "" {
			want = got
		}
		if got != want {
			t.Errorf("failed %s: %s\nfailed after it: %s", c.name, got, want)
		}
	}
}

package workflowruns

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

const gatedSteps = `
{"key":"pause","type":"timer","duration":"PT1H","next":"gate"},
{"key":"gate","type":"condition","field":"/a","op":"eq","value":1,"then":"secret","else":"seen"},
{"key":"seen","type":"update_record","set":{"c":1},"next":"z2"},
{"key":"secret","type":"condition","field":"/b","op":"eq","value":1,"then":"save","else":"z"},
{"key":"save","type":"update_record","set":{"c":1},"next":"z"},
{"key":"z","type":"end","result":"approved"},
{"key":"z2","type":"end","result":"refused"}`

// ADR-024-E4 E4-7: whoever has a hidden choice in the definition gets one answer
// for each state of a retried run, wherever it started and also if it retries a
// retry. From the Security spike docs/adr/ADR-024/E4/spikes/security_e4_7_test.go.txt.
func TestARetriedRunGivesOneAnswerPerState(t *testing.T) {
	v := versionOf(t, "pause", gatedSteps)
	id := func(k string) *uuid.UUID { return ptr(v.StepIDs[k]) }
	answer := func(run Run, walks []Walk, hidden ...string) string {
		vis := visible(v, run, hidden...)
		out, err := json.Marshal([]any{vis.State(true), vis.Result(), vis.EndedAt(), vis.StartedBy(), page(vis, walks...)})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	starts := map[string][]string{"pause": {"pause"}, "gate": {"gate", "seen"}, "secret": {"secret", "save"}, "save": {"save"}}
	for state, end := range map[string]Run{
		"open":      {},
		"failed":    {closedAt: ptr(at(9)), outcome: ptr(failed), failureCode: ptr("validation")},
		"stopped":   {closedAt: ptr(at(9)), outcome: ptr(stopped)},
		"completed": {closedAt: ptr(at(9)), outcome: ptr(completed)},
	} {
		t.Run(state, func(t *testing.T) {
			want, shown := "", map[string]bool{}
			for start, steps := range starts {
				run := end
				run.retryOf, run.startStep, run.step = ptr(uuid.New()), id(start), id(steps[len(steps)-1])
				switch {
				case state == "completed" && start == "gate":
					run.step = id("z2")
				case state == "completed":
					run.step = id("z")
				case state == "failed":
					run.failedStep = id(start)
				}
				walks := []Walk{walk(v, 1, "", "", steps...)}
				got := answer(run, walks, "b")
				if want == "" {
					want = got
				}
				if got != want {
					t.Errorf("started at %s:\n%s\nwant %s", start, got, want)
				}
				if p := page(visible(v, run, "b"), walks...); len(p.Steps) != 0 || p.Failure != nil || !p.FurtherHidden || p.EarlierMissing || visible(v, run, "b").Result() != nil {
					t.Errorf("started at %s: %s", start, say(p))
				}
				shown[answer(run, walks)] = true
			}
			if len(shown) < 2 {
				t.Error("control: with nothing hidden the answers must differ")
			}
		})
	}
	// Before a worker has started it, too.
	if p := page(visible(v, Run{retryOf: ptr(uuid.New()), startStep: id("save")}, "b")); !p.FurtherHidden || len(p.Steps) != 0 {
		t.Errorf("not started yet: %s", say(p))
	}
}

// A failed retry without a stored step or position failed in the walk from its
// own start step.
func TestAFailedRetryStartsAtItsOwnStep(t *testing.T) {
	v := versionOf(t, "pause", gatedSteps)
	id := func(k string) *uuid.UUID { return ptr(v.StepIDs[k]) }
	closed := Run{closedAt: ptr(at(9)), outcome: ptr(failed), retryOf: ptr(uuid.New())}
	for name, c := range map[string]struct {
		change func(*Run)
		walks  []Walk
		want   string
	}{
		"neither stored":     {func(*Run) {}, nil, "save failed -@0, failed save other false"},
		"a position":         {func(r *Run) { r.step = id("z") }, []Walk{walk(v, 1, "", "", "save"), walk(v, 2, "save", workerguard.ExitNext, "z")}, "save done next@1, z failed -@2, failed z other false"},
		"a failed step":      {func(r *Run) { r.failedStep = id("z") }, nil, "z failed -@0, failed z other false"},
		"no known start":     {func(r *Run) { r.startStep = ptr(uuid.New()) }, nil, "…"},
		"not a retry at all": {func(r *Run) { r.retryOf, r.startStep = nil, nil }, nil, "pause failed -@0, failed pause other false"},
	} {
		run := closed
		run.startStep = id("save")
		c.change(&run)
		if got := say(page(visible(v, run), c.walks...)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestStartedBy(t *testing.T) {
	v := newVersion(t)
	for want, run := range map[string]Run{
		"record.created": {},
		"workflow":       {starterVersions: []uuid.UUID{uuid.New()}},
		"retry":          {starterVersions: []uuid.UUID{uuid.New()}, retryOf: ptr(uuid.New())},
	} {
		if got := visible(v, run).StartedBy(); got != want {
			t.Errorf("started by %s, want %s", got, want)
		}
	}
}

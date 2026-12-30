package workflowruns

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// The workflow of these tests:
//
//	gate(/a) -then-> pick(/b) -case 1-> save -next-> wait -next-> gone -next-> yes
//	   |                 |-case 2-> no   |-on_rejected-> no  |-on_timeout-> no
//	   +-else-> no       +-default-> no
const steps = `
{"key":"gate","type":"condition","field":"/a","op":"eq","value":1,"then":"pick","else":"no"},
{"key":"pick","type":"branch","cases":[{"field":"/b","op":"eq","value":1,"next":"save"},{"field":"/b","op":"eq","value":2,"next":"no"}],"default":"no"},
{"key":"save","type":"update_record","set":{"c":1},"next":"wait","on_rejected":"no"},
{"key":"wait","type":"wait_signal","name":"go","timeout":"PT1H","next":"gone","on_timeout":"no"},
{"key":"gone","type":"timer","duration":"PT1H","next":"yes"},
{"key":"yes","type":"end","result":"approved"},
{"key":"no","type":"end","result":"refused"}`

func at(minute int) time.Time { return time.Date(2026, 12, 8, 9, minute, 0, 0, time.UTC) }

func ptr[T any](v T) *T { return &v }

func newVersion(t *testing.T) *Version {
	t.Helper()
	return versionOf(t, "gate", steps)
}

func versionOf(t *testing.T, start, steps string) *Version {
	t.Helper()
	d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"` + start + `","steps":[` + steps + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := def.AssignStepIDs(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Version{Version: visibility.Version{Definition: d, StepIDs: ids}, Key: "w", Entity: "ticket",
		labels: map[string]string{"gate": "Is it urgent?"}, resultLabels: map[string]string{"approved": "Approved"}}
}

// visible is run as a reader sees it from whom the fields are hidden.
func visible(v *Version, run Run, hidden ...string) *Visible {
	pol := &authz.Policy{EntityType: "ticket"}
	for _, f := range hidden {
		pol.Masks = append(pol.Masks, authz.Mask{Field: f, Read: authz.Subject{Users: []uuid.UUID{uuid.New()}}})
	}
	m := visibility.MaskOf(pol, identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}, nil)
	run.StartedAt = at(0)
	return &Visible{Run: &run, Version: v, seen: visibility.Of(registry.ByName, &v.Version, m, visibility.Chain{Recorded: true})}
}

// walk is a log row: the step the run came from and its way out ("" for the
// first), then the steps.
func walk(v *Version, minute int, from string, exit workerguard.Exit, keys ...string) Walk {
	w := Walk{Start: v.StepIDs[keys[0]], At: at(minute)}
	if from != "" {
		w.From, w.Exit = ptr(v.StepIDs[from]), ptr(workerguard.ExitID(exit))
	}
	for _, k := range keys {
		w.Steps = append(w.Steps, v.StepIDs[k])
	}
	return w
}

func page(v *Visible, walks ...Walk) Page {
	r := Reader{Types: registry.ByName}
	return r.Page(v, walks)
}

// say writes the steps as "key status exit@minute", with "…" for further hidden
// steps and "^" for missing earlier ones.
func say(p Page) string {
	var out []string
	if p.EarlierMissing {
		out = append(out, "^")
	}
	for _, s := range p.Steps {
		exit := "-"
		if s.Exit != nil {
			exit = *s.Exit
		}
		out = append(out, fmt.Sprintf("%s %s %s@%d", s.Key, s.Status, exit, s.At.Minute()))
	}
	if p.FurtherHidden {
		out = append(out, "…")
	}
	if f := p.Failure; f != nil {
		out = append(out, fmt.Sprintf("failed %s %s %v", f.Step, f.Code, f.Exact))
	}
	return strings.Join(out, ", ")
}

func TestPageSteps(t *testing.T) {
	v := newVersion(t)
	id := func(key string) *uuid.UUID { return ptr(v.StepIDs[key]) }
	first := walk(v, 1, "", "", "gate", "pick", "save")
	closed := ptr(at(9))
	for name, c := range map[string]struct {
		run    Run
		hidden []string
		walks  []Walk
		want   string
	}{
		"open, steps inside a walk": {run: Run{step: id("save")}, walks: []Walk{first},
			want: "gate done then@1, pick done case@1, save current -@1"},
		"a refused change shows only its way out": {run: Run{step: id("no"), closedAt: closed, outcome: ptr(completed)},
			walks: []Walk{first, walk(v, 2, "save", workerguard.ExitOnRejected, "no")},
			want:  "gate done then@1, pick done case@1, save done on_rejected@1, no done -@2"},
		"a timeout": {run: Run{step: id("no"), closedAt: closed, outcome: ptr(completed)},
			walks: []Walk{first, walk(v, 2, "save", workerguard.ExitNext, "wait"), walk(v, 3, "wait", workerguard.ExitOnTimeout, "no")},
			want:  "gate done then@1, pick done case@1, save done next@1, wait done on_timeout@2, no done -@3"},
		"two ways lead to the next step": {run: Run{step: id("no"), closedAt: closed, outcome: ptr(completed)},
			walks: []Walk{walk(v, 1, "", "", "gate", "pick", "no")}, want: "gate done then@1, pick done -@1, no done -@1"},
		"a way out nobody knows": {run: Run{step: id("wait")},
			walks: []Walk{first, {Start: *id("wait"), At: at(2), From: id("save"), Exit: ptr(uuid.New()), Steps: []uuid.UUID{*id("wait")}}},
			want:  "gate done then@1, pick done case@1, save done -@1, wait current -@2"},
		"stopped": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(stopped)}, walks: []Walk{first},
			want: "gate done then@1, pick done case@1, save stopped -@1"},
		"ended, result not recorded": {run: Run{step: id("save"), closedAt: closed}, walks: []Walk{first},
			want: "gate done then@1, pick done case@1, save done -@1"},

		"earlier steps missing": {run: Run{step: id("wait")}, walks: []Walk{walk(v, 2, "save", workerguard.ExitNext, "wait")},
			want: "^, wait current -@2"},
		"a retry begins in the middle": {run: Run{step: id("wait"), retryOf: ptr(uuid.New())}, walks: []Walk{walk(v, 2, "", "", "wait")},
			want: "wait current -@2"},
		"a saved step and no log": {run: Run{step: id("wait")}, want: "^"},
		"no step and no log":      {run: Run{}, want: ""},

		"failed at the step it was at": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(failed), failedStep: id("save"), failureCode: ptr("validation")},
			walks: []Walk{first}, want: "gate done then@1, pick done case@1, save failed -@1, failed save validation true"},
		"failed in the walk that began there": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(failed), failedStep: id("wait"), failureCode: ptr("step_invalid")},
			walks: []Walk{first}, want: "gate done then@1, pick done case@1, save done -@1, wait failed -@0, failed wait step_invalid false"},
		"failed, closed by the hourly check": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(failed)},
			walks: []Walk{first}, want: "gate done then@1, pick done case@1, save failed -@1, failed save other false"},
		"failed before any step was saved": {run: Run{closedAt: closed, outcome: ptr(failed)}, want: "gate failed -@0, failed gate other false"},
		"failed at a step it had finished": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(failed), failedStep: id("gate"), failureCode: ptr("timeout")},
			walks: []Walk{first}, want: "gate done then@1, pick done case@1, save done -@1, failed gate timeout false"},

		"at a hidden choice": {run: Run{step: id("save")}, hidden: []string{"b"}, walks: []Walk{first},
			want: "gate done then@1, pick current -@1, …"},
		"past a hidden choice": {run: Run{step: id("wait")}, hidden: []string{"b"},
			walks: []Walk{first, walk(v, 2, "save", workerguard.ExitNext, "wait")}, want: "gate done then@1, pick current -@1, …"},
		"stopped past a hidden choice": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(stopped)}, hidden: []string{"b"}, walks: []Walk{first},
			want: "gate done then@1, pick stopped -@1, …"},
		"failed past a hidden choice": {run: Run{step: id("save"), closedAt: closed, outcome: ptr(failed), failedStep: id("save"), failureCode: ptr("validation")},
			hidden: []string{"b"}, walks: []Walk{first}, want: "…"},
		"finished past a hidden choice": {run: Run{step: id("no"), closedAt: closed, outcome: ptr(completed)}, hidden: []string{"b"},
			walks: []Walk{walk(v, 1, "", "", "gate", "pick", "no")}, want: "gate done then@1, pick done -@1, …"},
		"failed at a hidden choice, before the log had it": {run: Run{closedAt: closed, outcome: ptr(failed), failedStep: id("gate"), failureCode: ptr("step_invalid")},
			hidden: []string{"a"}, want: "…"},
		// The failure is stored at the start of the walk, and can be of pick.
		"failed in a walk that meets a hidden choice": {run: Run{closedAt: closed, outcome: ptr(failed), failedStep: id("gate"), failureCode: ptr("step_invalid")},
			hidden: []string{"b"}, want: "…"},
		"the log begins at a hidden step": {run: Run{step: id("wait")}, hidden: []string{"b"},
			walks: []Walk{walk(v, 2, "save", workerguard.ExitNext, "wait")}, want: "^, …"},
		"a step the version doesn't have": {run: Run{step: id("wait")}, walks: []Walk{first, {Start: uuid.New(), At: at(2), Steps: []uuid.UUID{uuid.New()}}},
			want: "gate done then@1, pick done case@1, save done -@1, …"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := say(page(visible(v, c.run, c.hidden...), c.walks...)); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestPageLabels(t *testing.T) {
	v := newVersion(t)
	until := at(30)
	p := page(visible(v, Run{step: ptr(v.StepIDs["wait"]), waitUntil: &until}),
		walk(v, 1, "", "", "gate", "pick", "save"), walk(v, 2, "save", workerguard.ExitNext, "wait"))
	if len(p.Steps) != 4 {
		t.Fatalf("steps = %+v", p.Steps)
	}
	gate, pick, wait := p.Steps[0], p.Steps[1], p.Steps[3]
	if gate.Label == nil || *gate.Label != "Is it urgent?" || pick.Label != nil {
		t.Errorf("labels %v, %v", gate.Label, pick.Label)
	}
	if *gate.ExitLabel != "If yes" || *pick.ExitLabel != "Case 1" {
		t.Errorf("exit labels %q, %q", *gate.ExitLabel, *pick.ExitLabel)
	}
	if wait.WaitingUntil == nil || !wait.WaitingUntil.Equal(until) || wait.Type != def.TypeWaitSignal {
		t.Errorf("wait = %+v", wait)
	}
}

// From the moment a run is at a hidden choice, nothing the reader gets changes
// but what follows from the run's own state (D8-b).
func TestNothingChangesPastAHiddenChoice(t *testing.T) {
	v := newVersion(t)
	id := func(key string) *uuid.UUID { return ptr(v.StepIDs[key]) }
	until := at(40)
	answer := func(run Run, walks ...Walk) string {
		vis := visible(v, run, "b")
		out, err := json.Marshal([]any{vis.State(true), vis.Result(), vis.EndedAt(), page(vis, walks...)})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	at1 := walk(v, 1, "", "", "gate", "pick")
	past := []Walk{walk(v, 1, "", "", "gate", "pick", "save"), walk(v, 2, "save", workerguard.ExitNext, "wait")}
	for name, c := range map[string]struct{ there, gone Run }{
		"open":    {Run{step: id("save")}, Run{step: id("wait"), waitUntil: &until}},
		"stopped": {Run{closedAt: ptr(at(5)), outcome: ptr(stopped)}, Run{step: id("wait"), closedAt: ptr(at(9)), outcome: ptr(stopped)}},
		"finished": {Run{step: id("no"), closedAt: ptr(at(5)), outcome: ptr(completed)},
			Run{step: id("yes"), closedAt: ptr(at(9)), outcome: ptr(completed)}},
		"failed": {Run{step: id("save"), closedAt: ptr(at(5)), outcome: ptr(failed), failedStep: id("pick"), failureCode: ptr("step_invalid")},
			Run{step: id("wait"), closedAt: ptr(at(9)), outcome: ptr(failed), failedStep: id("wait"), failureCode: ptr("timeout")}},
	} {
		if there, gone := answer(c.there, at1), answer(c.gone, past...); there != gone {
			t.Errorf("%s:\nat it   %s\npast it %s", name, there, gone)
		}
	}
}

// The same for a run that failed (TICK-1963). While it decides a condition or a
// branch it saves nothing, so a run that failed there has no log row of that
// walk; one that got past has. The hourly check closes a run without a failed
// step.
func TestAFailedRunDoesNotShowThatItPassedAHiddenChoice(t *testing.T) {
	const pick = `{"key":"pick","type":"condition","field":"/b","op":"eq","value":1,"then":"late","else":"no"},
{"key":"late","type":"update_record","set":{"c":1},"next":"no"},{"key":"no","type":"end"}`
	afterTimer := versionOf(t, "first", `{"key":"first","type":"timer","duration":"PT1H","next":"pick"},`+pick)
	afterGate := versionOf(t, "first", `{"key":"first","type":"timer","duration":"PT1H","next":"gate"},
{"key":"gate","type":"condition","field":"/a","op":"eq","value":1,"then":"pick","else":"no"},`+pick)
	atStart := versionOf(t, "pick", pick)
	// Refusing the change is a choice that the run is saved at.
	saved := versionOf(t, "first", `{"key":"first","type":"timer","duration":"PT1H","next":"ask"},
{"key":"ask","type":"update_record","set":{"c":1},"next":"late","on_rejected":"no"},{"key":"late","type":"update_record","set":{"c":1},"next":"no"},{"key":"no","type":"end"}`)
	first := func(v *Version) Walk { return walk(v, 1, "", "", "first") }
	next := func(v *Version, keys ...string) Walk { return walk(v, 7, "first", workerguard.ExitNext, keys...) }
	asked := func(v *Version) []Walk { return []Walk{first(v), next(v, "ask")} }

	type ended struct {
		step, failed string // "" is NULL
		walks        []Walk
	}
	for name, c := range map[string]struct {
		v    *Version
		want string
		runs map[string]ended
	}{
		"after a timer": {afterTimer, "first done -@1, …", map[string]ended{
			"deciding it":                     {"first", "pick", []Walk{first(afterTimer)}},
			"after it":                        {"late", "late", []Walk{first(afterTimer), next(afterTimer, "pick", "late")}},
			"its walk was saved all the same": {"late", "pick", []Walk{first(afterTimer), next(afterTimer, "pick", "late")}},
			"hourly check, before it":         {"first", "", []Walk{first(afterTimer)}},
			"hourly check, after it":          {"late", "", []Walk{first(afterTimer), next(afterTimer, "pick", "late")}},
		}},
		"after another condition": {afterGate, "first done -@1, …", map[string]ended{
			"deciding it":             {"first", "gate", []Walk{first(afterGate)}},
			"after it":                {"late", "late", []Walk{first(afterGate), next(afterGate, "gate", "pick", "late")}},
			"hourly check, before it": {"first", "", []Walk{first(afterGate)}},
			"hourly check, after it":  {"late", "", []Walk{first(afterGate), next(afterGate, "gate", "pick", "late")}},
		}},
		"at the start": {atStart, "…", map[string]ended{
			"deciding it":             {"", "pick", nil},
			"after it":                {"late", "late", []Walk{walk(atStart, 1, "", "", "pick", "late")}},
			"hourly check, before it": {"", "", nil},
			"hourly check, after it":  {"late", "", []Walk{walk(atStart, 1, "", "", "pick", "late")}},
		}},
		"a choice the run is saved at": {saved, "first done -@1, …", map[string]ended{
			"at it":                   {"ask", "ask", asked(saved)},
			"leaving it":              {"ask", "late", asked(saved)},
			"after it":                {"late", "late", append(asked(saved), walk(saved, 9, "ask", workerguard.ExitNext, "late"))},
			"hourly check, before it": {"first", "", []Walk{first(saved)}},
			"hourly check, at it":     {"ask", "", asked(saved)},
			"hourly check, after it":  {"late", "", append(asked(saved), walk(saved, 9, "ask", workerguard.ExitNext, "late"))},
		}},
	} {
		shown := map[string]bool{}
		for when, r := range c.runs {
			run := Run{closedAt: ptr(at(9)), outcome: ptr(failed)}
			if r.step != "" {
				run.step = ptr(c.v.StepIDs[r.step])
			}
			if r.failed != "" {
				run.failedStep, run.failureCode = ptr(c.v.StepIDs[r.failed]), ptr("step_invalid")
			}
			if got := say(page(visible(c.v, run, "b"), r.walks...)); got != c.want {
				t.Errorf("%s, failed %s:\ngot  %s\nwant %s", name, when, got, c.want)
			}
			shown[say(page(visible(c.v, run), r.walks...))] = true
		}
		if len(shown) < 2 {
			t.Errorf("%s: control: with nothing hidden the pages must differ: %v", name, shown)
		}
	}
}

func TestStateAndResult(t *testing.T) {
	v := newVersion(t)
	id := func(key string) *uuid.UUID { return ptr(v.StepIDs[key]) }
	closed := ptr(at(9))
	for name, c := range map[string]struct {
		run           Run
		hidden        []string
		admin, others State
		result        string
	}{
		"completed":               {Run{step: id("yes"), closedAt: closed, outcome: ptr(completed)}, nil, Finished, Finished, "approved"},
		"hidden result":           {Run{step: id("yes"), closedAt: closed, outcome: ptr(completed)}, []string{"a"}, Finished, Finished, ""},
		"failed at an end":        {Run{step: id("yes"), closedAt: closed, outcome: ptr(failed)}, nil, Failed, Failed, ""},
		"stopped":                 {Run{step: id("wait"), closedAt: closed, outcome: ptr(stopped)}, nil, Stopped, Stopped, ""},
		"no outcome":              {Run{closedAt: closed}, nil, Ended, Ended, ""},
		"completed, step unknown": {Run{step: ptr(uuid.New()), closedAt: closed, outcome: ptr(completed)}, nil, Finished, Finished, ""},
		"completed, no result":    {Run{step: id("save"), closedAt: closed, outcome: ptr(completed)}, nil, Finished, Finished, ""},
		"closed wins":             {Run{closedAt: closed, outcome: ptr(stopped), needsAttention: true}, nil, Stopped, Stopped, ""},
		"needs attention":         {Run{step: id("wait"), needsAttention: true}, nil, NeedsAttention, Unknown, ""},
		"no step":                 {Run{}, nil, Unknown, Unknown, ""},
		"timer":                   {Run{step: id("gone")}, nil, Waiting, Waiting, ""},
		"signal":                  {Run{step: id("wait")}, nil, Waiting, Waiting, ""},
		"a hidden choice":         {Run{step: id("wait")}, []string{"b"}, Running, Running, ""},
		"another step":            {Run{step: id("save")}, nil, Running, Running, ""},
		"unknown step":            {Run{step: ptr(uuid.New())}, nil, Running, Running, ""},
	} {
		vis := visible(v, c.run, c.hidden...)
		if a, o := vis.State(true), vis.State(false); a != c.admin || o != c.others {
			t.Errorf("%s: %s and %s, want %s and %s", name, a, o, c.admin, c.others)
		}
		got := ""
		if r := vis.Result(); r != nil {
			got = r.Key
		}
		if got != c.result {
			t.Errorf("%s: result %q, want %q", name, got, c.result)
		}
		if hidden := vis.EndedAt() == nil; hidden != (vis.Open() || len(c.hidden) > 0) {
			t.Errorf("%s: ended_at is null: %v", name, hidden)
		}
	}
}

// A definition can have many ways through it; looking for a hidden choice must
// not walk each one.
func TestWalkOfManyWays(t *testing.T) {
	var many []string
	for i := range 60 {
		next := fmt.Sprintf("c%d", i+1)
		many = append(many, fmt.Sprintf(`{"key":"c%d","type":"condition","field":"/a","op":"eq","value":1,"then":%q,"else":%q}`, i, next, next))
	}
	many = append(many, `{"key":"c60","type":"end"}`)
	d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"c0","steps":[` + strings.Join(many, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := def.AssignStepIDs(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := &Version{Version: visibility.Version{Definition: d, StepIDs: ids}, Entity: "ticket"}
	p := page(visible(v, Run{closedAt: ptr(at(1)), outcome: ptr(failed), failedStep: ptr(ids["c0"]), failureCode: ptr("other")}))
	if p.Failure == nil || !slices.ContainsFunc(p.Steps, func(s Step) bool { return s.Key == "c0" }) {
		t.Errorf("page = %+v", p)
	}
}

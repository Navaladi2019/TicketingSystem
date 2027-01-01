package workflowruns

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// State is where a run is, as the API says it.
type State string

// The states.
const (
	Running        State = "running"
	Waiting        State = "waiting"
	Finished       State = "finished"
	Failed         State = "failed"
	Stopped        State = "stopped"
	Ended          State = "ended"
	Unknown        State = "unknown"
	NeedsAttention State = "needs_attention"
)

// Status is what became of one step.
type Status string

// The statuses.
const (
	StepDone    Status = "done"
	StepCurrent Status = "current"
	StepFailed  Status = "failed"
	StepStopped Status = "stopped"
)

// The outcomes of a closed run (workflow_ref.outcome).
const (
	completed = "completed"
	failed    = "failed"
	stopped   = "stopped"
)

// otherCode is the failure code of a run without a stored one.
const otherCode = "other"

// startedByWorkflow is StartedBy for a run that another run's step started.
const startedByWorkflow = "workflow"

// startedByRetry is StartedBy for a run that retries a failed one, whatever
// started that one.
const startedByRetry = "retry"

// Result is the business result a run ended with.
type Result struct {
	Key   string
	Label *string
}

// Step is a step a run reached.
type Step struct {
	Key             string
	Label           *string
	Type            def.StepType
	Status          Status
	At              time.Time
	Exit, ExitLabel *string
	WaitingUntil    *time.Time
}

// Failure is why a run failed. Exact is false when it failed at Step or after.
type Failure struct {
	Code, Step string
	Label      *string // of Step
	Exact      bool
}

// Page is a run as its page shows it.
type Page struct {
	Steps []Step
	// EarlierMissing: the run began before its steps were recorded.
	EarlierMissing bool
	// FurtherHidden: further steps depend on something hidden from the reader.
	FurtherHidden bool
	Failure       *Failure
}

// Failed reports whether the run ended as failed.
func (r *Run) Failed() bool { return r.ended(failed) }

func (r *Run) ended(outcome string) bool {
	return !r.Open() && r.outcome != nil && *r.outcome == outcome
}

// State is where the run is. The first rule that fits wins.
func (v *Visible) State(privileged bool) State {
	switch {
	case v.ended(completed):
		return Finished
	case v.ended(failed):
		return Failed
	case v.ended(stopped):
		return Stopped
	case !v.Open():
		return Ended
	case v.needsAttention && privileged:
		return NeedsAttention
	case v.needsAttention, v.step == nil:
		return Unknown
	}
	if key, ok := v.Version.key(*v.step); ok && v.Version.waits(key) && !v.seen.AnyHiddenChoice {
		return Waiting
	}
	return Running
}

// Result is the result of the end step the run finished at: nil when there is
// none and also when it is hidden.
func (v *Visible) Result() *Result {
	if !v.ended(completed) || v.step == nil || v.hiddenRetry() {
		return nil
	}
	key, ok := v.Version.key(*v.step)
	if !ok || v.seen.StepHidden(key) {
		return nil
	}
	s, _ := v.Version.Definition.Step(key)
	if s.Result == "" {
		return nil
	}
	return &Result{Key: s.Result, Label: labelOf(v.Version.resultLabels, s.Result)}
}

// hiddenRetry reports whether v retries a failed run of a definition with a
// choice hidden from the reader. Where such a run starts, and so each step it
// reaches, can tell which way the failed run went at that choice (ADR-024-E4
// E4-7).
func (v *Visible) hiddenRetry() bool { return v.retryOf != nil && v.seen.AnyHiddenChoice }

// StartedBy is what started the run.
func (v *Visible) StartedBy() string {
	if v.retryOf != nil {
		return startedByRetry
	}
	if len(v.starterVersions) > 0 {
		return startedByWorkflow
	}
	return v.Version.Definition.Trigger.On
}

// EndedAt is when the run ended: nil while it is open, and when a choice is
// hidden, because how long a run took can tell which way it went.
func (v *Visible) EndedAt() *time.Time {
	if v.seen.AnyHiddenChoice {
		return nil
	}
	return v.closedAt
}

// Page is the run with the steps of its log. From the moment the run reaches a
// hidden choice nothing here changes but what follows from the run's own state
// (ADR-012-A3 D8-b). A failed run is cut before the walk that came to
// the choice, because one that failed at a condition has no log row for it
// (TICK-1963). Of a retried run nothing is shown at all if any choice is hidden,
// and that is decided before the log is looked at (hiddenRetry).
func (r *Reader) Page(v *Visible, walks []Walk) Page {
	if v.hiddenRetry() {
		return Page{FurtherHidden: true}
	}
	b := pageBuilder{Reader: r, v: v}
	start := v.Version.StepIDs[v.Version.Definition.Start]
	b.EarlierMissing = v.retryOf == nil && v.step != nil
	if len(walks) > 0 {
		b.EarlierMissing = v.retryOf == nil && walks[0].Start != start
	}
	if v.ended(failed) {
		// A run that failed while it decided a condition saved no row for that
		// walk. A row with a hidden choice would show that the run got past.
		if i := slices.IndexFunc(walks, b.meetsHidden); i >= 0 {
			walks, b.FurtherHidden = walks[:i], true
		}
	}
	last := b.reached(walks)
	if last != nil {
		switch {
		case v.Open():
			last.Status = StepCurrent
			if v.Version.waits(last.Key) && !v.seen.AnyHiddenChoice {
				last.WaitingUntil = v.waitUntil
			}
		case v.ended(stopped):
			last.Status = StepStopped
		}
	}
	if v.ended(failed) {
		b.fail()
	}
	return b.Page
}

type pageBuilder struct {
	Page
	*Reader
	v *Visible
}

// reached adds the steps of the log up to and with the first hidden choice, and
// returns the step the run is at as far as the reader may know, nil if none.
func (b *pageBuilder) reached(walks []Walk) *Step {
	for i, w := range walks {
		for j, id := range w.Steps {
			key, ok := b.v.Version.key(id)
			if !ok || b.v.seen.StepHidden(key) {
				b.FurtherHidden = true
				return nil
			}
			s := b.step(key, w.At)
			if b.v.seen.HiddenChoice(key) {
				b.FurtherHidden = true
				b.Steps = append(b.Steps, s)
				return &b.Steps[len(b.Steps)-1]
			}
			var way *steptype.WayOut
			var n int
			switch {
			case j+1 < len(w.Steps):
				way, n = b.wayTo(key, w.Steps[j+1])
			case i+1 < len(walks) && walks[i+1].From != nil && *walks[i+1].From == id && walks[i+1].Exit != nil:
				way = b.wayNamed(key, *walks[i+1].Exit)
			}
			if way != nil {
				label := strings.ReplaceAll(way.Label, "{n}", strconv.Itoa(n))
				s.Exit, s.ExitLabel = &way.Exit, &label
			}
			b.Steps = append(b.Steps, s)
		}
	}
	if len(b.Steps) == 0 {
		return nil
	}
	return &b.Steps[len(b.Steps)-1]
}

func (b *pageBuilder) step(key string, at time.Time) Step {
	return Step{Key: key, Label: labelOf(b.v.Version.labels, key), Type: b.v.Version.stepType(key), Status: StepDone, At: at}
}

// wayTo is the one way out of the step that leads to the step next, nil if two
// do. n is the number of the case, from 1, for a way that is one of a list.
func (b *pageBuilder) wayTo(key string, next uuid.UUID) (way *steptype.WayOut, n int) {
	to, ok := b.v.Version.key(next)
	s, found := b.v.Version.Definition.Step(key)
	if !ok || !found {
		return nil, 0
	}
	t, ok := b.Types(s.Type)
	if !ok {
		return nil, 0
	}
	for _, e := range s.Edges() {
		if e.To != to {
			continue
		}
		if way != nil {
			return nil, 0
		}
		for i := range t.WaysOut {
			if at, ok := matches(t.WaysOut[i].Path, e.Field); ok {
				way, n = &t.WaysOut[i], at+1
			}
		}
	}
	return way, n
}

// matches reports whether the pointer field is one that path stands for, where
// "*" is any place in a list; at is that place.
func matches(path, field string) (at int, ok bool) {
	want, got := strings.Split(path, "/"), strings.Split(field, "/")
	if len(want) != len(got) {
		return 0, false
	}
	for i := range want {
		if want[i] == "*" {
			n, err := strconv.Atoi(got[i])
			if err != nil {
				return 0, false
			}
			at = n
		} else if want[i] != got[i] {
			return 0, false
		}
	}
	return at, true
}

// wayNamed is the way out of the step that id stands for in the log
// (workerguard.ExitID), nil if its type has none.
func (b *pageBuilder) wayNamed(key string, id uuid.UUID) *steptype.WayOut {
	t, ok := b.Types(b.v.Version.stepType(key))
	if !ok || id == uuid.Nil {
		return nil
	}
	for i := range t.WaysOut {
		if workerguard.ExitID(workerguard.Exit(t.WaysOut[i].Exit)) == id {
			return &t.WaysOut[i]
		}
	}
	return nil
}

// meetsHidden reports whether the walk came to a hidden choice or a hidden step.
func (b *pageBuilder) meetsHidden(w Walk) bool {
	return slices.ContainsFunc(w.Steps, func(id uuid.UUID) bool {
		key, ok := b.v.Version.key(id)
		return !ok || b.v.hides(key)
	})
}

// fail adds why the run failed, or nothing but FurtherHidden if it failed, or
// may have failed, where the reader may not know.
func (b *pageBuilder) fail() {
	if b.FurtherHidden {
		return
	}
	f := b.Reader.Failure(b.v)
	if f == nil {
		b.FurtherHidden = true
		return
	}
	i := slices.IndexFunc(b.Steps, func(s Step) bool { return s.Key == f.Step })
	if i < 0 {
		b.Steps = append(b.Steps, b.step(f.Step, b.v.StartedAt))
		i = len(b.Steps) - 1
	}
	if i == len(b.Steps)-1 {
		b.Steps[i].Status = StepFailed
	}
	b.Page.Failure = f
}

// Failure is why the run failed, as its page and its card say it: nil if it
// didn't, or if it failed, or may have failed, where the reader may not know
// (ADR-024-E4 E4-4, E4-7). It doesn't need the step log: a run that got past a
// hidden choice failed at a hidden step.
//
// A run without a stored failed step was closed by the hourly check: the step
// it was at, or the step it started at, stands in. Failure.Exact needs the run to have
// been at the stored step, that is, to have saved it as its position. Otherwise
// it failed in the walk that began there, at that step or after it (RFC-050 D7).
func (r *Reader) Failure(v *Visible) *Failure {
	if !v.ended(failed) || v.hiddenRetry() {
		return nil
	}
	d := v.Version.Definition
	at, code := v.failedStep, otherCode
	if v.failureCode != nil {
		code = *v.failureCode
	}
	exact := at != nil && v.step != nil && *at == *v.step
	if at == nil {
		at = v.step
	}
	if at == nil && v.retryOf != nil {
		at = v.startStep
	}
	key, ok := d.Start, true
	if at != nil {
		key, ok = v.Version.key(*at)
	}
	// walk is where the walk began in which the run may have failed.
	var walk []string
	switch {
	case exact:
	case v.failedStep == nil && v.step != nil:
		if s, found := d.Step(key); found {
			for _, e := range s.Edges() {
				walk = append(walk, e.To)
			}
		}
	default:
		walk = []string{key}
	}
	if !ok || v.hides(key) || r.walkCanMeetHidden(v, walk) {
		return nil
	}
	return &Failure{Code: code, Step: key, Label: labelOf(v.Version.labels, key), Exact: exact}
}

// hides reports whether the step is a hidden step or a hidden choice.
func (v *Visible) hides(key string) bool { return v.seen.StepHidden(key) || v.seen.HiddenChoice(key) }

// walkCanMeetHidden reports whether a walk from one of the steps todo can come
// to a hidden choice or a hidden step before or where the run stops. A run that
// failed in such a walk may have failed there, and then its code may not be
// shown.
func (r *Reader) walkCanMeetHidden(v *Visible, todo []string) bool {
	looked := map[string]bool{}
	for len(todo) > 0 {
		var key string
		key, todo = todo[len(todo)-1], todo[:len(todo)-1]
		if looked[key] {
			continue
		}
		looked[key] = true
		if v.hides(key) {
			return true
		}
		s, ok := v.Version.Definition.Step(key)
		if !ok {
			return true
		}
		t, ok := r.Types(s.Type)
		if !ok {
			return true
		}
		if t.Decision == nil {
			continue // the run stops here
		}
		for _, e := range s.Edges() {
			todo = append(todo, e.To)
		}
	}
	return false
}

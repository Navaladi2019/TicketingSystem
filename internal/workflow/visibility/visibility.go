// Package visibility decides what a reader may see of a workflow run (ADR-024
// D8, ADR-012-A3 D8-a and D8-b). It is the only code that does: the run page,
// the runs of a record, the stop and the check of a draft all ask it, and so
// will the board and the AI run view.
//
// It judges from the definition, the reader's masks and the run's chain of
// starters, which the caller reads. It reads no record and no run. Whatever it
// can't resolve is hidden.
package visibility

import (
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Version is a definition version and the ids of its steps.
type Version struct {
	Definition *def.Definition
	StepIDs    map[string]uuid.UUID
}

// Starter is one run above a run: its version, the step that started the next
// one, and the reader's mask of its record type. A nil Version is one that
// couldn't be read.
type Starter struct {
	Version *Version
	Step    uuid.UUID
	Mask    Mask
}

// Chain is a run's chain of starters. The zero value is "not recorded", which
// hides the run. Recorded without a starter means that no workflow started it.
type Chain struct {
	Recorded bool
	Starters []Starter
}

// StepTypes looks a step type up by name (registry.ByName).
type StepTypes func(def.StepType) (steptype.Type, bool)

// Result is what is hidden from the reader.
type Result struct {
	// RunHidden: to the reader the run doesn't exist. Then every step is hidden.
	RunHidden bool
	// AnyHiddenChoice: the definition has a choice hidden from the reader, so
	// "waiting" and the end time would tell something.
	AnyHiddenChoice bool

	shown   map[string]bool
	choices map[string]bool
}

// StepHidden reports whether the reader may not see that a run reached the
// step. It is true for a step the definition doesn't have.
func (r Result) StepHidden(key string) bool { return r.RunHidden || !r.shown[key] }

// HiddenChoice reports whether the step is a hidden choice: a reader who sees
// the step may not see that a run left it, by which way or when, nor why it
// failed there.
func (r Result) HiddenChoice(key string) bool { return r.choices[key] }

// HiddenRetry reports whether the reader may see no step of the run because it
// retries a failed one (retried) and the definition has a choice hidden from
// them. Where such a run starts, and so each step it reaches, can tell which way
// the failed run went at that choice (ADR-024-E4 E4-7, ADR-012-E9).
func (r Result) HiddenRetry(retried bool) bool { return retried && r.AnyHiddenChoice }

// Of judges a run of version v, with the reader's mask m of its record type.
func Of(types StepTypes, v *Version, m Mask, chain Chain) Result {
	r := judge(types, v, m)
	if !chain.Recorded {
		r.RunHidden = true
	}
	for _, s := range chain.Starters {
		if startsHidden(types, s) {
			r.RunHidden = true
		}
	}
	return r
}

// OfDefinition judges a definition without a run, as for a run that no
// workflow started.
func OfDefinition(types StepTypes, d *def.Definition, m Mask) Result {
	return judge(types, &Version{Definition: d}, m)
}

// startsHidden reports whether a run started by s tells something hidden: the
// step is hidden or is a hidden choice (D8-a), or its run is hidden.
func startsHidden(types StepTypes, s Starter) bool {
	if s.Version == nil {
		return true
	}
	for key, id := range s.Version.StepIDs {
		if id == s.Step {
			r := judge(types, s.Version, s.Mask)
			return r.StepHidden(key) || r.HiddenChoice(key)
		}
	}
	return true
}

func judge(types StepTypes, v *Version, m Mask) Result {
	r := Result{shown: map[string]bool{}, choices: map[string]bool{}}
	if v == nil || v.Definition == nil {
		r.RunHidden, r.AnyHiddenChoice = true, true
		return r
	}
	d := v.Definition
	r.RunHidden = hiddenTrigger(&d.Trigger, m)
	r.AnyHiddenChoice = r.RunHidden
	for i := range d.Steps {
		if hiddenChoice(types, &d.Steps[i], m) {
			r.choices[d.Steps[i].Key] = true
			r.AnyHiddenChoice = true
		}
	}
	reached, behind := reach(d, d.Start, nil), map[string]bool{}
	for key := range r.choices {
		if !reached[key] {
			continue
		}
		if s, ok := d.Step(key); ok {
			for _, e := range s.Edges() {
				reach(d, e.To, behind)
			}
		}
	}
	for key := range reached {
		r.shown[key] = !behind[key]
	}
	return r
}

// reach adds to seen every step on a way from key on, key included.
func reach(d *def.Definition, key string, seen map[string]bool) map[string]bool {
	if seen == nil {
		seen = map[string]bool{}
	}
	todo := []string{key}
	for len(todo) > 0 {
		key, todo = todo[len(todo)-1], todo[:len(todo)-1]
		s, ok := d.Step(key)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		for _, e := range s.Edges() {
			todo = append(todo, e.To)
		}
	}
	return seen
}

// hiddenTrigger reports whether that the workflow started tells something
// hidden.
func hiddenTrigger(t *def.Trigger, m Mask) bool {
	if t.On == def.OnDateDue && m.property(t.Field) {
		return true
	}
	if t.When == nil {
		return m.hidden == nil
	}
	hidden := false
	t.When.Leaves(func(_ string, leaf condition.Node) {
		if leaf.Field == nil || m.pointer(leaf.Field.Path) {
			hidden = true
		}
	})
	return hidden
}

// hiddenChoice reports whether what the step does depends on something hidden.
// The number of its ways out doesn't matter (ADR-012-A3).
func hiddenChoice(types StepTypes, s *def.Step, m Mask) bool {
	t, ok := types(s.Type)
	if !ok || t.Reads == nil {
		return true
	}
	reads := t.Reads(s)
	if reads.AllFields && m.Anything() {
		return true
	}
	if reads.Policy != nil && m.policy(*reads.Policy, s.Who) {
		return true
	}
	for _, ptr := range reads.Fields {
		if m.pointer(ptr) {
			return true
		}
	}
	return false
}

// pointer reports whether the reader may not see the record field at the JSON
// pointer: a mask names its first part. A pointer without one is the whole
// record.
func (m Mask) pointer(ptr string) bool {
	rest, ok := strings.CutPrefix(ptr, "/")
	if !ok {
		return m.Anything()
	}
	first, _, _ := strings.Cut(rest, "/")
	return m.property(condition.Unescape(first))
}

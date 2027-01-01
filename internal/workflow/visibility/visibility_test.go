package visibility_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

//nolint:gochecknoglobals // read only
var fixed = map[string]string{"status": "state", "raised_by": "requester_id", "owner": "assignee_id"}

// reader returns the mask of a person from whom fields are hidden.
func reader(fields ...string) visibility.Mask {
	return visibility.MaskOf(policy(fields...), identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}, fixed)
}

func policy(masked ...string) *authz.Policy {
	pol := &authz.Policy{EntityType: "ticket", Document: authz.Document{Policies: []authz.NamedPolicy{
		{Name: "by_state", Ops: []string{"read"}, When: authz.Node{Cmp: &authz.Cond{Column: "state", Op: "eq", Values: []string{"open"}}}},
		{Name: "by_unit", Ops: []string{"read"}, When: authz.Node{Under: &authz.Under{Caller: true}}},
		{Name: "bad_ref", Ops: []string{"read"}, When: authz.Node{Ref: "ghost"}},
	}}}
	for _, f := range masked {
		pol.Masks = append(pol.Masks, authz.Mask{Field: f, Read: authz.Subject{Users: []uuid.UUID{uuid.New()}}})
	}
	return pol
}

// version parses a definition on record.created that starts at its first step.
func version(t *testing.T, steps ...string) *visibility.Version {
	t.Helper()
	return triggered(t, `"on":"record.created"`, steps...)
}

func triggered(t *testing.T, trigger string, steps ...string) *visibility.Version {
	t.Helper()
	start, _, _ := strings.Cut(strings.TrimPrefix(steps[0], `{"key":"`), `"`)
	d, err := def.Parse(fmt.Appendf(nil, `{"format":"nava.workflow/v1","trigger":{"entity":"ticket",%s},"start":%q,"steps":[%s]}`,
		trigger, start, strings.Join(steps, ",")))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := def.AssignStepIDs(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &visibility.Version{Definition: d, StepIDs: ids}
}

func condition(key, field, then, els string) string {
	return fmt.Sprintf(`{"key":%q,"type":"condition","field":%q,"op":"eq","value":1,"then":%q,"else":%q}`, key, field, then, els)
}

func policyTest(key, name, who, then, els string) string {
	return fmt.Sprintf(`{"key":%q,"type":"condition","policy":{"entity_type":"ticket","name":%q},"who":%q,"op":"read","then":%q,"else":%q}`, key, name, who, then, els)
}

func timer(key, next string) string {
	return fmt.Sprintf(`{"key":%q,"type":"timer","duration":"PT1H","next":%q}`, key, next)
}

func update(key, next, onRejected string) string {
	if onRejected != "" {
		onRejected = fmt.Sprintf(`,"on_rejected":%q`, onRejected)
	}
	return fmt.Sprintf(`{"key":%q,"type":"update_record","set":{"a":1},"next":%q%s}`, key, next, onRejected)
}

func end(key string) string { return fmt.Sprintf(`{"key":%q,"type":"end"}`, key) }

// started is the chain of a run that no workflow started.
//
//nolint:gochecknoglobals // read only
var started = visibility.Chain{Recorded: true}

// check compares what of the version is hidden with want, both as sorted keys.
func check(t *testing.T, r visibility.Result, v *visibility.Version, hidden, choices []string) {
	t.Helper()
	var gotHidden, gotChoices []string
	for _, s := range v.Definition.Steps {
		if r.StepHidden(s.Key) {
			gotHidden = append(gotHidden, s.Key)
		}
		if r.HiddenChoice(s.Key) {
			gotChoices = append(gotChoices, s.Key)
		}
	}
	slices.Sort(gotHidden)
	slices.Sort(gotChoices)
	if !slices.Equal(gotHidden, hidden) {
		t.Errorf("hidden steps %v, want %v", gotHidden, hidden)
	}
	if !slices.Equal(gotChoices, choices) {
		t.Errorf("hidden choices %v, want %v", gotChoices, choices)
	}
	if r.HiddenRetry(false) || r.HiddenRetry(true) != r.AnyHiddenChoice {
		t.Errorf("HiddenRetry = %v, %v, want false and %v", r.HiddenRetry(false), r.HiddenRetry(true), r.AnyHiddenChoice)
	}
	if want := len(choices) > 0; r.AnyHiddenChoice != want {
		t.Errorf("AnyHiddenChoice = %v, want %v", r.AnyHiddenChoice, want)
	}
}

// ADR-012-A3 P11, P15: an AI step and a condition on applied are hidden choices
// for a reader from whom any field is hidden, whatever the field.
func TestADR012A3AIStepsAreHiddenChoices(t *testing.T) {
	v := version(t, `{"key":"help","type":"agent","agent":{"key":"triage","version":1},"apply":{"actions":["triage"]},"next":"done","on_rejected":"done","on_timeout":"done","on_error":"acted"}`,
		`{"key":"acted","type":"condition","applied":"help","then":"done","else":"other"}`, end("done"), end("other"))
	check(t, visibility.Of(registry.ByName, v, reader(), started), v, nil, nil)
	check(t, visibility.Of(registry.ByName, v, reader("cost"), started), v, []string{"acted", "done", "other"}, []string{"acted", "help"})
}

func TestStepsBehindAHiddenChoiceAreHidden(t *testing.T) {
	branch := `{"key":"pick","type":"branch","cases":[{"field":"/a","op":"eq","value":1,"next":"x"},{"field":"/salary/amount","op":"eq","value":2,"next":"y"}],"default":"z"}`
	for name, tc := range map[string]struct {
		mask            visibility.Mask
		v               *visibility.Version
		hidden, choices []string
	}{
		"nothing is masked":       {reader(), version(t, condition("c", "/salary", "x", "y"), end("x"), end("y")), nil, nil},
		"another field is masked": {reader("cost"), version(t, condition("c", "/salary", "x", "y"), end("x"), end("y")), nil, nil},
		"the choice itself stays visible, what is behind it is hidden": {
			reader("salary"), version(t, timer("first", "c"), condition("c", "/salary", "x", "y"), end("x"), end("y")), []string{"x", "y"}, []string{"c"}},
		"a pointer into the field": {reader("salary"), version(t, branch, end("x"), end("y"), end("z")), []string{"x", "y", "z"}, []string{"pick"}},
		"an escaped field name":    {reader("a/b~c"), version(t, condition("c", "/a~1b~0c/d", "x", "y"), end("x"), end("y")), []string{"x", "y"}, []string{"c"}},
		"one of two ways passes the choice": {
			reader("salary"), version(t, condition("open", "/a", "c", "x"), condition("c", "/salary", "x", "y"), end("x"), end("y")), []string{"x", "y"}, []string{"c"}},
		"the way beside the choice": {
			reader("salary"), version(t, condition("open", "/a", "c", "z"), condition("c", "/salary", "x", "y"), end("x"), end("y"), end("z")), []string{"x", "y"}, []string{"c"}},
		"a choice behind a choice": {
			reader("salary"), version(t, condition("c", "/salary", "d", "x"), condition("d", "/salary", "x", "y"), end("x"), end("y")), []string{"d", "x", "y"}, []string{"c", "d"}},
		"update_record with on_rejected reads every field": {
			reader("cost"), version(t, update("u", "x", "y"), end("x"), end("y")), []string{"x", "y"}, []string{"u"}},
		"update_record with on_rejected, nothing masked": {reader(), version(t, update("u", "x", "y"), end("x"), end("y")), nil, nil},
		"update_record without on_rejected declares nothing (AR-TICK-1876-09)": {
			reader("a"), version(t, update("u", "x", ""), end("x")), nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := visibility.Of(registry.ByName, tc.v, tc.mask, started)
			if r.RunHidden {
				t.Fatal("the run is hidden")
			}
			check(t, r, tc.v, tc.hidden, tc.choices)
		})
	}
}

func TestAPolicyTestIsHiddenByWhatThePolicyReads(t *testing.T) {
	for name, tc := range map[string]struct {
		policy, who string
		masked      []string
		hidden      bool
	}{
		"nothing masked":                              {"by_state", "requester", nil, false},
		"a field the policy doesn't read":             {"by_state", "requester", []string{"cost"}, false},
		"the field behind a column it reads":          {"by_state", "requester", []string{"status"}, true},
		"the person it asks about":                    {"by_state", "requester", []string{"raised_by"}, true},
		"the assignee, when it asks about them":       {"by_state", "assignee", []string{"owner"}, true},
		"the assignee, when it asks about another":    {"by_state", "requester", []string{"owner"}, false},
		"a column without a property, any mask":       {"by_unit", "requester", []string{"cost"}, true},
		"a column without a property, nothing masked": {"by_unit", "requester", nil, false},
		"a policy that is gone":                       {"no_such", "requester", nil, true},
		"a policy that can't be resolved":             {"bad_ref", "requester", nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			v := version(t, policyTest("p", tc.policy, tc.who, "x", "y"), end("x"), end("y"))
			r := visibility.Of(registry.ByName, v, reader(tc.masked...), started)
			if r.HiddenChoice("p") != tc.hidden || r.StepHidden("x") != tc.hidden || r.StepHidden("p") {
				t.Errorf("choice %v, step behind it %v, itself %v; want %v, %v, false", r.HiddenChoice("p"), r.StepHidden("x"), r.StepHidden("p"), tc.hidden, tc.hidden)
			}
		})
	}
}

func TestAHiddenTriggerHidesTheRun(t *testing.T) {
	when := `"on":"record.updated","when":{"any":[{"field":{"path":"/a","op":"eq","value":1}},{"not":{"field":{"path":"/salary/x","op":"eq","value":1}}}]}`
	due := `"on":"date.due","field":"due","offset":"-P1D"`
	for name, tc := range map[string]struct {
		trigger, masked string
		hidden          bool
	}{
		"when reads the field":        {when, "salary", true},
		"when reads another":          {when, "cost", false},
		"the date field":              {due, "due", true},
		"another field than the date": {due, "cost", false},
		"no condition":                {`"on":"record.created"`, "salary", false},
	} {
		t.Run(name, func(t *testing.T) {
			v := triggered(t, tc.trigger, end("x"))
			r := visibility.Of(registry.ByName, v, reader(tc.masked), started)
			if r.RunHidden != tc.hidden || r.AnyHiddenChoice != tc.hidden || r.StepHidden("x") != tc.hidden {
				t.Errorf("run %v, any choice %v, step %v; want all %v", r.RunHidden, r.AnyHiddenChoice, r.StepHidden("x"), tc.hidden)
			}
		})
	}
}

// oneWay makes the timer, which has one way out, depend on the field "salary",
// as an action step with criteria will.
func oneWay(name def.StepType) (steptype.Type, bool) {
	t, ok := registry.ByName(name)
	if name == def.TypeTimer {
		t.Reads = func(*def.Step) steptype.Reads { return steptype.Reads{Fields: []string{"/salary"}} }
	}
	return t, ok
}

func TestChainOfStarters(t *testing.T) {
	run := version(t, end("done"))
	a := version(t, timer("one_way", "two_ways"), condition("two_ways", "/salary", "x", "y"), end("x"), end("y"))
	open := version(t, condition("c", "/a", "u", "x"), update("u", "x", ""), end("x"))
	secret := triggered(t, `"on":"record.created","when":{"field":{"path":"/salary","op":"eq","value":1}}`, update("u", "x", ""), end("x"))
	mask := reader("salary")
	from := func(v *visibility.Version, step string) visibility.Starter {
		return visibility.Starter{Version: v, Step: v.StepIDs[step], Mask: mask}
	}
	for name, tc := range map[string]struct {
		chain  visibility.Chain
		hidden bool
	}{
		"no workflow started it":               {started, false},
		"not recorded":                         {visibility.Chain{}, true},
		"a step that reads nothing":            {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(open, "u")}}, false},
		"a hidden choice with one way out":     {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(a, "one_way")}}, true},
		"a hidden choice with two ways out":    {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(a, "two_ways")}}, true},
		"a step behind a hidden choice":        {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(a, "x")}}, true},
		"a run with a hidden trigger":          {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(secret, "u")}}, true},
		"one level further up":                 {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(a, "one_way"), from(open, "u")}}, true},
		"a hidden trigger, one level up":       {visibility.Chain{Recorded: true, Starters: []visibility.Starter{from(secret, "u"), from(open, "u")}}, true},
		"a version that can't be read":         {visibility.Chain{Recorded: true, Starters: []visibility.Starter{{Step: uuid.New(), Mask: mask}}}, true},
		"a step the version doesn't have":      {visibility.Chain{Recorded: true, Starters: []visibility.Starter{{Version: open, Step: uuid.New(), Mask: mask}}}, true},
		"a record type the reader has no mask": {visibility.Chain{Recorded: true, Starters: []visibility.Starter{{Version: open, Step: open.StepIDs["u"]}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if r := visibility.Of(oneWay, run, mask, tc.chain); r.RunHidden != tc.hidden || r.StepHidden("done") != tc.hidden {
				t.Errorf("run hidden %v, step hidden %v, want %v", r.RunHidden, r.StepHidden("done"), tc.hidden)
			}
		})
	}
}

func TestAChoiceWithOneWayOut(t *testing.T) {
	v := version(t, timer("one_way", "x"), end("x"))
	check(t, visibility.Of(oneWay, v, reader("salary"), started), v, []string{"x"}, []string{"one_way"})
	check(t, visibility.Of(oneWay, v, reader("cost"), started), v, nil, nil)
}

func TestWhatCannotBeResolvedIsHidden(t *testing.T) {
	v := version(t, timer("t", "x"), end("x"))
	noType := func(def.StepType) (steptype.Type, bool) { return steptype.Type{}, false }
	noReads := func(name def.StepType) (steptype.Type, bool) {
		typ, ok := registry.ByName(name)
		typ.Reads = nil
		return typ, ok
	}
	for name, types := range map[string]visibility.StepTypes{"an unknown step type": noType, "a step type without Reads": noReads} {
		t.Run(name, func(t *testing.T) {
			check(t, visibility.Of(types, v, reader(), started), v, []string{"x"}, []string{"t", "x"})
		})
	}
	t.Run("no version", func(t *testing.T) {
		if r := visibility.Of(registry.ByName, nil, reader(), started); !r.RunHidden || !r.AnyHiddenChoice || !r.StepHidden("x") {
			t.Errorf("%+v, want all hidden", r)
		}
	})
	t.Run("no policy", func(t *testing.T) {
		none := visibility.MaskOf(nil, identity.Principal{}, fixed)
		if r := visibility.Of(registry.ByName, v, none, started); !r.RunHidden {
			t.Error("the run is shown under no policy")
		}
	})
	t.Run("a policy test on another record type", func(t *testing.T) {
		v := version(t, policyTest("c", "by_state", "requester", "x", "y"), end("x"), end("y"))
		pol := policy()
		pol.EntityType = "asset"
		mask := visibility.MaskOf(pol, identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}, fixed)
		check(t, visibility.Of(registry.ByName, v, mask, started), v, []string{"x", "y"}, []string{"c"})
	})
	t.Run("a step that isn't in the version", func(t *testing.T) {
		if r := visibility.Of(registry.ByName, v, reader(), started); !r.StepHidden("ghost") {
			t.Error("an unknown step is shown")
		}
	})
}

// The mask is judged by its name, never by the type's fields, so one that
// outlives its field still hides.
func TestAMaskOutlivesItsField(t *testing.T) {
	v := version(t, update("u", "x", "y"), end("x"), end("y"))
	pol := policy("gone")
	mask := visibility.MaskOf(pol, identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}, map[string]string{"status": "state"})
	check(t, visibility.Of(registry.ByName, v, mask, started), v, []string{"x", "y"}, []string{"u"})
}

func TestOutsideUsersSeeNoChoiceOnEveryField(t *testing.T) {
	v := version(t, update("u", "x", "y"), end("x"), end("y"))
	mask := visibility.MaskOf(policy(), identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}, fixed)
	check(t, visibility.Of(registry.ByName, v, mask, started), v, []string{"x", "y"}, []string{"u"})
}

func TestMaskOfAnyone(t *testing.T) {
	v := version(t, condition("c", "/salary", "x", "y"), end("x"), end("y"))
	hidden := func(pol *authz.Policy) bool {
		return visibility.OfDefinition(registry.ByName, v.Definition, visibility.MaskOfAnyone(pol, fixed)).StepHidden("x")
	}
	if !hidden(policy("cost", "salary")) {
		t.Error("a mask on the field hides the step from nobody")
	}
	if hidden(policy("cost")) || hidden(policy()) {
		t.Error("the step is hidden without a mask on the field")
	}
	if !hidden(nil) {
		t.Error("the step is shown without a policy")
	}
}

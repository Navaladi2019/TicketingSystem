package registry_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
)

// full is one step of each type with every edge it can have.
//
//nolint:gochecknoglobals // fixed fixtures
var full = map[def.StepType]string{
	def.TypeCondition:    `{"key":"s","type":"condition","field":"/a","op":"eq","value":1,"then":"x","else":"y"}`,
	def.TypeBranch:       `{"key":"s","type":"branch","cases":[{"field":"/a","op":"eq","value":1,"next":"x"},{"field":"/b/c","op":"in","value":[2],"next":"y"}],"default":"z"}`,
	def.TypeTimer:        `{"key":"s","type":"timer","duration":"PT5M","next":"x"}`,
	def.TypeWaitSignal:   `{"key":"s","type":"wait_signal","name":"go","timeout":"PT5M","next":"x","on_timeout":"y"}`,
	def.TypeUpdateRecord: `{"key":"s","type":"update_record","set":{"a":1},"next":"x","on_rejected":"y"}`,
	def.TypeAIClassify:   aiStep(def.TypeAIClassify),
	def.TypeAIDecide:     aiStep(def.TypeAIDecide),
	def.TypeAIDraft:      aiStep(def.TypeAIDraft),
	def.TypeAgent:        aiStep(def.TypeAgent),
	def.TypeEnd:          `{"key":"s","type":"end","result":"done"}`,
}

func aiStep(typ def.StepType) string {
	return `{"key":"s","type":"` + string(typ) + `","agent":{"key":"triage","version":3},"autonomy":"act","threshold":0.9,"budget":{"max_turns":5},
		"apply":{"actions":["triage"]},"approval_timeout":"P5D","next":"x","on_rejected":"y","on_timeout":"z","on_error":"z"}`
}

// step parses one step, with an end step for every edge it names.
func step(t *testing.T, raw string) *def.Step {
	t.Helper()
	var s def.Step
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	steps, seen := []string{raw}, map[string]bool{}
	for _, e := range s.Edges() {
		if !seen[e.To] {
			seen[e.To] = true
			steps = append(steps, `{"key":"`+e.To+`","type":"end"}`)
		}
	}
	d, err := def.Parse(fmt.Appendf(nil, `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"s","steps":[%s]}`, strings.Join(steps, ",")))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := d.Step("s")
	return got
}

func fullStep(t *testing.T, typ def.StepType) *def.Step {
	t.Helper()
	raw, ok := full[typ]
	if !ok {
		t.Fatalf("no sample step of type %q: add it to full", typ)
	}
	return step(t, raw)
}

// missing lists what a step type has not declared (CI-15).
func missing(typ steptype.Type) []string {
	var out []string
	add := func(absent bool, what string) {
		if absent {
			out = append(out, what)
		}
	}
	_, err := def.StepSchema(typ.Name)
	add(err != nil, "schema")
	add(typ.Label == "" || typ.Description == "", "texts")
	add(len(typ.Form) == 0, "form")
	add(len(typ.Defaults) == 0, "defaults")
	add((typ.Decision == nil) == (typ.Directive == nil), "handler")
	guard := workerguard.DirectiveKinds()
	add((typ.Directive == nil) != (len(typ.Kinds) == 0) ||
		slices.ContainsFunc(typ.Kinds, func(k workerguard.Kind) bool { return !slices.Contains(guard, k) }), "guard rule")
	add(typ.Suspension != steptype.Held && typ.Suspension != steptype.Exempt, "suspension")
	add(typ.Reads == nil, "reads")
	return out
}

func TestEveryStepTypeIsComplete(t *testing.T) {
	want := []def.StepType{def.TypeCondition, def.TypeBranch, def.TypeTimer, def.TypeWaitSignal, def.TypeUpdateRecord,
		def.TypeAIClassify, def.TypeAIDecide, def.TypeAIDraft, def.TypeAgent, def.TypeEnd}
	var names []def.StepType
	var kinds []workerguard.Kind
	for _, typ := range registry.All() {
		names = append(names, typ.Name)
		kinds = append(kinds, typ.Kinds...)
		if m := missing(typ); len(m) > 0 {
			t.Errorf("%s lacks %q", typ.Name, m)
		}
		// S40 turns AI steps on (ADR-012 D7, release N+1).
		if typ.Publishable == typ.Name.AI() || typ.Suspension != steptype.Held {
			t.Errorf("%s: publishable %v, suspension %q; want all but the AI steps publishable, and all held", typ.Name, typ.Publishable, typ.Suspension)
		}
		if got, ok := registry.ByName(typ.Name); !ok || got.Name != typ.Name {
			t.Errorf("ByName(%s) = %q, %v", typ.Name, got.Name, ok)
		}
	}
	if !slices.Equal(names, want) {
		t.Errorf("All() = %q, want %q", names, want)
	}
	if _, ok := registry.ByName("loop"); ok {
		t.Error("ByName finds a type nobody registered")
	}
	// Every instruction the guard lets through belongs to exactly one type, but
	// the four AI types share one, and nothing sends agent_wait before S43.
	kinds = append(kinds, workerguard.KindAgentWait)
	slices.Sort(kinds)
	if n := len(kinds); n != len(slices.Compact(slices.Clone(kinds)))+3 {
		t.Errorf("two step types send the same instruction: %q", kinds)
	}
	kinds = slices.Compact(kinds)
	if got := workerguard.DirectiveKinds(); !slices.Equal(kinds, got) {
		t.Errorf("the step types send %q, the guard accepts %q", kinds, got)
	}
}

// The step types of the schema are the registered ones.
func TestTheSchemaHasNoOtherStepType(t *testing.T) {
	b, err := os.ReadFile("../../def/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Defs struct {
			Step struct {
				Properties struct {
					Type struct{ Enum []def.StepType }
				}
			}
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	var names []def.StepType
	for _, typ := range registry.All() {
		names = append(names, typ.Name)
	}
	if !slices.Equal(root.Defs.Step.Properties.Type.Enum, names) {
		t.Errorf("schema.json has %q, the registry %q", root.Defs.Step.Properties.Type.Enum, names)
	}
}

// Taking any one part away makes the completeness check name it.
func TestAnIncompleteStepTypeIsReported(t *testing.T) {
	for want, spoil := range map[string]func(*steptype.Type){
		"schema":     func(s *steptype.Type) { s.Name = "loop" },
		"texts":      func(s *steptype.Type) { s.Label = "" },
		"form":       func(s *steptype.Type) { s.Form = nil },
		"defaults":   func(s *steptype.Type) { s.Defaults = nil },
		"handler":    func(s *steptype.Type) { s.Directive = nil; s.Kinds = nil },
		"guard rule": func(s *steptype.Type) { s.Kinds = []workerguard.Kind{"teleport"} },
		"suspension": func(s *steptype.Type) { s.Suspension = "" },
		"reads":      func(s *steptype.Type) { s.Reads = nil },
	} {
		typ, _ := registry.ByName(def.TypeTimer)
		spoil(&typ)
		if got := missing(typ); !slices.Equal(got, []string{want}) {
			t.Errorf("without its %s the check reports %q", want, got)
		}
	}
}

// Each instruction is of a declared kind and holds exactly the ids of the
// step's own edges.
func TestDirectives(t *testing.T) {
	ids := map[string]uuid.UUID{}
	idOf := func(key string) (*uuid.UUID, error) {
		id, ok := ids[key]
		if !ok {
			id = uuid.New()
			ids[key] = id
		}
		return &id, nil
	}
	at := func(key string) *uuid.UUID { id, _ := idOf(key); return id }
	self := *at("s")
	for _, tc := range []struct {
		raw  string
		want workerguard.Directive
	}{
		{full[def.TypeTimer], workerguard.Directive{Step: self, Kind: workerguard.KindTimer, WaitSeconds: 300, Next: at("x")}},
		{full[def.TypeWaitSignal], workerguard.Directive{Step: self, Kind: workerguard.KindWaitSignal, WaitSeconds: 300, Next: at("x"), OnTimeout: at("y"), Signal: at("signal:go")}},
		{`{"key":"s","type":"update_record","set":{"a":1},"next":"x"}`, workerguard.Directive{Step: self, Kind: workerguard.KindUpdateRecord, Next: at("x")}},
		{full[def.TypeUpdateRecord], workerguard.Directive{Step: self, Kind: workerguard.KindApply}},
		// Neither the agent, its limits nor its approval time go into a history.
		{full[def.TypeAIClassify], workerguard.Directive{Step: self, Kind: workerguard.KindAgent}},
		{full[def.TypeAIDecide], workerguard.Directive{Step: self, Kind: workerguard.KindAgent}},
		{full[def.TypeAIDraft], workerguard.Directive{Step: self, Kind: workerguard.KindAgent}},
		{full[def.TypeAgent], workerguard.Directive{Step: self, Kind: workerguard.KindAgent}},
		{full[def.TypeEnd], workerguard.Directive{Step: self, Kind: workerguard.KindEnd}},
	} {
		s := step(t, tc.raw)
		typ, _ := registry.ByName(s.Type)
		got, err := typ.Directive(s, idOf)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v (%v), want %+v", tc.raw, got, err, tc.want)
		}
		if !slices.Contains(typ.Kinds, got.Kind) {
			t.Errorf("%s sends %q, which it does not declare", s.Type, got.Kind)
		}
		// An id the version lacks refuses the step, whichever id it is.
		for key := range ids {
			lacks := func(k string) (*uuid.UUID, error) {
				if k == key {
					return nil, os.ErrNotExist
				}
				return idOf(k)
			}
			d, err := typ.Directive(s, lacks)
			needed := reflect.DeepEqual(d, workerguard.Directive{})
			if (err != nil) != needed {
				t.Errorf("%s without the id of %q: %+v, %v", s.Type, key, d, err)
			}
			if key == "s" && err == nil {
				t.Errorf("%s without its own id was not refused", s.Type)
			}
		}
	}
}

func TestReads(t *testing.T) {
	policy := `{"key":"s","type":"condition","policy":{"entity_type":"incident","name":"edit"},"who":"assignee","op":"write","then":"x","else":"y"}`
	for raw, want := range map[string]steptype.Reads{
		full[def.TypeCondition]:    {Fields: []string{"/a"}},
		policy:                     {Policy: &def.PolicyRef{EntityType: "incident", Name: "edit"}},
		full[def.TypeBranch]:       {Fields: []string{"/a", "/b/c"}},
		full[def.TypeTimer]:        {},
		full[def.TypeWaitSignal]:   {},
		full[def.TypeUpdateRecord]: {AllFields: true},
		`{"key":"s","type":"update_record","set":{"a":1},"next":"x"}`: {},
		full[def.TypeEnd]: {},
		// ADR-012-A3 P11, P15: the agent reads the whole ticket.
		full[def.TypeAIClassify]: {AllFields: true},
		full[def.TypeAIDecide]:   {AllFields: true},
		full[def.TypeAIDraft]:    {AllFields: true},
		full[def.TypeAgent]:      {AllFields: true},
	} {
		s := step(t, raw)
		typ, _ := registry.ByName(s.Type)
		if got := typ.Reads(s); !reflect.DeepEqual(got, want) {
			t.Errorf("%s reads %+v, want %+v", raw, got, want)
		}
	}
}

// ADR-012-A3 P15: a condition on applied depends on every field, as the AI step
// does, and goes by the answer it is given.
func TestConditionOnApplied(t *testing.T) {
	d, err := def.Parse(fmt.Appendf(nil, `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"s","steps":[%s,
		{"key":"x","type":"end"},{"key":"y","type":"end"},{"key":"z","type":"condition","applied":"s","then":"yes","else":"no"},{"key":"yes","type":"end"},{"key":"no","type":"end"}]}`, full[def.TypeAgent]))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := d.Step("z")
	typ, _ := registry.ByName(s.Type)
	if got := typ.Reads(s); !reflect.DeepEqual(got, steptype.Reads{AllFields: true}) {
		t.Errorf("reads %+v, want every field", got)
	}
	for answer, want := range map[bool]string{true: "yes", false: "no"} {
		if got := typ.Decide(s, map[string]any{"a": 1}, answer); got != want {
			t.Errorf("applied %v goes to %q, want %q", answer, got, want)
		}
	}
	if !slices.Contains(typ.ReadOnlyIf, "/applied") {
		t.Error("the form has no control for applied, so the step must be read-only")
	}
}

func TestDecisions(t *testing.T) {
	policy := `{"key":"s","type":"condition","policy":{"entity_type":"incident","name":"edit"},"who":"assignee","op":"write","then":"x","else":"y"}`
	for _, tc := range []struct {
		name, raw, record string
		policyHolds       bool
		want              string
	}{
		{"condition holds", full[def.TypeCondition], `{"a":1}`, false, "x"},
		{"condition fails, whatever the policy says", full[def.TypeCondition], `{"a":2}`, true, "y"},
		{"policy holds", policy, `{}`, true, "x"},
		{"policy fails", policy, `{"a":1}`, false, "y"},
		{"first case", full[def.TypeBranch], `{"a":1,"b":{"c":2}}`, false, "x"},
		{"second case, nested field", full[def.TypeBranch], `{"b":{"c":2}}`, false, "y"},
		{"no case", full[def.TypeBranch], `{"b":2}`, false, "z"},
	} {
		s := step(t, tc.raw)
		typ, _ := registry.ByName(s.Type)
		var record map[string]any
		if err := json.Unmarshal([]byte(tc.record), &record); err != nil {
			t.Fatal(err)
		}
		if got := typ.Decide(s, record, tc.policyHolds); got != tc.want {
			t.Errorf("%s: goes to %q, want %q", tc.name, got, tc.want)
		}
	}
}

// --- the form contract ---------------------------------------------------------

// described is what a client sees of each type, decoded from its JSON.
type described struct {
	steptype.Description
	schema map[string]any
	sample *def.Step
}

func describeAll(t *testing.T) []described {
	t.Helper()
	var out []described
	for _, typ := range registry.All() {
		d, err := typ.Describe()
		if err != nil {
			t.Fatal(err)
		}
		x := described{Description: d, sample: fullStep(t, typ.Name)}
		if err := json.Unmarshal(d.Schema, &x.schema); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

// child is the subschema of node for one pointer token, * being any item. ok is
// false if the schema has no such property.
func child(root, node map[string]any, token string) (map[string]any, bool) {
	if ref, ok := node["$ref"].(string); ok {
		target, _ := root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		return child(root, target, token)
	}
	if token == "*" {
		items, ok := node["items"].(map[string]any)
		return items, ok
	}
	props, _ := node["properties"].(map[string]any)
	switch p := props[token].(type) {
	case map[string]any:
		return p, true
	case bool: // described elsewhere in the schema
		return map[string]any{}, p
	}
	return nil, false
}

func exists(root, node map[string]any, path string) (map[string]any, bool) {
	ok := strings.HasPrefix(path, "/")
	for tok := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		if ok {
			node, ok = child(root, node, tok)
		}
	}
	return node, ok
}

// uncovered lists the properties of node that no control edits.
func uncovered(root, node map[string]any, form []steptype.Control) []string {
	if ref, ok := node["$ref"].(string); ok {
		target, _ := root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		return uncovered(root, target, form)
	}
	var out []string
	props, _ := node["properties"].(map[string]any)
	for name := range props {
		if !slices.ContainsFunc(form, func(c steptype.Control) bool { return c.Path == "/"+name }) {
			out = append(out, name)
		}
	}
	for _, c := range form {
		if list, ok := exists(root, node, c.Path); ok && c.Control == steptype.ControlList {
			item, _ := child(root, list, "*")
			for _, name := range uncovered(root, item, c.Items) {
				out = append(out, strings.TrimPrefix(c.Path, "/")+"/*/"+name)
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestFormPathsExistInTheSchema(t *testing.T) {
	for _, d := range describeAll(t) {
		var check func(node map[string]any, form []steptype.Control)
		check = func(node map[string]any, form []steptype.Control) {
			for _, c := range form {
				paths := []string{c.Path}
				if c.FieldPath != "" {
					paths = append(paths, c.FieldPath)
				}
				if c.ManyIf != nil {
					paths = append(paths, c.ManyIf.Path)
				}
				for _, p := range paths {
					if _, ok := exists(d.schema, node, p); !ok {
						t.Errorf("%s: control %q names %s, which the schema does not have", d.Type, c.Label, p)
					}
				}
				if c.Control == steptype.ControlList {
					list, _ := exists(d.schema, node, c.Path)
					item, ok := child(d.schema, list, "*")
					if !ok {
						t.Errorf("%s: %s is no list", d.Type, c.Path)
					}
					check(item, c.Items)
				}
			}
		}
		check(d.schema, d.Form)
		for _, p := range d.ReadOnlyIf {
			if _, ok := exists(d.schema, d.schema, p); !ok {
				t.Errorf("%s: read_only_if names %s, which the schema does not have", d.Type, p)
			}
		}
		for _, w := range d.WaysOut {
			if _, ok := exists(d.schema, d.schema, w.Path); !ok {
				t.Errorf("%s: way out %s is not in the schema", d.Type, w.Path)
			}
		}
	}
}

func TestEveryPropertyHasAControl(t *testing.T) {
	for _, d := range describeAll(t) {
		want := []string{"key", "type"}
		for _, p := range d.ReadOnlyIf {
			want = append(want, strings.TrimPrefix(p, "/"))
			if p == "/policy" {
				want = append(want, "who") // the schema allows it only with policy
			}
		}
		slices.Sort(want)
		if got := uncovered(d.schema, d.schema, d.Form); !slices.Equal(got, want) {
			t.Errorf("%s: no control for %q, want exactly %q", d.Type, got, want)
		}
	}
}

func TestWaysOutAreTheEdges(t *testing.T) {
	number := regexp.MustCompile(`/[0-9]+(/|$)`)
	for _, d := range describeAll(t) {
		var got, want []string
		for _, w := range d.WaysOut {
			got = append(got, w.Path)
		}
		for _, e := range d.sample.Edges() {
			if p := number.ReplaceAllString(e.Field, "/*$1"); !slices.Contains(want, p) {
				want = append(want, p)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: ways_out %q, the edges are %q", d.Type, got, want)
		}
	}
}

func TestDefaultsHaveNoUnknownProperty(t *testing.T) {
	for _, d := range describeAll(t) {
		var check func(node map[string]any, at string, v any)
		check = func(node map[string]any, at string, v any) {
			switch v := v.(type) {
			case map[string]any:
				for name, x := range v {
					next, ok := child(d.schema, node, name)
					if !ok {
						t.Errorf("%s: defaults have %s/%s, which the schema does not", d.Type, at, name)
						continue
					}
					check(next, at+"/"+name, x)
				}
			case []any:
				item, ok := child(d.schema, node, "*")
				if !ok {
					t.Errorf("%s: defaults have a list at %s", d.Type, at)
				}
				for _, x := range v {
					check(item, at+"/*", x)
				}
			}
		}
		var defaults map[string]any
		if err := json.Unmarshal(d.Defaults, &defaults); err != nil {
			t.Fatalf("%s: defaults: %v", d.Type, err)
		}
		check(d.schema, "", defaults)
	}
}

// The JSON the builder gets, except the schema, is the contract of TICK-1881.
func TestDescriptionsAreTheContract(t *testing.T) {
	b, err := os.ReadFile("testdata/step-types.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []map[string]any
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	all := describeAll(t)
	if len(all) != len(want) {
		t.Fatalf("%d step types, want %d", len(all), len(want))
	}
	for i, d := range all {
		b, err := json.Marshal(d.Description)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["schema"].(map[string]any); !ok {
			t.Errorf("%s has no schema", d.Type)
		}
		delete(got, "schema")
		if !reflect.DeepEqual(got, want[i]) {
			g, _ := json.MarshalIndent(got, "", "  ")
			w, _ := json.MarshalIndent(want[i], "", "  ")
			t.Errorf("%s is\n%s\nwant\n%s", d.Type, g, w)
		}
	}
}

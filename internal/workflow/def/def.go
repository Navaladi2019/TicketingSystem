// Package def is the workflow definition format v1, "nava.workflow/v1"
// (P3-20, PLAN-003 D-3-11, D-3-12, D-3-15): the JSON Schema in schema.json,
// the Go validator Parse, the duration parser and AssignStepIDs.
//
// It is pure Go with no Temporal import, so the interpreter (P3-22a), the
// publish path (P3-41) and the Epic 12 canvas can all depend on it.
//
// A definition holds literals only: no expressions, and no field reference in
// a duration, a timeout or an edge, so a wait length or a path can never carry
// record data (TICK-363).
package def

import (
	"bytes"
	_ "embed" // schema.json is the shape contract
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// Format is the only accepted value of a definition's "format".
const Format = "nava.workflow/v1"

// MaxSteps bounds the number of steps in one definition.
const MaxSteps = 200

// maxCases bounds the number of cases of one branch step (also in schema.json).
const maxCases = 50

// maxActions bounds the actions of one AI step (also in schema.json).
const maxActions = 20

// schemaURL is the $id of schema.json. It is never fetched.
const schemaURL = "https://nava.local/schemas/workflow/v1/schema.json"

//go:embed schema.json
var schemaJSON []byte

// Trigger events.
const (
	OnRecordCreated = "record.created"
	OnRecordUpdated = "record.updated"
	// OnDateDue starts the workflow when the record's date Field plus Offset
	// is today (ADR-019 D11).
	OnDateDue = "date.due"
)

// Triggers returns every trigger event. The CHECK
// workflow_definition_versions_trigger_on_check mirrors it exactly
// (TestP1902TriggerAndAuditChecks).
func Triggers() []string { return []string{OnRecordCreated, OnRecordUpdated, OnDateDue} }

// MaxOffsetDays bounds a date.due offset either way (ADR-019 D11).
const MaxOffsetDays = 3650

// StepType is the closed set of step types in v1.
type StepType string

// Step types.
const (
	TypeCondition    StepType = "condition"
	TypeBranch       StepType = "branch"
	TypeTimer        StepType = "timer"
	TypeWaitSignal   StepType = "wait_signal"
	TypeUpdateRecord StepType = "update_record"
	TypeEnd          StepType = "end"
)

// Op is a comparison operator.
type Op string

// Comparison operators.
const (
	OpEq Op = "eq"
	OpNe Op = "ne"
	OpIn Op = "in"
)

// Definition is a parsed, validated workflow definition.
type Definition struct {
	Format  string  `json:"format"`
	Trigger Trigger `json:"trigger"`
	Start   string  `json:"start"`
	Steps   []Step  `json:"steps"`

	index map[string]int
	// malformed holds each step Check left out, with its key, type and edges
	// as far as they have the right shape. unsure says that one of them may
	// have an edge that is not known. Both are unset in a definition that
	// Parse returns.
	malformed []Step
	unsure    bool
}

// Trigger names what starts the workflow: a record event or a due date
// (ADR-019 D10, D11).
type Trigger struct {
	On     string `json:"on"`
	Entity string `json:"entity"`
	// When, if set, must hold for the record or the workflow does not start
	// (ADR-019 D7, D10).
	When *condition.Node `json:"when,omitempty"`
	// Field and Offset are set for date.due only: the top-level date property
	// of the entity and the ISO 8601 day offset from it ("-P30D" is 30 days
	// before).
	Field  string `json:"field,omitempty"`
	Offset string `json:"offset,omitempty"`

	offsetDays int
}

// OffsetDays is Offset in days, within ±MaxOffsetDays; 0 for every trigger
// but date.due.
func (t *Trigger) OffsetDays() int { return t.offsetDays }

// triggerDoc is a trigger as stored, before when and the offset are parsed.
type triggerDoc struct {
	On     string          `json:"on"`
	Entity string          `json:"entity"`
	When   json.RawMessage `json:"when"`
	Field  string          `json:"field"`
	Offset string          `json:"offset"`
}

// UnmarshalJSON parses when and the offset as Parse does, so a plain decode
// of a stored trigger never drops either (TICK-1576): a bad when or offset is
// an *ErrInvalidDefinition with every pointer. It does not run the schema;
// only Parse does.
func (t *Trigger) UnmarshalJSON(b []byte) error {
	var v triggerDoc
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	var bad condition.Problems
	tr := v.trigger(&bad)
	if list := bad.List(); len(list) > 0 {
		return refused(list)
	}
	*t = tr
	return nil
}

// offsetPattern is schema.json's offset pattern.
var offsetPattern = regexp.MustCompile(`^[+-]?P(0|[1-9][0-9]{0,3})D$`)

// trigger parses when and the offset and adds the problems to bad. A when
// problem is condition.Parse's, with "/trigger/when" before
// its pointer.
func (v triggerDoc) trigger(bad *condition.Problems) Trigger {
	t := Trigger{On: v.On, Entity: v.Entity, Field: v.Field, Offset: v.Offset}
	if v.When != nil {
		n, problems := condition.Parse(v.When)
		for _, p := range problems {
			bad.Add("/trigger/when"+p.Pointer, p.Rule)
		}
		if len(problems) == 0 {
			t.When = &n
		}
	}
	if t.On == OnDateDue {
		n, ok := parseOffset(t.Offset)
		if !ok {
			bad.Add("/trigger/offset", condition.RuleInvalid)
		}
		t.offsetDays = n
	}
	return t
}

// parseOffset reads a date trigger's offset in days, 0 when it is not ok.
func parseOffset(s string) (days int, ok bool) {
	m := offsetPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1]) // at most four digits
	if n > MaxOffsetDays {
		return 0, false
	}
	if strings.HasPrefix(s, "-") {
		n = -n
	}
	return n, true
}

// ValidOffset says whether a date trigger may have the offset s.
func ValidOffset(s string) bool {
	_, ok := parseOffset(s)
	return ok
}

// Condition compares one record field with a literal (see Holds).
type Condition struct {
	Field string          `json:"field,omitempty"` // JSON Pointer into the record
	Op    Op              `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// PolicyRef names an access policy by (entity type key, policy name)
// (ADR-010 D9). It is a literal; Parse does not check that the policy exists,
// references resolve at run time.
type PolicyRef struct {
	EntityType string `json:"entity_type"`
	Name       string `json:"name"`
}

// Who values of a policy test: whose access the test asks about.
const (
	WhoRequester = "requester"
	WhoAssignee  = "assignee"
)

// Ops of a policy test (Step.Op when Step.Policy is set).
const (
	OpRead  Op = "read"
	OpWrite Op = "write"
)

// Case is one arm of a branch step. A branch evaluates its cases in array
// order with Holds; the first case that holds wins and its Next is taken. When
// no case holds, the branch takes Default.
type Case struct {
	Condition
	Next string `json:"next"`
}

// Step is one step. Which fields are set depends on Type; schema.json allows
// no others.
type Step struct {
	Key  string   `json:"key"`
	Type StepType `json:"type"`

	// condition
	Condition
	Then string `json:"then,omitempty"`
	Else string `json:"else,omitempty"`
	// Policy, Who and Op (OpRead or OpWrite) form the named-policy test: set
	// instead of Field and Value. Holds does not evaluate it.
	Policy *PolicyRef `json:"policy,omitempty"`
	Who    string     `json:"who,omitempty"`
	// Applied is the key of an AI step: the condition holds if at least one of
	// that step's actions ran (ADR-012-A3 P15). Set instead of the other tests.
	// Holds does not evaluate it.
	Applied string `json:"applied,omitempty"`

	// branch
	Cases   []Case `json:"cases,omitempty"`
	Default string `json:"default,omitempty"`

	// timer
	Duration string `json:"duration,omitempty"`

	// wait_signal
	Name      string `json:"name,omitempty"`
	Timeout   string `json:"timeout,omitempty"`
	OnTimeout string `json:"on_timeout,omitempty"`

	// update_record
	Set map[string]json.RawMessage `json:"set,omitempty"`
	// OnRejected, if set, is where the run goes on when the change is refused
	// (ADR-024 D14). Without it a refused change fails the run. An AI step
	// always has it: a person rejected what the AI proposed.
	OnRejected string `json:"on_rejected,omitempty"`

	// ai_classify, ai_decide, ai_draft, agent (ai.go). Their ways out are Next,
	// OnRejected, OnTimeout and OnError.
	Agent     *AgentRef `json:"agent,omitempty"`
	Autonomy  Autonomy  `json:"autonomy,omitempty"` // see AutonomyOrDefault
	Threshold *float64  `json:"threshold,omitempty"`
	Budget    *Budget   `json:"budget,omitempty"` // see Limits
	// Apply lists the actions the step may propose.
	Apply           *ApplyActions `json:"apply,omitempty"`
	ApprovalTimeout string        `json:"approval_timeout,omitempty"` // see ApprovalSeconds
	OnError         string        `json:"on_error,omitempty"`

	// Result, on an end step, is the key of the run's business result
	// (ADR-024 D12). The interpreter ignores it.
	Result string `json:"result,omitempty"`

	// timer, wait_signal (on signal), update_record, the AI steps
	Next string `json:"next,omitempty"`

	waitSeconds     int32
	approvalSeconds int32
	pos             int  // position in the submitted steps
	malformed       bool // the schema has a problem with the step
}

// Position is the step's place in the submitted list of steps.
func (s *Step) Position() int { return s.pos }

// WaitSeconds is the timer duration or the wait_signal timeout in seconds,
// within [MinWaitSeconds, MaxWaitSeconds]; 0 for every other type.
func (s *Step) WaitSeconds() int32 { return s.waitSeconds }

// Edge is one out-edge of a step: the JSON pointer of the field that names it
// (relative to the step) and the target key.
type Edge struct {
	Field string // "/next", "/then", "/else", "/cases/0/next", "/default", "/on_timeout", "/on_rejected", "/on_error"
	To    string
}

// Edges returns the step's out-edges in a fixed order. An end step has none.
func (s *Step) Edges() []Edge {
	var out []Edge
	switch s.Type {
	case TypeCondition:
		out = append(out, Edge{"/then", s.Then}, Edge{"/else", s.Else})
	case TypeBranch:
		for i, c := range s.Cases {
			out = append(out, Edge{fmt.Sprintf("/cases/%d/next", i), c.Next})
		}
		out = append(out, Edge{"/default", s.Default})
	case TypeTimer:
		out = append(out, Edge{"/next", s.Next})
	case TypeUpdateRecord:
		out = append(out, Edge{"/next", s.Next})
		if s.OnRejected != "" {
			out = append(out, Edge{"/on_rejected", s.OnRejected})
		}
	case TypeWaitSignal:
		out = append(out, Edge{"/next", s.Next}, Edge{"/on_timeout", s.OnTimeout})
	case TypeAIClassify, TypeAIDecide, TypeAIDraft, TypeAgent:
		out = append(out, Edge{"/next", s.Next}, Edge{"/on_rejected", s.OnRejected}, Edge{"/on_timeout", s.OnTimeout}, Edge{"/on_error", s.OnError})
	case TypeEnd:
	}
	return out
}

// Step returns the step with the given key.
func (d *Definition) Step(key string) (*Step, bool) {
	i, ok := d.index[key]
	if !ok {
		return nil, false
	}
	return &d.Steps[i], true
}

// SignalNames returns the distinct wait_signal names, sorted.
func (d *Definition) SignalNames() []string {
	seen := map[string]struct{}{}
	for i := range d.Steps {
		if d.Steps[i].Type == TypeWaitSignal {
			seen[d.Steps[i].Name] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Rules of a problem beside condition.RuleInvalid and
// condition.RuleNotAvailable (ADR-024 D1).
const (
	RuleLoop               = "loop"                  // the edge closes a loop
	RuleUnreachable        = "unreachable"           // no way leads from start to the step
	RuleMissingTarget      = "missing_target"        // start, an edge or applied names no step
	RuleDurationOutOfRange = "duration_out_of_range" // a wait below 1 second or over 30 days
	RuleDuplicateKey       = "duplicate_key"         // an earlier step has the key
	RuleRequired           = condition.RuleRequired  // the property is missing
)

// ErrInvalidDefinition is returned by Parse. Paths are RFC 6901 JSON pointers
// into the submitted definition, sorted and without duplicates; "" is the
// whole document. It carries no definition or record values.
type ErrInvalidDefinition struct {
	Paths []string

	// rules holds the rule of each path whose rule is not "invalid".
	rules map[string]string
}

// Rule is the rule the path broke, one of the constants above.
func (e *ErrInvalidDefinition) Rule(path string) string {
	if r, ok := e.rules[path]; ok {
		return r
	}
	return condition.RuleInvalid
}

func (e *ErrInvalidDefinition) Error() string {
	quoted := make([]string, len(e.Paths))
	for i, p := range e.Paths {
		quoted[i] = fmt.Sprintf("%q", p)
	}
	return "workflow definition: invalid at " + strings.Join(quoted, ", ")
}

// refused is the error for the problems of a condition.Problems.
func refused(problems []condition.Problem) *ErrInvalidDefinition {
	e := &ErrInvalidDefinition{rules: map[string]string{}}
	for _, p := range problems {
		e.Paths = append(e.Paths, p.Pointer)
		if p.Rule != condition.RuleInvalid {
			e.rules[p.Pointer] = p.Rule
		}
	}
	return e
}

// Parse validates b against schema.json, then checks the step graph: unique
// keys, every edge and start naming a known key, no cycle, every step
// reachable from start, and duration bounds. It returns *ErrInvalidDefinition
// on any failure. It validates keys and literals only: the update_record.set
// check against the entity schema is a publish-time check (P3-41).
func Parse(b []byte) (*Definition, error) {
	d, problems, err := Check(b)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, refused(problems)
	}
	return d, nil
}

// Check is Parse for a definition that may be unfinished. It returns the
// problems of every check, sorted by pointer, one for each pointer and within
// the limits of condition.Problems, and a Definition with the parts whose shape is right: the steps, and the members of the trigger. A
// part of the wrong shape is left out and does not stop the checks of the
// others. Only a definition without problems may be run or stored.
func Check(b []byte) (*Definition, []condition.Problem, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return &Definition{}, []condition.Problem{{Rule: condition.RuleInvalid}}, nil
	}
	sch, err := compileSchema()
	if err != nil {
		return nil, nil, err
	}
	prepare(doc)
	var bad condition.Problems
	// broken holds each pointer the schema has a problem with and every pointer
	// above it. Unlike bad it has them all.
	broken := map[string]bool{}
	if err := sch.Validate(doc); err != nil {
		ve, ok := errors.AsType[*jsonschema.ValidationError](err)
		if !ok {
			return nil, nil, fmt.Errorf("workflow definition: validate: %w", err)
		}
		leafProblems(ve, func(pointer, rule string) {
			bad.Add(pointer, rule)
			for at := pointer; !broken[at]; at = at[:strings.LastIndexByte(at, '/')] {
				broken[at] = true
				if at == "" {
					break
				}
			}
		})
	}
	// The schema's problems come first: at one pointer they win.
	d, err := decode(b, broken, &bad)
	if err != nil {
		// The schema accepted the part, so this is a bug in the Go types.
		return nil, nil, fmt.Errorf("workflow definition: decode: %w", err)
	}
	unstorable(b, &bad)
	d.check(&bad)
	return d, bad.List(), nil
}

// prepare makes doc safe to check. It shortens a list of steps, cases or actions
// that is too long to one more than it may have: the schema still refuses it,
// but does not make a list of what is wrong with each of up to a million items.
// It also takes out the numbers the schema library can't compare
// (refuseHugeNumbers).
func prepare(doc any) {
	m, _ := doc.(map[string]any)
	steps, _ := m["steps"].([]any)
	if len(steps) > MaxSteps {
		steps = steps[:MaxSteps+1]
		m["steps"] = steps
	}
	for _, s := range steps {
		step, _ := s.(map[string]any)
		if cases, _ := step["cases"].([]any); len(cases) > maxCases {
			step["cases"] = cases[:maxCases+1]
		}
		apply, _ := step["apply"].(map[string]any)
		if actions, _ := apply["actions"].([]any); len(actions) > maxActions {
			apply["actions"] = actions[:maxActions+1]
		}
		refuseHugeNumbers(step)
	}
}

// decode reads the parts of b that the schema has no problem with: those not in
// refused. The
// trigger is decoded raw, not by Trigger.UnmarshalJSON, so a bad when or
// offset is reported with every other problem instead of failing the decode.
func decode(b []byte, refused map[string]bool, bad *condition.Problems) (*Definition, error) {
	d := &Definition{}
	var doc map[string]json.RawMessage
	if json.Unmarshal(b, &doc) != nil {
		return d, nil // no object, which is a problem already
	}
	for name, to := range map[string]*string{"format": &d.Format, "start": &d.Start} {
		if raw, ok := doc[name]; ok && !refused["/"+name] {
			if err := json.Unmarshal(raw, to); err != nil {
				return nil, err
			}
		}
	}

	var members map[string]json.RawMessage
	_ = json.Unmarshal(doc["trigger"], &members) // no object is a problem already
	for name := range members {
		if refused["/trigger/"+escape(name)] {
			delete(members, name)
		}
	}
	raw, err := json.Marshal(members)
	if err != nil {
		return nil, err
	}
	var t triggerDoc
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, err
	}
	d.Trigger = t.trigger(bad)

	var steps []json.RawMessage
	_ = json.Unmarshal(doc["steps"], &steps) // no array is a problem already
	if len(steps) > MaxSteps {
		return d, nil
	}
	for i, raw := range steps {
		s := Step{pos: i}
		if refused[fmt.Sprintf("/steps/%d", i)] {
			m, sure := decodeMalformed(raw, i, refused)
			d.malformed = append(d.malformed, m)
			d.unsure = d.unsure || !sure
			continue
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		d.Steps = append(d.Steps, s)
	}
	return d, nil
}

// decodeMalformed reads the key, the type and the edges of step i, which has
// the wrong shape somewhere. An edge that has it is left empty. sure is false
// if the step may have an edge that is not known.
func decodeMalformed(raw json.RawMessage, i int, refused map[string]bool) (s Step, sure bool) {
	s = Step{pos: i, malformed: true}
	at := fmt.Sprintf("/steps/%d", i)
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return s, false
	}
	// A key of the wrong shape is read too: it is not taken for a missing one.
	_ = json.Unmarshal(m["key"], &s.Key)
	sure = true
	if refused[at+"/type"] || json.Unmarshal(m["type"], &s.Type) != nil {
		return s, false
	}
	for name, to := range map[string]*string{"then": &s.Then, "else": &s.Else, "default": &s.Default, "next": &s.Next,
		"on_timeout": &s.OnTimeout, "on_rejected": &s.OnRejected, "on_error": &s.OnError} {
		if v, ok := m[name]; ok && (refused[at+"/"+name] || json.Unmarshal(v, to) != nil) {
			*to = ""
			// The others are required, and seen below.
			sure = sure && (name != "on_rejected" || s.Type != TypeUpdateRecord)
		}
	}
	var cases []map[string]json.RawMessage
	if s.Type == TypeBranch && (json.Unmarshal(m["cases"], &cases) != nil || len(cases) == 0) {
		sure = false // a branch without a case is not finished
	}
	if len(cases) > maxCases {
		cases, sure = cases[:maxCases], false
	}
	for j, c := range cases {
		var to string
		if refused[fmt.Sprintf("%s/cases/%d/next", at, j)] || json.Unmarshal(c["next"], &to) != nil {
			to = ""
		}
		s.Cases = append(s.Cases, Case{Next: to})
	}
	for _, e := range s.Edges() {
		sure = sure && e.To != ""
	}
	return s, sure
}

// compileSchema compiles the embedded schema with a loader that refuses every
// URL (D-3-18), so nothing outside schema.json and the 2020-12 meta-schema is
// ever read. A new Compiler per call keeps Parse free of shared state.
func compileSchema() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, fmt.Errorf("workflow definition: embedded schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(denyAll{})
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("workflow definition: embedded schema: %w", err)
	}
	sch, err := c.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("workflow definition: embedded schema: %w", err)
	}
	return sch, nil
}

type denyAll struct{}

func (denyAll) Load(url string) (any, error) {
	return nil, fmt.Errorf("workflow definition: schema loading is disabled (%s)", url)
}

// leafProblems calls fail for every leaf validation error. A missing or extra
// property is reported at the property itself, so a wait_signal without a
// timeout points at ".../timeout".
func leafProblems(ve *jsonschema.ValidationError, fail func(pointer, rule string)) {
	if len(ve.Causes) > 0 {
		for _, c := range ve.Causes {
			leafProblems(c, fail)
		}
		return
	}
	base := pointer(ve.InstanceLocation)
	at := func(names []string, rule string) {
		for _, n := range names {
			fail(base+"/"+escape(n), rule)
		}
	}
	switch k := ve.ErrorKind.(type) {
	case *kind.Required:
		at(k.Missing, RuleRequired)
	case *kind.AdditionalProperties:
		at(k.Properties, condition.RuleInvalid)
	default:
		fail(base, condition.RuleInvalid)
	}
}

func pointer(tokens []string) string {
	var sb strings.Builder
	for _, t := range tokens {
		sb.WriteByte('/')
		sb.WriteString(escape(t))
	}
	return sb.String()
}

func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// check runs the graph and duration rules on the steps whose shape is right
// and adds every violation to bad.
//
// The graph rules need a sure key for every step, so a bad or duplicate key
// stops them. They also follow the known edges of the steps whose shape is
// wrong. An edge without a target is reported once and then ignored.
// Reachability needs every edge: while one is not known it is not checked, or
// it would name steps that are not lost.
func (d *Definition) check(bad *condition.Problems) {
	if len(d.Steps) > MaxSteps { // also in schema.json; kept so the Go type never trusts it
		bad.Add("/steps", condition.RuleInvalid)
		return
	}
	fail := func(s *Step, field, rule string) {
		bad.Add(fmt.Sprintf("/steps/%d%s", s.pos, field), rule)
	}

	d.index = make(map[string]int, len(d.Steps))
	first := map[string]int{} // position of the first step with each key
	all := make([]*Step, 0, len(d.Steps)+len(d.malformed))
	for i := range d.Steps {
		all = append(all, &d.Steps[i])
	}
	for i := range d.malformed {
		all = append(all, &d.malformed[i])
	}
	slices.SortStableFunc(all, func(a, b *Step) int { return a.pos - b.pos })
	if len(all) == 0 {
		return // the schema has said that there are none
	}
	sure := true
	for _, s := range all {
		switch _, dup := first[s.Key]; {
		case !validKey(s.Key):
			if !s.malformed { // the schema has said it of a malformed step
				fail(s, "/key", condition.RuleInvalid)
			}
			sure = false
		case dup:
			fail(s, "/key", RuleDuplicateKey)
			sure = false
		default:
			first[s.Key] = s.pos
		}
	}
	for i := range d.Steps {
		if s := &d.Steps[i]; first[s.Key] == s.pos {
			d.index[s.Key] = i
		}
	}

	for i := range d.Steps {
		s := &d.Steps[i]
		field, wait, seconds := "", "", &s.waitSeconds
		switch s.Type {
		case TypeTimer:
			field, wait = "/duration", s.Duration
		case TypeWaitSignal:
			field, wait = "/timeout", s.Timeout
		case TypeAIClassify, TypeAIDecide, TypeAIDraft, TypeAgent:
			if s.ApprovalTimeout == "" {
				continue
			}
			field, wait, seconds = "/approval_timeout", s.ApprovalTimeout, &s.approvalSeconds
		case TypeCondition, TypeBranch, TypeUpdateRecord, TypeEnd:
			continue
		}
		n, err := ParseDuration(wait)
		*seconds = n
		if err != nil {
			rule := RuleDurationOutOfRange
			if wait == "" || wait == "P" || strings.HasSuffix(wait, "T") { // schema.json accepts the last two
				rule = condition.RuleInvalid
			}
			fail(s, field, rule)
		}
	}
	if !sure {
		return
	}

	g := graph{steps: all, index: make(map[string]int, len(all))}
	for i, s := range all {
		g.index[s.Key] = i
		for _, e := range s.Edges() {
			if _, ok := first[e.To]; !ok && (e.To != "" || !s.malformed) {
				fail(s, e.Field, RuleMissingTarget)
			}
		}
	}
	for i := range d.Steps {
		s := &d.Steps[i]
		if s.Applied == "" {
			continue
		}
		if at, ok := g.index[s.Applied]; !ok {
			fail(s, "/applied", RuleMissingTarget)
		} else if to := all[at]; !to.Type.AI() && to.Type != "" { // "" is a type the schema refused
			fail(s, "/applied", condition.RuleInvalid)
		}
	}
	start, started := g.index[d.Start]
	if !started && d.Start != "" {
		bad.Add("/start", RuleMissingTarget)
	}
	g.loops(bad)
	if started && !d.unsure {
		g.unreachable(start, bad)
	}
}

// graph is the steps of a definition, each with a key of its own, and the
// index of each key.
type graph struct {
	steps []*Step
	index map[string]int
}

// loops reports the edge that closes each loop (iterative DFS over all edge
// fields, so 200 steps never recurse deeply).
func (g graph) loops(bad *condition.Problems) {
	const (
		white = iota
		grey
		black
	)
	color := make([]int, len(g.steps))
	type frame struct {
		step  int
		edges []Edge
		next  int
	}
	for root := range g.steps {
		if color[root] != white {
			continue
		}
		stack := []frame{{step: root, edges: g.steps[root].Edges()}}
		color[root] = grey
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next == len(top.edges) {
				color[top.step] = black
				stack = stack[:len(stack)-1]
				continue
			}
			e := top.edges[top.next]
			top.next++
			to, ok := g.index[e.To]
			if !ok {
				continue
			}
			switch color[to] {
			case grey:
				bad.Add(fmt.Sprintf("/steps/%d%s", g.steps[top.step].pos, e.Field), RuleLoop)
			case white:
				color[to] = grey
				stack = append(stack, frame{step: to, edges: g.steps[to].Edges()})
			}
		}
	}
}

// unreachable reports every step no way leads to from the step at start.
func (g graph) unreachable(start int, bad *condition.Problems) {
	seen := make([]bool, len(g.steps))
	seen[start] = true
	for queue := []int{start}; len(queue) > 0; queue = queue[1:] {
		for _, e := range g.steps[queue[0]].Edges() {
			if to, ok := g.index[e.To]; ok && !seen[to] {
				seen[to] = true
				queue = append(queue, to)
			}
		}
	}
	for i, ok := range seen {
		if !ok {
			bad.Add(fmt.Sprintf("/steps/%d", g.steps[i].pos), RuleUnreachable)
		}
	}
}

// validKey reports whether k matches ^[a-z][a-z0-9_]{0,39}$ (also in
// schema.json).
func validKey(k string) bool {
	if len(k) == 0 || len(k) > 40 || k[0] < 'a' || k[0] > 'z' {
		return false
	}
	for i := 1; i < len(k); i++ {
		c := k[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

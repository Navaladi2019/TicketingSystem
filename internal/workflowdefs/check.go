package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// PublishResultAndOnRejected lets a version have an end step's result and an
// update_record step's on_rejected (ADR-024 D12, D14). Turn it on only where
// every worker and API process runs the code of TICK-1881: an older worker
// refuses such a step, and an older process cannot read a no_write key row, so
// a run would fail during a rolling deploy.
const PublishResultAndOnRejected = true

const (
	// maxFieldErrors caps the problems one check reports.
	maxFieldErrors = condition.MaxProblems
	// maxOpenRuns is the most open runs a check of a draft counts.
	maxOpenRuns = 1000
)

// WarnResultHidden is the code of a warning that some people who can open the
// record won't see the result of an end step (ADR-024 D5).
const WarnResultHidden = "result_hidden_for_some"

// checked is a body that check has read: its problems, and what a publish
// needs from the database when there are none.
type checked struct {
	d        *def.Definition
	names    stepNames
	fields   []FieldError
	entityID uuid.UUID
	// fixed is the record type's metadata.Compiled.FixedColumns.
	fixed map[string]string
	// defID and current are of the workflow the body is for: uuid.Nil and 0
	// before the first publish.
	defID   uuid.UUID
	current int
}

// check finds every problem of a workflow's body, at most maxFieldErrors and
// always the same ones for the same body and record type. It is the one check
// of Publish, PublishDraft and CheckDraft, and writes nothing. toPublish says
// that a write follows: a date.due trigger then holds the record type's row.
func (s Store) check(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, body []byte, includeDue, toPublish bool) (*checked, error) {
	c, bad, err := s.checkBody(body, includeDue)
	if err != nil {
		return nil, err
	}
	var defEntity uuid.UUID
	if err := tx.QueryRow(ctx, `
SELECT id, entity_definition_id, current_version FROM workflow_definitions WHERE tenant_id = $1 AND key = $2`,
		tenantID, key).Scan(&c.defID, &defEntity, &c.current); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("workflowdefs: read definition: %w", err)
	}
	if c.d.Trigger.Entity != "" {
		more, err := c.checkRecordType(ctx, tx, tenantID, defEntity, toPublish)
		if err != nil {
			return nil, err
		}
		bad = append(bad, more...)
	}
	c.fields = firstOfEach(bad)
	return c, nil
}

// PublishableTypes returns the step types a version may have, in the order the
// builder shows them.
func (s Store) PublishableTypes() []steptype.Type {
	types := registry.All
	if s.StepTypes != nil {
		types = s.StepTypes
	}
	return slices.DeleteFunc(types(), func(t steptype.Type) bool { return !t.Publishable })
}

// checkBody reads the body and finds the problems that need nothing else.
func (s Store) checkBody(body []byte, includeDue bool) (*checked, []FieldError, error) {
	d, problems, err := def.Check(body)
	if err != nil {
		return nil, nil, err
	}
	names := namesOf(body)
	bad := nameSteps(names, problems)
	bad = append(bad, checkAvailable(d, names, s.PublishableTypes(), PublishResultAndOnRejected)...)
	bad = append(bad, checkPolicyEntities(d, names)...)
	bad = append(bad, checkNullComparisons(d, names)...)
	if includeDue && d.Trigger.On != "" && d.Trigger.On != def.OnDateDue {
		bad = append(bad, FieldError{Pointer: "/trigger/on", Rule: RuleInvalid})
	}
	// Not in def.Check: the worker loads stored versions with it, and one stored
	// earlier may be over the limit.
	if jsonnum.WrittenLengthIn(body) > jsonnum.MaxWrittenLength {
		bad = append(bad, FieldError{Pointer: "", Rule: RuleInvalid})
	}
	return &checked{d: d, names: names}, firstOfEach(bad), nil
}

// checkRecordType finds the problems that need the tenant's record types.
// workflowEntity is the type of the published workflow, uuid.Nil without one.
func (c *checked) checkRecordType(ctx context.Context, tx pgx.Tx, tenantID, workflowEntity uuid.UUID, toPublish bool) ([]FieldError, error) {
	at := func(rule string) []FieldError { return []FieldError{{Pointer: "/trigger/entity", Rule: rule}} }
	// A date.due trigger reads the entity type row FOR SHARE first: entity
	// type publish locks it FOR UPDATE, so a publish of this trigger and an
	// un-flag of its field cannot pass each other.
	q := `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`
	if toPublish && c.d.Trigger.On == def.OnDateDue {
		q += ` FOR SHARE`
	}
	err := tx.QueryRow(ctx, q, tenantID, c.d.Trigger.Entity).Scan(&c.entityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return at(RuleUnknownEntity), nil
	}
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: read trigger entity id: %w", err)
	}
	compiled, _, err := entitytypes.Store{}.Current(ctx, tx, c.d.Trigger.Entity)
	if errors.Is(err, entitytypes.ErrNotFound) {
		return at(RuleUnknownEntity), nil
	}
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: read trigger entity: %w", err)
	}
	c.fixed = compiled.FixedColumns()
	// Before the other problems at the same field, such as a blank value.
	bad := checkSecretFields(c.d, c.names, compiled.SecretProperties())
	sets, err := checkSets(c.d, c.names, compiled)
	if err != nil {
		return nil, err
	}
	bad = append(bad, sets...)
	bad = append(bad, checkTrigger(c.d, compiled)...)
	if workflowEntity != uuid.Nil && workflowEntity != c.entityID {
		// A definition belongs to one entity type for life (its trigger index
		// and the sink read it so); a new type is a new definition.
		bad = append(bad, at(RuleEntityChange)...)
	}
	return bad, nil
}

// firstOfEach keeps the first problem at each pointer, in order, and at most
// maxFieldErrors of them.
func firstOfEach(bad []FieldError) []FieldError {
	seen := make(map[string]bool, len(bad))
	bad = slices.DeleteFunc(bad, func(f FieldError) bool {
		dup := seen[f.Pointer]
		seen[f.Pointer] = true
		return dup
	})
	return bad[:min(len(bad), maxFieldErrors)]
}

// checkSecretFields reports each place where a step sets or tests one of
// secret, the trigger entity's secret fields, or trigger.when tests one: the
// first maxFieldErrors of them. Any value is refused, a blank one too: a
// record never has a value in such a field, so the step could do nothing.
func checkSecretFields(d *def.Definition, names stepNames, secret []string) []FieldError {
	if len(secret) == 0 {
		return nil
	}
	var bad []FieldError
	report := func(pointer string) { bad = append(bad, FieldError{Pointer: pointer, Rule: RuleSecretField}) }
	tests := func(c def.Condition) bool { return slices.Contains(secret, topLevel(c.Field)) }
	for i := range d.Steps {
		s := &d.Steps[i]
		at := names.pointer(s.Position())
		if tests(s.Condition) {
			report(at + "/field")
		}
		for n, c := range s.Cases {
			if tests(c.Condition) {
				report(at + "/cases/" + strconv.Itoa(n) + "/field")
			}
		}
		for _, f := range secret {
			if _, ok := s.Set[f]; ok {
				report(at + "/set/" + escape(f))
			}
		}
	}
	if d.Trigger.When != nil {
		for _, ref := range d.Trigger.When.Properties() {
			if slices.Contains(secret, ref.Property) {
				report("/trigger/when" + ref.Pointer)
			}
		}
	}
	return bad[:min(len(bad), maxFieldErrors)]
}

// topLevel is the record's own field that a JSON pointer names or goes
// through: "site" for "/site/city".
func topLevel(pointer string) string {
	first, _, _ := strings.Cut(strings.TrimPrefix(pointer, "/"), "/")
	return strings.ReplaceAll(strings.ReplaceAll(first, "~1", "/"), "~0", "~")
}

// recordType is what checkSets needs of a *metadata.Compiled.
type recordType interface {
	PropertyTypes() map[string]string
	AcceptsEmptyText(name string) (bool, error)
}

// checkSets reports the update_record.set fields the trigger entity's schema
// has no top-level property for (unknown_field), and those set to "" whose
// schema refuses it (required): the first maxFieldErrors of them. For a field
// that accepts "", it means "clear the field". No other value is checked.
// Each field is checked once, as that may be slow and many steps may set it.
func checkSets(d *def.Definition, names stepNames, compiled recordType) ([]FieldError, error) {
	props := compiled.PropertyTypes()
	acceptsEmpty := map[string]bool{}
	var bad []FieldError
	for i := range d.Steps {
		s := &d.Steps[i]
		if s.Type != def.TypeUpdateRecord {
			continue
		}
		for _, f := range slices.Sorted(maps.Keys(s.Set)) {
			rule := ""
			if _, ok := props[f]; !ok {
				rule = RuleUnknownField
			} else if string(s.Set[f]) == `""` {
				accepts, known := acceptsEmpty[f]
				if !known {
					var err error
					if accepts, err = compiled.AcceptsEmptyText(f); err != nil {
						return nil, fmt.Errorf("workflowdefs: check set: %w", err)
					}
					acceptsEmpty[f] = accepts
				}
				if !accepts {
					rule = def.RuleRequired
				}
			}
			if rule == "" {
				continue
			}
			bad = append(bad, FieldError{Pointer: names.pointer(s.Position()) + "/set/" + escape(f), Rule: rule})
			if len(bad) == maxFieldErrors {
				return bad, nil
			}
		}
	}
	return bad, nil
}

// checkTrigger reports a when leaf that names a property the trigger entity
// lacks (/trigger/when/..., unknown_field) and a date.due field that is not a
// filterable property with format: date (/trigger/field, date_field_required).
// A when value of the wrong type is not checked: it is never equal, as in a
// condition step.
func checkTrigger(d *def.Definition, compiled *metadata.Compiled) []FieldError {
	var bad []FieldError
	if d.Trigger.When != nil {
		props := compiled.PropertyTypes()
		for _, ref := range d.Trigger.When.Properties() {
			if _, ok := props[ref.Property]; !ok {
				bad = append(bad, FieldError{Pointer: "/trigger/when" + ref.Pointer, Rule: RuleUnknownField})
			}
		}
	}
	if d.Trigger.On == def.OnDateDue && !compiled.DateFilterable()[d.Trigger.Field] {
		bad = append(bad, FieldError{Pointer: "/trigger/field", Rule: RuleDateFieldRequired})
	}
	return bad
}

// checkAvailable refuses a step whose type is not one of types, a condition on
// applied while no AI step can be published (ADR-012-A3 P15) and, unless
// results is set, an end step's result and an update_record step's
// on_rejected. Only publish refuses them: a stored version that has them loads
// and runs.
func checkAvailable(d *def.Definition, names stepNames, types []steptype.Type, results bool) []FieldError {
	var bad []FieldError
	ai := slices.ContainsFunc(types, func(t steptype.Type) bool { return t.Name.AI() })
	for i := range d.Steps {
		s := &d.Steps[i]
		fail := func(field string) {
			bad = append(bad, FieldError{Pointer: names.pointer(s.Position()) + field, Rule: RuleNotAvailable})
		}
		if !ai && s.Applied != "" {
			fail("/applied")
		}
		if !slices.ContainsFunc(types, func(t steptype.Type) bool { return t.Name == s.Type }) {
			fail("/type")
		}
		if !results && s.OnRejected != "" {
			fail("/on_rejected")
		}
		if !results && s.Result != "" {
			fail("/result")
		}
	}
	return bad
}

// checkPolicyEntities refuses every condition step whose policy test names an
// entity type other than the trigger entity. It does not look the policy up:
// references resolve at run time (ADR-010 D9).
func checkPolicyEntities(d *def.Definition, names stepNames) []FieldError {
	if d.Trigger.Entity == "" {
		return nil // its own problem
	}
	var bad []FieldError
	for i := range d.Steps {
		if s := &d.Steps[i]; s.Type == def.TypeCondition && s.Policy != nil && s.Policy.EntityType != d.Trigger.Entity {
			bad = append(bad, FieldError{Pointer: names.pointer(s.Position()) + "/policy/entity_type", Rule: RuleEntityTypeMismatch})
		}
	}
	return bad
}

// checkNullComparisons refuses every place where trigger.when, a condition step
// or a branch case compares with null: the first maxFieldErrors of them. Only
// publish refuses them: a stored version that has them loads and runs.
func checkNullComparisons(d *def.Definition, names stepNames) []FieldError {
	var bad []FieldError
	report := func(at, op string, value json.RawMessage) {
		for _, ptr := range condition.NullValues(op, value) {
			bad = append(bad, FieldError{Pointer: at + "/value" + ptr, Rule: RuleNullComparison})
		}
	}
	if d.Trigger.When != nil {
		d.Trigger.When.Leaves(func(ptr string, leaf condition.Node) {
			if leaf.Field != nil {
				report("/trigger/when"+ptr, leaf.Field.Op, leaf.Field.Value)
			}
		})
	}
	for i := range d.Steps {
		s := &d.Steps[i]
		at := names.pointer(s.Position())
		report(at, string(s.Op), s.Value)
		for n, c := range s.Cases {
			report(at+"/cases/"+strconv.Itoa(n), string(c.Op), c.Value)
		}
	}
	return bad[:min(len(bad), maxFieldErrors)]
}

// stepKeyPattern is the shape of a step key (def.validKey).
var stepKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// stepNames is how pointers name the submitted steps.
type stepNames struct {
	keys  []string       // the key of each step, "" where it has no usable one
	first map[string]int // the position of the first step with each key
}

func namesOf(body []byte) stepNames {
	var doc struct {
		Steps []json.RawMessage `json:"steps"`
	}
	_ = json.Unmarshal(body, &doc) // a failure leaves no steps
	n := stepNames{keys: make([]string, len(doc.Steps)), first: map[string]int{}}
	for i, raw := range doc.Steps {
		var s struct {
			Key any `json:"key"`
		}
		_ = json.Unmarshal(raw, &s)
		k, ok := s.Key.(string)
		if !ok || !stepKeyPattern.MatchString(k) {
			continue
		}
		n.keys[i] = k
		if _, dup := n.first[k]; !dup {
			n.first[k] = i
		}
	}
	return n
}

// key is the key of the step at position i, "" without a usable one.
func (n stepNames) key(i int) string {
	if i < 0 || i >= len(n.keys) {
		return ""
	}
	return n.keys[i]
}

// pointer names the step at position i: by its key or, if it has no usable one
// or an earlier step has it too, by its position.
func (n stepNames) pointer(i int) string {
	if k := n.key(i); k != "" && n.first[k] == i {
		return "/steps/" + k
	}
	return "/steps/" + strconv.Itoa(i)
}

// nameSteps turns def.Check's problems into FieldErrors, at most
// maxFieldErrors, with each step named by names.
func nameSteps(names stepNames, problems []condition.Problem) []FieldError {
	out := make([]FieldError, min(len(problems), maxFieldErrors))
	for i := range out {
		p := problems[i]
		out[i] = FieldError{Pointer: p.Pointer, Rule: p.Rule}
		rest, ok := strings.CutPrefix(p.Pointer, "/steps/")
		if !ok {
			continue
		}
		idx, tail, _ := strings.Cut(rest, "/")
		n, err := strconv.Atoi(idx)
		if err != nil {
			continue
		}
		out[i].Pointer = names.pointer(n)
		if tail != "" {
			out[i].Pointer += "/" + tail
		}
	}
	return out
}

// escape is RFC 6901 escaping of one token.
func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// Problem is one problem of a draft. Step is the key of the step it is in,
// nil outside a step and for a step without a usable key.
type Problem struct {
	Step    *string
	Pointer string
	Code    string
}

// problems adds the step to each of fields.
func problems(names stepNames, fields []FieldError) []Problem {
	out := make([]Problem, len(fields))
	for i, f := range fields {
		out[i] = Problem{Pointer: f.Pointer, Code: f.Rule}
		rest, ok := strings.CutPrefix(f.Pointer, "/steps/")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(rest, "/")
		if n, err := strconv.Atoi(name); err == nil { // a key starts with a letter
			name = names.key(n)
		}
		if name != "" {
			out[i].Step = &name
		}
	}
	return out
}

// VersionCount is how many open runs a version has.
type VersionCount struct{ Version, Count int }

// DraftCheck is what publishing a draft would say.
type DraftCheck struct {
	Problems []Problem
	// Warnings don't stop a publish. There are none while there are problems.
	Warnings []Problem
	// DateTrigger is nil with a problem and for a trigger that is no date.
	DateTrigger *DateTrigger
	// Publishing answers *VersionChangedError when the two differ.
	BaseVersion, CurrentVersion int
	// OpenRuns are the workflow's open runs by version, newest first. Capped
	// says there are more than the maxOpenRuns that were counted.
	OpenRuns       []VersionCount
	OpenRunsCapped bool
}

// CheckDraft runs the check of a publish on the workflow's draft and writes
// nothing. It returns ErrNotFound without a draft. Without a problem, and while
// the draft's base version is current, it returns the error of trialAudit, as
// a publish by the principal by would.
func (s Store) CheckDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, by uuid.UUID, masked FieldMasked) (*DraftCheck, error) {
	draft, err := s.GetDraft(ctx, tx, tenantID, key)
	if err != nil {
		return nil, err
	}
	c, err := s.check(ctx, tx, tenantID, key, draft.Body, false, false)
	if err != nil {
		return nil, err
	}
	out := &DraftCheck{Problems: problems(c.names, c.fields), BaseVersion: draft.BaseVersion, CurrentVersion: c.current}
	if len(c.fields) == 0 {
		if out.BaseVersion == out.CurrentVersion {
			if err := trialAudit(ctx, tx, tenantID, PublishInput{PublishedBy: by, Body: draft.Body}, c, draft); err != nil {
				return nil, err
			}
		}
		if out.DateTrigger, err = s.trialDateTrigger(ctx, tx, tenantID, c, masked); err != nil {
			return nil, err
		}
		if out.Warnings, err = s.hiddenResults(ctx, tx, c); err != nil {
			return nil, err
		}
	}
	if c.defID != uuid.Nil {
		if out.OpenRuns, out.OpenRunsCapped, err = openRuns(ctx, tx, tenantID, c.defID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// hiddenResults warns of each end step whose result a mask of the record type's
// current access policy hides from somebody. The checked body has no problems.
func (s Store) hiddenResults(ctx context.Context, tx pgx.Tx, c *checked) ([]Problem, error) {
	if !slices.ContainsFunc(c.d.Steps, func(st def.Step) bool { return st.Result != "" }) {
		return nil, nil
	}
	pol, err := authz.PolicyStore{}.Current(ctx, tx, c.d.Trigger.Entity)
	if err != nil {
		return nil, err
	}
	if pol == nil { // no mask, and nobody can read the records
		return nil, nil
	}
	if pol, err = authz.CategoryMasks(ctx, tx, entitytypes.Store{}, pol, c.d.Trigger.Entity); err != nil {
		return nil, err
	}
	types := s.PublishableTypes()
	seen := visibility.OfDefinition(func(name def.StepType) (steptype.Type, bool) {
		i := slices.IndexFunc(types, func(t steptype.Type) bool { return t.Name == name })
		if i < 0 {
			return steptype.Type{}, false
		}
		return types[i], true
	}, c.d, visibility.MaskOfAnyone(pol, c.fixed))
	var out []Problem
	for i := range c.d.Steps {
		if st := &c.d.Steps[i]; st.Result != "" && seen.StepHidden(st.Key) {
			out = append(out, Problem{Step: &st.Key, Pointer: c.names.pointer(st.Position()) + "/result", Code: WarnResultHidden})
		}
	}
	return out, nil
}

// openRuns counts the open runs of a workflow by version, on the index
// workflow_ref_open and at most maxOpenRuns of them. A new run is
// counted from its start. Only one that started before S89 can still have no
// version; it is read but not counted. It counts runs on records the caller
// may not read (docs/security/accepted-risks.md, ADR-024).
func openRuns(ctx context.Context, tx pgx.Tx, tenantID, defID uuid.UUID) (out []VersionCount, capped bool, err error) {
	rows, err := tx.Query(ctx, `
WITH open AS (
    SELECT definition_version_id AS id, row_number() OVER () AS n
    FROM (SELECT definition_version_id FROM workflow_ref
          WHERE tenant_id = $1 AND definition_id = $2 AND closed_at IS NULL
          ORDER BY step_id, outbox_id LIMIT $3 + 1) r
), runs AS (SELECT id, count(*) AS c FROM open WHERE n <= $3 GROUP BY id)
SELECT coalesce(v.version, 0), coalesce(r.c, 0), t.capped
FROM (SELECT coalesce(max(n), 0) > $3 AS capped FROM open) t
LEFT JOIN (runs r JOIN workflow_definition_versions v ON v.tenant_id = $1 AND v.id = r.id) ON true
ORDER BY v.version DESC`, tenantID, defID, maxOpenRuns)
	if err != nil {
		return nil, false, fmt.Errorf("workflowdefs: count open runs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v VersionCount
		if err := rows.Scan(&v.Version, &v.Count, &capped); err != nil {
			return nil, false, fmt.Errorf("workflowdefs: count open runs: %w", err)
		}
		if v.Version > 0 {
			out = append(out, v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("workflowdefs: count open runs: %w", err)
	}
	return out, capped, nil
}

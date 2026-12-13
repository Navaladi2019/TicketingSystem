package server

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const listTestSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object", "additionalProperties": false,
  "required": ["short_description", "state"],
  "properties": {
    "short_description": {"type": "string"},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "group": {"type": "string", "format": "uuid"},
    "assignee": {"type": "string", "format": "uuid"},
    "cost": {"type": "number"},
    "count": {"type": "integer"},
    "urgent": {"type": "boolean"},
    "tags": {"type": "array", "items": {"type": "string"}},
    "token": {"type": "string", "x-nava-secret": true}
  }
}`

func listTestDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	c, err := metadata.Compile(metadata.Definition{
		Key: "job", NumberPrefix: "JOB", Schema: json.RawMessage(listTestSchema),
		FixedColumns: map[string]string{"state": metadata.ColumnState, "group": metadata.ColumnAssignmentGroupID, "assignee": metadata.ColumnAssigneeID},
		States:       metadata.StateModel{Initial: "new", States: []string{"new", "closed"}, Transitions: []metadata.Transition{{From: "new", To: "closed"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func qs(t *testing.T, raw string) url.Values {
	t.Helper()
	v, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func wantProblemCode(t *testing.T, err error, code problem.Code) {
	t.Helper()
	var pe *problemError
	if !errors.As(err, &pe) || pe.code != code {
		t.Fatalf("error = %v, want problem %s", err, code)
	}
}

func TestPlanListValidation(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	bad := map[string]struct{ q, sort string }{
		"unknown filter field":        {q: "filter[nope]=1"},
		"secret field":                {q: "filter[token]=x"},
		"nested path":                 {q: "filter[a.b]=1"},
		"unknown operator":            {q: "filter[cost][like]=1"},
		"range on a fixed column":     {q: "filter[state][gt]=a"},
		"range on a group":            {q: "filter[group][lt]=" + "x"},
		"bare filter":                 {q: "filter=1"},
		"repeated value":              {q: "filter[cost]=1&filter[cost]=2"},
		"non-uuid group":              {q: "filter[group]=x"},
		"empty state":                 {q: "filter[state]="},
		"in with too many values":     {q: "filter[short_description][in]=" + strings.Repeat("a,", maxInValues) + "a"},
		"sort on a data property":     {sort: "cost"},
		"sort on an unknown property": {sort: "-nope"},
	}
	for name, c := range bad {
		var sort *string
		if c.sort != "" {
			sort = new(c.sort)
		}
		if _, perr := planList(def, qs(t, c.q), sort, nil); perr == nil || perr.code != problem.ValidationFailed {
			t.Errorf("%s: planList = %v, want 400 validation_failed", name, perr)
		}
	}
}

func TestPlanListAccepts(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	pl, perr := planList(def, qs(t, "filter[state]=new&filter[state][in]=a,b&filter[group]="+uuid.NewString()), new("-state"), nil)
	if perr != nil {
		t.Fatal(perr)
	}
	if pl.sortProp != "state" || pl.sortCol != metadata.ColumnState || !pl.desc || pl.limit != defaultRecordsLimit || len(pl.filters) != 3 {
		t.Fatalf("plan = %+v", pl)
	}
	sql, args := pl.where(4)
	if want := "$5::"; !strings.Contains(sql, want) || strings.Contains(sql, "$4") {
		t.Errorf("placeholders must start after the base: %s", sql)
	}
	if len(args) != 3 {
		t.Errorf("args = %d, want 3 (group, state, state in)", len(args))
	}
	// The default sort is -updated_at.
	pl, _ = planList(def, qs(t, ""), nil, nil)
	if pl.sortProp != "updated_at" || !pl.desc {
		t.Fatalf("default plan = %+v", pl)
	}
	// A value is data, never SQL.
	pl, _ = planList(def, qs(t, "filter[state]="+url.QueryEscape("x' OR 1=1 --")), nil, nil)
	if sql, _ := pl.where(0); strings.Contains(sql, "OR 1=1") {
		t.Errorf("filter value reached the SQL text: %s", sql)
	}
	// A data filter is parsed after the registry check, not by planList.
	pl, perr = planList(def, qs(t, "filter[cost][gte]=1&filter[count][in]=1,x"), nil, nil)
	if perr != nil || len(pl.filters) != 2 || pl.filters[0].op != "gte" || len(pl.filters[1].raws) != 2 {
		t.Fatalf("data filters = %+v, %v", pl.filters, perr)
	}
}

// maskPolicy masks the named fields from everyone: a mask naming nobody.
func maskPolicy(fields ...string) *authz.Policy {
	pol := &authz.Policy{}
	for _, f := range fields {
		pol.Masks = append(pol.Masks, authz.Mask{Field: f})
	}
	return pol
}

// One test per entry point that names a field: each answers 400
// masked_field from the pure planning step, which has no database to reach.
func TestMaskedFieldInFilterIsRefusedBeforeSQL(t *testing.T) {
	t.Parallel()
	pl, perr := planList(listTestDef(t), qs(t, "filter[cost]=1"), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	wantProblemCode(t, checkPlan(maskPolicy("cost"), identity.Principal{}, pl), problem.MaskedField)
}

func TestMaskedFieldInFilterInIsRefusedBeforeSQL(t *testing.T) {
	t.Parallel()
	pl, perr := planList(listTestDef(t), qs(t, "filter[count][in]=1,2"), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	wantProblemCode(t, checkPlan(maskPolicy("count"), identity.Principal{}, pl), problem.MaskedField)
}

func TestMaskedFixedColumnInFilterIsRefusedBeforeSQL(t *testing.T) {
	t.Parallel()
	// assignment_group_id is checked under its property name, group.
	pl, perr := planList(listTestDef(t), qs(t, "filter[group]="+uuid.NewString()), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	wantProblemCode(t, checkPlan(maskPolicy("group"), identity.Principal{}, pl), problem.MaskedField)
}

func TestMaskedFieldInSortIsRefusedBeforeSQL(t *testing.T) {
	t.Parallel()
	pl, perr := planList(listTestDef(t), qs(t, ""), new("-assignee"), nil)
	if perr != nil {
		t.Fatal(perr)
	}
	wantProblemCode(t, checkPlan(maskPolicy("assignee"), identity.Principal{}, pl), problem.MaskedField)
}

func TestMaskedFieldInDefaultSortIsRefusedBeforeSQL(t *testing.T) {
	t.Parallel()
	pl, perr := planList(listTestDef(t), qs(t, ""), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	if got := pl.fields(); len(got) != 1 || got[0] != "updated_at" {
		t.Fatalf("fields = %v: the default sort must be checked", got)
	}
	wantProblemCode(t, checkPlan(maskPolicy("updated_at"), identity.Principal{}, pl), problem.MaskedField)
}

func TestUnmaskedPlanPasses(t *testing.T) {
	t.Parallel()
	pl, _ := planList(listTestDef(t), qs(t, "filter[cost]=1"), new("created_at"), nil)
	if err := checkPlan(maskPolicy("other"), identity.Principal{}, pl); err != nil {
		t.Fatal(err)
	}
}

func TestKeysetPredicate(t *testing.T) {
	t.Parallel()
	pl, _ := planList(listTestDef(t), qs(t, ""), new("-created_at"), nil)
	id := uuid.NewString()
	v := "2026-11-09 03:39:54.145534+00"
	if !pl.validPos(listPos{Sort: "created_at", Desc: true, Val: &v, ID: id}) {
		t.Error("a cursor for this sort must be valid")
	}
	for name, pos := range map[string]listPos{
		"other sort":      {Sort: "updated_at", Desc: true, Val: &v, ID: id},
		"other direction": {Sort: "created_at", Desc: false, Val: &v, ID: id},
		"bad id":          {Sort: "created_at", Desc: true, Val: &v, ID: "x"},
		"bad time":        {Sort: "created_at", Desc: true, Val: new("yesterday"), ID: id},
	} {
		if pl.validPos(pos) {
			t.Errorf("%s: cursor accepted", name)
		}
	}
	sql, args := pl.keyset(listPos{Sort: "created_at", Desc: true, Val: &v, ID: id}, 7)
	if !strings.Contains(sql, "$8::timestamptz") || !strings.Contains(sql, "$9::uuid") || !strings.Contains(sql, "(r.created_at, r.id) < ($8::timestamptz, $9::uuid)") || len(args) != 2 {
		t.Errorf("keyset = %s %v", sql, args)
	}
}

func TestKeysetNullSegments(t *testing.T) {
	t.Parallel()
	id, v, u := uuid.NewString(), uuid.NewString(), "2026-11-09 03:39:54.145534Z"
	for _, c := range []struct {
		sort string
		pos  listPos
		want string
	}{
		{"-assignee", listPos{Sort: "assignee", Desc: true, ID: id, Upd: u}, "(r.assignee_id IS NOT NULL OR (r.updated_at, r.id) < ($4::timestamptz, $5::uuid))"},
		{"assignee", listPos{Sort: "assignee", ID: id, Upd: u}, "(r.assignee_id IS NULL AND (r.updated_at, r.id) > ($4::timestamptz, $5::uuid))"},
		{"-assignee", listPos{Sort: "assignee", Desc: true, Val: &v, ID: id, Upd: u}, "((r.assignee_id, r.updated_at, r.id) < ($4::uuid, $5::timestamptz, $6::uuid))"},
		{"assignee", listPos{Sort: "assignee", Val: &v, ID: id, Upd: u}, "(((r.assignee_id, r.updated_at, r.id) > ($4::uuid, $5::timestamptz, $6::uuid)) OR r.assignee_id IS NULL)"},
		{"state", listPos{Sort: "state", Val: new("new"), ID: id, Upd: u}, "((r.state, r.updated_at, r.id) > ($4::text, $5::timestamptz, $6::uuid))"},
		{"-updated_at", listPos{Sort: "updated_at", Desc: true, Val: &u, ID: id}, "((r.updated_at, r.id) < ($4::timestamptz, $5::uuid))"},
	} {
		pl, perr := planList(listTestDef(t), qs(t, ""), new(c.sort), nil)
		if perr != nil {
			t.Fatal(perr)
		}
		if !pl.validPos(c.pos) {
			t.Errorf("%s %+v: cursor invalid", c.sort, c.pos)
		}
		if got, _ := pl.keyset(c.pos, 3); got != c.want {
			t.Errorf("%s %+v:\n got %s\nwant %s", c.sort, c.pos, got, c.want)
		}
	}
	// A tie-break sort needs the updated_at in its cursor; the others must not carry one.
	pl, _ := planList(listTestDef(t), qs(t, ""), new("state"), nil)
	if pl.validPos(listPos{Sort: "state", Val: new("new"), ID: id}) {
		t.Error("a state cursor without updated_at was accepted")
	}
	pl, _ = planList(listTestDef(t), qs(t, ""), nil, nil)
	if pl.validPos(listPos{Sort: "updated_at", Desc: true, Val: &u, ID: id, Upd: u}) {
		t.Error("an updated_at cursor with a tie-break updated_at was accepted")
	}
}

// A data filter that resolveFilters left without a side table matches
// nothing: where() fails closed instead of dropping it (S22 P7-12).
func TestWhereFailsClosedForADataFilterWithNoSideTable(t *testing.T) {
	t.Parallel()
	pl := &listPlan{filters: []listFilter{{prop: "priority", op: "eq", raws: []string{"1"}}}}
	sql, args := pl.where(0)
	if sql != "false" || len(args) != 0 {
		t.Errorf("where = %q %v, want false and no arguments", sql, args)
	}
}

// ADR-013-A2 A2-2: filter[<property>][empty]=true.
func TestPlanListEmptyFilter(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	for _, c := range []struct {
		name, q, col string
	}{
		{"group", "filter[group][empty]=true", metadata.ColumnAssignmentGroupID},
		{"assignee", "filter[assignee][empty]=true", metadata.ColumnAssigneeID},
	} {
		pl, perr := planList(def, qs(t, c.q), nil, nil)
		if perr != nil {
			t.Fatalf("%s: %v", c.name, perr)
		}
		sql, args := pl.where(2)
		if sql != "r."+c.col+" IS NULL" || len(args) != 0 {
			t.Errorf("%s: where = %q %v, want r.%s IS NULL and no arguments", c.name, sql, args, c.col)
		}
		if got := pl.fields(); got[0] != c.name {
			t.Errorf("%s: the masked-field check does not see the property: %v", c.name, got)
		}
	}
	// ANDed with another filter; an [empty] and an [eq] on one column are both kept.
	pl, perr := planList(def, qs(t, "filter[group][empty]=true&filter[state]=new"), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	if sql, _ := pl.where(2); !strings.Contains(sql, "r.assignment_group_id IS NULL AND r.state = ANY(") {
		t.Errorf("where = %s", sql)
	}
	pl, _ = planList(def, qs(t, "filter[group][empty]=true&filter[group]="+uuid.NewString()), nil, nil)
	if sql, _ := pl.where(2); !strings.Contains(sql, "r.assignment_group_id IS NULL") || !strings.Contains(sql, "r.assignment_group_id = ANY(") {
		t.Errorf("empty and eq must both apply: %s", sql)
	}
}

func TestPlanListEmptyFilterRefusals(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	for name, c := range map[string]struct{ q, pointer, rule string }{
		"state":              {"filter[state][empty]=true", "/filter/state", "operator"},
		"data field":         {"filter[cost][empty]=true", "/filter/cost", "operator"},
		"data text field":    {"filter[short_description][empty]=true", "/filter/short_description", "operator"},
		"unknown":            {"filter[nope][empty]=true", "/filter/nope", "unknown"},
		"secret":             {"filter[token][empty]=true", "/filter/token", "unknown"},
		"false":              {"filter[group][empty]=false", "/filter/group", "type"},
		"empty value":        {"filter[group][empty]=", "/filter/group", "type"},
		"yes":                {"filter[group][empty]=1", "/filter/group", "type"},
		"True":               {"filter[group][empty]=True", "/filter/group", "type"},
		"repeated":           {"filter[group][empty]=true&filter[group][empty]=true", "/filter/group", "repeated"},
		"state with a value": {"filter[state][empty]=false", "/filter/state", "operator"},
	} {
		_, perr := planList(def, qs(t, c.q), nil, nil)
		if perr == nil || perr.code != problem.ValidationFailed {
			t.Errorf("%s: planList = %v, want 400 validation_failed", name, perr)
			continue
		}
		if len(perr.fields) != 1 || perr.fields[0].Pointer != c.pointer || perr.fields[0].Rule != c.rule {
			t.Errorf("%s: errors = %+v, want pointer %s rule %s", name, perr.fields, c.pointer, c.rule)
		}
	}
}

// A masked property is refused by the same gate as any other filter, after the
// parse (so a bad value on a masked property is validation_failed).
func TestPlanListEmptyFilterMasked(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	pl, perr := planList(def, qs(t, "filter[group][empty]=true"), nil, nil)
	if perr != nil {
		t.Fatal(perr)
	}
	wantProblemCode(t, checkPlan(maskPolicy("group"), identity.Principal{}, pl), problem.MaskedField)
	if err := checkPlan(maskPolicy("assignee"), identity.Principal{}, pl); err != nil {
		t.Errorf("a mask on another field refused the list: %v", err)
	}
	_, perr = planList(def, qs(t, "filter[group][empty]=false"), nil, nil)
	if perr == nil || perr.code != problem.ValidationFailed {
		t.Errorf("a bad value on a masked property = %v, want validation_failed", perr)
	}
}

func TestPlanListLeadColumn(t *testing.T) {
	t.Parallel()
	def := listTestDef(t)
	for name, c := range map[string]struct {
		q, sort, want string
	}{
		"updated_at, group":              {"filter[group][empty]=true", "", "assignment_group_id"},
		"updated_at asc, assignee":       {"filter[assignee][empty]=true", "updated_at", "assignee_id"},
		"several: the group wins":        {"filter[assignee][empty]=true&filter[group][empty]=true", "", "assignment_group_id"},
		"state sort, group":              {"filter[group][empty]=true&filter[state]=new", "-state", "assignment_group_id"},
		"state sort, assignee":           {"filter[assignee][empty]=true", "state", ""},
		"created_at sort":                {"filter[group][empty]=true", "created_at", ""},
		"other sort":                     {"filter[group][empty]=true", "-assignee", ""},
		"a data-field filter":            {"filter[group][empty]=true&filter[cost]=1", "", ""},
		"no empty filter":                {"filter[group]=" + uuid.NewString(), "", ""},
		"no filter":                      {"", "", ""},
		"the group filter with sort=grp": {"filter[group][empty]=true", "group", ""},
	} {
		var sort *string
		if c.sort != "" {
			sort = new(c.sort)
		}
		pl, perr := planList(def, qs(t, c.q), sort, nil)
		if perr != nil {
			t.Fatalf("%s: %v", name, perr)
		}
		if got := pl.leadColumn(); got != c.want {
			t.Errorf("%s: leadColumn = %q, want %q", name, got, c.want)
		}
	}
}

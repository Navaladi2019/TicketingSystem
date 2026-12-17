package authz

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

//nolint:gochecknoglobals // fixed ids, never changed
var (
	impHR, impMgr, impOther = uuid.MustParse("0c000000-0000-4000-8000-000000000001"), uuid.MustParse("0c000000-0000-4000-8000-000000000002"), uuid.MustParse("0c000000-0000-4000-8000-000000000003")
	impUser                 = uuid.MustParse("0c000000-0000-4000-8000-000000000009")
)

// impPolicy is a policy with one document policy per (ops, when) pair.
func impPolicy(t *testing.T, masks []Mask, opsWhen ...string) *Policy {
	t.Helper()
	body := `{"format":2,"conditions":[],"policies":[`
	for i := 0; i < len(opsWhen); i += 2 {
		if i > 0 {
			body += ","
		}
		body += `{"name":"p` + string(rune('a'+i/2)) + `","ops":[` + opsWhen[i] + `],"when":` + opsWhen[i+1] + `}`
	}
	doc, err := Decode([]byte(body + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return &Policy{Document: doc, Masks: masks}
}

func member(g uuid.UUID) string { return `{"member_of":{"groups":["` + g.String() + `"],"users":[]}}` }

func ids(g ...uuid.UUID) []uuid.UUID { return g }

func TestImpactCountsEveryMembershipSetOnce(t *testing.T) {
	t.Parallel()
	// 3 in HR only, 2 in Managers only, 4 in both, 5 in neither.
	sets := []memberSet{{groups: ids(impHR), count: 3}, {groups: ids(impMgr), count: 2}, {groups: ids(impHR, impMgr), count: 4}, {count: 5}}
	before := impPolicy(t, nil, `"read"`, member(impHR))
	after := impPolicy(t, nil, `"read"`, `{"all":[`+member(impHR)+`,`+member(impMgr)+`]}`, `"write"`, `{"all":[`+member(impMgr)+`,{"cmp":{"column":"state","op":"eq","values":["new"]}}]}`)
	got := foldImpact(before, after, sets)
	want := map[string]OpImpact{
		OpRead:       {Before: OpCounts{All: 7, None: 7}, After: OpCounts{All: 4, None: 10}},
		OpWrite:      {Before: OpCounts{None: 14}, After: OpCounts{Conditional: 6, None: 8}},
		OpInternal:   {Before: OpCounts{None: 14}, After: OpCounts{None: 14}},
		OpTransition: {Before: OpCounts{None: 14}, After: OpCounts{None: 14}},
	}
	if !reflect.DeepEqual(got.Ops, want) {
		t.Errorf("ops = %+v, want %+v", got.Ops, want)
	}
}

// Every leaf that only the caller's other rows decide stays what it is for a
// real user: a projected set must not turn it into a constant.
func TestImpactLeavesThatDependOnMoreThanTheNamedGroups(t *testing.T) {
	t.Parallel()
	const myGroups = `{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}`
	for name, tc := range map[string]struct {
		when string
		set  memberSet
		want OpCounts
	}{
		"under caller is conditional":                    {`{"under":{"of":"caller"}}`, memberSet{count: 1}, OpCounts{Conditional: 1}},
		"not under caller is conditional, never all":     {`{"not":{"under":{"of":"caller"}}}`, memberSet{count: 1}, OpCounts{Conditional: 1}},
		"self is conditional":                            {`{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`, memberSet{count: 1}, OpCounts{Conditional: 1}},
		"shared is conditional":                          {`{"shared":true}`, memberSet{count: 1}, OpCounts{Conditional: 1}},
		"my_groups of a user with an unnamed group":      {myGroups, memberSet{count: 1, anyGroup: true}, OpCounts{Conditional: 1}},
		"my_groups of a user with no group is none":      {myGroups, memberSet{count: 1}, OpCounts{None: 1}},
		"an unconditional policy beats a conditional":    {`{"any":[` + member(impHR) + `,{"shared":true}]}`, memberSet{count: 1, groups: ids(impHR)}, OpCounts{All: 1}},
		"a named user is matched by id":                  {`{"member_of":{"groups":[],"users":["` + impUser.String() + `"]}}`, memberSet{count: 1, user: impUser}, OpCounts{All: 1}},
		"an unresolved ref voids the policy: it is none": {`{"any":[{"shared":true},{"ref":"gone"}]}`, memberSet{count: 1}, OpCounts{None: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := foldImpact(nil, impPolicy(t, nil, `"read"`, tc.when), []memberSet{tc.set}).Ops[OpRead]
			if got.After != tc.want || got.Before != (OpCounts{None: 1}) {
				t.Errorf("read = %+v, want after %+v", got, tc.want)
			}
		})
	}
}

func TestImpactMasksOfOneFieldCombineWithAnd(t *testing.T) {
	t.Parallel()
	hr, mgr := Subject{Groups: ids(impHR)}, Subject{Groups: ids(impMgr)}
	sets := []memberSet{{groups: ids(impHR), count: 3}, {groups: ids(impMgr), count: 2}, {groups: ids(impHR, impMgr), count: 4}, {count: 5}}
	before := impPolicy(t, []Mask{{Field: "salary", Read: hr, Write: hr}})
	after := impPolicy(t, []Mask{{Field: "salary", Read: hr, Write: hr}, {Field: "salary", Read: mgr}, {Field: "note", Read: mgr, Write: mgr}})
	want := []MaskImpact{
		{Field: "note", Op: OpRead, Before: HiddenCount{0}, After: HiddenCount{8}},
		{Field: "note", Op: OpWrite, Before: HiddenCount{0}, After: HiddenCount{8}},
		{Field: "salary", Op: OpRead, Before: HiddenCount{7}, After: HiddenCount{10}},
		{Field: "salary", Op: OpWrite, Before: HiddenCount{7}, After: HiddenCount{14}},
	}
	if got := foldImpact(before, after, sets).Masks; !reflect.DeepEqual(got, want) {
		t.Errorf("masks = %+v, want %+v", got, want)
	}
}

func TestNamedIDsReadsConditionsPoliciesAndMasksOfBothVersions(t *testing.T) {
	t.Parallel()
	doc, err := Decode([]byte(`{"format":2,"conditions":[{"name":"c","expr":{"not":` + member(impMgr) + `}}],"policies":[{"name":"p","ops":["read"],"when":{"all":[{"ref":"c"},` + member(impHR) + `]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	groups, users := namedIDs(nil, &Policy{Document: doc}, &Policy{Masks: []Mask{{Read: Subject{Groups: ids(impOther, impHR)}, Write: Subject{Users: ids(impUser)}}}})
	if !reflect.DeepEqual(groups, ids(impHR, impMgr, impOther)) || !reflect.DeepEqual(users, ids(impUser)) {
		t.Errorf("named = %v, %v", groups, users)
	}
}

// The response of a type with no mask has an empty list, not null.
func TestImpactJSONHasNoNulls(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(foldImpact(nil, impPolicy(t, nil), nil))
	if err != nil {
		t.Fatal(err)
	}
	const zero = `{"before":{"all":0,"conditional":0,"none":0},"after":{"all":0,"conditional":0,"none":0}}`
	want := `{"approximate":false,"principals_total":0,"ops":{"internal":` + zero + `,"read":` + zero + `,"transition":` + zero + `,"write":` + zero + `},"masks":[]}`
	if string(b) != want {
		t.Errorf("impact = %s, want %s", b, want)
	}
}

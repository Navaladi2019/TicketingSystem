package authz

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

func mustFold(t *testing.T, before, after *Policy, sets []memberSet) *Impact {
	t.Helper()
	got, err := foldImpact(t.Context(), before, after, sets)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestImpactCountsEveryMembershipSetOnce(t *testing.T) {
	t.Parallel()
	// 3 in HR only, 2 in Managers only, 4 in both, 5 in neither.
	sets := []memberSet{{groups: ids(impHR), count: 3}, {groups: ids(impMgr), count: 2}, {groups: ids(impHR, impMgr), count: 4}, {count: 5}}
	before := impPolicy(t, nil, `"read"`, member(impHR))
	after := impPolicy(t, nil, `"read"`, `{"all":[`+member(impHR)+`,`+member(impMgr)+`]}`, `"write"`, `{"all":[`+member(impMgr)+`,{"cmp":{"column":"state","op":"eq","values":["new"]}}]}`)
	got := mustFold(t, before, after, sets)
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
			got := mustFold(t, nil, impPolicy(t, nil, `"read"`, tc.when), []memberSet{tc.set}).Ops[OpRead]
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
	if got := mustFold(t, before, after, sets).Masks; !reflect.DeepEqual(got, want) {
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
	b, err := json.Marshal(mustFold(t, nil, impPolicy(t, nil), nil))
	if err != nil {
		t.Fatal(err)
	}
	const zero = `{"before":{"all":0,"conditional":0,"none":0},"after":{"all":0,"conditional":0,"none":0}}`
	want := `{"approximate":false,"principals_total":0,"ops":{"internal":` + zero + `,"read":` + zero + `,"transition":` + zero + `,"write":` + zero + `},"masks":[]}`
	if string(b) != want {
		t.Errorf("impact = %s, want %s", b, want)
	}
}

// impactTx answers ReadImpactSets's statements: every set statement has two rows,
// so a cap of 1 reaches the per-group fallback. failSQL is refused, or with
// rowErr set fails while its rows are read.
type impactTx struct {
	pgx.Tx
	failSQL string
	rowErr  bool
	err     error
}

type impactRow func(dest ...any) error

func (r impactRow) Scan(dest ...any) error { return r(dest...) }

func (x impactTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return impactRow(func(dest ...any) error {
		if sql == x.failSQL {
			return x.err
		}
		if s, ok := dest[0].(*string); ok { // tenancy.TenantOf
			if x.failSQL == "" {
				return x.err
			}
			*s = impOther.String()
		}
		return nil
	})
}

func (x impactTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if sql != x.failSQL {
		return &impactRows{left: 2}, nil
	}
	if x.rowErr {
		return &impactRows{left: 2, err: x.err}, nil
	}
	return nil, x.err
}

type impactRows struct {
	pgx.Rows
	left int
	err  error
}

func (r *impactRows) Next() bool        { r.left--; return r.left >= 0 }
func (r *impactRows) Scan(...any) error { return r.err }
func (r *impactRows) Err() error        { return nil }
func (r *impactRows) Close()            {}

func TestReadImpactSetsReturnsEveryDatabaseError(t *testing.T) {
	t.Parallel()
	for name, tx := range map[string]impactTx{
		"tenant":             {},
		"named users":        {failSQL: namedUsersSQL},
		"a named user's row": {failSQL: namedUsersSQL, rowErr: true},
		"sets":               {failSQL: memberSetsSQL},
		"a set's row":        {failSQL: memberSetsSQL, rowErr: true},
		"per-group sets":     {failSQL: groupSetsSQL},
		"user count":         {failSQL: countUsersSQL},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tx.err = errors.New("database down")
			got, err := ReadImpactSets(t.Context(), tx, nil, impPolicy(t, nil, `"read"`, member(impHR)), 1)
			if !errors.Is(err, tx.err) || got != nil {
				t.Errorf("ReadImpactSets = %+v, %v, want no sets and the database's error", got, err)
			}
		})
	}
}

// endingCtx ends after n checks, as a request cancelled during the fold.
type endingCtx struct {
	context.Context
	checks *int
	n      int
}

func (c endingCtx) Err() error {
	if *c.checks++; *c.checks > c.n {
		return context.Canceled
	}
	return nil
}

func TestImpactFoldStopsWhenTheRequestIsCancelled(t *testing.T) {
	t.Parallel()
	checks := 0
	s := &ImpactSets{after: impPolicy(t, nil, `"read"`, member(impHR)), sets: make([]memberSet, 100)}
	got, err := s.Fold(endingCtx{t.Context(), &checks, 3})
	if !errors.Is(err, context.Canceled) || got != nil || checks != 4 {
		t.Errorf("Fold = %+v, %v after %d checks, want it to stop at the 4th of 100 sets", got, err, checks)
	}
}

package authz

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// writeIn is a write policy over the records in the states, limited to fields
// when there are any.
func writeIn(name string, states []string, fields ...string) NamedPolicy {
	return NamedPolicy{Name: name, Ops: []string{OpWrite}, Fields: fields,
		When: Node{Cmp: &Cond{Column: metadata.ColumnState, Op: CondIn, Values: states}}}
}

func policyOf(ps ...NamedPolicy) *Policy {
	return &Policy{Document: Document{Format: FormatV2, Policies: ps}}
}

// ADR-010-A7 A7-2: the row check first, then every written field covered on
// each row by the union of the policies that admit that row.
func TestCheckWrite(t *testing.T) {
	t.Parallel()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	at := func(state string) Row { return Row{ID: uuid.New(), State: state} }
	isNew, open := []string{"new"}, []string{"open"}
	both := []string{"new", "open"}
	for _, c := range []struct {
		name    string
		pol     *Policy
		rows    []Row // after, then before
		written []string
		want    []string // the uncovered fields
		refused bool     // the row check fails
	}{
		{"a listed field", policyOf(writeIn("a", isNew, "x", "y")), []Row{at("new")}, []string{"x"}, nil, false},
		{"an unlisted field", policyOf(writeIn("a", isNew, "x")), []Row{at("new")}, []string{"x", "z", "y"}, []string{"y", "z"}, false},
		{"no field written", policyOf(writeIn("a", isNew, "x")), []Row{at("new")}, nil, nil, false},
		{"no list covers every field", policyOf(writeIn("a", isNew)), []Row{at("new")}, []string{"x", "y"}, nil, false},
		{"two policies cover a field each", policyOf(writeIn("a", isNew, "x"), writeIn("b", both, "y")), []Row{at("new")}, []string{"x", "y"}, nil, false},
		{"the second policy has no list", policyOf(writeIn("a", isNew, "x"), writeIn("b", isNew)), []Row{at("new")}, []string{"x", "y"}, nil, false},
		{"a policy that does not admit the row covers nothing", policyOf(writeIn("a", isNew, "x"), writeIn("b", open)), []Row{at("new")}, []string{"y"}, []string{"y"}, false},
		{"covered before only", policyOf(writeIn("a", isNew, "x"), writeIn("b", open, "y")), []Row{at("open"), at("new")}, []string{"x"}, []string{"x"}, false},
		{"covered after only", policyOf(writeIn("a", isNew, "x"), writeIn("b", open, "y")), []Row{at("open"), at("new")}, []string{"y"}, []string{"y"}, false},
		{"one uncovered on each side", policyOf(writeIn("a", isNew, "x"), writeIn("b", open, "y")), []Row{at("open"), at("new")}, []string{"x", "y"}, []string{"x", "y"}, false},
		{"covered on both sides by different policies", policyOf(writeIn("a", isNew, "x"), writeIn("b", open, "x")), []Row{at("open"), at("new")}, []string{"x"}, nil, false},
		// TA-1: no list anywhere, and different policies admit the two rows.
		{"no list, different policies before and after", policyOf(writeIn("a", isNew), writeIn("b", open)), []Row{at("open"), at("new")}, []string{"x", "state"}, nil, false},
		{"the after row refused", policyOf(writeIn("a", isNew, "x")), []Row{at("open"), at("new")}, []string{"z"}, nil, true},
		{"the before row refused", policyOf(writeIn("a", isNew, "x")), []Row{at("new"), at("open")}, []string{"z"}, nil, true},
		{"no policy", nil, []Row{at("new")}, []string{"x"}, nil, true},
		{"a voided policy covers nothing", policyOf(writeIn("a", isNew, "x"), writeIn("b", isNew, "y", "y")), []Row{at("new")}, []string{"y"}, []string{"y"}, false},
	} {
		err := checkWrite(c.pol, p, c.rows, c.written)
		var nw *ErrFieldNotWritable
		switch {
		case c.refused:
			if !errors.Is(err, ErrForbidden) {
				t.Errorf("%s: %v, want ErrForbidden", c.name, err)
			}
		case c.want == nil:
			if err != nil {
				t.Errorf("%s: %v, want allowed", c.name, err)
			}
		case !errors.As(err, &nw) || !slices.Equal(nw.Fields, c.want):
			t.Errorf("%s: %v, want %v not writable", c.name, err, c.want)
		}
	}
}

// A7-2 and D1, over random policies: with no list the answer is the row check
// alone, and adding a policy, with a list or without, valid or not, never turns
// an allowed write into a refusal.
func TestWriteFieldsAreAllowOnly(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1550, 7))
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	states, fields := []string{"new", "open", "done"}, []string{"a", "b", "c", "state"}
	some := func(from []string) []string {
		return slices.DeleteFunc(slices.Clone(from), func(string) bool { return r.IntN(2) == 0 })
	}
	random := func(name string, limited bool) NamedPolicy {
		np := writeIn(name, some(states))
		if limited {
			np.Fields = some(fields) // sometimes empty: voided
		}
		return np
	}
	allowed, refused := 0, 0
	for range 5000 {
		var ps []NamedPolicy
		for _, n := range []string{"p", "q", "s"}[:r.IntN(4)] {
			ps = append(ps, random(n, r.IntN(2) == 0))
		}
		rows := []Row{{State: states[r.IntN(3)]}, {State: states[r.IntN(3)]}}[:1+r.IntN(2)]
		written := some(fields)
		plain := slices.Clone(ps)
		for i := range plain {
			plain[i].Fields = nil
		}
		rowsPass := !slices.ContainsFunc(rows, func(row Row) bool { _, _, ok := Allows(policyOf(plain...), p, OpWrite, row); return !ok })
		if err := checkWrite(policyOf(plain...), p, rows, written); (err == nil) != rowsPass {
			t.Fatalf("%+v on %+v: %v, the row check says %v", plain, rows, err, rowsPass)
		}
		if checkWrite(policyOf(ps...), p, rows, written) != nil {
			refused++
			continue
		}
		allowed++
		if !rowsPass {
			t.Fatalf("%+v on %+v writing %v: the list allowed what the rows do not", ps, rows, written)
		}
		at := r.IntN(len(ps) + 1)
		more := slices.Insert(slices.Clone(ps), at, random("added", r.IntN(3) > 0))
		if err := checkWrite(policyOf(more...), p, rows, written); err != nil {
			t.Fatalf("adding %+v to %+v refused %v on %+v: %v", more[at], ps, written, rows, err)
		}
	}
	if allowed == 0 || refused == 0 {
		t.Errorf("%d allowed and %d refused, want some of each", allowed, refused)
	}
}

// A7-4: fields never reaches a read: the predicate and the list read are the
// same, byte for byte, with and without it.
func TestWriteFieldsNeverReachCompileRead(t *testing.T) {
	t.Parallel()
	me, group := uuid.New(), uuid.New()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: me, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{group}}
	rules := []Rule{
		{ID: "mine", Ops: []string{OpRead, OpWrite}, Who: Subject{Requester: true}, Where: []Cond{{Column: metadata.ColumnState, Op: CondEq, Values: []string{"new"}}}},
		{ID: "desk", Ops: []string{OpRead, OpWrite, OpInternal}, Who: Subject{Groups: []uuid.UUID{group}, Shared: true}, Where: []Cond{{Column: metadata.ColumnAssignmentGroupID, Op: CondIn, Caller: CallerMyGroups}}},
	}
	limited := slices.Clone(rules)
	for i := range limited {
		limited[i].Fields = []string{"short_description"}
	}
	plain, with := &Policy{Document: ConvertFormat1(rules)}, &Policy{Document: ConvertFormat1(limited)}
	for _, op := range []string{OpRead, OpWrite, OpInternal} {
		wantSQL, wantArgs := CompileOp(plain, p, op, "r", 3)
		if gotSQL, gotArgs := CompileOp(with, p, op, "r", 3); gotSQL != wantSQL || !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Errorf("CompileOp(%s) = %s %v, want %s %v", op, gotSQL, gotArgs, wantSQL, wantArgs)
		}
	}
	if got, want := ReadList(with, p, "r", 2), ReadList(plain, p, "r", 2); !reflect.DeepEqual(got, want) {
		t.Errorf("ReadList = %+v, want %+v", got, want)
	}
}

// A7-5: a malformed list that reached storage voids its policy for every op.
func TestMalformedWriteFieldsVoidThePolicy(t *testing.T) {
	t.Parallel()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	for name, np := range map[string]NamedPolicy{
		"on a read-only policy": {Ops: []string{OpRead, OpInternal}, Fields: []string{"a"}},
		"empty":                 {Ops: []string{OpRead, OpWrite}, Fields: []string{}},
		"a repeated name":       {Ops: []string{OpRead, OpWrite}, Fields: []string{"a", "b", "a"}},
		"on a transition":       {Ops: []string{OpTransition}, To: []string{"open"}, Fields: []string{"a"}},
	} {
		np.Name, np.When = "bad", writeIn("", []string{"new"}).When
		row := Row{State: "new"}
		for _, op := range []string{OpRead, OpWrite, OpInternal} {
			if _, _, ok := Allows(policyOf(np), p, op, row); ok {
				t.Errorf("%s: Allows(%s)", name, op)
			}
		}
		if _, _, ok := AllowsTo(policyOf(np), p, row, "open"); ok {
			t.Errorf("%s: AllowsTo", name)
		}
		if sql, _ := CompileRead(policyOf(np), p, "r", 0); sql != "false" {
			t.Errorf("%s: CompileRead = %s", name, sql)
		}
	}
}

// A7-5: the publish check, in both formats: what it stores and what it refuses,
// each at its pointer.
func TestPublishCheckOfWriteFields(t *testing.T) {
	t.Parallel()
	body := map[int]string{
		1: `{"rules": [{"id": "r", "ops": OPS, "fields": FIELDS, "who": {"requester": true}}]}`,
		2: `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "r", "ops": OPS, "fields": FIELDS, "when": {"shared": true}}]}}`,
	}
	rule := map[int]string{1: "/rules/0", 2: "/rules/policies/0"}
	for _, c := range []struct{ name, ops, fields, at, code string }{
		{"valid", `["read", "write"]`, `["b", "a"]`, "", ""},
		{"without write", `["read"]`, `["a"]`, "/fields", RuleValue},
		{"empty without write", `["read"]`, `[]`, "/fields", RuleValue},
		{"empty", `["write"]`, `[]`, "/fields", RuleEmpty},
		{"a repeated name", `["write"]`, `["a", "b", "a", "b"]`, "/fields/2", RuleDuplicate},
		{"null", `["write"]`, `null`, "/fields", RuleType},
		{"a string", `["write"]`, `"a"`, "/fields", RuleType},
		{"a number in it", `["write"]`, `["a", 1]`, "/fields/1", RuleType},
	} {
		for format, b := range body {
			b = strings.NewReplacer("OPS", c.ops, "FIELDS", c.fields).Replace(b)
			prep, got := Prepare([]byte(b), DefaultMaxDocumentBytes)
			if c.code != "" {
				if want := []Problem{{rule[format] + c.at, c.code}}; !slices.Equal(got, want) {
					t.Errorf("%s, format %d: %v, want %v", c.name, format, got, want)
				}
				continue
			}
			if len(got) > 0 {
				t.Fatalf("%s, format %d: %v", c.name, format, got)
			}
			doc, err := Decode(prep.Rules)
			if err != nil || !slices.Equal(doc.Policies[0].Fields, []string{"b", "a"}) {
				t.Errorf("%s, format %d: stored %s, %v", c.name, format, prep.Rules, err)
			}
			if got, want := prep.CheckFields([]string{"b", "c"}), []Problem{{rule[format] + "/fields/1", RuleField}}; !slices.Equal(got, want) {
				t.Errorf("format %d: CheckFields = %v, want %v", format, got, want)
			}
			if got := prep.CheckFields([]string{"a", "b"}); len(got) > 0 {
				t.Errorf("format %d: CheckFields of known names = %v", format, got)
			}
		}
	}
}

// An empty list is encoded, so the check that refuses it sees it; dropped, the
// rule would let its subject write every field.
func TestEmptyWriteFieldsAreNotDroppedWhenEncoded(t *testing.T) {
	t.Parallel()
	for _, v := range []any{Rule{ID: "r", Fields: []string{}}, NamedPolicy{Name: "p", Fields: []string{}, When: Node{Shared: true}},
		ConvertFormat1([]Rule{{ID: "r", Fields: []string{}, Who: Subject{Shared: true}}})} {
		if b, err := json.Marshal(v); err != nil || !strings.Contains(string(b), `"fields":[]`) {
			t.Errorf("%T = %s, %v", v, b, err)
		}
	}
	for _, v := range []any{Rule{ID: "r"}, NamedPolicy{Name: "p", When: Node{Shared: true}}} {
		if b, err := json.Marshal(v); err != nil || strings.Contains(string(b), "fields") {
			t.Errorf("%T with no list = %s, %v", v, b, err)
		}
	}
}

// A7-6: the fields a screen offers: the masks and some write policy that can
// hold for the caller.
func TestWritableOf(t *testing.T) {
	t.Parallel()
	me := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	names := func(id uuid.UUID) Node { return Node{MemberOf: &MemberOf{Users: []uuid.UUID{id}}} }
	write := func(when Node, fields ...string) NamedPolicy {
		return NamedPolicy{Name: "w" + strings.Join(fields, "_"), Ops: []string{OpRead, OpWrite}, When: when, Fields: fields}
	}
	mine := Node{Cmp: &Cond{Column: metadata.ColumnRequesterID, Op: CondEq, Caller: CallerSelf}}
	all := []string{"a", "b", "c"}
	for _, c := range []struct {
		name string
		pol  *Policy
		want []string
	}{
		{"no policy published", nil, []string{}},
		{"no write policy", policyOf(NamedPolicy{Name: "r", Ops: []string{OpRead}, When: names(me.PrincipalID)}), []string{}},
		{"no list", policyOf(write(mine)), all},
		{"a list", policyOf(write(mine, "c", "a")), []string{"a", "c"}},
		{"two lists", policyOf(write(mine, "a"), write(names(me.PrincipalID), "b")), []string{"a", "b"}},
		{"another user's policy", policyOf(write(mine, "a"), write(names(uuid.New()))), []string{"a"}},
		{"a voided policy", policyOf(write(mine, "a"), write(mine, "b", "b")), []string{"a"}},
		{"a masked field", &Policy{Document: policyOf(write(mine)).Document, Masks: []Mask{{Field: "b", Read: Subject{Users: []uuid.UUID{me.PrincipalID}}}}}, []string{"a", "c"}},
	} {
		if got := writableOf(c.pol, me, all); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

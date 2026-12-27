package authz

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// The own-tickets floor (ADR-017 D1, D8; TICK-1513): an external caller gets
// only the records it requested, whatever the policies say. The database half
// (SQL equals Go, counts) is in internal/tenancy/isolation and
// internal/records/pipeline.

// flExternal is a customer, an outside user who signed in by emailed code, with
// ptMe's id. It carries ga on purpose: the floor must hold even for a caller
// somebody built with groups.
func flExternal() identity.Principal {
	return identity.Principal{TenantID: utTenant(), PrincipalID: ptCaller(), Kind: identity.PrincipalKindExternal,
		ExternalMethod: externalaccess.MethodEmail, Groups: []uuid.UUID{ptGA()}}
}

func everyRow() string { return `{"not":{"cmp":{"column":"state","op":"in","values":[]}}}` }

// flPolicies are staff-era policies, each opening more than the caller's own
// records, over every op and every leaf kind, bound for p.
func flPolicies(t *testing.T, p identity.Principal) map[string]*Policy {
	t.Helper()
	const ops = `["read","write","internal"]`
	doc := func(whens ...string) *Policy {
		var ps []string
		for i, w := range whens {
			ps = append(ps, fmt.Sprintf(`{"name":"p%d","ops":%s,"when":%s}`, i, ops, w),
				fmt.Sprintf(`{"name":"t%d","ops":["transition"],"to":["closed"],"when":%s}`, i, w))
		}
		pol := ptDoc(t, `{"format":2,"conditions":[`+ptCond("mine", isRequester())+`],"policies":[`+strings.Join(ps, ",")+`]}`)
		return BindUnder(pol, p, []uuid.UUID{utUnit(1)}, utClosure())
	}
	under := `{"under":{"of":"caller"}}`
	return map[string]*Policy{
		"everyone":               doc(everyRow()),
		"everyone beside mine":   doc(everyRow(), isRequester()),
		"mine beside everyone":   doc(isRequester(), everyRow()),
		"open to everyone":       doc(stateOpen()),
		"names the caller":       doc(memberCaller()),
		"staff group":            doc(memberGA()),
		"my groups":              doc(inMyGroup()),
		"shared":                 doc(`{"shared":true}`),
		"under caller":           doc(under),
		"under a unit":           doc(utOf(utUnit(1))),
		"not under":              doc(`{"not":` + under + `}`),
		"not requester":          doc(`{"not":` + isRequester() + `}`),
		"not a ref":              doc(`{"not":{"ref":"mine"}}`),
		"any":                    doc(`{"any":[` + stateOpen() + `,{"shared":true},` + under + `]}`),
		"distributed all":        doc(`{"all":[{"any":[` + stateOpen() + `,{"shared":true}]},{"not":` + inMyGroup() + `}]}`),
		"several":                doc(stateOpen(), `{"shared":true}`, under, isRequester()),
		"a voided one beside it": doc(`{"ref":"missing"}`, everyRow()),
	}
}

// flRows are ptRows and utRows, each also as the caller's own record.
func flRows() []Row {
	var out []Row
	add := func(rows map[string]Row) {
		for _, r := range rows {
			own := r
			own.RequesterID = ptRef(ptCaller())
			out = append(out, r, own)
		}
	}
	add(ptRows())
	add(utRows())
	return out
}

func own(r Row) bool { return r.RequesterID != nil && *r.RequesterID == ptCaller() }

// flPlanner stands for plan and readList together: what a mutant replaces.
type flPlanner func(pol *Policy, p identity.Principal) (planned []plannedPolicy, list ListRead)

func flReal(pol *Policy, p identity.Principal) ([]plannedPolicy, ListRead) {
	planned := plan(pol, p, OpRead)
	list, _, _ := readList(planned, "r", 2, ListShapes{})
	return planned, list
}

// flFaults is the floor's contract on one policy: only own records in Go, and
// one list term, page and count, that starts with the floor and is not
// AllRows. It also returns how many rows the caller may read.
func flFaults(pol *Policy, planned []plannedPolicy, list ListRead) (faults []string, granted int) {
	for _, r := range flRows() {
		if _, _, ok := firstGrant(planned, r); ok {
			granted++
			if !own(r) {
				faults = append(faults, fmt.Sprintf("admits a record the caller did not request: %+v", r))
			}
		}
	}
	if list.AllRows {
		faults = append(faults, "AllRows is true")
	}
	if len(list.Branches) > 0 || len(list.CountBranches) > 0 {
		faults = append(faults, fmt.Sprintf("%d page and %d count branches, want one term", len(list.Branches), len(list.CountBranches)))
	}
	const floor = "(r.requester_id IS NOT NULL AND r.requester_id = $3::uuid)"
	for name, sql := range map[string]string{"page": list.Where, "count": list.CountWhere} {
		if sql == "false" {
			continue
		}
		_, rest, found := strings.Cut(sql, floor)
		if !found || strings.Trim(sql[:strings.Index(sql, floor)], "(") != "" || (rest != ")" && !strings.HasPrefix(rest, " AND ")) {
			faults = append(faults, name+" does not start with the floor: "+sql)
		}
	}
	for _, d := range list.Drivers {
		if d.From != "" {
			faults = append(faults, "a region drives the count, not the requester index")
		}
	}
	return faults, granted
}

func TestFloorHoldsForEveryPolicy(t *testing.T) {
	t.Parallel()
	total := 0
	for name, pol := range flPolicies(t, flExternal()) {
		planned, list := flReal(pol, flExternal())
		faults, granted := flFaults(pol, planned, list)
		for _, f := range faults {
			t.Errorf("%s: %s", name, f)
		}
		total += granted
	}
	if total == 0 {
		t.Fatal("the external caller reads nothing at all: the floor proves nothing")
	}
}

// The ADR's two mutants fail the same check the real planner passes.
func TestFloorMutantsAreCaught(t *testing.T) {
	t.Parallel()
	staff := flExternal()
	staff.Kind = identity.PrincipalKindUser
	for name, mutant := range map[string]flPlanner{
		"floor removed": func(pol *Policy, _ identity.Principal) ([]plannedPolicy, ListRead) {
			return flReal(BindUnder(pol, staff, []uuid.UUID{utUnit(1)}, utClosure()), staff)
		},
		"floor after AllRows": func(pol *Policy, p identity.Principal) ([]plannedPolicy, ListRead) {
			_, before := flReal(BindUnder(pol, staff, []uuid.UUID{utUnit(1)}, utClosure()), staff)
			planned, list := flReal(pol, p)
			list.AllRows = before.AllRows
			return planned, list
		},
	} {
		caught := 0
		for _, pol := range flPolicies(t, flExternal()) {
			planned, list := mutant(pol, flExternal())
			if faults, _ := flFaults(pol, planned, list); len(faults) > 0 {
				caught++
			}
		}
		if caught == 0 {
			t.Errorf("mutant %q passes the floor's check", name)
		}
	}
}

// The one list term, word for word: requester_id = me AND (P1 OR P2 …).
func TestFloorRendersOneBranch(t *testing.T) {
	t.Parallel()
	const floor = "(r.requester_id IS NOT NULL AND r.requester_id = $3::uuid)"
	pols := flPolicies(t, flExternal())
	for name, want := range map[string]string{
		"everyone":             "(" + floor + ")",
		"mine beside everyone": "(" + floor + ")",
		"open to everyone":     "((" + floor + " AND (r.state = ANY($4::text[]))))",
	} {
		sql, args := CompileRead(pols[name], flExternal(), "r", 2)
		if sql != want {
			t.Errorf("%s: %s, want %s", name, sql, want)
		}
		if len(args) == 0 || args[0] != ptCaller() {
			t.Errorf("%s: args = %v, want the caller first", name, args)
		}
	}
	sql, _ := CompileRead(pols["several"], flExternal(), "r", 2)
	if !strings.HasPrefix(sql, "(("+floor+" AND ((r.state = ANY($4::text[])) OR EXISTS (") || strings.Count(sql, "requester_id = $3::uuid") != 1 {
		t.Errorf("several policies: %s, want the floor once, then the OR", sql)
	}
	if br, _ := ReadBranches(pols["several"], flExternal(), "r", 2); len(br) != 1 {
		t.Errorf("ReadBranches gives %d branches, want 1", len(br))
	}
}

// Every op but read and write, and every path that names one policy.
func TestFloorOnEveryOp(t *testing.T) {
	t.Parallel()
	x := flExternal()
	mine, others := Row{State: "open", RequesterID: ptRef(ptCaller())}, Row{State: "open", RequesterID: ptRef(ptOther()), AssigneeID: ptRef(ptCaller())}
	pol := flPolicies(t, x)["everyone"]
	for _, op := range []string{OpRead, OpWrite} {
		if _, _, ok := Allows(pol, x, op, mine); !ok {
			t.Errorf("%s: refused on the caller's own record", op)
		}
		if _, _, ok := Allows(pol, x, op, others); ok {
			t.Errorf("%s: granted on somebody else's record", op)
		}
	}
	if _, _, ok := AllowsTo(pol, x, mine, "closed"); !ok {
		t.Error("transition: refused on the caller's own record")
	}
	if _, _, ok := AllowsTo(pol, x, others, "closed"); ok {
		t.Error("transition: granted on somebody else's record")
	}
	// internal, even by a policy that names the caller.
	for _, name := range []string{"everyone", "names the caller"} {
		p := flPolicies(t, x)[name]
		if _, _, ok := Allows(p, x, OpInternal, mine); ok {
			t.Errorf("%s: internal granted", name)
		}
		if sql, _ := CompileOp(p, x, OpInternal, "r", 0); sql != "false" {
			t.Errorf("%s: internal compiles to %s", name, sql)
		}
		if ex := Explain(p, x, x, mine); !ex.Allow || ex.Internal {
			t.Errorf("%s: explainer on own record = allow %v, internal %v", name, ex.Allow, ex.Internal)
		}
		if ex := Explain(p, x, x, others); ex.Allow || ex.Policy != "" {
			t.Errorf("%s: explainer allows somebody else's record by %q", name, ex.Policy)
		}
	}
	if NamedPolicyAllows(pol, "p0", x, OpRead, others) || !NamedPolicyAllows(pol, "p0", x, OpRead, mine) {
		t.Error("a workflow's named policy test ignores the floor")
	}
	fixed := NewRecordShape{InitialState: "open", FixedColumns: map[string]string{"who": "requester_id"}}
	if got := opsOf(pol, x, fixed); !slices.Equal(got, []string{OpRead, OpCreate, OpWrite}) {
		t.Errorf("Ops = %v, want read, create, write and never internal", got)
	}
	if err := checkWrite(pol, x, []Row{others, mine}, nil); err == nil {
		t.Error("a write that takes over somebody else's record passes")
	}
	noID := x
	noID.PrincipalID = uuid.Nil
	if got := plan(flPolicies(t, noID)["everyone"], noID, OpRead); got != nil {
		t.Errorf("an external caller with no id plans %d policies", len(got))
	}
}

// CI-X2: a caller whose kind nobody set, or that is no known kind, gets
// nothing on any op; a staff or system caller keeps today's access.
func TestUnknownKindPlansNothing(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"", "User", "guest", "external "} {
		p := utMe()
		p.Kind = kind
		for name, pol := range flPolicies(t, p) {
			for _, op := range []string{OpRead, OpWrite, OpInternal, OpTransition} {
				if got := plan(pol, p, op); got != nil {
					t.Errorf("kind %q, %s, %s: plans %d policies", kind, name, op, len(got))
				}
			}
			if sql, _ := CompileRead(pol, p, "r", 2); sql != "false" {
				t.Errorf("kind %q, %s: compiles to %s", kind, name, sql)
			}
		}
	}
	for _, kind := range []string{identity.PrincipalKindUser, identity.PrincipalKindIntegration, identity.PrincipalKindSystem} {
		p := utMe()
		p.Kind = kind
		if !ReadList(flPolicies(t, p)["everyone"], p, "r", 2).AllRows {
			t.Errorf("kind %q lost its access", kind)
		}
	}
}

// A binding made for one kind is not read for another.
func TestUnderBindingIsPerKind(t *testing.T) {
	t.Parallel()
	pol := utBound(t, `{"under":{"of":"caller"}}`)
	x := utMe()
	x.Kind = identity.PrincipalKindIntegration
	if planned := plan(pol, x, OpRead); len(planned) != 1 || planned[0].err == nil {
		t.Errorf("a user's binding was read for an integration: %+v", planned)
	}
}

// Staff SQL is byte-identical to the planner's before the floor. The golden
// was written at b3b3ce1e2 (the story branch before TICK-1513); a diff here is
// a change to every staff list, never a reason to regenerate it.
func TestStaffSQLGolden(t *testing.T) {
	t.Parallel()
	noID, lonely := ptNoID(), ptLonely()
	noID.TenantID, lonely.TenantID = utTenant(), utTenant()
	sqlGolden(t, "testdata/staff_sql.golden.json", map[string]identity.Principal{"in groups": utMe(), "no groups": lonely, "no id": noID})
}

// Customer SQL is byte-identical to the planner's before the guest's floor. The
// golden was written at 9abfe75a (before TICK-1724); a diff here is a change to
// every customer's list, never a reason to regenerate it.
func TestCustomerSQLGolden(t *testing.T) {
	t.Parallel()
	company := flExternal()
	company.ExternalMethod, company.Groups = externalaccess.MethodOIDC, nil
	sqlGolden(t, "testdata/customer_sql.golden.json", map[string]identity.Principal{"email": flExternal(), "oidc": company})
}

// sqlGolden compares the SQL of every flPolicies policy, op and list shape for
// each caller with the golden file.
func sqlGolden(t *testing.T, golden string, callers map[string]identity.Principal) {
	t.Helper()
	type entry struct {
		List ListRead
		Ops  map[string]string
		Args string
	}
	got := map[string]entry{}
	for who, p := range callers {
		for name, pol := range flPolicies(t, p) {
			for shape, s := range map[string]ListShapes{"walk": {}, "c3": FixedListShapes(ShapeC3), "records": FixedListShapes(ShapeRecords)} {
				e := entry{List: ReadListShaped(pol, p, "r", 2, s), Ops: map[string]string{}}
				e.Args, e.List.Args = fmt.Sprintf("%v", e.List.Args), nil
				for _, op := range []string{OpRead, OpWrite, OpInternal} {
					sql, args := CompileOp(pol, p, op, "r", 2)
					e.Ops[op] = fmt.Sprintf("%s %v", sql, args)
				}
				got[who+"/"+name+"/"+shape] = e
			}
		}
	}
	out, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, '\n')
	if os.Getenv("NAVA_UPDATE_STAFF_GOLDEN") == "1" {
		if err := os.WriteFile(golden, out, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("the SQL differs from %s", golden)
	}
}

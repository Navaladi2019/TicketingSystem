package authz

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// The guest's floor (ADR-017-E4 E4-1, TICK-1724): a guest gets only the record
// it raised and is still the requester of. The database half is in
// internal/records/pipeline and internal/server.

const (
	gfRequester = "(r.requester_id IS NOT NULL AND r.requester_id = $3::uuid)"
	gfFloor     = "(" + gfRequester + " AND (r.created_by IS NOT NULL AND r.created_by = $4::uuid))"
)

func gfCaller(method string) identity.Principal {
	p := flExternal()
	p.ExternalMethod = method
	return p
}

// gfRows are flRows, each raised by the caller, by somebody else and by nobody
// known.
func gfRows() []Row {
	var out []Row
	for _, r := range flRows() {
		for _, by := range []*uuid.UUID{nil, ptRef(ptCaller()), ptRef(ptOther())} {
			r.CreatedBy = by
			out = append(out, r)
		}
	}
	return out
}

func raised(r Row) bool { return own(r) && r.CreatedBy != nil && *r.CreatedBy == ptCaller() }

// gfListed evaluates the tree the list renders on r.
func gfListed(planned []plannedPolicy, r Row) bool {
	return slices.ContainsFunc(oneBranch(planned), func(pp plannedPolicy) bool { return pp.err == nil && pp.tree.eval(r) })
}

// CI-X29: whatever the rules and their order, a guest's list holds what opening
// each record says, and that is only the one it raised. A rule without a
// condition comes down to the floor alone, which is what would open the rest.
func TestGuestFloorListAgreesWithOpening(t *testing.T) {
	t.Parallel()
	guest := gfCaller(externalaccess.MethodGuest)
	pols := flPolicies(t, guest)
	pols["everyone, then open"] = ptDoc(t, `{"format":2,"conditions":[],"policies":[{"name":"a","ops":["read"],"when":`+everyRow()+`},{"name":"b","ops":["read"],"when":`+stateOpen()+`}]}`)
	pols["open, then everyone"] = ptDoc(t, `{"format":2,"conditions":[],"policies":[{"name":"b","ops":["read"],"when":`+stateOpen()+`},{"name":"a","ops":["read"],"when":`+everyRow()+`}]}`)
	granted := 0
	for name, pol := range pols {
		planned := plan(pol, guest, OpRead)
		for _, r := range gfRows() {
			_, _, opens := firstGrant(planned, r)
			if opens && !raised(r) {
				t.Errorf("%s: opens a record the guest did not raise: %+v", name, r)
			}
			if listed := gfListed(planned, r); listed != opens {
				t.Errorf("%s: listed %v, opens %v: requester %v, created_by %v", name, listed, opens, r.RequesterID, r.CreatedBy)
			}
			if opens {
				granted++
			}
		}
	}
	if granted == 0 {
		t.Fatal("the guest reads nothing at all: the floor proves nothing")
	}
}

// The list's term, word for word: both conditions outside the OR, page and
// count alike, in one branch that is never AllRows.
func TestGuestFloorRendersOneUnit(t *testing.T) {
	t.Parallel()
	guest := gfCaller(externalaccess.MethodGuest)
	pols := flPolicies(t, guest)
	for name, want := range map[string]string{
		"everyone":             "(" + gfFloor + ")",
		"mine beside everyone": "(" + gfFloor + ")",
		"everyone beside mine": "(" + gfFloor + ")",
		"open to everyone":     "((" + gfFloor + " AND (r.state = ANY($5::text[]))))",
	} {
		lr := ReadList(pols[name], guest, "r", 2)
		if lr.Where != want || lr.CountWhere != want {
			t.Errorf("%s: page %s, count %s, want %s", name, lr.Where, lr.CountWhere, want)
		}
		if len(lr.Args) < 2 || lr.Args[0] != ptCaller() || lr.Args[1] != ptCaller() {
			t.Errorf("%s: args = %v, want the caller twice first", name, lr.Args)
		}
	}
	for name, pol := range pols {
		lr := ReadList(pol, guest, "r", 2)
		if lr.AllRows || len(lr.Branches)+len(lr.CountBranches) > 0 {
			t.Errorf("%s: AllRows %v, %d page and %d count branches, want one narrowing term", name, lr.AllRows, len(lr.Branches), len(lr.CountBranches))
		}
		for _, sql := range []string{lr.Where, lr.CountWhere} {
			if sql != "false" && !strings.HasPrefix(strings.TrimLeft(sql, "("), strings.TrimLeft(gfFloor, "(")) {
				t.Errorf("%s: does not start with the guest's floor: %s", name, sql)
			}
			if n := strings.Count(sql, "r.created_by = "); sql != "false" && n != 1 {
				t.Errorf("%s: created_by appears %d times, want 1: %s", name, n, sql)
			}
		}
		if slices.ContainsFunc(lr.Drivers, func(d RegionDriver) bool { return d.From != "" }) {
			t.Errorf("%s: a region drives the count, not the requester index", name)
		}
	}
}

// Only a caller known to be a customer has the customer's floor. Anything else
// gets the guest's, so a forgotten method shows less, never more.
func TestFloorByMethod(t *testing.T) {
	t.Parallel()
	named := Row{State: "open", RequesterID: ptRef(ptCaller()), CreatedBy: ptRef(ptOther())} // staff raised it
	unknown := Row{State: "open", RequesterID: ptRef(ptCaller())}
	theirs := Row{State: "open", RequesterID: ptRef(ptCaller()), CreatedBy: ptRef(ptCaller())}
	moved := Row{State: "open", RequesterID: ptRef(ptOther()), CreatedBy: ptRef(ptCaller())}
	for method, customer := range map[string]bool{
		externalaccess.MethodEmail: true, externalaccess.MethodOIDC: true,
		externalaccess.MethodGuest: false, "": false, "saml": false, "Email": false, "email ": false,
	} {
		p := gfCaller(method)
		pol := flPolicies(t, p)["everyone"]
		for _, op := range []string{OpRead, OpWrite} {
			for what, c := range map[string]struct {
				row  Row
				want bool
			}{"raised by staff": {named, customer}, "raised by nobody known": {unknown, customer}, "raised by the caller": {theirs, true}, "given to someone else": {moved, false}} {
				if _, _, ok := Allows(pol, p, op, c.row); ok != c.want {
					t.Errorf("method %q, %s, %s: allowed %v, want %v", method, op, what, ok, c.want)
				}
			}
		}
		if _, _, ok := AllowsTo(pol, p, named, "closed"); ok != customer {
			t.Errorf("method %q: transition on a record staff raised: %v, want %v", method, ok, customer)
		}
		if got := NamedPolicyAllows(pol, "p0", p, OpRead, named); got != customer {
			t.Errorf("method %q: a workflow's policy test on a record staff raised: %v, want %v", method, got, customer)
		}
		if ex := Explain(pol, p, p, named); ex.Allow != customer {
			t.Errorf("method %q: the explainer on a record staff raised: %v, want %v", method, ex.Allow, customer)
		}
		if _, _, ok := Allows(pol, p, OpInternal, theirs); ok {
			t.Errorf("method %q: internal granted", method)
		}
	}
	// The method is an outside user's only: staff never have a floor.
	staff := utMe()
	staff.ExternalMethod = externalaccess.MethodGuest
	if !ReadList(flPolicies(t, staff)["everyone"], staff, "r", 2).AllRows {
		t.Error("a staff member with a method lost access")
	}
}

// The guest's own create and update pass the write check with no exception; a
// write that hands the record to someone else does not.
func TestGuestFloorWriteCheck(t *testing.T) {
	t.Parallel()
	guest := gfCaller(externalaccess.MethodGuest)
	pol := flPolicies(t, guest)["everyone"]
	theirs := Row{State: "open", RequesterID: ptRef(ptCaller()), CreatedBy: ptRef(ptCaller())}
	if err := checkWrite(pol, guest, []Row{theirs}, nil); err != nil {
		t.Errorf("the guest's own create: %v", err)
	}
	given := theirs
	given.RequesterID = ptRef(ptOther())
	if err := checkWrite(pol, guest, []Row{theirs, given}, nil); err == nil {
		t.Error("a write that gives the guest's record away passes")
	}
}

// created_by is the floor's own: a tenant's rule that names it is refused at
// publish, and one that reached storage voids its policy.
func TestRulesCannotNameCreatedBy(t *testing.T) {
	t.Parallel()
	for _, cond := range []Cond{
		{Column: "created_by", Op: CondEq, Caller: CallerSelf},
		{Column: "created_by", Op: CondEq, Values: []string{ptCaller().String()}},
	} {
		if _, st := planCond(cond, gfCaller(externalaccess.MethodGuest)); st != condInvalid {
			t.Errorf("planCond(%+v) = %v, want invalid", cond, st)
		}
	}
	publish := func(column string) []Problem {
		_, problems := Prepare([]byte(`{"rules":{"format":2,"conditions":[],"policies":[{"name":"p","ops":["read"],"when":{"cmp":{"column":"`+column+`","op":"eq","caller":"self"}}}]}}`), DefaultMaxDocumentBytes)
		return problems
	}
	if problems := publish("requester_id"); len(problems) != 0 {
		t.Fatalf("the same policy on requester_id is refused: %v", problems)
	}
	if problems := publish("created_by"); len(problems) == 0 {
		t.Error("a published policy may name created_by")
	}
}

// A guest is told it may create: a new record's creator is the caller, so the
// guest's floor can hold on it although no type maps created_by.
func TestGuestMayCreate(t *testing.T) {
	t.Parallel()
	shape := NewRecordShape{InitialState: "open", FixedColumns: map[string]string{"who": "requester_id"}}
	for _, m := range []string{externalaccess.MethodEmail, externalaccess.MethodGuest} {
		p := gfCaller(m)
		if got := opsOf(flPolicies(t, p)["everyone"], p, shape); !slices.Contains(got, OpCreate) {
			t.Errorf("%s: Ops = %v, want create", m, got)
		}
	}
}

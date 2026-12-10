package isolation

import (
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

// ADR-010-A6 tests 4 and 5, on the P3-32 and P11-10 worlds: transition rules
// added anywhere in a policy leave CompileRead and the list read byte for
// byte the same, and change no read, write or internal decision, so an
// allowed write never becomes a denial (A6 is allow-only).
//
// The agreement suites leave OpTransition out on purpose (A6-6): it is
// decided in Go only and has no SQL form to agree with.
func TestI5TransitionRulesChangeNoOtherOp(t *testing.T) {
	i5Quiet(t)
	seed, err := i5Seed()
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(seed, 6))
	w, f1 := i5Generate(seed)
	_, f2 := i5F2Generate(seed)
	// with is pol with a transition rule, sometimes a malformed one, before
	// each policy and after the last.
	with := func(pol *authz.Policy) *authz.Policy {
		out := *pol
		out.Document.Policies = nil
		add := func() {
			np := authz.NamedPolicy{Name: "t" + strconv.Itoa(len(out.Document.Policies)), Ops: []string{authz.OpTransition},
				To: []string{i5Pick(r, i5States())}, When: i5True()}
			if len(pol.Document.Policies) > 0 && i5Chance(r, 70) {
				np.When = i5Pick(r, pol.Document.Policies).When // shares its refs
			}
			if i5Chance(r, 10) {
				np.To = nil
			}
			out.Document.Policies = append(out.Document.Policies, np)
		}
		for _, np := range pol.Document.Policies {
			add()
			out.Document.Policies = append(out.Document.Policies, np)
		}
		add()
		return &out
	}
	cases := make([]i5F2Case, 0, len(f1)+len(f2))
	for _, c := range f1 {
		cases = append(cases, i5F2Case{Policy: c.Policy, Principals: c.Principals})
	}
	cases = append(cases, f2...)
	writes, moves := 0, 0
	for ci, c := range cases {
		if c.Policy == nil {
			continue
		}
		pol := with(c.Policy)
		for pi, p := range c.Principals[:i5F2UnitPrincipals] {
			plain, added := i5Bind(c.Policy, p, nil), i5Bind(pol, p, nil)
			wantSQL, wantArgs := authz.CompileRead(plain, p, "r", 2)
			gotSQL, gotArgs := authz.CompileRead(added, p, "r", 2)
			if gotSQL != wantSQL || !reflect.DeepEqual(gotArgs, wantArgs) {
				t.Fatalf("case %d principal %d: CompileRead = %s %v, want %s %v", ci, pi, gotSQL, gotArgs, wantSQL, wantArgs)
			}
			if got, want := authz.ReadList(added, p, "r", 2), authz.ReadList(plain, p, "r", 2); !reflect.DeepEqual(got, want) {
				t.Fatalf("case %d principal %d: ReadList = %+v, want %+v", ci, pi, got, want)
			}
			for i := 0; i < len(w.Records); i += 4 {
				row := w.Records[i].row(p)
				for _, op := range []string{authz.OpRead, authz.OpWrite, authz.OpInternal} {
					wantBy, wantTrace, want := authz.Allows(plain, p, op, row)
					gotBy, gotTrace, got := authz.Allows(added, p, op, row)
					if got != want || gotBy != wantBy || !reflect.DeepEqual(gotTrace, wantTrace) {
						t.Fatalf("case %d principal %d row %d: Allows(%s) = %q %v, want %q %v", ci, pi, i, op, gotBy, got, wantBy, want)
					}
					if op == authz.OpWrite && want {
						writes++
					}
				}
				if _, _, ok := authz.AllowsTo(added, p, row, i5States()[0]); ok {
					moves++
				}
			}
		}
	}
	// Both sides of the property were exercised.
	if writes == 0 || moves == 0 {
		t.Errorf("%d writes and %d transitions allowed, want some of each", writes, moves)
	}
}

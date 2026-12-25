package authz

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// Group and user ids of the classifier tests.
const (
	cg1 = "11111111-1111-4111-8111-111111111111"
	cg2 = "22222222-2222-4222-8222-222222222222"
	cg3 = "33333333-3333-4333-8333-333333333333"
	cu1 = "44444444-4444-4444-8444-444444444444"
)

// prepBody prepares a publish body or fails the test.
func prepBody(t testing.TB, body string) *Prepared {
	t.Helper()
	p, ps := Prepare([]byte(body), DefaultMaxDocumentBytes)
	if len(ps) > 0 {
		t.Fatalf("Prepare(%s): %v", body, ps)
	}
	return p
}

// doc2 is a format-2 publish body with the given policies and masks (JSON
// array texts) and no conditions.
func clDoc(policies, masks string) string {
	return `{"rules":{"format":2,"conditions":[],"policies":` + policies + `},"masks":` + masks + `}`
}

func clG(ids ...string) string {
	return `{"member_of":{"groups":["` + strings.Join(ids, `","`) + `"]}}`
}

const (
	clOpen     = `{"cmp":{"column":"state","op":"in","values":["open"]}}`
	clOpenN    = `{"cmp":{"column":"state","op":"in","values":["open","new"]}}`
	clMyGroups = `{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}`
	clReq      = `{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`
	clAsg      = `{"cmp":{"column":"assignee_id","op":"eq","caller":"self"}}`
)

func clPol(name, ops, when string) string {
	return `{"name":"` + name + `","ops":` + ops + `,"when":` + when + `}`
}

func clTPol(name, to, when string) string {
	return `{"name":"` + name + `","ops":["transition"],"to":` + to + `,"when":` + when + `}`
}

func clAll(ns ...string) string  { return `{"all":[` + strings.Join(ns, ",") + `]}` }
func clAny(ns ...string) string  { return `{"any":[` + strings.Join(ns, ",") + `]}` }
func clList(ps ...string) string { return `[` + strings.Join(ps, ",") + `]` }

type changeCase struct {
	name     string
	old, new string
	want     ChangeKind
	code     string // a reason code that must be present when widening
	pointer  string // its pointer, when set
}

func runChangeCases(t *testing.T, cases []changeCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyChange(prepBody(t, tc.old), prepBody(t, tc.new))
			if got.Kind != tc.want {
				t.Fatalf("kind = %s, want %s; reasons %+v", got.Kind, tc.want, got.Reasons)
			}
			if tc.want != ChangeWidening {
				if len(got.Reasons) != 0 {
					t.Fatalf("reasons on %s: %+v", got.Kind, got.Reasons)
				}
				return
			}
			if len(got.Reasons) == 0 {
				t.Fatal("widening with no reason")
			}
			if tc.code == "" {
				return
			}
			for _, r := range got.Reasons {
				if r.Code == tc.code && (tc.pointer == "" || r.Pointer == tc.pointer) {
					return
				}
			}
			t.Fatalf("no reason %s at %q in %+v", tc.code, tc.pointer, got.Reasons)
		})
	}
}

// TestClassifyTransition is the CTO ruling on TICK-1395 (to sets) and the
// Solution Architect's plan verdict on TICK-1414 (same to, other parts).
func TestClassifyTransition(t *testing.T) {
	who := clG(cg1)
	base := clDoc(clList(clTPol("close", `["resolved","closed"]`, clAll(who, clOpen))), `[]`)
	runChangeCases(t, []changeCase{
		{"to strict subset", base, clDoc(clList(clTPol("close", `["resolved"]`, clAll(who, clOpen))), `[]`), ChangeNarrowing, "", ""},
		{"to equal", base, base, ChangeNarrowing, "", ""},
		{"to equal reordered", base, clDoc(clList(clTPol("close", `["closed","resolved"]`, clAll(who, clOpen))), `[]`), ChangeNarrowing, "", ""},
		{"to superset", base, clDoc(clList(clTPol("close", `["resolved","closed","cancelled"]`, clAll(who, clOpen))), `[]`),
			ChangeWidening, ReasonTransitionToAdded, "/rules/policies/0/to/2"},
		{"to disjoint", base, clDoc(clList(clTPol("close", `["cancelled"]`, clAll(who, clOpen))), `[]`),
			ChangeWidening, ReasonTransitionToAdded, "/rules/policies/0/to/0"},
		{"transition added where none existed", clDoc(clList(clPol("r", `["read"]`, who)), `[]`),
			clDoc(clList(clPol("r", `["read"]`, who), clTPol("close", `["closed"]`, clAll(who, clOpen))), `[]`),
			ChangeWidening, ReasonPolicyAdded, "/rules/policies/1"},
		{"transition added with the when of a read policy", clDoc(clList(clPol("r", `["read"]`, who)), `[]`),
			clDoc(clList(clPol("r", `["read"]`, who), clTPol("close", `["closed"]`, who)), `[]`),
			ChangeWidening, ReasonOpAdded, "/rules/policies/1/ops/0"},
		{"transition removed", base, clDoc(`[]`, `[]`), ChangeNarrowing, "", ""},
		{"same to, where conjunct dropped", base, clDoc(clList(clTPol("close", `["resolved","closed"]`, who)), `[]`),
			ChangeWidening, ReasonConditionRelaxed, "/rules/policies/0/when"},
		{"same to, where conjunct relaxed", base, clDoc(clList(clTPol("close", `["resolved","closed"]`, clAll(who, clOpenN))), `[]`),
			ChangeWidening, ReasonConditionRelaxed, "/rules/policies/0/when"},
		{"same to, who grown", base, clDoc(clList(clTPol("close", `["resolved","closed"]`, clAll(clG(cg1, cg2), clOpen))), `[]`),
			ChangeWidening, ReasonSubjectAdded, "/rules/policies/0/when"},
		{"same to, where conjunct added", base, clDoc(clList(clTPol("close", `["resolved","closed"]`, clAll(who, clOpen, clMyGroups))), `[]`),
			ChangeNarrowing, "", ""},
		{"split into two policies covering the to set", base,
			clDoc(clList(clTPol("a", `["resolved"]`, clAll(who, clOpen)), clTPol("b", `["closed"]`, clAll(who, clOpen))), `[]`),
			ChangeNarrowing, "", ""},
	})
}

// clRef is a body whose one read policy reaches cond through a ref.
func clRef(cond string) string {
	return `{"rules":{"format":2,"conditions":[{"name":"c","expr":` + cond + `}],"policies":[` + clPol("p", `["read"]`, clAll(clG(cg1), `{"ref":"c"}`)) + `]},"masks":[]}`
}

// TestClassifyClauses covers every A1-6 clause.
func TestClassifyClauses(t *testing.T) {
	read := func(when string) string { return clDoc(clList(clPol("p", `["read"]`, when)), `[]`) }
	runChangeCases(t, []changeCase{
		{"added conjunct", read(clG(cg1)), read(clAll(clG(cg1), clOpen)), ChangeNarrowing, "", ""},
		{"added conjunct to an all", read(clAll(clG(cg1), clOpen)), read(clAll(clG(cg1), clOpen, clMyGroups)), ChangeNarrowing, "", ""},
		{"dropped conjunct", read(clAll(clG(cg1), clOpen)), read(clG(cg1)), ChangeWidening, ReasonConditionRelaxed, "/rules/policies/0/when"},
		{"op added", read(clG(cg1)), clDoc(clList(clPol("p", `["read","write"]`, clG(cg1))), `[]`), ChangeWidening, ReasonOpAdded, "/rules/policies/0/ops/1"},
		{"op removed", clDoc(clList(clPol("p", `["read","write"]`, clG(cg1))), `[]`), read(clG(cg1)), ChangeNarrowing, "", ""},
		{"internal op added", read(clG(cg1)), clDoc(clList(clPol("p", `["read","internal"]`, clG(cg1))), `[]`), ChangeWidening, ReasonOpAdded, ""},
		{"group set grown", read(clG(cg1)), read(clG(cg1, cg2)), ChangeWidening, ReasonSubjectAdded, ""},
		{"group set shrunk", read(clG(cg1, cg2)), read(clG(cg1)), ChangeNarrowing, "", ""},
		{"group set reordered", read(clG(cg1, cg2)), read(clG(cg2, cg1)), ChangeNarrowing, "", ""},
		{"group swapped", read(clG(cg1)), read(clG(cg2)), ChangeWidening, ReasonSubjectAdded, ""},
		{"user added", read(clG(cg1)), read(`{"member_of":{"groups":["` + cg1 + `"],"users":["` + cu1 + `"]}}`), ChangeWidening, ReasonSubjectAdded, ""},
		{"requester added", read(clAny(clG(cg1), clAsg)), read(clAny(clG(cg1), clAsg, clReq)), ChangeWidening, ReasonSubjectAdded, ""},
		{"requester removed", read(clAny(clG(cg1), clReq)), read(clG(cg1)), ChangeNarrowing, "", ""},
		{"assignee added", read(clG(cg1)), read(clAny(clG(cg1), clAsg)), ChangeWidening, ReasonSubjectAdded, ""},
		{"shared added", read(clG(cg1)), read(clAny(clG(cg1), `{"shared":true}`)), ChangeWidening, ReasonSubjectAdded, ""},
		{"shared removed", read(clAny(clG(cg1), `{"shared":true}`)), read(clG(cg1)), ChangeNarrowing, "", ""},
		{"state value added", read(clOpen), read(clOpenN), ChangeWidening, ReasonConditionRelaxed, ""},
		// Narrowing in fact, but not a change A1-6 compares: fails closed (R2).
		{"state value removed", read(clOpenN), read(clOpen), ChangeWidening, ReasonUndecidable, "/rules/policies/0/when"},
		{"state values reordered", read(clOpenN), read(`{"cmp":{"column":"state","op":"in","values":["new","open"]}}`), ChangeNarrowing, "", ""},
		{"renamed policy, same content", read(clG(cg1)), clDoc(clList(clPol("renamed", `["read"]`, clG(cg1))), `[]`), ChangeNarrowing, "", ""},
		{"policies reordered", clDoc(clList(clPol("a", `["read"]`, clG(cg1)), clPol("b", `["write"]`, clG(cg2))), `[]`),
			clDoc(clList(clPol("b", `["write"]`, clG(cg2)), clPol("a", `["read"]`, clG(cg1))), `[]`), ChangeNarrowing, "", ""},
		{"two policies merged into one any", clDoc(clList(clPol("a", `["read"]`, clG(cg1)), clPol("b", `["read"]`, clReq)), `[]`),
			read(clAny(clG(cg1), clReq)), ChangeWidening, ReasonPolicyAdded, "/rules/policies/0"},
		{"two policies of one op each merged into one", clDoc(clList(clPol("a", `["read"]`, clG(cg1)), clPol("b", `["write"]`, clG(cg1))), `[]`),
			clDoc(clList(clPol("p", `["read","write"]`, clG(cg1))), `[]`), ChangeWidening, ReasonOpAdded, "/rules/policies/0/ops/1"},
		{"one any split into two policies", read(clAny(clG(cg1), clReq)),
			clDoc(clList(clPol("a", `["read"]`, clG(cg1)), clPol("b", `["read"]`, clReq)), `[]`), ChangeNarrowing, "", ""},
		{"merged any with a member no old policy grants", clDoc(clList(clPol("a", `["read"]`, clG(cg1)), clPol("b", `["read"]`, clReq)), `[]`),
			read(clAny(clG(cg1), clReq, clAsg)), ChangeWidening, ReasonPolicyAdded, "/rules/policies/0"},
		{"new policy", read(clG(cg1)), clDoc(clList(clPol("p", `["read"]`, clG(cg1)), clPol("q", `["read"]`, clG(cg2))), `[]`), ChangeWidening, ReasonPolicyAdded, "/rules/policies/1"},
		{"ref vs inlined, ref new",
			read(clAll(clG(cg1), clOpen)),
			`{"rules":{"format":2,"conditions":[{"name":"open","expr":` + clOpen + `}],"policies":[` + clPol("p", `["read"]`, clAll(clG(cg1), `{"ref":"open"}`)) + `]},"masks":[]}`,
			ChangeNarrowing, "", ""},
		{"ref vs inlined, inlined new",
			`{"rules":{"format":2,"conditions":[{"name":"open","expr":` + clOpen + `}],"policies":[` + clPol("p", `["read"]`, clAll(clG(cg1), `{"ref":"open"}`)) + `]},"masks":[]}`,
			read(clAll(clG(cg1), clOpen)),
			ChangeNarrowing, "", ""},
		{"not over a narrower condition widens", read(clAll(clG(cg1), `{"not":`+clOpenN+`}`)), read(clAll(clG(cg1), `{"not":`+clOpen+`}`)), ChangeWidening, ReasonUndecidable, ""},
		{"same not, conjunct added", read(clAll(clG(cg1), `{"not":`+clOpen+`}`)), read(clAll(clG(cg1), `{"not":`+clOpen+`}`, clMyGroups)), ChangeNarrowing, "", ""},
		{"not added as a conjunct", read(clG(cg1)), read(clAll(clG(cg1), `{"not":`+clOpen+`}`)), ChangeNarrowing, "", ""},
		{"not around the subject set", read(clAll(clMyGroups, `{"not":`+clG(cg1, cg2)+`}`)), read(clAll(clMyGroups, `{"not":`+clG(cg1)+`}`)), ChangeWidening, ReasonUndecidable, ""},
		{"not over a wider condition", read(clAll(clG(cg1), `{"not":`+clOpen+`}`)), read(clAll(clG(cg1), `{"not":`+clOpenN+`}`)), ChangeWidening, ReasonUndecidable, ""},
		{"condition edited behind an unchanged ref", clRef(clOpen), clRef(clOpenN), ChangeWidening, ReasonConditionRelaxed, "/rules/policies/0/when"},
		{"under units shrunk", read(`{"under":{"of":["` + cg1 + `","` + cg2 + `"]}}`), read(`{"under":{"of":["` + cg1 + `"]}}`), ChangeWidening, ReasonUndecidable, ""},
		{"under units unchanged", read(`{"under":{"of":["` + cg1 + `","` + cg2 + `"]}}`), read(`{"under":{"of":["` + cg1 + `","` + cg2 + `"]}}`), ChangeNarrowing, "", ""},
		{"under units reordered", read(`{"under":{"of":["` + cg1 + `","` + cg2 + `"]}}`), read(`{"under":{"of":["` + cg2 + `","` + cg1 + `"]}}`), ChangeNarrowing, "", ""},
		{"under units grown", read(`{"under":{"of":["` + cg1 + `"]}}`), read(`{"under":{"of":["` + cg1 + `","` + cg2 + `"]}}`), ChangeWidening, ReasonConditionRelaxed, ""},
		{"under caller to listed", read(`{"under":{"of":"caller"}}`), read(`{"under":{"of":["` + cg1 + `"]}}`), ChangeWidening, ReasonUndecidable, ""},
		{"write fields shrunk", clDoc(clList(`{"name":"p","ops":["write"],"fields":["a","b"],"when":`+clG(cg1)+`}`), `[]`),
			clDoc(clList(`{"name":"p","ops":["write"],"fields":["a"],"when":`+clG(cg1)+`}`), `[]`), ChangeNarrowing, "", ""},
		{"write fields grown", clDoc(clList(`{"name":"p","ops":["write"],"fields":["a"],"when":`+clG(cg1)+`}`), `[]`),
			clDoc(clList(`{"name":"p","ops":["write"],"fields":["a","b"],"when":`+clG(cg1)+`}`), `[]`), ChangeWidening, ReasonOpAdded, "/rules/policies/0/fields/1"},
		{"write fields dropped (all fields)", clDoc(clList(`{"name":"p","ops":["write"],"fields":["a"],"when":`+clG(cg1)+`}`), `[]`),
			clDoc(clList(clPol("p", `["write"]`, clG(cg1))), `[]`), ChangeWidening, ReasonOpAdded, "/rules/policies/0"},
		{"write fields added (was all)", clDoc(clList(clPol("p", `["write"]`, clG(cg1))), `[]`),
			clDoc(clList(`{"name":"p","ops":["write"],"fields":["a"],"when":`+clG(cg1)+`}`), `[]`), ChangeNarrowing, "", ""},
	})
}

func clMask(field, read, write string) string {
	return `{"field":"` + field + `","read":` + read + `,"write":` + write + `}`
}

func clGrp(ids ...string) string { return `{"groups":["` + strings.Join(ids, `","`) + `"]}` }

func TestClassifyMasks(t *testing.T) {
	p := clList(clPol("p", `["read"]`, clG(cg1)))
	m := func(ms ...string) string { return clDoc(p, clList(ms...)) }
	none := clDoc(p, `[]`)
	runChangeCases(t, []changeCase{
		{"mask added", none, m(clMask("salary", clGrp(cg1), clGrp(cg1))), ChangeNarrowing, "", ""},
		{"mask unchanged", m(clMask("salary", clGrp(cg1), clGrp(cg1))), m(clMask("salary", clGrp(cg1), clGrp(cg1))), ChangeNarrowing, "", ""},
		{"masked property dropped", m(clMask("salary", clGrp(cg1), clGrp(cg1))), none, ChangeWidening, ReasonMaskPropertyDropped, "/masks"},
		{"masked property dropped beside another mask", m(clMask("salary", clGrp(cg1), clGrp(cg1)), clMask("grade", clGrp(cg1), clGrp(cg1))),
			m(clMask("grade", clGrp(cg1), clGrp(cg1))), ChangeWidening, ReasonMaskPropertyDropped, "/masks"},
		{"mask read grown", m(clMask("salary", clGrp(cg1), clGrp(cg1))), m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1))), ChangeWidening, ReasonMaskRelaxed, "/masks/0"},
		{"mask write grown", m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1))), m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1, cg2))), ChangeWidening, ReasonMaskRelaxed, "/masks/0"},
		{"mask read shrunk", m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1))), m(clMask("salary", clGrp(cg1), clGrp(cg1))), ChangeNarrowing, "", ""},
		{"two masks on one field, one removed", m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("salary", clGrp(cg2, cg3), clGrp(cg2))),
			m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1))), ChangeWidening, ReasonMaskRemoved, "/masks"},
		{"two masks on one field, a third added", m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("salary", clGrp(cg2, cg3), clGrp(cg2))),
			m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("salary", clGrp(cg2, cg3), clGrp(cg2)), clMask("salary", clGrp(cg2), clGrp(cg2))), ChangeNarrowing, "", ""},
		{"two masks on one field, replaced by one tighter than both", m(clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("salary", clGrp(cg2, cg3), clGrp(cg2))),
			m(clMask("salary", clGrp(cg2), `{}`)), ChangeNarrowing, "", ""},
		{"two masks on one field, one relaxed", m(clMask("salary", clGrp(cg1), clGrp(cg1)), clMask("salary", clGrp(cg2), clGrp(cg2))),
			m(clMask("salary", clGrp(cg1), clGrp(cg1)), clMask("salary", clGrp(cg2, cg3), clGrp(cg2))), ChangeWidening, ReasonMaskRelaxed, ""},
	})
}

func TestClassifyFormat1(t *testing.T) {
	f1 := `{"rules":[{"id":"agents","ops":["read","write"],"who":{"groups":["` + cg1 + `"]},"where":[{"column":"state","op":"in","values":["open"]}]}],"masks":[]}`
	runChangeCases(t, []changeCase{
		{"format-1 old, same content format-2 new, other name", f1,
			clDoc(clList(clPol("desk", `["read","write"]`, clAll(clAny(clG(cg1)), clOpen))), `[]`), ChangeNarrowing, "", ""},
		{"format-1 old, format-2 new with a conjunct", f1,
			clDoc(clList(clPol("desk", `["read"]`, clAll(clG(cg1), clOpen, clMyGroups))), `[]`), ChangeNarrowing, "", ""},
		{"format-1 old, format-2 new grows who", f1,
			clDoc(clList(clPol("agents", `["read","write"]`, clAll(clG(cg1, cg2), clOpen))), `[]`), ChangeWidening, ReasonSubjectAdded, ""},
		{"format-1 old, format-1 new with requester", f1,
			`{"rules":[{"id":"agents","ops":["read","write"],"who":{"groups":["` + cg1 + `"],"requester":true},"where":[{"column":"state","op":"in","values":["open"]}]}],"masks":[]}`,
			ChangeWidening, ReasonSubjectAdded, "/rules/0/when"},
	})
}

func TestClassifyInitialAndNil(t *testing.T) {
	p := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clG(cg1))), `[]`))
	if got := ClassifyChange(nil, p); got.Kind != ChangeInitial || len(got.Reasons) != 0 {
		t.Fatalf("nil old = %+v, want initial", got)
	}
	got := ClassifyChange(p, nil)
	if got.Kind != ChangeWidening || len(got.Reasons) != 1 || got.Reasons[0].Code != ReasonUndecidable {
		t.Fatalf("nil new = %+v, want widening undecidable", got)
	}
}

// TestClassifyFailsClosed: what the classifier cannot normalize is widening,
// undecidable, and an old policy the save-time checks void never matches.
func TestClassifyFailsClosed(t *testing.T) {
	old := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clG(cg1))), `[]`))
	bad := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clG(cg1))), `[]`))
	bad.Document.Policies[0].When = Node{Ref: "missing"}
	got := ClassifyChange(old, bad)
	if got.Kind != ChangeWidening || got.Reasons[0].Code != ReasonUndecidable || got.Reasons[0].Pointer != "/rules/policies/0" {
		t.Fatalf("unresolved ref in new = %+v", got)
	}

	// An old policy above the depth cap was voided by the planner: it granted
	// nothing, so a valid narrower-looking new policy is still widening.
	deep := clG(cg1)
	for range MaxDepth {
		deep = clAll(deep, clOpen)
	}
	voided := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clG(cg1))), `[]`))
	d, err := Decode([]byte(`{"format":2,"conditions":[],"policies":[` + clPol("p", `["read"]`, deep) + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	voided.Document = d
	if !invalidPolicies(d)(0) {
		t.Fatal("test document is not above the cap")
	}
	newer := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clAll(clG(cg1), clOpen, clMyGroups))), `[]`))
	if got := ClassifyChange(voided, newer); got.Kind != ChangeWidening {
		t.Fatalf("voided old = %+v, want widening", got)
	}

	// A budget too small to prove anything fails closed.
	c := &classifier{budget: 1, at: "/rules/policies"}
	if rs := c.policies(old.Document, old.Document); len(rs) == 0 || rs[0].Code != ReasonUndecidable {
		t.Fatalf("exhausted budget = %+v, want undecidable", rs)
	}
}

func TestClassifyReasonsSortedAndOnlyOnWidening(t *testing.T) {
	old := prepBody(t, clDoc(clList(clPol("p", `["read"]`, clG(cg1))), clList(clMask("salary", clGrp(cg1), clGrp(cg1)))))
	nw := prepBody(t, clDoc(clList(clPol("p", `["read","write"]`, clG(cg1, cg2)), clPol("q", `["read"]`, clG(cg3))), `[]`))
	got := ClassifyChange(old, nw)
	if got.Kind != ChangeWidening {
		t.Fatalf("kind = %s", got.Kind)
	}
	for i := 1; i < len(got.Reasons); i++ {
		a, b := got.Reasons[i-1], got.Reasons[i]
		if a.Pointer > b.Pointer || (a.Pointer == b.Pointer && a.Code > b.Code) {
			t.Fatalf("reasons not sorted: %+v", got.Reasons)
		}
	}
	codes := map[string]bool{}
	for _, r := range got.Reasons {
		codes[r.Code] = true
	}
	for _, want := range []string{ReasonSubjectAdded, ReasonPolicyAdded, ReasonMaskPropertyDropped} {
		if !codes[want] {
			t.Errorf("missing %s in %+v", want, got.Reasons)
		}
	}
}

// clGen builds random valid publish bodies for the fuzz test.
type clGen struct{ r *rand.Rand }

func (g clGen) leaf() string {
	switch g.r.IntN(6) {
	case 0:
		groups := []string{cg1, cg2, cg3}
		return clG(groups[:1+g.r.IntN(len(groups))]...)
	case 1:
		return clOpen
	case 2:
		return clOpenN
	case 3:
		return clReq
	case 4:
		return clMyGroups
	}
	return `{"shared":true}`
}

func (g clGen) node(depth int) string {
	if depth <= 1 || g.r.IntN(3) == 0 {
		return g.leaf()
	}
	switch g.r.IntN(3) {
	case 0:
		return `{"not":` + g.node(depth-1) + `}`
	case 1:
		return clAll(g.node(depth-1), g.node(depth-1))
	}
	return clAny(g.node(depth-1), g.node(depth-1))
}

func (g clGen) body() string {
	var ps []string
	for i := range 1 + g.r.IntN(4) {
		name := "p" + strconv.Itoa(i)
		when := g.node(4)
		switch g.r.IntN(4) {
		case 0:
			ps = append(ps, clTPol(name, `["closed"]`, when))
		case 1:
			ps = append(ps, `{"name":"`+name+`","ops":["write"],"fields":["a"],"when":`+when+`}`)
		default:
			ps = append(ps, clPol(name, `["read","internal"]`, when))
		}
	}
	var ms []string
	if g.r.IntN(2) == 0 {
		ms = append(ms, clMask("salary", clGrp(cg1, cg2), clGrp(cg1)))
	}
	return clDoc(clList(ps...), clList(ms...))
}

// clFresh is a group no generated document names.
const clFresh = "55555555-5555-4555-8555-555555555555"

// widen returns a body that gives someone access body does not: a policy for
// a fresh group, a fresh group or-ed into a policy, a dropped or relaxed
// mask, or a new transition target.
func (g clGen) widen(body string) string {
	switch g.r.IntN(5) {
	case 0:
		if strings.Contains(body, `"field":"salary"`) {
			return strings.Replace(body, clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("salary", clGrp(cg1, cg2, clFresh), clGrp(cg1)), 1)
		}
	case 1:
		if strings.Contains(body, `"to":["closed"]`) {
			return strings.Replace(body, `"to":["closed"]`, `"to":["closed","reopened"]`, 1)
		}
	case 2:
		if i := strings.Index(body, `"when":`); i >= 0 {
			// Or a fresh group into the first policy's when.
			rest := body[i+len(`"when":`):]
			end := matchingBrace(rest)
			return body[:i] + `"when":` + clAny(rest[:end], clG(clFresh)) + rest[end:]
		}
	case 3:
		if strings.Contains(body, `"masks":[{`) {
			return strings.Replace(body, clMask("salary", clGrp(cg1, cg2), clGrp(cg1)), clMask("grade", clGrp(cg1), clGrp(cg1)), 1)
		}
	}
	return strings.Replace(body, `"policies":[`, `"policies":[`+clPol("fresh", `["read"]`, clG(clFresh))+`,`, 1)
}

// matchingBrace is the index just past the JSON object s starts with.
func matchingBrace(s string) int {
	depth, inStr := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case inStr && c == '\\':
			i++
		case inStr && c == '"':
			inStr = false
		case inStr:
		case c == '"':
			inStr = true
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

// FuzzClassifyChange: a document classified against itself is narrowing (no
// change), and against a widened copy it is never narrowing.
func FuzzClassifyChange(f *testing.F) {
	for _, s := range []uint64{1, 2, 3, 42, 1418} {
		f.Add(s, s*7+1)
	}
	f.Fuzz(func(t *testing.T, s1, s2 uint64) {
		g := clGen{rand.New(rand.NewPCG(s1, s2))}
		body := g.body()
		d, ps := Prepare([]byte(body), DefaultMaxDocumentBytes)
		if len(ps) > 0 {
			t.Skip()
		}
		if got := ClassifyChange(d, d); got.Kind != ChangeNarrowing {
			t.Fatalf("d vs d = %+v\n%s", got, body)
		}
		wide := g.widen(body)
		w, ps := Prepare([]byte(wide), DefaultMaxDocumentBytes)
		if len(ps) > 0 {
			t.Fatalf("widened body does not prepare: %v\n%s", ps, wide)
		}
		if got := ClassifyChange(d, w); got.Kind == ChangeNarrowing {
			t.Fatalf("d vs widen(d) is narrowing\nold %s\nnew %s", body, wide)
		}
	})
}

// TestClassifyChangeRandom runs the fuzz property over many seeds on every
// test run (the fuzz corpus alone is five).
func TestClassifyChangeRandom(t *testing.T) {
	for s := range uint64(300) {
		g := clGen{rand.New(rand.NewPCG(s, s^0x9e3779b97f4a7c15))}
		body := g.body()
		d, ps := Prepare([]byte(body), DefaultMaxDocumentBytes)
		if len(ps) > 0 {
			continue
		}
		if got := ClassifyChange(d, d); got.Kind != ChangeNarrowing {
			t.Fatalf("seed %d: d vs d = %+v\n%s", s, got, body)
		}
		wide := g.widen(body)
		w, ps := Prepare([]byte(wide), DefaultMaxDocumentBytes)
		if len(ps) > 0 {
			t.Fatalf("seed %d: widened body does not prepare: %v\n%s", s, ps, wide)
		}
		if got := ClassifyChange(d, w); got.Kind == ChangeNarrowing {
			t.Fatalf("seed %d: d vs widen(d) is narrowing\nold %s\nnew %s", s, body, wide)
		}
	}
}

package authz

// SPIKE for RFC-059 question 4 (TICK-1877). Throwaway: never committed.
// Hypothesis: the existing branch machinery (readBranches, readList,
// disjunctCount, splitAt) can carry the RFC-059 read floor as two branches,
// own AND P and company AND P', each with its floor arm whole, and the list
// agrees with opening one row, for every policy shape the floor tests use.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

const spikeColShared = "shared_customer_id"

func spK() uuid.UUID { return uuid.MustParse("0b000000-0000-4000-8000-0000000000e1") } // Acme, the company the caller manages
func spG() uuid.UUID { return uuid.MustParse("0b000000-0000-4000-8000-0000000000e2") } // Globex

// spRefold is group()'s folding over already planned children.
func spRefold(op pop, kids []pnode) pnode {
	if op == pNot {
		k := kids[0]
		if k.isConst() {
			return constant(k.op == pFalse)
		}
		return pnode{op: pNot, kids: []pnode{k}}
	}
	absorb := pFalse
	if op == pAny {
		absorb = pTrue
	}
	var keep []pnode
	for _, k := range kids {
		switch {
		case k.op == absorb:
			return k
		case k.isConst():
		default:
			keep = append(keep, k)
		}
	}
	switch len(keep) {
	case 0:
		return constant(op == pAll)
	case 1:
		return keep[0]
	}
	return pnode{op: op, kids: keep}
}

// spPrime is P'. rfcText=true is the RFC's wording: only the caller:self
// requester leaf counts as true. rfcText=false evaluates every requester leaf
// at requester = me, which is what "as if it were their own" means.
// It never writes into n: planned trees share children through the memo.
func spPrime(n pnode, me uuid.UUID, rfcText bool) pnode {
	switch n.op {
	case pCmp:
		if n.cond.column != metadata.ColumnRequesterID {
			return n
		}
		if rfcText {
			if n.cond.scalar && n.cond.ids[0] == me {
				return constant(true)
			}
			return n
		}
		return constant(slices.Contains(n.cond.ids, me))
	case pAll, pAny, pNot:
		kids := make([]pnode, len(n.kids))
		for i, k := range n.kids {
			kids[i] = spPrime(k, me, rfcText)
		}
		return spRefold(n.op, kids)
	}
	return n
}

// spArms is one policy planned under the new read floor: arm 1 is plan()'s
// tree as today (own AND t), arm 2 is company AND P' (absent when P' is false).
type spArms struct {
	own, company pnode
	hasCompany   bool
	t            pnode // the policy's own tree, for the spec
}

func spCompanyLeaf(k uuid.UUID) pnode {
	return pnode{op: pCmp, cond: plannedCond{column: spikeColShared, ids: []uuid.UUID{k}, scalar: true}, floored: true, isFloor: true}
}

func spPlan(t *testing.T, pol *Policy, me, k uuid.UUID, rfcText bool) []spArms {
	t.Helper()
	p := flExternal()
	var out []spArms
	for _, pp := range plan(pol, p, OpRead) {
		if pp.err != nil {
			continue
		}
		var body pnode
		switch {
		case pp.tree.isFloor:
			body = constant(true)
		case pp.tree.floored && pp.tree.op == pAll && len(pp.tree.kids) == 2:
			body = pp.tree.kids[1]
		default:
			t.Fatalf("unexpected floored shape %+v", pp.tree)
		}
		a := spArms{own: pp.tree, t: body}
		pr := spPrime(body, me, rfcText)
		switch pr.op {
		case pFalse:
		case pTrue:
			a.company, a.hasCompany = spCompanyLeaf(k), true
		default:
			a.company, a.hasCompany = pnode{op: pAll, kids: []pnode{spCompanyLeaf(k), pr}, floored: true}, true
		}
		out = append(out, a)
	}
	return out
}

// spOneBranch is the proposed oneBranch: two plannedPolicies, one per arm, each
// floored (so splitAt never distributes it) and each starting with its arm.
func spOneBranch(arms []spArms, k uuid.UUID) []plannedPolicy {
	var naive []plannedPolicy
	for _, a := range arms {
		naive = append(naive, plannedPolicy{tree: a.own})
	}
	for _, a := range arms {
		if a.hasCompany {
			naive = append(naive, plannedPolicy{tree: a.company})
		}
	}
	return oneBranch(naive)
}

// spRows: flRows, each unstamped, stamped Acme (K) and stamped Globex.
func spRows() []Row {
	var out []Row
	for _, r := range flRows() {
		for _, s := range []*uuid.UUID{nil, ptRef(spK()), ptRef(spG())} {
			r.SharedCustomerID = s
			out = append(out, r)
		}
	}
	return out
}

func spStamped(r Row) bool { return r.SharedCustomerID != nil && *r.SharedCustomerID == spK() }

// spSpec is the RFC's sentence: own and P, or stamped K and P on the row as if
// the caller were its requester.
func spSpec(arms []spArms, r Row) bool {
	asOwn := r
	asOwn.RequesterID = ptRef(ptCaller())
	for _, a := range arms {
		if own(r) && a.t.eval(r) {
			return true
		}
		if spStamped(r) && a.t.eval(asOwn) {
			return true
		}
	}
	return false
}

func spListed(planned []plannedPolicy, r Row) bool {
	for _, pp := range planned {
		if pp.err != nil {
			continue
		}
		for _, d := range pp.tree.disjunctTrees() {
			if d.eval(r) {
				return true
			}
		}
	}
	return false
}

func spPolicies(t *testing.T) map[string]*Policy {
	pols := flPolicies(t, flExternal())
	doc := func(when string) *Policy {
		return ptDoc(t, `{"format":2,"conditions":[],"policies":[{"name":"p","ops":["read"],"when":`+when+`}]}`)
	}
	pols["requester literal (other)"] = doc(fmt.Sprintf(`{"cmp":{"column":"requester_id","op":"in","values":[%q]}}`, ptOther()))
	pols["requester literal (me and other)"] = doc(fmt.Sprintf(`{"cmp":{"column":"requester_id","op":"in","values":[%q,%q]}}`, ptCaller(), ptOther()))
	pols["mine and open"] = doc(`{"all":[` + isRequester() + `,` + stateOpen() + `]}`)
	pols["mine or open"] = doc(`{"any":[` + isRequester() + `,` + stateOpen() + `]}`)
	pols["not mine"] = doc(`{"not":` + isRequester() + `}`)
	return pols
}

// Q4: the proposed shape, through today's readBranches and readList.
func TestSpikeTwoBranchFloor(t *testing.T) {
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range spPolicies(t) {
			if !yield(n) {
				return
			}
		}
	})
	pols := spPolicies(t)
	rows := spRows()
	for _, name := range names {
		pol := pols[name]
		arms := spPlan(t, pol, ptCaller(), spK(), false)
		two := spOneBranch(arms, spK())
		faults, granted, company := 0, 0, 0
		for _, r := range rows {
			spec := spSpec(arms, r)
			opens := false
			for _, a := range arms {
				if a.own.eval(r) || (a.hasCompany && a.company.eval(r)) {
					opens = true
				}
			}
			listed := spListed(two, r)
			if opens != spec || listed != spec {
				faults++
			}
			if listed && !own(r) && !spStamped(r) {
				t.Errorf("%s: FLOOR BROKEN on %+v", name, r)
			}
			if listed {
				granted++
				if !own(r) {
					company++
				}
			}
		}
		c := &compiler{alias: "r", base: 2}
		br, over := readBranches(two, c)
		lr, _, _ := readList(two, "r", 2, ListShapes{})
		armOK := len(br) == 2 && strings.Contains(br[0], "r.requester_id IS NOT NULL AND r.requester_id = $3::uuid") &&
			strings.HasPrefix(strings.TrimLeft(br[1], "("), "r.shared_customer_id IS NOT NULL")
		if !slices.ContainsFunc(arms, func(a spArms) bool { return a.hasCompany }) {
			armOK = len(br) <= 1 // P' folds to false: the own arm alone
		}
		t.Logf("%-34s rows granted %3d (company-only %3d) faults %d | branches %d over=%v armsWhole=%v page=%d count=%d drivers=%v",
			name, granted, company, faults, len(br), over, armOK, len(lr.Branches), len(lr.CountBranches), lr.Drivers)
		if faults > 0 || !armOK {
			t.Errorf("%s: faults %d, armsWhole %v: %q", name, faults, armOK, br)
		}
	}
	// One rendering, as the comment quotes it.
	arms := spPlan(t, pols["open to everyone"], ptCaller(), spK(), false)
	c := &compiler{alias: "r", base: 2}
	br, _ := readBranches(spOneBranch(arms, spK()), c)
	for i, b := range br {
		t.Logf("open to everyone, branch %d: %s", i+1, b)
	}
	t.Logf("args: %v", c.args)
}

// Mutant 1: feed the two arms, as two floored policies, to today's oneBranch.
func TestSpikeTodayOneBranchMergesArms(t *testing.T) {
	pols := spPolicies(t)
	for _, name := range []string{"not mine", "open to everyone", "everyone", "requester literal (other)"} {
		arms := spPlan(t, pols[name], ptCaller(), spK(), false)
		var naive []plannedPolicy
		for _, a := range arms {
			naive = append(naive, plannedPolicy{tree: a.own})
			if a.hasCompany {
				naive = append(naive, plannedPolicy{tree: a.company})
			}
		}
		merged := spTodayOneBranch(naive)
		wrongIn, wrongOut := 0, 0
		for _, r := range spRows() {
			spec, got := spSpec(arms, r), spListed(merged, r)
			if got && !spec {
				wrongIn++
			}
			if !got && spec {
				wrongOut++
			}
		}
		c := &compiler{alias: "r", base: 2}
		t.Logf("%-26s today's oneBranch -> %d plan(s); rows wrongly listed %d, wrongly missing %d; SQL %s",
			name, len(merged), wrongIn, wrongOut, compileRead(merged, c))
	}
}

// Mutant 2: the RFC's literal wording of P' against "as if it were their own".
func TestSpikePrimeWording(t *testing.T) {
	pols := spPolicies(t)
	for _, name := range []string{"requester literal (other)", "requester literal (me and other)", "open to everyone", "mine and open", "not mine", "not a ref"} {
		rfc := spPlan(t, pols[name], ptCaller(), spK(), true)
		full := spPlan(t, pols[name], ptCaller(), spK(), false)
		extra := 0
		for _, r := range spRows() {
			a, b := false, false
			for _, x := range rfc {
				a = a || (x.hasCompany && x.company.eval(r))
			}
			for _, x := range full {
				b = b || (x.hasCompany && x.company.eval(r))
			}
			if a && !b {
				extra++
			}
		}
		t.Logf("%-34s company rows granted by RFC wording but not by 'as if own': %d", name, extra)
	}
}

// spTodayOneBranch is oneBranch as it is at d41ccf76, verbatim.
func spTodayOneBranch(planned []plannedPolicy) []plannedPolicy {
	var own pnode
	var rest []pnode
	bare := false
	for _, pp := range planned {
		switch {
		case pp.err != nil:
			continue
		case !pp.tree.floored:
			return planned
		case pp.tree.isFloor:
			own, bare = pp.tree, true
		default:
			own, rest = pp.tree.kids[0], append(rest, pp.tree.kids[1])
		}
	}
	switch {
	case bare:
		return []plannedPolicy{{tree: own}}
	case len(rest) == 0:
		return planned
	case len(rest) == 1:
		return []plannedPolicy{{tree: pnode{op: pAll, kids: []pnode{own, rest[0]}, floored: true}}}
	}
	return []plannedPolicy{{tree: pnode{op: pAll, kids: []pnode{own, {op: pAny, kids: rest}}, floored: true}}}
}

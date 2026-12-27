<!-- Archived from TICK-1877 comment 01a2b863-5c06-7816-8f8d-058b4107bc0c, 2026-12-27T16:44:09Z. Mention links are shown as plain names. -->

**Technical Architect, RFC-059 round 1: changes needed. 1 blocking item (its fix is tested), 4 non-blocking, and §2 misses no path that returns ticket data.**

**Question 4: yes, but not by changing `oneBranch` alone as §2 says.** I tested it on the code at `d41ccf76` (S72), with a prototype of the floor and P′ in a throwaway test file in the real `authz` package.

## Findings

| # | Verdict | Mechanism | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | **blocking** (fix tested) | §2: "`oneBranch` returns the two branches" | `readBranches` (`acl.go:553`), `readList` (`:398`) and `compileRead` (`:256`) each call `oneBranch` **again** on what they get. Today's `oneBranch` (`plan.go:230-255`) assumes there is one floor. For each floored policy it overwrites `own` with that policy's `kids[0]`, so every policy ends up under the **last** policy's floor. So two arms passed in as two policies merge into one: `company AND (P OR P′)`. On the test rows, the list **dropped 32 of the manager's own tickets** ("everyone") and 22 ("open to everyone"). It added 0 extra tickets, so it shows less and nothing leaks. But the list no longer agrees with opening one ticket, which D8 and CI-C2 require. **Fix:** `oneBranch` merges per arm. It groups floored policies by their floor arm and returns one policy per arm, own arm first. Each arm stays whole, two arms are never merged, and calling it twice gives the same result. With that fix, the RFC's matrix gives 0 faults (table below). **The full `authz` suite passes with it: 219 tests, `ok`.** | Known |
| F2 | non-blocking | P′ = "the test *the requester is me* counted as true" | That wording doesn't match the RFC's own rule, "exactly when they could read it if it were their own". A literal list such as `requester_id in [Bob]` stays tested on the real row, so a staff rule naming Bob opens Bob's company tickets to the manager. In my matrix that is 1 company row granted by the wording and refused by "as if their own". **Fix:** test **every** `requester_id` leaf with requester = me and fold it to a constant. This is `spPrime(…, false)` below. P′ must also be built **as a copy**: the planner shares condition trees between policies (`plan.go:464-483`), so changing them in place would also change the write floor's P. There is no helper that folds a planned tree again, so the build needs one (`spRefold`). | Known |
| F3 | non-blocking | Which ticket types are shared, at read time (§2 row 3, CI-C3 "switch off the type") | N2 lists four conditions for `K`, and none of them is per type. `plan()` knows `pol.EntityType`, but nothing gives it the type's `company_shared` flag. The stamp alone can't do it: switching a type off has to hide tickets that are already stamped. **Fix:** N2 also puts the shared types on `Principal`, read from the settings document (`x.doc`, which `checkSQL` already reads). `floor()` adds the company arm only when `pol.EntityType` is one of them. | Known (gap in the text) |
| F4 | non-blocking | Explainer, "says which arm granted" | The trace is `pp.named` (`plan.go:319, 653-663`), and it is built from P, not P′. When the company arm grants a ticket, the trace still shows P's values, for example "mine = false", next to "granted". **Fix:** for the company arm, trace P′'s named trees, and mark the trace `via: company`. | Known (from code; not tested) |
| F5 | non-blocking | The list SQL in §2 | The engine doesn't output §2's branch 2. `readBranches` adds `AND NOT <branch 1>` (output below). It is equivalent, and placeholders `$3`, `$4` are reused. **The `Design spike` (§7) must time the SQL the engine outputs** (take it from a golden test), not the SQL written by hand. | Known |

**Confirmed sound**
- **A tenant rule can't name `shared_customer_id`.** Three places allow only four columns (state, requester, assignee, assignment group): the planner (`plan.go:521`, which voids such a policy), the publish check (`policycheck.go:436`) and the database check (`acl_rules_valid_format2` migration). Keep it out of all three. CI-C2 should state that.
- **Code that forgets the stamp shows less.** A nil `SharedCustomerID` makes the leaf false (`plannedCond.allows`, `plan.go:611`). Every place that builds a `Row` must set it: `pipeline.rowOf`, `pipeline.RowOf` and `pipeline.RowWith`. If one misses it, the effect is less access, not more.
- **Comments, adding (§2 row 6).** The fault is real. `AddComment` → `readableRecord` → `CanRead` only (`pipeline/comments.go:99-105, 211-238`). The other paths that check reading before a write also check writing: transition (`pipeline.go:1048` → `DecideTransition`) and link (`comments.go:151-158` → `CanWrite`). So comments are the only path to fix.
- **Two branches fit the list engine.** There are 2 branches, under the limit of 16 (`ReadBranchThreshold`). The page and the count both split into 2. No region driver runs (`driverKey` returns "" for a floored term), so the requester and stamp indexes drive the list, not a region probe.

## §2 completeness: no path is missing

Outside users can reach only the operations marked `x-nava-external`. `externalGate` (`internal/server/external_gate.go:19-60`) returns 403 for anything else, right after sign-in, before any handler runs. At `d41ccf76` the marked operations are: `listRecords`, `createRecord`, `getRecord`, `getRecordHistory`, `addRecordComment`, `listRecordComments`, `listRecordTransitions`, `transitionRecord`, `/me`, `entity-types`, `entity-types/{key}` and its `capabilities`, and `theme`.
- **Search** isn't its own operation. Data filters and searchable fields run inside the `listRecords` condition, so the floor covers them.
- **Exports** (`audit_export`), **attachments** (no such operation), **links** (`addRecordLink`, `listRecordLinks`), `patchRecord` and the explainer endpoint aren't open to outside users.
- **Mail:** at this commit, mail to outside users carries sign-in codes only (`portal.go:382`). S73's notices aren't on this branch, so "notices go to the requester only" is **Inferred**. **Add CI-C13:** on a stamped ticket, a staff reply, a state change and a requester reply send no mail to the manager.
- **Ask:** add one sentence to §2: "Outside users reach only `x-nava-external` operations (`externalGate`); RFC-059 marks none." Add a test that fails if any operation gains the mark without a change to this ADR.

## Proposed text for §2 (for the Solution Architect)

> List row, change column: "`oneBranch` keeps **one branch per floor arm**. It merges policies only under the same arm, own arm first, and never merges two arms. It is called again by `readBranches`, `readList` and `compileRead`, so it must give the same result when run twice. `isFloor` now means 'one arm, never taken apart'."
> Under the table: "P′ = P with every `requester_id` leaf tested as requester = me and folded to a constant. It is built as a copy, because conditions are shared between policies."

## What I ran

- **Setup:** `main` `f9db7ac` and the S72 commit `d41ccf76`, Go 1.27.5 (`go.mod` toolchain), windows/amd64. Pure Go, no database, no CPU slot: the whole run took 3 s.
- **Local throwaway edits, never pushed:** `Row.SharedCustomerID`, one `case` in `plannedCond.allows`, and the arm-aware `oneBranch`.
- **Matrix:** the 17 policy shapes from `flPolicies` plus 5 of my own (literal requester lists, "mine and open", "mine or open", "not mine"). Each runs against `flRows` × stamp ∈ {none, Acme = `K`, Globex}.
- **Check on every row:** opening the ticket (Go tree), the list (each branch tree from `disjunctTrees`) and the RFC's sentence must give the same answer. Separately: nothing is listed outside own ∪ stamped-`K`, `readBranches` returns one branch per arm, and each branch starts with its whole arm.

| Result | Count |
|---|---|
| Policy shapes with 0 faults and their floor intact | **22 / 22** |
| Shapes listed as 2 branches (page 2, count 2, no driver) | 18 |
| Shapes with 1 branch (P′ folds to false, so own arm only, which is correct) | 4 (`not a ref`, `not mine`, `not requester`, `requester literal (other)`) |
| Today's `oneBranch` given the two arms (mutant) | own tickets missing: 32 (`everyone`), 22 (`open to everyone`); wrongly listed: 0 |
| P′ as the RFC words it vs "as if their own" | 1 extra company row (`requester literal (other)`) |
| Full `go test ./internal/authz/` with the arm-aware `oneBranch` | `ok` (219 tests, 201 s) |

The engine's SQL for "open to everyone" (`$3` = me, `$5` = `K`):
```sql
-- branch 1
(((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.state = ANY($4::text[]))))
-- branch 2
(((r.shared_customer_id IS NOT NULL AND r.shared_customer_id = $5::uuid) AND (r.state = ANY($6::text[])))
  AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.state = ANY($4::text[]))))
```

**Not covered here:** whether the SQL and Go answers agree on a real database. That is CI-C2's job, and it needs Postgres. The prototype's answers in Go match the RFC's sentence.

**How to rerun:** check out `d41ccf76` and apply the three edits below. Then run `go test ./internal/authz/ -run Spike -v`. To see the mutant fail in the list, use today's `oneBranch` instead.

<details><summary>Arm-aware <code>oneBranch</code> (replaces <code>plan.go:230-255</code>) and the <code>Row</code> / <code>allows</code> edits</summary>

```go
// acl.go, type Row: add
	SharedCustomerID *uuid.UUID
// plan.go, plannedCond.allows: add
	case spikeColShared: // "shared_customer_id"
		col = r.SharedCustomerID

func oneBranch(planned []plannedPolicy) []plannedPolicy {
	type arm struct {
		floor pnode
		rest  []pnode
		bare  bool
	}
	var order []string
	arms := map[string]*arm{}
	for _, pp := range planned {
		switch {
		case pp.err != nil:
			continue
		case !pp.tree.floored:
			return planned
		}
		f := pp.tree
		if !f.isFloor {
			f = pp.tree.kids[0]
		}
		k := spikeArmKey(f)
		a := arms[k]
		if a == nil {
			a = &arm{floor: f}
			arms[k] = a
			order = append(order, k)
		}
		if pp.tree.isFloor {
			a.bare = true
		} else {
			a.rest = append(a.rest, pp.tree.kids[1])
		}
	}
	if len(order) == 0 {
		return planned
	}
	var out []plannedPolicy
	for _, k := range order {
		a := arms[k]
		switch {
		case a.bare:
			out = append(out, plannedPolicy{tree: a.floor})
		case len(a.rest) == 1:
			out = append(out, plannedPolicy{tree: pnode{op: pAll, kids: []pnode{a.floor, a.rest[0]}, floored: true}})
		default:
			out = append(out, plannedPolicy{tree: pnode{op: pAll, kids: []pnode{a.floor, {op: pAny, kids: a.rest}}, floored: true}})
		}
	}
	return out
}

// spikeArmKey identifies an arm by its columns. A build should use an explicit arm id on pnode instead.
func spikeArmKey(n pnode) string {
	if n.op == pCmp {
		return n.cond.column
	}
	k := ""
	for _, c := range n.kids {
		k += spikeArmKey(c) + "&"
	}
	return k
}
```
</details>

<details><summary>Spike test: <code>internal/authz/spike_rfc059_test.go</code></summary>

```go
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

```
</details>

Spike code is throwaway and was not pushed. The engineers own the change.

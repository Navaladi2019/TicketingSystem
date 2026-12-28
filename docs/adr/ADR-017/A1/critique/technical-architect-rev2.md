<!-- Archived from TICK-1877 comment 01a2bb75-0089-71fc-bddb-1049fb2192ca, 2026-12-28T07:02:16Z. Mention links are shown as plain names. -->

**Technical Architect, review of RFC-059 rev 2 (customer groups): VERDICT: APPROVE. Nothing is blocking.** I extended the prototype to replying and to moves, and ran it on the same rule shapes. Seeing never gave a right to act, and a `write` rule never let a colleague move a ticket. The parts I approved in rev 1 still hold. Three notes for the build follow, all non-blocking.

## What I tested

**Code and tools:** the same S72 code (`d41ccf76`) and Go 1.27.5, pure Go, no database or CPU slot needed. It took 1 s.

**The model, as rev 2 §2 describes it:**
- `floor()` takes the operation. The company arm is added for `read` from `See` and for `transition` from `Move`. `write` and every other operation get none.
- `CanReply` = read **and** (own **or** stamped `K` with `Reply`).
- A move runs in the pipeline's real order: `CanRead` first (`pipeline.go:1048`), then `DecideTransition`, which is `CanWrite(before, after)` **or** `CanTransition` → `AllowsTo`, with `to` filtered.
- The planner, `P′`/`M′` and `isFloor` are the real code. P′ follows F2: every `requester_id` leaf is answered as if the requester were me.

**The matrix:**
- 27 rule shapes: the 22 from rev 1, plus 5 that mix `write` and transition rules.
- × 5 sets of rights: none, see, see+reply, see+move, all.
- × 84 rows: the ticket is the caller's own, an Acme colleague's, a Globex ticket, or unstamped.
- × reply, and moves to `open` and to `closed`.

Each answer was compared with rev 2 §2's table, which I wrote out separately from the raw rule trees. The state model's steps and the field masks are left out: they apply to own and colleague tickets alike.

| Check | Result |
|---|---|
| Cells (see, reply and two moves), total | 45,360 |
| Differences from §2's table | **0** |
| I1: acting without seeing | **0** |
| I2: a colleague acting without that right | **0** |
| I3: a `write` rule admitting a colleague's ticket | **0** |
| I4: anything outside "own or stamped `K`" | **0** |
| Colleague acts allowed, so the test proves something | 644 |
| Moves of the caller's own ticket allowed | 3,435 |

**Mutants. All three fail, as they must:**

| Mutant | Differences | I2 | I3 |
|---|---|---|---|
| The arm of *see* used for `transition` | 210 | 210 | 0 |
| A company arm added to `write` | 414 | 286 | 1,525 |
| `AddComment` without `CanReply`, as today | 434 | 434 | 0 |

**A `write` rule for a colleague's ticket, the named cases (all rights given):**

| Rules | Colleague moves | ... if a `write` rule counted | Own moves |
|---|---|---|---|
| Everyone may write, no transition rule | **0** | 12 | 48 |
| Everyone writes, the requester may cancel | 7 (only to `closed`, from the transition rule) | 12 | 48 |
| A transition rule that names Bob | **0** (M′ answers "no", as F2 requires) | 0 | 0 |
| Anyone may cancel open tickets | 7 | 7 | 33 |

## Confirmed sound, from the code

- **A `write` rule can never also be a transition rule.** A policy with `transition` may hold no other operation (`policycheck.go:362-377`). So "only transition rules count for a colleague" is a clean split.
- **A move skips the write check.** For `Transition: true`, the write and field checks are replaced by `DecideTransition` (`pipeline.go:173-176, 1084, 1120`). So a colleague's move fails only where it should: the `CanWrite` branch is false under the own-only write floor, and only `CanTransition` is left.
- **A move with a comment needs both rights.** `TransitionRecord` runs `DecideTransition`, then `AddComment` (where `CanReply` will run), then the write, all in one transaction (`records_transitions.go:226-245`). A move without *reply* plus a comment rolls back as a whole, as §6 says.
- **Rev 1's parts hold.** The read floor, P′ and one branch per arm are unchanged. The F1 and F2 tests from rev 1 still pass in the same run. `Ops` (capabilities) and `TestPolicyRef` see no change: the write floor and `PrincipalOf` are the same as before.

## Notes for the build (non-blocking)

| # | Note | Evidence | Proposed text or test |
|---|---|---|---|
| T1 | "the condition for *see* AND …" on the move row holds **only because every caller reads first**. `AllowsTo` and `CanTransition` themselves don't check reading. A member with *move* could pass `M′` on a ticket the read rules hide, for example "requester may reopen closed tickets" when the read rule is "open only". Today all three callers check reading first: `pipeline.go:1048` → `:1060`, `records_transitions.go:82` → `:87`, and `:212` → `:234`. | Known | Add to CI-C6, a mutant that must fail: `DecideTransition` reached without a read check. Or make the read check part of `CanTransition` for outside users. Either is fine. |
| T2 | The `to` list exists per policy (`AllowsTo` filters `pp.to` before it evaluates). The company arm must stay on each transition policy, as in the prototype. Merging the arms the way `oneBranch` does for lists would lose the `to` lists. Today `AllowsTo` doesn't call `oneBranch`, so nothing is wrong. | Known | One line under §2: "Transition plans are never merged with `oneBranch`. The arm is added per policy." |
| T3 | Customer groups must never become `identity.Principal.Groups`. N2 puts only the three type sets on `Principal`, which is right. If the group ids went into `Groups`, rules on `member_of`, `my_groups` and group shares would start answering for outside users. | Inferred | Add to CI-C14: an outside user's `Principal.Groups` stays empty with any number of customer groups. |

**Rev 2's question for me** (does the company arm for `transition` hold in `AllowsTo` for the same rule shapes?): **yes.** The table above covers 27 shapes, the 22 from rev 1 and 5 more.

**How to rerun:** check out `d41ccf76` and apply the three edits from my round-1 comment. Add the file below next to `spike_rfc059_test.go`, then run `go test ./internal/authz/ -run Spike -v`. The spike code is throwaway: it wasn't committed or pushed.

<details><summary>Spike test: <code>internal/authz/spike_rfc059_rev2_test.go</code></summary>

```go
package authz

// SPIKE for RFC-059 rev 2 (TICK-1877): customer groups with see, reply and
// move. Throwaway: never committed. Extends spike_rfc059_test.go.
//
// Hypothesis: with floor() taking the op (read gets the arm from See,
// transition from Move, every other op none), CanReply = read AND (own OR
// stamped K AND Reply), and DecideTransition's order (CanRead, then CanWrite
// OR CanTransition), for every rule shape and every combination of rights:
//   I1 acting implies seeing; I2 a colleague acts only with that right;
//   I3 a write rule never admits a colleague's ticket; I4 nothing outside
//   own or stamped K; and the three answers equal the RFC's table (§2).

import (
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type spRights struct{ see, reply, move bool }

func (r spRights) String() string {
	s := ""
	for _, x := range []struct {
		on bool
		n  string
	}{{r.see, "see"}, {r.reply, "+reply"}, {r.move, "+move"}} {
		if x.on {
			s += x.n
		}
	}
	if s == "" {
		return "none"
	}
	return s
}

var spAllRights = []spRights{{}, {see: true}, {see: true, reply: true}, {see: true, move: true}, {see: true, reply: true, move: true}}

// spMutant switches one rule of the design off.
type spMutant struct {
	transitionFromSee bool // the arm of see used for transition
	writeArm          bool // the company arm added for write
	noReplyCheck      bool // AddComment checks read only (today)
	writeForColleague bool // DecideTransition lets a write rule count via the company arm
}

type spTree struct {
	tree pnode
	to   []string
}

// spPlanOp is plan() with the rev 2 floor: the company arm only when the op's
// own set has the type.
func spPlanOp(t *testing.T, pol *Policy, op string, rt spRights, m spMutant) []spTree {
	t.Helper()
	arm := false
	switch op {
	case OpRead:
		arm = rt.see
	case OpTransition:
		arm = rt.move
		if m.transitionFromSee {
			arm = rt.see
		}
	case OpWrite:
		arm = m.writeArm || m.writeForColleague
	}
	var out []spTree
	for _, pp := range plan(pol, flExternal(), op) {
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
		tree := pp.tree
		if arm {
			if pr := spPrime(body, ptCaller(), false); pr.op != pFalse {
				company := spCompanyLeaf(spK())
				if pr.op != pTrue {
					company = pnode{op: pAll, kids: []pnode{company, pr}, floored: true}
				}
				tree = pnode{op: pAny, kids: []pnode{pp.tree, company}}
			}
		}
		out = append(out, spTree{tree: tree, to: pp.to})
	}
	return out
}

func spAny(ts []spTree, r Row, to string) bool {
	for _, x := range ts {
		if (to == "" || slices.Contains(x.to, to)) && x.tree.eval(r) {
			return true
		}
	}
	return false
}

type spImpl struct{ read, write, trans []spTree }

func spBuild(t *testing.T, pol *Policy, rt spRights, m spMutant) spImpl {
	return spImpl{spPlanOp(t, pol, OpRead, rt, m), spPlanOp(t, pol, OpWrite, rt, m), spPlanOp(t, pol, OpTransition, rt, m)}
}

func (im spImpl) see(r Row) bool { return spAny(im.read, r, "") }

// checkWrite: every row (before and after) admitted by some write policy.
func (im spImpl) canWrite(before, after Row) bool {
	return spAny(im.write, before, "") && spAny(im.write, after, "")
}

func (im spImpl) reply(r Row, rt spRights, m spMutant) bool {
	if !im.see(r) {
		return false
	}
	if m.noReplyCheck {
		return true
	}
	return own(r) || (spStamped(r) && rt.reply)
}

// move is the pipeline's order: CanRead (pipeline.go:1048), then
// DecideTransition: CanWrite(before, after) OR CanTransition(before, to).
// The state model's edge and the state field's masks are not modelled.
func (im spImpl) move(r Row, to string) bool {
	if to == r.State || !im.see(r) {
		return false
	}
	after := r
	after.State = to
	return im.canWrite(r, after) || spAny(im.trans, r, to)
}

// The spec, from RFC-059 rev 2 §2, written from the raw policy trees.
type spSpec2 struct{ read, write, trans []plannedPolicy }

func spSpecOf(pol *Policy) spSpec2 {
	p := flExternal()
	return spSpec2{plan(pol, p, OpRead), plan(pol, p, OpWrite), plan(pol, p, OpTransition)}
}

func spBody(pp plannedPolicy) pnode {
	if pp.tree.isFloor {
		return constant(true)
	}
	return pp.tree.kids[1]
}

func spHolds(pps []plannedPolicy, r Row, to string) bool {
	for _, pp := range pps {
		if pp.err == nil && (to == "" || slices.Contains(pp.to, to)) && spBody(pp).eval(r) {
			return true
		}
	}
	return false
}

func spAsOwn(r Row) Row { r.RequesterID = ptRef(ptCaller()); return r }

func (s spSpec2) see(r Row, rt spRights) bool {
	return (own(r) && spHolds(s.read, r, "")) || (spStamped(r) && rt.see && spHolds(s.read, spAsOwn(r), ""))
}
func (s spSpec2) reply(r Row, rt spRights) bool {
	return s.see(r, rt) && (own(r) || (spStamped(r) && rt.reply))
}
func (s spSpec2) move(r Row, rt spRights, to string) bool {
	if to == r.State || !s.see(r, rt) {
		return false
	}
	after := r
	after.State = to
	if own(r) {
		return (spHolds(s.write, r, "") && spHolds(s.write, after, "")) || spHolds(s.trans, r, to)
	}
	return spStamped(r) && rt.move && spHolds(s.trans, spAsOwn(r), to)
}

func spPolicies2(t *testing.T) map[string]*Policy {
	pols := spPolicies(t)
	doc := func(ps ...string) *Policy {
		return ptDoc(t, `{"format":2,"conditions":[],"policies":[`+joinComma(ps)+`]}`)
	}
	pol := func(name, ops, when string) string {
		return fmt.Sprintf(`{"name":%q,"ops":%s,"when":%s}`, name, ops, when)
	}
	tr := func(name, to, when string) string {
		return fmt.Sprintf(`{"name":%q,"ops":["transition"],"to":[%q],"when":%s}`, name, to, when)
	}
	pols["W everyone may write, no transition rule"] = doc(pol("r", `["read"]`, everyRow()), pol("w", `["write"]`, everyRow()))
	pols["W everyone writes, requester may cancel"] = doc(pol("r", `["read"]`, everyRow()), pol("w", `["write"]`, everyRow()), tr("c", "closed", isRequester()))
	pols["W requester reads, writes, cancels, reopens"] = doc(pol("r", `["read","write"]`, isRequester()), tr("c", "closed", isRequester()), tr("o", "open", isRequester()))
	pols["W cancel open tickets, anyone"] = doc(pol("r", `["read"]`, everyRow()), tr("c", "closed", stateOpen()))
	pols["W cancel only if requester is Bob"] = doc(pol("r", `["read"]`, everyRow()), tr("c", "closed", fmt.Sprintf(`{"cmp":{"column":"requester_id","op":"in","values":[%q]}}`, ptOther())))
	return pols
}

func joinComma(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

type spCount struct{ cells, faults, i1, i2, i3, i4, colleagueActs, ownActs int }

func spRun(t *testing.T, pols map[string]*Policy, m spMutant) (spCount, map[string]int) {
	var c spCount
	perPolicy := map[string]int{}
	tos := []string{"open", "closed"}
	for name, pol := range pols {
		spec := spSpecOf(pol)
		for _, rt := range spAllRights {
			im := spBuild(t, pol, rt, m)
			for _, r := range spRows() {
				see, rep := im.see(r), im.reply(r, rt, m)
				colleague := !own(r)
				c.cells += 2
				if see != spec.see(r, rt) || rep != spec.reply(r, rt) {
					c.faults++
					perPolicy[name]++
				}
				if rep && !see {
					c.i1++
				}
				if colleague && rep && !rt.reply {
					c.i2++
				}
				if (see || rep) && !own(r) && !spStamped(r) {
					c.i4++
				}
				if colleague && rep {
					c.colleagueActs++
				}
				for _, to := range tos {
					mv := im.move(r, to)
					c.cells++
					if mv != spec.move(r, rt, to) {
						c.faults++
						perPolicy[name]++
					}
					if mv && !see {
						c.i1++
					}
					if colleague && mv && !rt.move {
						c.i2++
					}
					if mv && !own(r) && !spStamped(r) {
						c.i4++
					}
					if colleague && mv {
						c.colleagueActs++
					}
					if !colleague && mv {
						c.ownActs++
					}
					after := r
					after.State = to
					if colleague && im.canWrite(r, after) {
						c.i3++
					}
				}
			}
		}
	}
	return c, perPolicy
}

func TestSpikeRev2Rights(t *testing.T) {
	pols := spPolicies2(t)
	c, per := spRun(t, pols, spMutant{})
	t.Logf("design: %d policy shapes x %d rights x %d rows; %d cells; faults vs spec %d; I1 act-without-see %d; I2 colleague act without the right %d; I3 write admits a colleague %d; I4 outside own/K %d; colleague acts allowed %d; own moves allowed %d",
		len(pols), len(spAllRights), len(spRows()), c.cells, c.faults, c.i1, c.i2, c.i3, c.i4, c.colleagueActs, c.ownActs)
	if c.faults+c.i1+c.i2+c.i3+c.i4 > 0 {
		t.Errorf("design fails: %+v %v", c, per)
	}
	if c.colleagueActs == 0 {
		t.Fatal("no colleague ever acts: the test proves nothing")
	}
	for _, mc := range []struct {
		name string
		m    spMutant
	}{
		{"arm of see used for transition", spMutant{transitionFromSee: true}},
		{"company arm on write", spMutant{writeArm: true}},
		{"AddComment without CanReply (today)", spMutant{noReplyCheck: true}},
	} {
		mc2, _ := spRun(t, pols, mc.m)
		t.Logf("mutant %-38s faults %4d  I1 %d  I2 %4d  I3 %4d  I4 %d", mc.name, mc2.faults, mc2.i1, mc2.i2, mc2.i3, mc2.i4)
		if mc2.faults+mc2.i2+mc2.i3 == 0 {
			t.Errorf("mutant %s is not caught", mc.name)
		}
	}
	// The write rule for a colleague, named cases.
	for _, name := range []string{"W everyone may write, no transition rule", "W everyone writes, requester may cancel", "W cancel only if requester is Bob", "W cancel open tickets, anyone"} {
		pol := pols[name]
		all := spRights{true, true, true}
		im := spBuild(t, pol, all, spMutant{})
		mut := spBuild(t, pol, all, spMutant{writeForColleague: true})
		var colleague, colleagueMut, ownN int
		for _, r := range spRows() {
			for _, to := range []string{"open", "closed"} {
				if !own(r) && spStamped(r) && im.move(r, to) {
					colleague++
				}
				if !own(r) && spStamped(r) && mut.move(r, to) {
					colleagueMut++
				}
				if own(r) && im.move(r, to) {
					ownN++
				}
			}
		}
		t.Logf("%-44s all rights: colleague moves %3d (with write counted: %3d); own moves %3d", name, colleague, colleagueMut, ownN)
	}
	_ = uuid.Nil
}
```
</details>

VERDICT: APPROVE

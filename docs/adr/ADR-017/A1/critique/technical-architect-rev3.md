<!-- Archived from TICK-1877 comment 01a2bb83-45f8-7646-a6e1-0071794b3af5, 2026-12-28T07:17:52Z. Mention links are shown as plain names. -->

**Technical Architect, last re-check of RFC-059 rev 3: T1, T2 and T3 are resolved, and a move needs both the listed state and a transition rule. VERDICT: APPROVE.** The list of states changes the model, so I reran the matrix with it, on the same S72 code (`d41ccf76`) and Go 1.27.5. The full run took 0.7 s.

## T1 to T3

| Item | Status | Rev 3 wording compared with the code and the prototype |
|---|---|---|
| **T1** read check inside `CanTransition` | **Resolved** | §2 says "`CanTransition` itself checks reading for an outside user, on the row before the move". CI-C6 has the mutant "`CanTransition` without its read check, reached directly". **The rerun shows why both matter:** through today's callers that mutant changes nothing (0 faults), because all three read first. But a direct call grants **20** colleague moves on tickets the caller can't see, for example "requester may reopen" when the read rule is "open only". With the check inside, it grants 0. **Known.** The `CanWrite` side of `DecideTransition` has no read check of its own. That is still safe: `write` keeps the own-only floor, so a colleague can never pass that side. |
| **T2** no `oneBranch` for transitions | **Resolved** | "Transition plans are never merged with `oneBranch`. The arm is added per policy." That is the prototype's shape. `AllowsTo` filters `pp.to` per policy (`acl.go:196-200`). |
| **T3** `Principal.Groups` | **Resolved** | N2: "Customer group ids never go into `Principal.Groups`". CI-C14: "`Principal.Groups` stays empty with any number of customer groups". |

## A move needs both the listed state and a transition rule

**Model:** the company arm for `transition` is added only when the target `s` is in `Move(T)`. That arm uses M′, so the rule is asked as if the ticket were the caller's own. `CanTransition` checks reading itself, and the caller's read check and `DecideTransition` run in the pipeline's order, as before.

**Matrix:**
- 29 rule shapes: rev 2's 27, plus "read open only; requester may reopen" and "cancel in January, reopen rule added later".
- × 9 sets of rights: none, and see × with or without reply × `move_states` ∈ {none, [closed], [open], [open, closed]}.
- × 84 rows × the targets `open` and `closed`.

| Check | Result |
|---|---|
| Cells | 43,848 |
| Differences from §2's row "reopen, cancel" | **0** |
| A colleague's move to a state not on the list | **0** |
| A move without the right to see | **0** |
| `CanTransition` reached directly, granting a ticket the caller can't see | **0** |
| Colleague moves allowed, so the test proves something | 468 |
| **Mutant:** yes/no right, as in rev 2 | 234 differences, all of them moves to an unlisted state |
| **Mutant:** `CanTransition` without its read check | 20 moves on unseen tickets when reached directly |

**Security's B2 case, by name.** The rules allow the requester to cancel, and a "reopen" rule was added later. A group whose list is [closed]: **0 colleague moves to `open`**, against 5 under the yes/no right. Moves to `closed` stay at 7. Giving the group [open] gives exactly those 5.

**The other rev 3 sentences in §2 hold:**
- **"A rule added later gives existing groups nothing":** shown above.
- **"The list limits the target, not where the ticket comes from":** right. The list holds targets only, and M′ decides the starting state.
- **"The dropped state gives nothing, because the state model has no step to it":** right. `DecideTransition` returns false before any access check when `def.AllowsTransition(before.State, to)` fails (`pipeline/transition.go:39`).
- **"The limit of N15 applies to the move, not to the list":** worth keeping as written. `listRecordTransitions` calls `DecideTransition` once per possible state (`records_transitions.go:86-87`). A limit placed inside `DecideTransition` would count every list view.

**For the build:** today `plan()` doesn't receive the target state, and `AllowsTo` filters by state only after planning. For "only for a listed target", `floor()` must therefore be given the target for `transition`, which is what the prototype does (one plan per target). "A plan for `transition` without a target gets no company arm" is the safe default for every other caller. That is what rev 3 says, so no change is needed.

**How to rerun:** check out `d41ccf76` and apply the three edits from my round-1 comment. Add `spike_rfc059_rev2_test.go` (from my rev 2 comment) and the file below, then run `go test ./internal/authz/ -run Spike -v`. The spike code is throwaway and wasn't pushed.

<details><summary>Spike test: <code>internal/authz/spike_rfc059_rev3_test.go</code></summary>

```go
package authz

// SPIKE for RFC-059 rev 3 (TICK-1877): the move right is a list of target
// states (move_states). Throwaway: never committed. Builds on the rev 2 file.
//
// Hypothesis: with the company arm added for transition only when the target
// s is in Move(T), and CanTransition checking read itself for an outside
// user, for every rule shape and every list of states:
//   a colleague moves to s only if s is listed AND a transition rule (M') allows
//   it; a later rule for an unlisted state gives nothing; acting implies seeing,
//   even when CanTransition is reached without the caller's read check.

import (
	"fmt"
	"slices"
	"testing"
)

type spRights3 struct {
	see, reply bool
	moveTo     []string
}

func (r spRights3) String() string {
	if !r.see {
		return "none"
	}
	s := "see"
	if r.reply {
		s += "+reply"
	}
	return s + fmt.Sprintf("+move%v", r.moveTo)
}

func spAllRights3() []spRights3 {
	out := []spRights3{{}}
	for _, rep := range []bool{false, true} {
		for _, mv := range [][]string{nil, {"closed"}, {"open"}, {"open", "closed"}} {
			out = append(out, spRights3{see: true, reply: rep, moveTo: mv})
		}
	}
	return out
}

type spMutant3 struct {
	yesNo            bool // rev 2: the arm if the list is non-empty, whatever the target
	noReadInCanTrans bool // CanTransition without its own read check
}

type spImpl3 struct {
	read, write []spTree
	trans       map[string][]spTree // per target state
	rt          spRights3
	m           spMutant3
}

func spBuild3(t *testing.T, pol *Policy, rt spRights3, m spMutant3) spImpl3 {
	im := spImpl3{rt: rt, m: m, trans: map[string][]spTree{}}
	im.read = spPlanOp(t, pol, OpRead, spRights{see: rt.see}, spMutant{})
	im.write = spPlanOp(t, pol, OpWrite, spRights{}, spMutant{})
	for _, to := range []string{"open", "closed"} {
		arm := slices.Contains(rt.moveTo, to)
		if m.yesNo {
			arm = len(rt.moveTo) > 0
		}
		im.trans[to] = spPlanOp(t, pol, OpTransition, spRights{see: rt.see, move: arm}, spMutant{})
	}
	return im
}

func (im spImpl3) see(r Row) bool { return spAny(im.read, r, "") }

// canTransition is CanTransition as rev 3 words it: for an outside user it
// checks read on the row before the move, then AllowsTo with the target.
func (im spImpl3) canTransition(r Row, to string) bool {
	if !im.m.noReadInCanTrans && !im.see(r) {
		return false
	}
	return spAny(im.trans[to], r, to)
}

// move is the pipeline: the caller's read check, then DecideTransition.
func (im spImpl3) move(r Row, to string) bool {
	if to == r.State || !im.see(r) {
		return false
	}
	after := r
	after.State = to
	return (spAny(im.write, r, "") && spAny(im.write, after, "")) || im.canTransition(r, to)
}

func (s spSpec2) see3(r Row, rt spRights3) bool {
	return s.see(r, spRights{see: rt.see})
}

func (s spSpec2) move3(r Row, rt spRights3, to string) bool {
	if to == r.State || !s.see3(r, rt) {
		return false
	}
	after := r
	after.State = to
	if own(r) {
		return (spHolds(s.write, r, "") && spHolds(s.write, after, "")) || spHolds(s.trans, r, to)
	}
	return spStamped(r) && slices.Contains(rt.moveTo, to) && spHolds(s.trans, spAsOwn(r), to)
}

func spPolicies3(t *testing.T) map[string]*Policy {
	pols := spPolicies2(t)
	doc := func(ps ...string) *Policy {
		return ptDoc(t, `{"format":2,"conditions":[],"policies":[`+joinComma(ps)+`]}`)
	}
	pol := func(name, ops, when string) string {
		return fmt.Sprintf(`{"name":%q,"ops":%s,"when":%s}`, name, ops, when)
	}
	tr := func(name, to, when string) string {
		return fmt.Sprintf(`{"name":%q,"ops":["transition"],"to":[%q],"when":%s}`, name, to, when)
	}
	// Read hides closed tickets, but the requester may reopen closed ones: M' true where P' is false.
	pols["X read open only; requester may reopen"] = doc(pol("r", `["read"]`, stateOpen()), tr("o", "open", isRequester()))
	// January: requester may cancel. March: a rule for a second target is added.
	pols["X cancel (January) + reopen added later"] = doc(pol("r", `["read"]`, everyRow()), tr("c", "closed", isRequester()), tr("o", "open", isRequester()))
	return pols
}

func TestSpikeRev3MoveStates(t *testing.T) {
	pols := spPolicies3(t)
	rights := spAllRights3()
	run := func(m spMutant3) (cells, faults, unlisted, noSee, directNoSee, colleague int) {
		for _, pol := range pols {
			spec := spSpecOf(pol)
			for _, rt := range rights {
				im := spBuild3(t, pol, rt, m)
				for _, r := range spRows() {
					for _, to := range []string{"open", "closed"} {
						mv := im.move(r, to)
						cells++
						if mv != spec.move3(r, rt, to) {
							faults++
						}
						if mv && !own(r) {
							colleague++
							if !slices.Contains(rt.moveTo, to) {
								unlisted++
							}
						}
						if mv && !im.see(r) {
							noSee++
						}
						// CanTransition reached directly, without the caller's read check.
						if !own(r) && to != r.State && im.canTransition(r, to) && !im.see(r) {
							directNoSee++
						}
					}
				}
			}
		}
		return
	}
	c, f, u, ns, d, col := run(spMutant3{})
	t.Logf("design: %d shapes x %d rights x %d rows x 2 targets = %d cells; faults vs spec %d; colleague move to an unlisted state %d; move without see %d; CanTransition reached directly grants an unseen colleague ticket %d; colleague moves allowed %d",
		len(pols), len(rights), len(spRows()), c, f, u, ns, d, col)
	if f+u+ns+d > 0 || col == 0 {
		t.Errorf("design fails")
	}
	for _, mc := range []struct {
		name string
		m    spMutant3
	}{{"yes/no right (rev 2)", spMutant3{yesNo: true}}, {"CanTransition without its read check", spMutant3{noReadInCanTrans: true}}} {
		_, f, u, ns, d, _ := run(mc.m)
		t.Logf("mutant %-38s faults %4d  unlisted %4d  move-without-see %d  direct-without-see %d", mc.name, f, u, ns, d)
		if f+u+d == 0 {
			t.Errorf("mutant %s not caught", mc.name)
		}
	}
	// Named: the rule added later, and reopen from a hidden state.
	for _, name := range []string{"X cancel (January) + reopen added later", "X read open only; requester may reopen"} {
		pol := pols[name]
		for _, rt := range []spRights3{{see: true, moveTo: []string{"closed"}}, {see: true, moveTo: []string{"open"}}, {see: true, moveTo: []string{"open", "closed"}}} {
			im := spBuild3(t, pol, rt, spMutant3{})
			yn := spBuild3(t, pol, rt, spMutant3{yesNo: true})
			nr := spBuild3(t, pol, rt, spMutant3{noReadInCanTrans: true})
			n := map[string][3]int{}
			for _, r := range spRows() {
				if own(r) || !spStamped(r) {
					continue
				}
				for _, to := range []string{"open", "closed"} {
					if to == r.State {
						continue
					}
					x := n[to]
					if im.move(r, to) {
						x[0]++
					}
					if yn.move(r, to) {
						x[1]++
					}
					if nr.canTransition(r, to) && !nr.see(r) {
						x[2]++
					}
					n[to] = x
				}
			}
			t.Logf("%-40s %-24s colleague moves: to open %d (yes/no %d), to closed %d (yes/no %d); direct CanTransition on an unseen ticket without the read check: %d",
				name, rt, n["open"][0], n["open"][1], n["closed"][0], n["closed"][1], n["open"][2]+n["closed"][2])
		}
	}
}
```
</details>

VERDICT: APPROVE

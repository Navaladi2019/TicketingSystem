"""RFC-060: a model of ADR-024's fence. Python 3, no database.

Part 1 (ordinary steps): every late attempt x every later point x every order of
the clocks, over runs with continue-as-new and walks scheduled again. Counts the
late attempts that are accepted, and those that move the saved step.
Part 2 (run_app, ADR-024-A1): the wording of A1 as it stands and as proposed,
on a run_app step that is REACHED from another step. walk_step_id is the step
the call began at, which for P>S is S (TICK-1589), not P as in RFC-056's model.

Not covered: two late attempts at once, clocks that are equal for two activities.
"""
from itertools import permutations

# walk = (from_step_id, step it began at, step it saves, books, scheduled again?)
def W(frm, walk, to, books=False, again=False):
    return dict(frm=frm, walk=walk, to=to, books=books, again=again)

def fence(st, w, s, a, rule):
    saved, walk, ws, wa = st
    if saved is None:
        return True
    lower = walk == w["walk"] and ws == s and wa > a
    came = saved == (w["frm"] or w["walk"]) and not lower
    repeat = walk == w["walk"] and (ws, wa) <= (s, a)
    if w["books"] and rule == "literal":     # A1: "no saved position, or the saved step is this one"
        return saved == w["walk"] and not lower
    if w["books"] and rule == "start-only":  # D6's rows 1 and 2 only, as RFC-056's model does
        return came
    if w["books"] and rule == "proposed":    # came from, or already here
        return came or (saved == w["walk"] and not lower)
    return came or repeat

def monotonic_reschedule(walks, clocks):
    """True if a walk scheduled again always has a later time than before."""
    return all(not w["again"] or clocks[i] > clocks[i - 1] for i, w in enumerate(walks))

def run(walks, rule, attempts=2):
    out = dict(orders=0, accepted=0, moved=0, refused=0); ex = {}
    for clocks in permutations(range(len(walks))):
        for late in range(len(walks)):
            for after in range(late, len(walks)):
                out["orders"] += 1
                st = (None,) * 4
                for i, w in enumerate(walks):
                    a = attempts if i == late else 1
                    if not fence(st, w, clocks[i], a, rule):
                        out["refused"] += 1; ex.setdefault("refused", (clocks, f"real walk {i}, late {late} after {after}"))
                        break
                    st = (w["to"], w["walk"], clocks[i], a)
                    if i == after:
                        l = walks[late]
                        if fence(st, l, clocks[late], 1, rule):
                            out["accepted"] += 1
                            if l["to"] != st[0]:
                                out["moved"] += 1
                                ex.setdefault("moved", (clocks, f"late {late} after {after}: {st[0]}>{l['to']}"))
                            st = (l["to"], l["walk"], clocks[late], 1)
    return out, ex

def show(name, walks, rule="D6"):
    o, ex = run(walks, rule)
    print(f"{name:58} {rule:10} orders {o['orders']:4}  late accepted {o['accepted']:3}  "
          f"step moved {o['moved']:3}  real walk refused {o['refused']:3}  {ex or ''}")

print("Part 1: ordinary steps, D6 as written")
show("first S>S, again S>S, next S>T, U", [W(None,"S","S"), W(None,"S","S",again=True), W("S","T","T"), W("T","U","U")])
show("P, P>S, continue-as-new S>S twice, next T", [W(None,"P","P"), W("P","S","S"), W(None,"S","S"), W(None,"S","S"), W("S","T","T")])
show("first C>Q (condition), continue-as-new Q>Q, next T", [W(None,"C","Q"), W(None,"Q","Q"), W("Q","T","T")])
show("P, P>S, continue-as-new S>S, end", [W(None,"P","P"), W("P","S","S"), W(None,"S","S"), W("S","E","E")])

def show_reschedule(name, walks):
    """The first of the two 'same walk' entries never saved (its attempt is only the late one)."""
    res = {True: [0, 0, 0], False: [0, 0, 0]}
    k = next(i for i, w in enumerate(walks) if w["again"])
    for clocks in permutations(range(len(walks))):
        mono = clocks[k] > clocks[k - 1]
        for after in range(k, len(walks)):
            st = (None,) * 4; r = res[mono]; r[0] += 1
            for i, w in enumerate(walks):
                if i == k - 1:
                    continue
                if not fence(st, w, clocks[i], 1, "D6"):
                    r[2] += 1; break
                st = (w["to"], w["walk"], clocks[i], 1)
                l = walks[k - 1]
                if i == after and fence(st, l, clocks[k - 1], 1, "D6"):
                    r[1] += l["to"] != st[0]
                    st = (l["to"], l["walk"], clocks[k - 1], 1)
    for mono, (n, moved, refused) in res.items():
        print(f"{name:58} {'later time' if mono else 'EARLIER   '} orders {n:4}  step moved {moved:3}  real walk refused {refused:3}")

print("\nPart 1b: scheduled again after a suspension; the attempt from before it saw another branch")
show_reschedule("P, P>C>Q1 (late), again P>C>Q2, next T", [W(None,"P","P"), W("P","C","Q1"), W("P","C","Q2",again=True), W("Q2","T","T")])

print("\nPart 2: run_app step S")
APP = {
    "S is the first step": [W(None,"S","S",True), W("S","S","T"), W("T","U","U")],
    "S reached from P": [W(None,"P","P"), W("P","S","S",True), W("S","S","T"), W("T","U","U")],
    "S reached from P through condition C": [W(None,"P","P"), W("P","C","S",False), W("S","S","T"), W("T","U","U")],
}
def repeat_after_lost_answer(walks, rule):
    """The booking walk saves, its answer is lost, attempt 2 saves again."""
    st = (None,) * 4
    for i, w in enumerate(walks):
        for a in ((1, 2) if w["books"] else (1,)):
            if not fence(st, w, i, a, rule):
                return f"walk {i} attempt {a} REFUSED"
            st = (w["to"], w["walk"], i, a)
    return "ok"
for name, walks in APP.items():
    for rule in ("D6", "literal", "start-only", "proposed"):
        show(name, walks, rule)
        print(f"{'':58} {rule:10} clocks in order, booking walk repeated: {repeat_after_lost_answer(walks, rule)}")

print("\nPart 2b: CI-W10, the booking walk scheduled again after a suspension, rule 'proposed'")
for frm in (None, "P"):
    for clock in ("later", "earlier"):
        old, new = (10, 90) if clock == "later" else (90, 10)
        st = (frm, frm, 0, 1) if frm else (None,) * 4
        b = W(frm, "S", "S", True)
        r1 = fence(st, b, new, 1, "proposed"); st = ("S", "S", new, 1)
        r2 = fence(st, b, old, 1, "proposed"); st2 = ("S", "S", old, 1)
        leave = W("S", "S", "T")
        r3 = fence(st2, leave, 95, 1, "proposed"); st3 = ("T", "S", 95, 1)
        r4 = fence(st3, b, old, 1, "proposed")
        print(f"from={frm or '-'} new time {clock:8} again: {r1}  late while at S: {r2}  leaving walk: {r3}  late after leaving: {r4}")

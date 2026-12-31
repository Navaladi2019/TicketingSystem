"""RFC-060 rev 1: conditions for a booking walk (starts at run_app step S, no signal id).
Needs model.py beside it. Run: python -I booking.py model.py

Design A = the accepted text (ADR-024-A1 "The fence and the locks", RFC-056 S6): a booking
walk ALWAYS saves S. If the app can't start, it stores a closed execution, and the leaving
walk takes on_failed. Design B = what the critique assumed: it saves on_failed's target F itself.
"""
import sys, io, contextlib, importlib.util
from itertools import permutations
spec = importlib.util.spec_from_file_location("m", sys.argv[1]); m = importlib.util.module_from_spec(spec)
with contextlib.redirect_stdout(io.StringIO()): spec.loader.exec_module(m)
W, d6 = m.W, m.fence

def cond(rule):
    def f(st, w, s, a):
        if not w["books"]: return d6(st, w, s, a, "D6")
        saved, walk, ws, wa = st; S, frm, dst = w["walk"], w["frm"], w["to"]
        if rule == "rev 1" and dst != S: return False
        if saved is None: return True
        if walk == S and ws == s and wa > a: return False
        came = frm is not None and saved == frm
        if rule == "rev 0": return came or saved == S
        if rule == "T1 fix": return came or (saved == S and dst == S)
        if rule == "CTO candidate": return came or (walk == S and saved == dst)
        if rule == "rev 1": return came or saved == S
    return f
RULES = ("rev 0", "T1 fix", "CTO candidate", "rev 1")
def go(f, frm, steps):
    st = (frm, frm, 0, 1) if frm else (None,) * 4; out = []
    for w, s, a in steps:
        ok = f(st, w, s, a); out.append("ok" if ok else "refused")
        if ok: st = (w["to"], w["walk"], s, a)
    return " > ".join(out) + f"   saved: {st[0]}"

for frm in (None, "P"):
    S, F = W(frm, "S", "S", True), W(frm, "S", "F", True)
    leaveF, U = W("S", "S", "F"), W("F", "U", "U")
    print(f"\n===== S {'is the first step' if not frm else 'reached from P'}")
    cases = [
     ("A1  app off: book S (10,1), answer lost, repeat (10,2), leave to F, next U", [(S,10,1),(S,10,2),(leaveF,20,1),(U,30,1)]),
     ("A2  book S (90,1) after a suspension, late S (10,1), leave, late S again",    [(S,90,1),(S,10,1),(leaveF,95,1),(S,10,1),(U,99,1)]),
     ("A3  as A2, clock set back",                                                 [(S,10,1),(S,90,1),(leaveF,20,1),(S,90,1),(U,30,1)]),
     ("B1  CTO's case: F (10,1), answer lost, F again (10,2)",                       [(F,10,1),(F,10,2)]),
     ("B2  T1: S (90,1) after a suspension, late F (10,1)",                          [(S,90,1),(F,10,1)]),
     ("B3  F (10,1) lands first, then S (90,1): a DIFFERENT step (TICK-1892)",       [(F,10,1),(S,90,1)]),
    ]
    for name, steps in cases:
        print(name)
        for r in RULES: print(f"    {r:14} {go(cond(r), frm, steps)}")

print("\n===== Design A, every order of the clocks, one or two late attempts of the booking walk at every later point")
for name in ("S is the first step", "S reached from P"):
    walks = m.APP[name]; b = next(i for i, w in enumerate(walks) if w["books"])
    for r in RULES:
        f = cond(r); n = moved = refused = accepted = 0
        for clocks in permutations(range(len(walks))):
            for p1 in range(b, len(walks)):
                for p2 in range(p1, len(walks)):
                    n += 1; st = (None,) * 4
                    for i, w in enumerate(walks):
                        a = 3 if i == b else 1
                        if not f(st, w, clocks[i], a): refused += 1; break
                        st = (w["to"], w["walk"], clocks[i], a)
                        for p, la in ((p1, 2), (p2, 1)):
                            if i == p and f(st, walks[b], clocks[b], la):
                                accepted += 1; moved += st[0] != "S"
                                st = ("S", "S", clocks[b], la)
        print(f"{name:20} {r:14} orders {n:4}  late accepted {accepted}  step moved {moved}  real walk refused {refused}")

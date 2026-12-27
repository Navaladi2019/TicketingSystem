"""RFC-056 rev 1: ADR-024's fence on walks around a run_app step S.

Every walk may have a late attempt 1 whose commit arrives after any later
walk. Clocks of different walks are arbitrary (every ordering is tried).
Bad = a late attempt changes the position, or a real walk is refused.
Runs: P>S>T>U (S reached from P), S>T>U (S is first step, or a retry at S).
"""
from itertools import product

def fence(st, w, s, a, strict):
    saved, walk, ws, wa = st
    if saved is None: return True
    start = w["frm"] or w["walk"]
    rule2 = saved == start and not (walk == w["walk"] and ws == s and wa > a)
    if strict and w["books_own_start"]: return rule2     # rev 1: rules 1 and 2 only
    return rule2 or (walk == w["walk"] and (ws, wa) <= (s, a))

def W(frm, walk, to, books=False): return dict(frm=frm, walk=walk, to=to, books_own_start=books)

RUNS = {
 "arrives from P, one leaving walk": [W(None,"P","S"), W("S","S","T"), W("T","T","U")],
 "first step is S": [W(None,"S","S",True), W("S","S","T"), W("T","T","U")],
 "rev 0: early wake S>S": [W(None,"P","S"), W("S","S","S"), W("S","S","T"), W("T","T","U")],
}
def run(walks, strict):
    n = len(walks); bad = 0; total = 0; ex = None
    for clocks in product(range(n), repeat=n):
        if len(set(clocks)) != n: continue      # two walks never share a ScheduledTime here
        for late in range(n):
            for after in range(late, n):
                total += 1; st = (None,)*4; msg = None
                for i, w in enumerate(walks):
                    a = 2 if i == late else 1
                    if not fence(st, w, clocks[i], a, strict): msg = f"real walk {i} refused"; break
                    st = (w["to"], w["walk"], clocks[i], a)
                    if i == after:
                        l = walks[late]
                        if fence(st, l, clocks[late], 1, strict): 
                            new = (l["to"], l["walk"], clocks[late], 1)
                            if new[0] != st[0]: msg = f"late walk {late} after {after} moved {st[0]}>{new[0]}"; break
                            st = new
                if msg: bad += 1; ex = ex or (clocks, msg)
    return bad, total, ex
for name, w in RUNS.items():
    for strict in (False, True):
        b, t, ex = run(w, strict)
        print(f"{name:36} extra rule={'yes' if strict else 'no ':3} bad {b:3} of {t:3}  {ex or ''}")

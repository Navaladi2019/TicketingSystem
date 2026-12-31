# How often a model passes for `apply`: simulation

Pure Python, no packages, about 5 minutes on a laptop. Run on 2026-12-31. **How confidence relates to errors is assumed, not measured.** The first model is the Technical Architect's ([critique](../critique/technical-architect-round1.md)). It concerns `apply` only, so S45.

| 200 tuning tickets, 3,000 rounds | Model | Not scored for `apply` | Threshold truly above 5% | Passes K3 when scored |
|---|---|---|---|---|
| Best predicted chance, at least 50% (chosen) | Technical Architect's | 47.4% | 0.3% | 35.5% |
| At most 2.5% wrong | The same | 25.4% | 2.5% | 29.8% |
| At most 5% wrong | The same | 2.8% | 33.9% | 13.8% |
| Best predicted chance, at least 50% (chosen) | A better one | 11.0% | 0% | 80.5% |
| At most 2.5% wrong | The same | 4.8% | 0% | 62.8% |

```python
from math import comb
from functools import lru_cache
import random
def cdf(k,n,p): return sum(comb(n,i)*p**i*(1-p)**(n-i) for i in range(k+1)) if k>=0 else 0.0
def ub(k,n,a=0.05):
    if k>=n: return 1.0
    lo,hi=0.0,1.0
    for _ in range(40):
        m=(lo+hi)/2
        if cdf(k,n,m)>a: lo=m
        else: hi=m
    return hi
@lru_cache(None)
def kmax(n):
    k=-1
    while cdf(k+1,n,.05)<=.05: k+=1
    return k
levels=[.6,.7,.8,.85,.9,.93,.95,.97,.99]; share=[.05,.07,.10,.10,.15,.13,.15,.13,.12]
CURVES={"TA":[.35,.25,.15,.10,.07,.05,.035,.02,.01],
"better":[.20,.12,.08,.05,.035,.025,.015,.01,.005],
"flat5":[.05]*9,"flat8":[.08]*9}
def run(err,rule,NT,T=3000):
    random.seed(1)
    def draw(n): return [(lv,random.random()<err[lv]) for lv in random.choices(range(9),weights=share,k=n)]
    def tr(i): s=sum(share[i:]); return sum(share[j]*err[j] for j in range(i,9))/s
    none=bad=ok=falsep=ren=0; cov=0
    for _ in range(T):
        t=draw(NT); pick=None; best=-1
        for i in range(9):
            sel=[w for lv,w in t if lv>=i]; n=len(sel); k=sum(sel)
            if n*400/NT<100: continue
            if rule[0]=="point":
                if k/n<=rule[1]: pick=i; break
            elif rule[0]=="ub":
                if ub(k,n)<=.05: pick=i; break
            else:  # best predicted chance to pass on 400
                N=round(n*400/NT); q=cdf(kmax(N),N,(k+.5)/(n+1))
                if q>best+1e-9: best=q; pick=i
        if rule[0]=="best" and best<rule[1]: pick=None
        if pick is None: none+=1; continue
        r=tr(pick); bad+=r>.05
        def sc():
            s=[w for lv,w in draw(400) if lv>=pick]; return len(s)>=100 and sum(s)<=kmax(len(s))
        if sc():
            ok+=1; falsep+=r>.05; cov+=sum(share[pick:]); ren+=sc()
    m=T-none
    print(f"{str(rule):16}{NT:4} none {none/T:.3f} pick>5% {bad/max(m,1):.3f} pass|pick {ok/max(m,1):.3f} overall {ok/T:.3f} bad-pass {falsep/T:.3f} renew|pass {ren/max(ok,1):.2f} cov {cov/max(ok,1):.2f}",flush=True)
for c,e in CURVES.items():
    print("##",c,"true rate by level",[round(sum(share[j]*e[j] for j in range(i,9))/sum(share[i:]),3) for i in range(9)])
    for NT in (200,400):
        for rule in (("point",.05),("point",.025),("point",.02),("ub",0),("best",.5),("best",0)):
            if c in("flat5","flat8") and rule in(("point",.05),("point",.02)): continue
            run(e,rule,NT)
print("7/360",ub(7,360),"0/60",ub(0,60),"0/360",ub(0,360)); print([k for k in range(5,12) if k/360<=.02][-1])
```

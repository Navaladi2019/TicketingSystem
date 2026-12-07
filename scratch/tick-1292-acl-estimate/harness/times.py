import re, sys, collections
cur=None; t=collections.OrderedDict()
for l in open(sys.argv[1], encoding='utf-8', errors='replace'):
    m=re.match(r'==== (\S+) (\S*) ?rep', l)
    if m: cur=(m.group(1)+' '+m.group(2)).strip(); t.setdefault(cur,[]); continue
    m=re.search(r'Execution Time: ([\d.]+)', l)
    if m and cur: t[cur].append(float(m.group(1)))
    if 'ERROR' in l: print('ERR', cur, l.strip())
for k,v in t.items():
    s=sorted(v); print(f"{k:22s} n={len(v)} min={s[0]:.1f} median={s[len(s)//2]:.1f} max={s[-1]:.1f}  all={' '.join(f'{x:.1f}' for x in v)}")

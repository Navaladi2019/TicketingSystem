import re, sys, collections, json
txt = open(sys.argv[1], encoding='utf-8', errors='replace').read()
# split entries at log line starts
ents = re.split(r'\n(?=\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d+ UTC \[\d+\] )', txt)
stats = collections.defaultdict(list); samples = {}
for i, e in enumerate(ents):
    m = re.match(r'\S+ \S+ UTC \[(\d+)\] LOG:  duration: ([\d.]+) ms  (execute [^:]*|statement): (.*)', e, re.S)
    if not m: continue
    sql = m.group(4)
    if 'timer_tasks' in sql or 'temporal' in sql.lower() or 'nexus' in sql or 'shard' in sql: continue
    key = re.sub(r'\s+', ' ', sql)[:110]
    stats[key].append(float(m.group(2)))
    if key not in samples:
        params = ents[i+1] if i+1 < len(ents) and 'DETAIL:  parameters' in ents[i+1] else ''
        samples[key] = (sql, params)
rows = sorted(stats.items(), key=lambda kv: -sum(kv[1]))
for k, v in rows[:25]:
    v.sort(); p95 = v[min(len(v)-1, int(0.95*len(v)))]
    print(f"{len(v):5d} sum={sum(v):8.1f} p50={v[len(v)//2]:7.2f} p95={p95:7.2f} max={v[-1]:7.2f} | {k}")
json.dump({k: samples[k] for k, _ in rows[:25]}, open(sys.argv[1] + '.samples.json', 'w'), indent=1)

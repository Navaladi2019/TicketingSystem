# Build an EXPLAIN (ANALYZE, BUFFERS) script from captured statements.
import json, re, sys
d = json.load(open(sys.argv[1])); reps = int(sys.argv[2]) if len(sys.argv) > 2 else 3
out = ["\pset pager off", "SET plan_cache_mode = force_custom_plan;"]
def lit(params):
    vals = dict((int(k), v) for k, v in re.findall(r"\$(\d+) = ('(?:[^']|'')*')", params))
    return [vals[i] for i in sorted(vals)]
want = [('page_alice', 'SELECT x.tenant_id'), ('page_admin', 'SELECT r.tenant_id, r.id'), ('count_admin', 'SELECT count(*) FROM (SELECT 1 FROM records r')]
for name, pre in want:
    k = next((k for k in d if k.startswith(pre)), None)
    if not k: continue
    sql, params = d[k]; args = lit(params)
    arms = [('serial', 'SET LOCAL max_parallel_workers_per_gather = 0;'), ('server', '')] if name.startswith('count') else [('', '')]
    for arm, setl in arms:
        for i in range(reps):
            out.append(f"\echo ==== {name} {arm} rep {i+1}")
            out.append(r"BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id', '00000000-0000-4000-8000-0000000000a1', true) \g /dev/null")
            if setl: out.append(setl)
            out.append(f"PREPARE q AS {sql.strip()};")
            out.append(f"EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE q({', '.join(args)});")
            out.append("ROLLBACK; DEALLOCATE q;")
print("\n".join(out))

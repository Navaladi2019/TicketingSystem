# Technical architect: review of ADR-030-E1, round 1

*Archived from TICK-1834, of commit `36414c55`.*

**VERDICT: CHANGES.** Four parts need a text change before I can approve: E1-3, E1-6 and E1-7, plus one wrong claim in E1-6. Most of the erratum holds, and E1-2's two tables are the right call. Every fix below is a change of a few lines. None reopens a decision.

I reran your check on PostgreSQL 16.10 (throwaway container, correctness only, no timing beyond lock waits), adding REPEATABLE READ and lock-mode cases. The code is at the end.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | **E1-3**: the trigger locks the application's row, then counts | **blocking** | It holds only at READ COMMITTED. At REPEATABLE READ the count runs on the snapshot taken when the INSERT started, so it misses the other session's committed key. Result: `K-REPEATABLE READ … live: 3`. At READ COMMITTED: `two live keys already`, `live: 2`. Nothing in E1-3 fixes the isolation level, so this is enforced by habit, not by mechanism | Known (run) |
| 2 | **E1-3**: the lock mode, `FOR UPDATE` | non-blocking | `FOR UPDATE` conflicts with the `FOR KEY SHARE` lock that every foreign-key check takes on `application`: new tenants, shared texts, `send_count`'s first row. Measured: an insert into `send_count` waited **2041 ms** behind a 3 s key creation. With `FOR NO KEY UPDATE` it waited **83 ms**, and two key inserts were still serialized (`live: 2`). [Row-level lock conflict table, PG 16 §13.3.2](https://www.postgresql.org/docs/16/explicit-locking.html#LOCKING-ROWS) | Known (run + doc) |
| 3 | **E1-3**: replacing the trigger with a constraint | proposal for #1 and #2 | Add a `slot smallint NOT NULL CHECK (slot IN (1,2))` column and `UNIQUE (app_id, scopes, tenant_id, slot) NULLS NOT DISTINCT WHERE revoked_at IS NULL`. `app key new` takes the lowest free slot. Unique checks don't depend on the isolation level: `live: 2` at both RC and RR, and a revoked key coming back as a third is refused. This needs no trigger, no lock and no `spike.lock`. `NULLS NOT DISTINCT` exists since PG 15 | Known (run) |
| 4 | **E1-3**: "scopes are stored sorted, without repeats" | non-blocking | As written this relies on discipline. `{token,send}` and `{send,token}` are different keys under both the count and the index, so a caller that skips sorting gets four live keys. Enforce it with `CHECK (scopes = notify_canonical_scopes(scopes))`, an IMMUTABLE SQL function that sorts and removes repeats (a CHECK can't hold a subquery) | Inferred (follows from array `=`) |
| 5 | **E1-4**: check for a retired id after the insert | confirmed sound, simplification proposed | It held at both RC and RR (`R-RC`, `R-RR`: `key id is retired`, `in use: 0`). **Simpler:** keep every id ever *added*, not every id deleted. Use `encryption_key_used(id PRIMARY KEY)`, filled by one AFTER INSERT trigger. `notify_rekey` gets `INSERT` only, so it can't read the list. Adding an id again is a primary-key violation, during a delete that is being committed or later, at RC and RR (`U-RR`, `U-RC`, `U-later`). Emptying or reading the list: `permission denied`. That is one trigger instead of two, and the "after, not before" ordering rule disappears. Existing ids are backfilled in the migration | Known (run) |
| 6 | **E1-6**: `send_count` as the last lock, "whoever holds this row waits for no other lock" | **blocking (the claim is false as written)** | The first handover of an application *inserts* the row, and that insert's foreign-key check waits on `application` (finding 2: 2041 ms). **Fix:** `notify app create` creates the row. `notify_api` gets `UPDATE` only on `send_count`, not `INSERT`. The handover's statement is then a plain `UPDATE … WHERE app_id = …`, and its key doesn't change, so no foreign-key check runs. The claim also needs a second condition, below | Known (FK wait); Inferred (rest) |
| 7 | **E1-6**: nothing runs after the last statement | non-blocking (must be stated) | "Last statement" isn't last if a deferred constraint or deferred trigger fires at `COMMIT`, because that one can wait on another lock while the transaction holds `send_count`. Add this rule: *no DEFERRABLE constraint and no deferred constraint trigger on any table a handover writes*. P30-02 then gets a test that lists `pg_constraint.condeferrable` / `pg_trigger.tgdeferrable` for those tables and expects none | Inferred |
| 8 | **E1-6**: clock for the minute | non-blocking | The check passes `m` in from the caller. Several `serve` processes with skewed clocks still give one count, thanks to `greatest()`, but `Retry-After` would then come from each process's own clock. State that the minute is `date_trunc('minute', statement_timestamp())`, the database's clock, as D3 already does for claims, and that `Retry-After` is computed from the same value | Inferred |
| 9 | **E1-6**: what the shared row costs | **verify-by-spike** | All handovers of one application are serialized from the `send_count` UPDATE until their commit has been flushed to disk. So the ceiling per application is about 1 / (commit latency). Our platform is one application for all five of its services. **Spike:** add a mark to SP-1, which already needs a CPU slot and the owner's go-ahead. *One application, 1 person per handover, 16 concurrent callers, on the SP-1 box: pass if ≥ 300 handovers/s at p95 ≤ 50 ms (the numbers are proposals until measured).* Fallback if it fails, written into E1-6 now so a miss doesn't reopen the ADR: *N rows per application, `(app_id, slot)` with slot = hash(tenant) mod N, each with cap/N*. The cost of that fallback: one tenant can reach only cap/N | Inferred |
| 10 | **E1-7**: loopback checked at start and "on each new connection" | **blocking (mechanism must be named)** | If the check resolves the name and the SMTP client then dials *the name*, the name is resolved a second time, and a DNS answer that changes in between (rebinding) sends plaintext to another host. Do the check where the connection is made. Go: [`net.Dialer.Control`](https://pkg.go.dev/net@go1.27.5#Dialer) is called with the resolved `ip:port` just before connecting. Reject unless `netip.ParseAddrPort(address).Addr().Unmap().IsLoopback()`. Then no window is left, `::ffff:127.0.0.1` is covered, and the start-time check stays as fail-fast | Known (Go doc); Inferred (rebinding path) |
| 11 | **E1-7**: test and dev stacks | non-blocking | `compose.yaml:702` points the portal at `mail-catcher:1025` with `TLS: none`. That is another container, not loopback, so E1-7 as written stops `work` from starting against such a catcher. Add one line saying how tests reach a catcher: in the same network namespace (`network_mode: "service:<notify container>"`, so it is `127.0.0.1:1025`), or over TLS with a test CA. Otherwise P30-09 and the InstaBox runs will each invent their own way | Known (file) |
| 12 | E1-2: two tables, policies, error without a tenant | confirmed sound | Your T1–T5 output, and I read `check.sql`. Without `missing_ok`, a missing `notify.tenant_id` raises an error rather than returning NULL | Known |
| 13 | E1-1, E1-5 | confirmed sound (design) | E1-5's rule for `//host` and backslashes matches how browsers treat those URLs. E1-1 adds no running role, so P7 holds | Inferred, as the ADR says |

## Proposed text

**E1-3**, replace the last two sentences with:
> A unique index enforces it: each live key has `slot` 1 or 2, and `(app_id, scopes, tenant_id, slot)` is unique among keys that aren't revoked (`NULLS NOT DISTINCT`). `app key new` takes the lowest free slot; with none free, it fails. A CHECK keeps `scopes` sorted and without repeats. This holds at any isolation level and takes no lock on the application.

**E1-4**, replace "Deleted ids are kept … Both run with the caller's rights." with:
> Every id ever added is kept in `encryption_key_used` (primary key `id`). One trigger, after insert, writes it there with the caller's rights. Adding an id again is a primary-key violation, whether its delete is still being committed or is long done. `notify_rekey` has only `INSERT` on that table, and no other running role has any right.

**E1-6, "When"**, replace with:
> In the handover's transaction, as its last statement, after the locks of D12: `UPDATE send_count … WHERE app_id = …`. `notify app create` creates the row, and `notify_api` has only `UPDATE` on it, so the statement runs no foreign-key check. No table a handover writes has a deferrable constraint or a deferred trigger. The minute comes from the database's clock. Whoever holds this row waits for no other lock until commit.

**E1-6, "The cost"**, append: *Measured as a mark of SP-1 (one application, 16 callers, ≥ 300/s at p95 ≤ 50 ms, unverified). If it is missed: N rows per application, chosen by a hash of the tenant, each with cap/N.*

**E1-7**, after "on each new connection", add: *at the moment the connection is made, on the address it is made to (in Go, in `net.Dialer.Control`), not by a separate lookup. Tests reach a mail catcher on loopback, in the same network namespace, or over TLS with a test CA.*

**Tests table**: in row 1, replace "fail when the lock is removed or the trigger runs before the insert" with *"run at READ COMMITTED and at REPEATABLE READ; with the unique index or the primary key dropped, they must fail"*. In row 6, add *"a name that resolves to loopback at start and to another address at the next connection: nothing is sent"*.

<details><summary>Spike code and how to rerun (PostgreSQL 16.10, Docker 29.9.3, Windows host, 2026-12-27)</summary>

The three scripts build on `docs/adr/ADR-030/E1/spikes/tables-and-keys/check.sql` from PR #1501 (`slot.sh` stands alone). For each script, start a fresh container:

```bash
docker run -d --rm --name e1 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 && sleep 6
docker cp check.sql e1:/check.sql && docker exec -i e1 bash < rr.sh; docker rm -f e1
```

Ignore lines 26–33 of `rr.sh`'s output (`L-…` cases): they failed on a script error. `lock.sh` is the corrected rerun of those cases.

`rr.sh`
```bash
#!/bin/bash
# TA spike on ADR-030-E1: do the E1-3 and E1-4 trigger rules hold under REPEATABLE READ?
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
P < /check.sql
# E1-4 alternative: every id ever added, kept by primary key
cat <<'SQL' | P
SET ROLE notify_owner;
CREATE TABLE encryption_key_used(id bigint PRIMARY KEY);
ALTER TABLE encryption_key_used ENABLE ROW LEVEL SECURITY; ALTER TABLE encryption_key_used FORCE ROW LEVEL SECURITY;
CREATE POLICY k ON encryption_key_used TO notify_rekey USING (true);
GRANT INSERT ON encryption_key_used TO notify_rekey;
CREATE FUNCTION mark_used() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN INSERT INTO encryption_key_used VALUES(NEW.id); RETURN NULL; END $$;
SQL
t(){ iso=$1; r=$2; s=$3; shift 3; echo "BEGIN ISOLATION LEVEL $iso; SET LOCAL ROLE $r; $s $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1';"; ON="SET LOCAL spike.lock='on';"
S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
t "READ COMMITTED" notify_owner "$A1" "INSERT INTO application VALUES(1);"
key(){ echo "INSERT INTO api_key VALUES(1,$1,'$2',NULL);"; }
C="SELECT '   live: '||count(*) FROM api_key WHERE revoked_at IS NULL AND scopes="
for iso in "READ COMMITTED" "REPEATABLE READ"; do
  sc="{s$RANDOM}"
  echo "K-$iso: E1-3 with the lock, one key exists, two more at once"
  t "$iso" notify_owner "$A1 $ON" "$(key 1$RANDOM $sc)"
  t "$iso" notify_owner "$A1 $ON" "$(key 2$RANDOM $sc) $S" & sleep 1; t "$iso" notify_owner "$A1 $ON" "$(key 3$RANDOM $sc)"; wait
  echo "$C'$sc'" | P
done
trig(){ echo "SET ROLE notify_owner; DROP TRIGGER IF EXISTS refuse_retired ON encryption_key; DROP TRIGGER IF EXISTS mark_used ON encryption_key; $1" | P; }
race(){ iso=$1; id=$2
  t "READ COMMITTED" notify_rekey "" "INSERT INTO encryption_key VALUES($id,NULL,'\\x01');"
  t "$iso" notify_rekey "" "DELETE FROM encryption_key WHERE id=$id; $S" & sleep 1; t "$iso" notify_rekey "" "INSERT INTO encryption_key VALUES($id,NULL,'\\x02');"; wait
  echo "SELECT '   in use: '||(SELECT count(*) FROM encryption_key WHERE id=$id)" | P; }
trig "CREATE TRIGGER refuse_retired AFTER INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION refuse_retired();"
echo "R-RC: E1-4 as written (check AFTER INSERT), READ COMMITTED"; race "READ COMMITTED" 201
echo "R-RR: E1-4 as written (check AFTER INSERT), REPEATABLE READ"; race "REPEATABLE READ" 202
trig "CREATE TRIGGER mark_used AFTER INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION mark_used();"
echo "U-RR: alternative, ids kept by primary key on insert, REPEATABLE READ"; race "REPEATABLE READ" 203
echo "U-RC: alternative, READ COMMITTED"; race "READ COMMITTED" 204
echo "U-later: alternative, the id added again later"; t "REPEATABLE READ" notify_rekey "" "INSERT INTO encryption_key VALUES(203,NULL,'\\x03');"
echo "U-rights: notify_rekey empties or reads the used list"; t "READ COMMITTED" notify_rekey "" "DELETE FROM encryption_key_used;"; t "READ COMMITTED" notify_rekey "" "SELECT count(*) FROM encryption_key_used;"
# lock mode: does the application-row lock block a foreign-key insert (send_count's first row)?
echo "L-FOR UPDATE: key insert holds the app row; another session inserts send_count's first row (FK)"
t "READ COMMITTED" notify_owner "$A1 $ON" "$(key 5$RANDOM '{lk}') $S" & sleep 1
s=$(date +%s.%N); t "READ COMMITTED" notify_api "$A1" "INSERT INTO send_count VALUES(1,now(),1);"; e=$(date +%s.%N); wait; echo "   waited: $(echo "$e - $s" | bc) s"
echo "SET ROLE notify_owner; CREATE OR REPLACE FUNCTION two_live_keys() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS \$\$ BEGIN
  PERFORM 1 FROM application WHERE id=NEW.app_id FOR NO KEY UPDATE;
  IF (SELECT count(*) FROM api_key WHERE app_id=NEW.app_id AND scopes=NEW.scopes AND tenant_id IS NOT DISTINCT FROM NEW.tenant_id AND revoked_at IS NULL) > 2 THEN RAISE 'two live keys already'; END IF;
  RETURN NULL; END \$\$; DELETE FROM send_count;" | P
echo "L-NO KEY UPDATE: the same"
t "READ COMMITTED" notify_owner "$A1" "$(key 6$RANDOM '{lk}') $S" & sleep 1
s=$(date +%s.%N); t "READ COMMITTED" notify_api "$A1" "INSERT INTO send_count VALUES(1,now(),1);"; e=$(date +%s.%N); wait; echo "   waited: $(echo "$e - $s" | bc) s"
echo "K-NOKEY-RC: FOR NO KEY UPDATE still serialises two key inserts"
sc="{nk}"; t "READ COMMITTED" notify_owner "$A1" "$(key 71 $sc)"
t "READ COMMITTED" notify_owner "$A1" "$(key 72 $sc) $S" & sleep 1; t "READ COMMITTED" notify_owner "$A1" "$(key 73 $sc)"; wait
echo "$C'$sc'" | P
echo FINISHED
```

`lock.sh`
```bash
#!/bin/bash
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
P < /check.sql
t(){ local r=$1 st=$2; shift 2; echo "BEGIN; SET LOCAL ROLE $r; $st $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1';"; S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
t notify_owner "$A1" "INSERT INTO application VALUES(1);"; t notify_owner "SET LOCAL notify.app_id='2';" "INSERT INTO application VALUES(2);"
for mode in "FOR UPDATE" "FOR NO KEY UPDATE"; do
  echo "SET ROLE notify_owner; CREATE OR REPLACE FUNCTION two_live_keys() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS \$\$ BEGIN
  PERFORM 1 FROM application WHERE id=NEW.app_id $mode;
  IF (SELECT count(*) FROM api_key WHERE app_id=NEW.app_id AND scopes=NEW.scopes AND tenant_id IS NOT DISTINCT FROM NEW.tenant_id AND revoked_at IS NULL) > 2 THEN RAISE 'two live keys already'; END IF;
  RETURN NULL; END \$\$;" | P
  echo "SET ROLE notify_owner; SET notify.app_id='1'; DELETE FROM send_count;" | P
  echo "L [$mode]: key insert holds app 1's row 3 s; meanwhile send_count's first row for app 1 is inserted (FK check)"
  id=$RANDOM; t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$id,'{lk$id}',NULL); $S" & sleep 1
  t0=$(date +%s%N); t notify_api "$A1" "INSERT INTO send_count VALUES(1,now(),1);"; t1=$(date +%s%N); wait
  echo "   send_count insert took $(( (t1-t0)/1000000 )) ms"
done
echo "K [FOR NO KEY UPDATE]: one key exists, two more at once"
t notify_owner "$A1" "INSERT INTO api_key VALUES(1,71,'{nk}',NULL);"
t notify_owner "$A1" "INSERT INTO api_key VALUES(1,72,'{nk}',NULL); $S" & sleep 1; t notify_owner "$A1" "INSERT INTO api_key VALUES(1,73,'{nk}',NULL);"; wait
echo "SELECT '   live: '||count(*) FROM api_key WHERE scopes='{nk}'" | P
echo FINISHED
```

`slot.sh`
```bash
#!/bin/bash
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
cat <<'SQL' | P
CREATE TABLE api_key(app_id bigint, id bigint, scopes text[] NOT NULL, tenant_id bigint, slot smallint NOT NULL CHECK (slot IN (1,2)), revoked_at timestamptz, PRIMARY KEY(app_id,id));
CREATE UNIQUE INDEX two_live ON api_key(app_id, scopes, tenant_id, slot) NULLS NOT DISTINCT WHERE revoked_at IS NULL;
INSERT INTO api_key VALUES(1,1,'{send}',NULL,1,NULL);
SQL
t(){ local iso=$1 st=$2; shift 2; echo "BEGIN ISOLATION LEVEL $iso; $st $* COMMIT;" | P; }
S="SELECT pg_sleep(3);"
# the command picks the lowest free slot; two callers at once both see slot 2 free
ins(){ echo "INSERT INTO api_key SELECT 1,$1,'{send}',NULL,s,NULL FROM (SELECT min(s) s FROM generate_series(1,2) s WHERE s NOT IN (SELECT slot FROM api_key WHERE app_id=1 AND scopes='{send}' AND tenant_id IS NULL AND revoked_at IS NULL)) x WHERE s IS NOT NULL;"; }
for iso in "READ COMMITTED" "REPEATABLE READ"; do
  echo "SLOT [$iso]: one key exists, two more at once"
  t "$iso" "$(ins 1$RANDOM)" "$S" >/dev/null & sleep 1; t "$iso" "$(ins 2$RANDOM)"; wait
  echo "SELECT '   live: '||count(*) FROM api_key WHERE revoked_at IS NULL" | P
  echo "UPDATE api_key SET revoked_at=now() WHERE id<>1;" | P
done
echo "SLOT: a tenant-limited key counts on its own; a revoked key can't come back as a third"
echo "INSERT INTO api_key VALUES(1,90,'{send}',11,1,NULL); INSERT INTO api_key VALUES(1,91,'{send}',NULL,2,NULL); SELECT '   both added';" | P
echo "UPDATE api_key SET revoked_at=NULL WHERE id IN (SELECT id FROM api_key WHERE revoked_at IS NOT NULL LIMIT 1);" | P
echo FINISHED
```

Raw output
```
K-READ COMMITTED: E1-3 with the lock, one key exists, two more at once
ERROR:  two live keys already
   live: 2
K-REPEATABLE READ: E1-3 with the lock, one key exists, two more at once
   live: 3
NOTICE:  trigger "refuse_retired" for relation "encryption_key" does not exist, skipping
NOTICE:  trigger "mark_used" for relation "encryption_key" does not exist, skipping
R-RC: E1-4 as written (check AFTER INSERT), READ COMMITTED
ERROR:  key id is retired
   in use: 0
R-RR: E1-4 as written (check AFTER INSERT), REPEATABLE READ
ERROR:  key id is retired
   in use: 0
NOTICE:  trigger "mark_used" for relation "encryption_key" does not exist, skipping
U-RR: alternative, ids kept by primary key on insert, REPEATABLE READ
ERROR:  duplicate key value violates unique constraint "encryption_key_used_pkey"
   in use: 0
U-RC: alternative, READ COMMITTED
ERROR:  duplicate key value violates unique constraint "encryption_key_used_pkey"
   in use: 0
U-later: alternative, the id added again later
ERROR:  duplicate key value violates unique constraint "encryption_key_used_pkey"
U-rights: notify_rekey empties or reads the used list
ERROR:  permission denied for table encryption_key_used
ERROR:  permission denied for table encryption_key_used
L-FOR UPDATE: key insert holds the app row; another session inserts send_count's first row (FK)
bash: line 43: bc: command not found
   waited:  s
ERROR:  unrecognized configuration parameter "notify.app_id"
L-NO KEY UPDATE: the same
ERROR:  duplicate key value violates unique constraint "send_count_pkey"
bash: line 50: bc: command not found
   waited:  s
K-NOKEY-RC: FOR NO KEY UPDATE still serialises two key inserts
ERROR:  two live keys already
   live: 2
FINISHED
PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
L [FOR UPDATE]: key insert holds app 1's row 3 s; meanwhile send_count's first row for app 1 is inserted (FK check)
   send_count insert took 2041 ms
L [FOR NO KEY UPDATE]: key insert holds app 1's row 3 s; meanwhile send_count's first row for app 1 is inserted (FK check)
   send_count insert took 83 ms
K [FOR NO KEY UPDATE]: one key exists, two more at once
ERROR:  two live keys already
   live: 2
FINISHED
SLOT [READ COMMITTED]: one key exists, two more at once
ERROR:  duplicate key value violates unique constraint "two_live"
   live: 2
SLOT [REPEATABLE READ]: one key exists, two more at once
ERROR:  duplicate key value violates unique constraint "two_live"
   live: 2
SLOT: a tenant-limited key counts on its own; a revoked key can't come back as a third
   both added
ERROR:  duplicate key value violates unique constraint "two_live"
FINISHED
```
</details>

Not checked: CI on the PR, and the `.html` explainer (I reviewed the `.md`).

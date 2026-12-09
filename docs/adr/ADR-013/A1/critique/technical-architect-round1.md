<!-- Archived from TICK-1448 comment 01a25bbf-9a05-736f-aa04-33dbed8c6fe2 (2026-12-09T17:00:13Z) -->

**Technical Architect critique, round 1: ADR-013-A1 / RFC-036 rev 0 (PR #1196).** Nothing blocking. A value-derived ETag needs no version column, but **only if the write is a compare-and-set inside the SQL statement**. If the implementer copies the existing `tenantsettings.put` pattern, updates get lost. I showed this on Postgres 16.10 (spike below). Please put this rule into A1-3(c) before ACCEPTED. The other points are wording changes or confirmations.

Checked against `main` `ae9f429c9` and `origin/TICK-1369/s46-console-foundation` (where `TimeZoneETag` lives; it is not on `main` yet).

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | Value-derived ETag over a row that may be missing (your Q3) | **confirmed sound, with a required A1-3(c) wording change** | Spike T1–T4 below | Known |
| F2 | `PUT /me/time-zone` and Idempotency-Key | **non-blocking** (wording) | `internal/platform/idempotency/idempotency.go:2-3, 210-226` | Known |
| F3 | Where the "kind `user` only" rule is enforced (Security S2 vs. Postgres point 2) | **non-blocking**: handler check, no policy subquery | `20261205172632_principal_kind.sql` header, Security S4 | Known (immutable kind); Inferred (harm analysis) |
| F4 | A1-5 under Temporal replay, when tzdata changes | **non-blocking** now (a rule for the future SLA ADR) | Go embeds tzdata per toolchain (`time/tzdata`, `go.mod` toolchain go1.27.4) | Inferred; verify-by-spike when the SLA RFC arrives |
| F5 | A1-6a trigger ("zone removed from tzdata") | **non-blocking** (wording) | IANA keeps old names as links in `backward`; Go and the browser's ICU ship different tzdata versions | Inferred |
| F6 | Zone validation, storage, `Me` read | **confirmed sound** | `tenantsettings.CheckTimeZone` refuses `""` and `"Local"`; PK probe | Known |
| F7 | ETag digest is the same document as the tenant setting's | **nit** | `etagDigest(settingTimeZone, v)` hashes `{"time_zone": v}` | Known |

### F1: the ETag is safe only as a compare-and-set (answers Q3)
- **Safe parts.** "No row" and "row with null" are the same state, so they share one ETag (`{"time_zone":null}`). The ABA case (A→B→A) lets a client holding ETag(A) write. That is correct for one scalar owned by one person, because the client's precondition ("the value is A") is true. No version column is needed.
- **The trap.** `tenantsettings.put` reads with `SELECT … FOR UPDATE`, compares the digest in Go, then writes. That is fine on `tenants`, where the row always exists. On `principal_preferences` the row is often missing, and `FOR UPDATE` on no row locks nothing. Spike T1: two first-time `PUT`s both read `<no row>`, both match the null ETag, both write, and the second silently overwrites the first. With a plain `INSERT`, the second gets `23505` instead, which surfaces as a 500.
- **Detail the Postgres proposal leaves open.** The ETag is a SHA-256 digest (`etagDigest`), so Go cannot recover `$expected` from `If-Match`. The value-form `UPDATE … WHERE time_zone = $expected` must use the plaintext the handler has just read.
- **Proposed A1-3(c) addition** (paste as is):
  > The `If-Match` check is a compare-and-set in the write statement, never "lock-read, then write": the row may not exist, and `FOR UPDATE` on a missing row locks nothing. The handler reads the current value (no lock). If its ETag is not in `If-Match`, it returns `412` with the current ETag. Otherwise it writes with the value it read as the precondition. If the read value was null or there was no row: `INSERT … ON CONFLICT (tenant_id, principal_id) DO UPDATE SET time_zone = EXCLUDED.time_zone, updated_at = now() WHERE principal_preferences.time_zone IS NULL RETURNING time_zone`. If it was a value: `UPDATE … SET time_zone = $new, updated_at = now() WHERE tenant_id = $t AND principal_id = $p AND time_zone = $read RETURNING time_zone`. Zero rows means a concurrent change: re-read and return `412` with the current ETag. Required test: two concurrent first-time `PUT`s with the null ETag; exactly one gets `200`, the other `412`.
- Spike T2 and T3 show both statements hold under READ COMMITTED: the second writer blocks, then re-checks its `WHERE` against the committed row and gets 0 rows. Spike T4: the null-form statement against an existing non-null row returns 0 rows with no RLS error as `nava_app` (the SELECT and UPDATE `USING` policies pass), so it maps cleanly to `412`.

### F2: Idempotency-Key is required, not "if the route class requires it"
The middleware rejects every `POST`/`PUT`/`PATCH`/`DELETE` without the key (`idempotency.go:210-226`). Change the I7 row to: "`PUT` carries `Idempotency-Key` (mandatory, as for every write). The handler completes the key in its write transaction (`idempotency.CompleteInTx`), as `PutTenantTimeZone` does. A replay after success returns the stored `200`, not `412`." The console's SDK call must send the key.

### F3: the kind rule (a tie-break between Security S2 and Postgres point 2)
My reading: this rule is **not a security property**. With Security's S4 (no grant to `nava_worker`/`nava_relay`), no non-display reader exists. The row is reachable only by its own principal. So a forgotten check "fails open" into an unused row with no effect. `principals.kind` never changes after insert (no `UPDATE` grant on `kind`, per the `20261205172632` header), so a check at write time cannot go stale. Recommendation: the handler reads `kind` in the same transaction (one PK probe) and returns `403`, with the HTTP test (Security test 3, HTTP half). Keep the canonical one-predicate policies (Postgres point 2) and drop the raw-INSERT-refused-by-RLS test. If Security still wants a database guarantee, the declarative form is a composite FK `(tenant_id, principal_id, principal_kind)` → `principals (tenant_id, id, kind)` with `principal_kind` constrained to `'user'`, not a policy subquery. It costs a new unique index on `principals`, which I don't think is worth it. Solution Architect's call.

### F4: A1-5 also needs "zone rules", not just "the zone"
Pinning the zone **name** as workflow input is not enough for replay. If workflow code calls `time.LoadLocation` and converts wall-clock business hours into timer durations, the answer depends on the worker binary's embedded tzdata. Go upgrades it with the toolchain, and IANA ships several releases a year that change DST rules. After a worker upgrade, replay can compute a different timer duration, which is a nondeterminism error. Proposed sentence for A1-5:
> Workflow code never calls `time.LoadLocation` or does wall-clock arithmetic. Business-time deadlines are computed in an activity (its result is recorded in history) from the pinned zone name.

Spike for the future SLA RFC (not now): replay one workflow history against two worker builds whose tzdata differs for one zone. **Pass:** no `NondeterminismError` when the computation runs in an activity. **Fail:** a mismatch when it runs in workflow code.

### F5: A1-6a, what actually triggers the fallback
IANA does not remove zone names; retired ones become links in `backward`, which `time.LoadLocation` still loads. The real trigger is version skew between Go's embedded tzdata and the browser's ICU. It goes both ways:
- **The server accepts a zone the browser doesn't know.** The fallback notice already covers this.
- **The browser knows a zone the server doesn't.** A picker built from `Intl.supportedValuesOf('timeZone')` in a newer browser offers it, and the server returns `422`. The profile control must show that `422` next to the field.

Suggested A1-6a lead: "A saved zone this browser does not recognise (tzdata versions differ between server and browser)…". The picker should list `Intl.supportedValuesOf('timeZone')`. Link names it returns (e.g. `Asia/Calcutta`) load in Go, so they are accepted.

### F6: confirmed sound
- Option A, plus the 4th subquery as a single PK probe (the Postgres specialist's point 1 holds; no extra index).
- The shape CHECK, plus Go validation. **The handler must reuse `tenantsettings.CheckTimeZone`, not a bare `time.LoadLocation`.** `LoadLocation("Local")` returns the server's zone without error, and `CheckTimeZone` refuses it.
- `time/tzdata` is already imported, so validation is the same on every host.
- Spike T5: as `nava_app`, a write under another tenant's `app.tenant_id` fails `WITH CHECK`.
- I also agree with the Postgres specialist's point 4 (`tenants.time_zone` serves as both the numbering zone and the display default): record it as a revisit trigger.

### F7: nit
Digest the personal setting under its own key (e.g. `principal_time_zone`). Then an ETag from `/tenant/settings/time-zone` is not accepted by `/me/time-zone` just because the values match. It is harmless either way (equal value means equal state), but resource-specific ETags are easier to debug.

## Spike: lost update vs. compare-and-set (run 2026-12-09)
- **Verdict:** the lock-read-then-write pattern loses an update on a missing row; both compare-and-set forms hold.
- **Hypothesis:** `SELECT … FOR UPDATE` on a missing row does not serialize two first-time writers, while the compare-and-set forms do.
- **Pass/fail:** T1 should show both writers succeeding (lost update). T2 and T3 pass if the second writer gets 0 rows. T4 passes if it gets 0 rows with no error.
- **Setup:** `postgres:16.10` (the repo's pin in `compose.yaml:25`), a throwaway container on a dev laptop, one row, forced RLS, policies and grants per the Postgres DDL above, run as `nava_app`. The container has been removed.

| Test | Result |
|---|---|
| T1 naive (FOR UPDATE, compare, unconditional upsert) | A read `<no row>`, B read `<no row>`, A wrote Europe/Berlin, B wrote Asia/Tokyo → final `Asia/Tokyo` (**lost update**) |
| T2 null form, concurrent | A wrote Europe/Berlin; B blocked, then **0 rows** → final `Europe/Berlin` |
| T3 value form, concurrent, both holding ETag(Europe/Berlin) | A wrote Asia/Tokyo; B blocked, then **0 rows** → final `Asia/Tokyo` |
| T4 null form vs. existing non-null row | 0 rows, exit 0 (no RLS error) |
| T5 other tenant's `app.tenant_id` | `ERROR: new row violates row-level security policy` |

<details><summary>How to rerun (bash + docker)</summary>

```sql
-- setup.sql (run as postgres)
CREATE ROLE nava_app LOGIN PASSWORD 'x';
CREATE TABLE principals (tenant_id uuid, id uuid, kind text NOT NULL DEFAULT 'user', PRIMARY KEY (tenant_id,id));
CREATE TABLE principal_preferences (
  tenant_id uuid NOT NULL, principal_id uuid NOT NULL, time_zone text,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, principal_id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES principals (tenant_id, id) ON DELETE CASCADE,
  CHECK (time_zone ~ '^[A-Za-z][A-Za-z0-9_+./-]{0,63}$'));
ALTER TABLE principal_preferences ENABLE ROW LEVEL SECURITY;
ALTER TABLE principal_preferences FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON principal_preferences FOR SELECT TO nava_app USING (tenant_id = current_setting('app.tenant_id')::uuid);
CREATE POLICY i ON principal_preferences FOR INSERT TO nava_app WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
CREATE POLICY u ON principal_preferences FOR UPDATE TO nava_app USING (tenant_id = current_setting('app.tenant_id')::uuid) WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
GRANT SELECT, INSERT ON principal_preferences TO nava_app;
GRANT UPDATE (time_zone, updated_at) ON principal_preferences TO nava_app;
INSERT INTO principals VALUES ('11111111-1111-1111-1111-111111111111','22222222-2222-2222-2222-222222222222','user');
```

```bash
docker run -d --name tzspike -e POSTGRES_PASSWORD=x postgres:16.10
until docker exec tzspike pg_isready -U postgres -q; do sleep 1; done; sleep 2
docker exec -i tzspike psql -U postgres -q -v ON_ERROR_STOP=1 < setup.sql
T=11111111-1111-1111-1111-111111111111; P=22222222-2222-2222-2222-222222222222
PS="docker exec -i tzspike psql -U nava_app -d postgres -X -q -A -t"; pre="SET app.tenant_id='$T';"
# T1 naive: both clients hold the null ETag
naive(){ $PS <<SQL
BEGIN; $pre
SELECT 'client $1 read: '||coalesce((SELECT coalesce(time_zone,'<null>') FROM principal_preferences WHERE tenant_id='$T' AND principal_id='$P' FOR UPDATE),'<no row>');
SELECT pg_sleep($2);
INSERT INTO principal_preferences(tenant_id,principal_id,time_zone) VALUES ('$T','$P','$3')
 ON CONFLICT (tenant_id,principal_id) DO UPDATE SET time_zone=EXCLUDED.time_zone, updated_at=now()
 RETURNING 'client $1 wrote '||time_zone;
COMMIT;
SQL
}
naive A 1 Europe/Berlin & sleep 0.3; naive B 1.5 Asia/Tokyo; wait
# T2 null-form CAS
docker exec tzspike psql -U postgres -qc "DELETE FROM principal_preferences"
cas_null(){ $PS <<SQL
BEGIN; $pre
INSERT INTO principal_preferences(tenant_id,principal_id,time_zone) VALUES ('$T','$P','$2')
 ON CONFLICT (tenant_id,principal_id) DO UPDATE SET time_zone=EXCLUDED.time_zone, updated_at=now()
 WHERE principal_preferences.time_zone IS NULL RETURNING 'client $1 wrote '||time_zone;
SELECT pg_sleep($3); COMMIT;
SQL
}
cas_null A Europe/Berlin 1.5 & sleep 0.4; cas_null B Asia/Tokyo 0; wait
# T3 value-form CAS (both hold ETag of Europe/Berlin)
cas_val(){ $PS <<SQL
BEGIN; $pre
UPDATE principal_preferences SET time_zone='$2', updated_at=now() WHERE tenant_id='$T' AND principal_id='$P' AND time_zone='Europe/Berlin' RETURNING 'client $1 wrote '||time_zone;
SELECT pg_sleep($3); COMMIT;
SQL
}
cas_val A Asia/Tokyo 1.5 & sleep 0.4; cas_val B America/New_York 0; wait
$PS -c "$pre SELECT time_zone FROM principal_preferences"
docker rm -f tzspike
```
</details>

## What I need for round 2
- Add F1's paragraph to A1-3(c).
- Fix the I7 row (F2).
- Add F4's sentence to A1-5.
- Rewrite the A1-6a lead (F5).
- Decide F3 with the Security reviewer.

F6 and F7 need no answer. Once those land I have no further objection. Points we still disagree on go to a spike or the CTO, not a third round.

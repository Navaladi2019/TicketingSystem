<!-- Archived from TICK-703, comment 01a2ad2c-30f4-741f-98e8-4bd2b0c45beb, 2026-12-25T12:28:04Z -->

## Critique — round 1 (Technical Architect)

**VERDICT: CHANGES.** There is one blocking item, and it is a two-line fix to D5's text. The token design holds at the implementation layer. Every remaining item is non-blocking, with exact wording for rev 1.

Code was read at `main` `63f81e3` (2026-12-25), which is newer than the draft's `e705243`. The D5 spike ran on that commit's real schema (177 migrations applied by `nava-db migrate`).

### Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| **TA-1** | D5 policy as worded: `token_hash = <setting app.token_hash>` | **blocking** | Spike T7 (below). After any lookup on a pooled server connection, `current_setting('app.token_hash', true)` returns `''`, not NULL. `decode('', 'hex')` is the empty bytea. A row whose `token_hash` is empty, and there is no length CHECK to stop one, is then visible to **every** request with no hash set, in any tenant. Run 1 returned `1 rows, tenants=03` with no setting at all. This breaks CI-P4 ("no hash setting → 0 rows") under pooling, although a fresh test connection hides it. | Known |
| TA-2 | D5 otherwise: exactly one row, unique index, PgBouncer transaction mode, cached prepared statements | **confirmed** | Spike T1–T6 and T10 pass, both directly and through PgBouncer 1.24.1. The plan is an `Index Scan using scoped_token_token_hash_key` with `shared hit=4`. D5 grants no UPDATE, DELETE, `FOR UPDATE` or INSERT on another tenant's row. **U1 is settled.** | Known |
| TA-3 | Session-level `set_config(..., false)` through transaction pooling | non-blocking | Spike T8: client A sets the hash session-wide, and client B, which set nothing, sees B's row. This risk already exists for `app.tenant_id`. `tools/navalint/setconfig` reports any `set_config` outside `internal/tenancy`, but a plain `SET app.token_hash = …` matches none of its needles (`setconfig.go:67`: `set_config`, `app.tenant_id`, `synchronous_commit`). **Fix:** set the hash only in a helper in `internal/tenancy`, with `is_local = true` and the hex passed as a parameter, never concatenated the way `beginPrefix` is. Add `"app.token_hash"` to the needles. | Known |
| TA-4 | D5 used with the tenant set in the same transaction | confirmed, note | T5: tenant A plus B's hash returns 401 rows (A's 400 and B's one). That is harmless because the resolver takes the tenant from the hash row. Rule for rev 1: the lookup transaction sets the hash only, and the tenant transaction sets the tenant only. | Known |
| TA-5 | §6 "group sync would disable every app within one cycle" | non-blocking (rationale wrong, change still right) | `internal/groupsync/apply.go:408` reads only `keycloak_user_id IS NOT NULL`, so an `app` row is never tombstoned. What sync does delete is every `group_members` and `org_unit_members` pair missing from the snapshot (`apply.go:550,616`, `:798,863`), and under D1 an app has none. Narrowing `principals_groupsync_select`, `principals_insert` and `principals_update` to `kind IN ('user','integration')` is still correct, for I3 least privilege. Fix the reason in the text. CI-P7 stays. | Known |
| TA-6 | D6 "`RequireTenantAdminTx` … always refuses an app"; D2 "only an admin of kind `user`" | non-blocking | `internal/authz/admin.go:49-68` decides on group membership alone and never checks kind. An app is refused only because it has no groups. An `integration` principal in the admin group **passes today**, so CI-P11's host-backend case fails unless the install routes add an explicit `Kind == user` check. Rev 1: put a kind check in the installation and token handlers. Optionally also put `Kind ∈ {user, integration}` in `RequireTenantAdminTx`. | Known |
| TA-7 | §6 "about 30 uses" of `Kind != external` | non-blocking | There are **21** non-test sites that send any non-external kind down the staff path (`aclstore.go:260,390,405`, `caninternal.go:26`, `explain.go:144`, `external.go:106`, `mask.go:75`, `plan.go:178`, `pgstore.go:164`, `clientgate.go:134`, `api.go:532`, `entitytypes.go:83,262`, `external_types.go:21`, `outside_refusals.go:37,60`, `person_labels.go:39,90`, `records.go:386`, `records_list.go:131`, `records_patch.go:308`). I spot-checked `external.go:106` and `caninternal.go:26`: on the staff path the normal ACL and field masks still decide, which is what D6 intends. Rev 1 should say outright that "an app takes the staff path, governed by the ACL", so the story audits against a stated rule. The fail-closed backstops hold today: `externalGate` (`external_gate.go:74-84`, `default:` 403), `mayPlan` (`plan.go:187-195`), and `clientgate` (an empty `ClientID` gets 403). | Known, except: the other 19 sites are not checked (Inferred) |
| TA-8 | D9: one function derives `source` | non-blocking | The architecture test must cover **both** `audit.SourceUser` (12 assignments, for example `numberformats.go:285`, `entitytypes/audit.go:284,363`, `tenantsettings.go:297`) **and** `pipeline.SourceUser` (6 record-write sites: `records.go:124`, `records_patch.go:135`, `records_comments.go:124,255`, `records_transitions.go:241,248`). Also: `authz/twoperson.go:149` refuses any source other than `user`, which is correct as long as apps have no access scope (D8). | Known |
| TA-9 | D10: the idempotency store must not keep the plaintext | confirmed (the claim), mechanism missing | `internal/platform/idempotency/idempotency.go:520-524` stores `response_body` for every status below 500 (`storable()`, `:589`), and nothing in the package redacts. Rev 1 should name the mechanism, for example a per-route "replay body" the handler supplies (`token: null`) that `CompleteInTx` stores in place of the wire body. CI-P9 then tests it. | Known |
| TA-10 | §6: the `principals` CHECKs must change | confirmed | Today `principals_kind_check` admits `user`, `integration` and `external` only, and `principals_external_keycloak_check` is `(kind = 'external') = (keycloak_user_id IS NULL)`. Both need the change §6 describes. The spike applied it, and the `(tenant_id, id, kind)` FK from `scoped_token` works against `principals_tenant_id_kind_key`. nava_app has **no** INSERT policy on `principals` today, so the new one is a new grant in `db/grants.yaml`. | Known |
| TA-11 | `UNIQUE (token_hash)` without `tenant_id` | non-blocking (name it) | ADR-001 I1 says "Unique keys and foreign keys include `tenant_id`." Three precedents exist, all tenant-resolution tables: `tenant_identity_binding (issuer, org_id)`, `tenant_email_domain (domain)` and `portal_address (host)`. I found no generic CI check. The global UNIQUE is what makes "exactly one row" true, so keep it, but list it in the I1 row of the amendment. | Known |

### U1–U5

| # | Result |
|---|---|
| **U1** | **Settled by spike: holds once TA-1 is fixed.** One row, a unique-index scan, and the same results through PgBouncer in transaction mode and with cached statements. |
| U2 | Not run, because it needs a CPU slot. Structurally the lookup is one 4-buffer index probe, against the client gate's join of two tables (`docs/budgets.md:120`, S4: 1.52 / 3.12 ms p95). The one-table probe should cost no more than the client gate, but that is Inferred. It stays `Performance pending` inside the story, as the RFC says. |
| U3 | Not run, a `Design spike` before Epic 13, as stated. It does not affect apps. |
| **U4** | **Confirmed from code.** `member_of.users` takes any principal id (`internal/authz/document.go:183-188`). Publish checks only "exists in this tenant and not deleted" (`explain.go:152`, `publish.go:192`, and the DB trigger `acl2_tenant_ids`), never kind, so an app's principal can be named. One gap: `authz/impact.go:264` counts only `kind = 'user'`, so impact previews leave apps out. That is a non-blocking display issue. |
| U5 | Inferred, not settled. The Keycloak 26.8 docs, read through a summary, list FGAP v2 Clients scopes as view, manage and map-roles. They have no create scope, and creating a client needs the realm-wide `create-client` role. I got no verbatim quote. It matters only if option B comes back. Then the spike is: in a 26.8.1 test realm, a service account with FGAP v2 tries to create a client limited to one organization. Pass: the create is refused. |

### ADR-001 I1–I9 check (completing §0)

| Inv. | Result |
|---|---|
| I1 | Holds once **TA-1** and **TA-11** are addressed. There are two FORCE-RLS tenant tables and one new allow-list entry (D5), which needs CTO sign-off under `internal/db/catalog/policy.go:37`. |
| I2 | Holds. The tenant comes from a row we saved, and the label routes but never selects. Spike T2/T5 confirm the row's tenant is the only one exposed. |
| I3 | Holds, with new grants: `nava_app` INSERT/UPDATE on `principals` where `kind = 'app'`, groupsync narrowed (TA-5), a DELETE policy for `nava_purge`, and later a worker INSERT policy that excludes `api`. All go in `db/grants.yaml`. |
| I4 | Holds once **TA-8** is in place: app writes go through the pipeline with a derived source. |
| I5 | Holds: the app is evaluated by the same plan, the ACL can name it (U4), and the staff path still applies the ACL (TA-7). Two code paths, `mayPlan` and `externalGate`, need the `app` case. |
| I6 | Not touched. Install, rotate and uninstall start no workflow. |
| I7 | Holds once **TA-9** is in place. |
| I8 | Holds. Apps reach data only through the API, and the token never enters guest code (§7). |
| I9 | Holds for platform-run tokens (causation is inherited, §4). **R3 is a real I9 gap** for external apps reacting to events. It is acceptable only while TICK-706 delivers no events to outside apps. Make TICK-706 the named trigger, not an open-ended "revisit". |

### Exact text for rev 1 (TA-1)

D5 and the catalog pin, as PostgreSQL itself prints the expression:

```sql
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app
  USING (token_hash = decode(NULLIF(current_setting('app.token_hash', true), ''), 'hex'));
ALTER TABLE scoped_token ADD CONSTRAINT scoped_token_hash_len CHECK (octet_length(token_hash) = 32);
```

```go
"public.scoped_token.scoped_token_lookup": {"SELECT", "nava_app", "(token_hash = decode(NULLIF(current_setting('app.token_hash'::text, true), ''::text), 'hex'::text))", ""},
```

Add to CI-P4: "on a pooled connection that has just served a lookup, with no hash set → 0 rows; inserting a hash that is not 32 bytes → 23514."

What would change my mind on TA-1: a CHECK that makes an empty or short hash impossible **and** a test of CI-P4 on a reused connection. Either alone leaves one of the two ways in.

---

### Spike report: D5 (Q4 / U1)

**Verdict: holds with the fix.** As worded, D5 fails one case (TA-1). With NULLIF and the length CHECK, every case passes. The one remaining fail, T8, is the transaction-pooling property we already accept for `app.tenant_id` (TA-3).

- **Hypothesis.** Under `nava_app`, D5 exposes at most the one row whose hash the transaction set. With no hash set it exposes none. It never allows a write to another tenant's row. All of this holds through PgBouncer in transaction mode, with pgx's cached prepared statements.
- **Pass/fail.** Each check matches the expected row count or error exactly.
- **Setup.** PostgreSQL 16.10 (`postgres:16.10`, fsync off). PgBouncer 1.24.1 (`edoburu/pgbouncer:v1.24.1-p1`), `pool_mode=transaction`, `max_prepared_statements=100`, and `pool_size=1` so every client shares one server connection. pgx v5.11.0. Schema: `main` `63f81e3` from `nava-db roles` and `nava-db migrate`, plus RFC §6's `scoped_token` (D3 columns, `UNIQUE (token_hash)`, FORCE RLS, four tenant policies plus D5) and the `principals` CHECK changes. Data: 50 tenants, 50 app principals, 20,000 tokens (400 per tenant), ANALYZEd. Windows 11 host with Docker Desktop. This is a functional run: no timings were taken and no CPU slot was used.
- **Method.** One Go program, run as `nava_app`. Every check is its own transaction with `set_config(..., true)`. The suite runs once directly and once through PgBouncer. T7 and T8 use two client connections through PgBouncer. Three runs: (1) D5 as worded; (2) `NULLIF` added; (3) `NULLIF` plus `CHECK (octet_length(token_hash) = 32)`.

**Raw results.** T1–T6 and T10 gave the same results in all three runs and on both paths.

```
PASS T1 no tenant, no hash: whole table                                  got=0 rows
PASS T2 no tenant, hash of A's token: exactly that row                   got=1 rows, tenants=01
PASS T3 no tenant, unknown hash                                          got=0 rows
PASS T4 tenant A, no hash: none of B                                     got=400 rows, tenants=01
PASS T5 tenant A + hash of B's token: union                              got=401 rows, tenants=01,02
PASS T6a no tenant, hash B: UPDATE (revoke) B's row                      got=0
PASS T6b no tenant, hash B: DELETE B's row                               got=0
PASS T6c no tenant, hash B: SELECT ... FOR UPDATE                        got=0
PASS T6d tenant A, hash B: UPDATE B's row                                got=0
PASS T6e no tenant, hash B: INSERT a row for B                           got=ERROR new row violates row-level security policy (42501)
PASS T10 12 cached-statement executions, alternating A/B/unknown         got=12/12

Run 1 (D5 as worded)
PASS T7a tenant C inserts token_hash = '' (no length CHECK)              got=1
FAIL T7c same server conn after one lookup, client B with NO hash set    got=1 rows, tenants=03   <- TA-1
FAIL T7d current_setting('app.token_hash', true) there                   got='' (fresh session: NULL)
FAIL T8  client B, no settings, after client A's session-level set       got=1 rows, tenants=02   <- TA-3

Run 2 (NULLIF)
PASS T7c                                                                 got=0 rows
FAIL T8                                                                  got=1 rows, tenants=02

Run 3 (NULLIF + CHECK octet_length = 32)
PASS T7a' insert of '' refused: violates check constraint "scoped_token_hash_len" (23514)
PASS T7c                                                                 got=0 rows
FAIL T8                                                                  got=1 rows, tenants=02   (pooling property, see TA-3)

T9a resolver query WHERE token_hash = $1, hash setting only
  Index Scan using scoped_token_token_hash_key on scoped_token (actual rows=1 loops=1)
    Index Cond: (token_hash = '\x52af…6934'::bytea)
    Filter: ((tenant_id = (NULLIF(current_setting('app.tenant_id', true), ''))::uuid) OR (token_hash = decode(current_setting('app.token_hash', true), 'hex')))
    Buffers: shared hit=4
T9c policy alone, no WHERE
  Bitmap Heap Scan on scoped_token (actual rows=1)
    ->  BitmapOr
          ->  Bitmap Index Scan on scoped_token_pkey          (tenant_id = …)   rows=0
          ->  Bitmap Index Scan on scoped_token_token_hash_key (token_hash = …) rows=1, shared hit=3
```

**Implications.** D5 is safe to add to the allow-list in the form given under TA-1. The resolver needs no index beyond the UNIQUE. A request without a tenant and without a hash sees nothing, provided the length CHECK is there. Setting the hash must go through one `internal/tenancy` helper, with navalint extended (TA-3).

**How to rerun.** Start `postgres:16.10`. Run `nava-db roles`, then `nava-db migrate` (built from `cmd/nava-db` at `63f81e3`). Apply the setup SQL below as superuser. Seed with `session_replication_role = replica`, because the tenants audit commit check refuses a bare insert. Start PgBouncer with the ini below. Then run the Go program.

<details><summary>Setup SQL, seed and pgbouncer.ini</summary>

```sql
ALTER TABLE principals DROP CONSTRAINT principals_kind_check,
  ADD CONSTRAINT principals_kind_check CHECK (kind IN ('user','integration','external','app'));
ALTER TABLE principals DROP CONSTRAINT principals_external_keycloak_check,
  ADD CONSTRAINT principals_external_keycloak_check CHECK ((kind IN ('external','app')) = (keycloak_user_id IS NULL));
CREATE TABLE scoped_token (
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  token_hash bytea NOT NULL,
  audience text NOT NULL CHECK (audience IN ('api','capability','agent_tools')),
  principal_id uuid NOT NULL,
  principal_kind text NOT NULL DEFAULT 'app',
  scopes text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (tenant_id, principal_id, principal_kind) REFERENCES principals (tenant_id, id, kind),
  CHECK (expires_at <= created_at + interval '90 days'));
ALTER TABLE scoped_token ENABLE ROW LEVEL SECURITY;
ALTER TABLE scoped_token FORCE ROW LEVEL SECURITY;
CREATE POLICY scoped_token_select ON scoped_token FOR SELECT TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_insert ON scoped_token FOR INSERT TO nava_app WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_update ON scoped_token FOR UPDATE TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_delete ON scoped_token FOR DELETE TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- run 1: as worded
CREATE POLICY scoped_token_lookup ON scoped_token FOR SELECT TO nava_app USING (token_hash = decode(current_setting('app.token_hash', true), 'hex'));
-- run 2: DROP POLICY scoped_token_lookup ...; CREATE POLICY ... USING (token_hash = decode(NULLIF(current_setting('app.token_hash', true), ''), 'hex'));
-- run 3: ALTER TABLE scoped_token ADD CONSTRAINT scoped_token_hash_len CHECK (octet_length(token_hash) = 32);
GRANT SELECT, INSERT, UPDATE, DELETE ON scoped_token TO nava_app;

-- seed
SET session_replication_role = replica;
INSERT INTO tenants (id, state) SELECT ('00000000-0000-0000-0000-' || lpad(g::text, 12, '0'))::uuid, 'active' FROM generate_series(1,50) g;
INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at)
  SELECT t.id, ('00000000-0000-0000-0001-' || right(t.id::text, 12))::uuid, 'app', NULL, true, now() FROM tenants t;
INSERT INTO scoped_token (tenant_id, token_hash, audience, principal_id, expires_at)
  SELECT p.tenant_id, sha256(convert_to(p.tenant_id::text || ':' || g, 'UTF8')), 'api', p.id, now() + interval '30 days'
  FROM principals p CROSS JOIN generate_series(1,400) g WHERE p.kind = 'app';
SET session_replication_role = origin;
ANALYZE scoped_token;
```

```ini
[databases]
nava = host=<pg host> port=5432 dbname=nava pool_size=1
[pgbouncer]
listen_addr = 0.0.0.0
listen_port = 5432
auth_type = scram-sha-256
auth_file = /etc/pgbouncer/userlist.txt
pool_mode = transaction
max_prepared_statements = 100
default_pool_size = 1
max_client_conn = 50
ignore_startup_parameters = extra_float_digits
```
</details>

<details><summary>Spike program (Go, pgx v5.11.0), abridged to the checks above</summary>

```go
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

const (
	tA  = "00000000-0000-0000-0000-000000000001"
	tB  = "00000000-0000-0000-0000-000000000002"
	tC  = "00000000-0000-0000-0000-000000000003"
	hA1 = "52aff933662a757c970bbaaa17cae895795be3d82b5100558f2eb61aec5c6934" // sha256("<tA>:1")
	hB1 = "e00657e3c5348a56037c8fc382b0cd2d4444391b480f6990308bd991a8dac83a" // sha256("<tB>:1")
	cnt = "SELECT count(*)::text || ' rows, tenants=' || coalesce(string_agg(DISTINCT right(tenant_id::text,2), ','), '-') FROM scoped_token"
)

var ctx = context.Background()

// tx: one transaction with transaction-local settings ("" = not set).
func tx(c *pgx.Conn, tenant, hash string, f func(pgx.Tx) any) any {
	t, _ := c.Begin(ctx)
	defer t.Rollback(ctx)
	if tenant != "" { t.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant) }
	if hash != "" { t.Exec(ctx, "SELECT set_config('app.token_hash', $1, true)", hash) }
	r := f(t); t.Commit(ctx); return r
}
func one(q string, a ...any) func(pgx.Tx) any { return func(t pgx.Tx) any { var s string; if err := t.QueryRow(ctx, q, a...).Scan(&s); err != nil { return "ERR " + err.Error() }; return s } }
func exec(q string, a ...any) func(pgx.Tx) any { return func(t pgx.Tx) any { ct, err := t.Exec(ctx, q, a...); if err != nil { return "ERR " + err.Error() }; return ct.RowsAffected() } }
func rnd() string { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }

func suite(c *pgx.Conn) {
	fmt.Println("T1", tx(c, "", "", one(cnt)))       // 0 rows
	fmt.Println("T2", tx(c, "", hA1, one(cnt)))      // 1 rows, tenants=01
	fmt.Println("T3", tx(c, "", rnd(), one(cnt)))    // 0 rows
	fmt.Println("T4", tx(c, tA, "", one(cnt)))       // 400 rows, tenants=01
	fmt.Println("T5", tx(c, tA, hB1, one(cnt)))      // 401 rows, tenants=01,02
	fmt.Println("T6a", tx(c, "", hB1, exec("UPDATE scoped_token SET revoked_at = now() WHERE token_hash = decode($1,'hex')", hB1)))
	fmt.Println("T6b", tx(c, "", hB1, exec("DELETE FROM scoped_token WHERE token_hash = decode($1,'hex')", hB1)))
	fmt.Println("T6c", tx(c, "", hB1, exec("SELECT 1 FROM scoped_token WHERE token_hash = decode($1,'hex') FOR UPDATE", hB1)))
	fmt.Println("T6d", tx(c, tA, hB1, exec("UPDATE scoped_token SET revoked_at = now() WHERE token_hash = decode($1,'hex')", hB1)))
	fmt.Println("T6e", tx(c, "", hB1, exec("INSERT INTO scoped_token (tenant_id, token_hash, audience, principal_id, expires_at) VALUES ($1, decode($2,'hex'), 'api', '00000000-0000-0000-0001-000000000002', now()+interval '1 day')", tB, rnd())))
	for i := 0; i < 12; i++ { h := []string{hA1, hB1, rnd()}[i%3]; fmt.Println("T10", i, tx(c, "", h, one(cnt))) } // cached statements, > 5 runs
}

func main() {
	direct, pgb := os.Getenv("DIRECT_DSN"), os.Getenv("PGB_DSN") // both as nava_app
	for _, d := range []string{direct, pgb} { c, _ := pgx.Connect(ctx, d); suite(c); c.Close(ctx) }
	a, _ := pgx.Connect(ctx, pgb); b, _ := pgx.Connect(ctx, pgb)
	fmt.Println("T7a", tx(a, tC, "", exec("INSERT INTO scoped_token (tenant_id, token_hash, audience, principal_id, expires_at) VALUES ($1, ''::bytea, 'api', '00000000-0000-0000-0001-000000000003', now()+interval '1 day')", tC)))
	tx(a, "", hA1, one(cnt)) // an ordinary lookup on the shared server connection
	fmt.Println("T7c", tx(b, "", "", one(cnt)))
	fmt.Println("T7d", tx(b, "", "", one("SELECT coalesce(current_setting('app.token_hash', true), '<NULL>')")))
	tx(a, tC, "", exec("DELETE FROM scoped_token WHERE token_hash = ''::bytea"))
	a.Exec(ctx, "SELECT set_config('app.token_hash', $1, false)", hB1) // session-level
	fmt.Println("T8", tx(b, "", "", one(cnt)))
	a.Exec(ctx, "RESET app.token_hash")
	// T9: EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) of the resolver query, direct, hash setting only
}
```
</details>

The spike containers have been removed. Nothing was committed.

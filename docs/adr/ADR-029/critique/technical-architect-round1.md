# Technical Architect, round 1 (rev 0)

> Copied from TICK-40, comment `01a2b18c-6691-7a7d-a112-40cb4f8bd5b7`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**RFC-053 rev 0, Technical Architect critique, round 1. One blocking finding, and the fix is ready below. §9 item 2 holds. Items 1 and 4 need changes to the text.**

I read the code at `main` `2c37d069` and ran two functional spikes on PostgreSQL 16.10 with pgx v5.11.0 (our pins). No load was involved. The code for both spikes is at the end.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | **D10/D11 state trigger (§9 item 1)** | **blocking** | As written in rev 0 ("only `nava_app` sets `approved`", plus the `expires_at` CHECK), the database does **not** stop a grant from being renewed. With no trigger, `nava_app` updated an approved grant to `decided_at = now()+3h, expires_at = now()+7h`. The CHECK passed and the grant then ran past its window (case C1b: `extended_past_window = t`). The rev-0 spike's S3 proves nothing about the trigger: `nava_onboard` had no UPDATE grant at all, so it got `permission denied`. But D3 needs `nava_onboard` to withdraw and end grants, so it must have that grant. | Known (spike) |
| 1a | The trigger below, with column-level grants | **confirmed sound** | All 11 cases behaved as expected (table below). It fails closed for any role it does not know, including a `SECURITY DEFINER` caller, because that call runs as the function's owner. | Known (spike) |
| 2 | **`BEGIN READ ONLY` on the first-batch path (§9 item 2)** | **confirmed sound** for PostgreSQL and pgx | A pgx pipeline batch `BEGIN READ ONLY; set_config($1); …` stays read-only. A write in the same batch, in a later batch, through the simple-protocol `BeginQuery`, and through a write queued for the commit batch (`ExecAtCommit`) all fail with `25006`. The control case, plain `BEGIN`, lets the write through (P1–P5). | Known (spike) |
| 2a | D5(b): "both begin paths" | **non-blocking** (wrong in the text) | `internal/tenancy` has **four** places that open a transaction: `conn.BeginTx` with `o.begin` (`tenancy.go:126`), `lazyTx.begin`, which calls `beginSQL` **directly** rather than `o.begin` (`firstbatch.go:110`), `lazyTx.SendBatch` with `firstBeginSQL` (`firstbatch.go:129`), and `AllocTx` with `allocBeginSQL` (`alloc.go:29`). If only `o.begin` is patched, a support transaction whose first call is `Exec` or `QueryRow` opens **read-write**. Fix: put the access mode in `txOptions` and use one constructor at all three `InTenantTx` sites. `AllocTx` should return an error when the context carries a support session. The tracer parsers `BeginTenant` (`tenancy.go:62`) and `FirstBatchTenant` (`firstbatch.go:70`) match exact strings, so they must learn the READ ONLY forms or `tenancytest.Guard` will reject them. | Known (code) |
| 3 | **`Principal.Kind` against D4 (§9 item 4)** | **non-blocking**, but rev 1 must decide it | D4 contradicts itself. The planner is to run "with the approver's principal", yet the principal is a new kind `support`, and `mayPlan` (`authz/plan.go:188`) returns `false` for any kind it does not know. So **either** support sees nothing, **or** the planner gets a `user` principal, and then every other gate sees `user` as well. I count **23** non-test places that compare `p.Kind`. Only **3** refuse a kind they don't know: `plan.go:188`, `server/external_gate.go:74` and `identity/keycloak/keycloak.go:239`. The other **20** are of the form `if p.Kind == External { restrict }`. A `support` kind passes through them as if it were internal: `authz/aclstore.go:260,390,405`, `caninternal.go:26`, `explain.go:144`, `external.go:106`, `mask.go:75`, `plan.go:178`, `identity/pgstore/pgstore.go:164`, `platform/clientgate/clientgate.go:134`, and `server/` `api.go:532`, `entitytypes.go:83,262`, `external_types.go:21`, `outside_refusals.go:37,60`, `person_labels.go:39,90`, `records.go:386`, `records_list.go:131`, `records_patch.go:308`. That is acceptable **only because** support sees no more than the approver. So "a place we forget refuses" is true at 3 of 23 places, not in general. | Known (code); acceptability is Inferred |
| 3a | `RequireTenantAdminTx` | **non-blocking**, must be fixed | `authz/admin.go:58-66` checks only `p.Groups`. D3 makes every approver an administrator, so a support principal that carries the approver's groups **always passes the admin check**. The D5 route marker is then the only thing keeping support off admin routes. Add a second check: `decide` refuses `PrincipalKindSupport`. | Known (code) |
| 4 | D7 release: `FOR SHARE` on the grant row | **confirmed sound** | `InTenantTx` opens a plain `BEGIN`, which is READ COMMITTED (`tenancy.go:44`). A waiting `FOR SHARE` therefore checks the updated row again and returns 0 rows (rev-0 R1/R2). Pin it in the text: release must never use `ReadOnlySnapshot` or REPEATABLE READ, because there the same race returns `40001`. Map `40001` to `401 support_session_ended` anyway. | Known (code + spike); the 40001 behaviour is from the PostgreSQL docs |
| 4a | Release vs. session end, approver demotion, tenant suspension | **non-blocking** | None of these writes the grant row, so release is not ordered against them. One answer that is already in flight can still leave after `DELETE /support-sessions/current`, after the approver is demoted, or after the tenant is suspended. Fix: release also takes `FOR SHARE` on the `support_session` row, and ending a session is an UPDATE of that row. Release also re-reads tenant `state` and the approver's admin membership without a lock. Record what remains (a demotion that commits during the handler) as R7. | Inferred from D7 as written |
| 5 | D7 holds the whole answer in memory | **non-blocking**, budget **unverified** | The RFC sets no size cap. Proposal: support routes keep their normal page limit, and release refuses any answer over a fixed size (proposed 4 MiB) with `503`. This needs a measurement before it goes into `docs/budgets.md`. | Inferred |
| 6 | §9 item 5, the cost of release | **confirmed sound** as "no budget" | It is one short transaction per request a person makes, off the customer path. I agree no p95 budget is needed. | Inferred |

### Trigger spike results (§9 item 1)

| Case | Result |
|---|---|
| T1 `nava_onboard` pending→approved | refused: `nava_onboard may not move pending -> approved` |
| T2 `nava_onboard` sets `expires_at` | refused: column grant |
| T3 `nava_onboard` withdraws a pending grant | UPDATE 1 |
| T4 a withdrawn grant back to pending | refused: final |
| T5 `nava_app` approves | UPDATE 1 |
| T6 `nava_app` renews an approved grant | refused: approved→approved |
| T7 approve a request pending for 73 h | refused: pending request expired |
| T8 approve with `decided_at` 10 h in the future, to slip past the cap | refused |
| T9 `nava_app` withdraws | refused (only operators withdraw) |
| T10 `nava_onboard` ends an approved grant | UPDATE 1 |
| T11 re-approve an ended grant | refused: final |

## Proposed content for rev 1 (Solution Architect to fold in)

**D10, replace the trigger sentence with:**
> A BEFORE UPDATE trigger enforces, by `current_user`: `nava_onboard` may only move `pending→withdrawn` and `approved→ended`. `nava_app` may only move `pending→approved|rejected` and `approved→ended`. Any other role is refused. Final states never change. `decided_by`, `decided_at` and `expires_at` are written once, on the move out of `pending`, with `decided_at` within 5 s of `clock_timestamp()`. A request older than 72 h cannot be approved. Identity columns never change. Column grants: `nava_onboard UPDATE(state, ended_at)`; `nava_app UPDATE(state, decided_by, decided_at, expires_at, ended_at)`.

**D5(b), replace "on both of its begin paths" with:**
> at all three places where `InTenantTx` opens a transaction (`BeginTx`, `lazyTx.begin`, the first batch), through one constructor. `AllocTx` refuses a support context. `BeginTenant` and `FirstBatchTenant` recognise the READ ONLY forms.

**D4, add:**
> The context principal has `Kind = support`, `PrincipalID` and `Groups` of the approver (read fresh), and the operator in a separate field. `mayPlan` admits `support` for read operations only. `externalGate` passes `support` on to the D5 gate. `authz.decide` refuses `support`. CI-S11: an architecture test lists every non-test `p.Kind` comparison and fails when a new one appears without a recorded verdict.

**D7, add:** READ COMMITTED only; also `FOR SHARE` the session row; re-check tenant state and the approver's membership; R7 as in row 4a.

## Spikes needed

None. Rows 1, 2 and 4 are settled above. CI-S1, CI-S4 and CI-S5 in §8 turn them into regression tests. Please add T6 (renewal), T7 (stale) and T8 (future-dated decision) to CI-S1, and add a lazy-`Exec`-first case to CI-S4.

<details><summary>How to rerun (PostgreSQL 16.10, pgx v5.11.0, 2026-12-26, throwaway container)</summary>

`docker run -d --name s -e POSTGRES_PASSWORD=spike -p 55440:5432 postgres:16.10`, then `psql -U postgres < trigger.sql`, then `go run .` in a module that pins the repo's `go.mod` versions of pgx, x/text, x/crypto, x/sync and puddle.

**trigger.sql** (the trigger and the cases)
```sql
CREATE TABLE support_grant(tenant_id uuid, id uuid, operator_sub text NOT NULL, state text NOT NULL DEFAULT 'pending'
   CHECK (state IN ('pending','approved','rejected','withdrawn','ended')),
 window_minutes int NOT NULL CHECK (window_minutes BETWEEN 15 AND 1440),
 created_at timestamptz NOT NULL DEFAULT now(), decided_by uuid, decided_at timestamptz, expires_at timestamptz, ended_at timestamptz,
 PRIMARY KEY(tenant_id,id),
 CHECK (expires_at IS NULL OR expires_at <= decided_at + make_interval(mins=>window_minutes)));
-- RLS as in the rev-0 spike, plus:
CREATE POLICY g_on_u ON support_grant FOR UPDATE TO nava_onboard USING (tenant_id=t()) WITH CHECK (tenant_id=t());
GRANT UPDATE(state,ended_at) ON support_grant TO nava_onboard;
GRANT SELECT,UPDATE(state,decided_by,decided_at,expires_at,ended_at) ON support_grant TO nava_app;

CREATE FUNCTION support_grant_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE r text := current_user; ok boolean;
BEGIN
  IF (OLD.tenant_id, OLD.id, OLD.operator_sub, OLD.window_minutes, OLD.created_at)
     IS DISTINCT FROM (NEW.tenant_id, NEW.id, NEW.operator_sub, NEW.window_minutes, NEW.created_at) THEN
    RAISE EXCEPTION 'support_grant: identity columns are immutable' USING ERRCODE='check_violation';
  END IF;
  IF OLD.state IN ('rejected','withdrawn','ended') THEN
    RAISE EXCEPTION 'support_grant: % is final', OLD.state USING ERRCODE='check_violation';
  END IF;
  ok := CASE
    WHEN r='nava_onboard' THEN (OLD.state,NEW.state) IN (('pending','withdrawn'),('approved','ended'))
    WHEN r='nava_app'     THEN (OLD.state,NEW.state) IN (('pending','approved'),('pending','rejected'),('approved','ended'))
    ELSE false END;
  IF NOT ok THEN
    RAISE EXCEPTION 'support_grant: % may not move % -> %', r, OLD.state, NEW.state USING ERRCODE='check_violation';
  END IF;
  IF OLD.state='pending' AND NEW.state IN ('approved','rejected') THEN
    IF NEW.decided_by IS NULL OR NEW.decided_at IS NULL OR abs(extract(epoch FROM NEW.decided_at-clock_timestamp()))>5 THEN
      RAISE EXCEPTION 'support_grant: decision needs decider and current time' USING ERRCODE='check_violation';
    END IF;
    IF OLD.created_at < clock_timestamp() - interval '72 hours' THEN
      RAISE EXCEPTION 'support_grant: pending request expired' USING ERRCODE='check_violation';
    END IF;
    IF NEW.state='approved' AND NEW.expires_at IS NULL THEN
      RAISE EXCEPTION 'support_grant: approval needs expires_at' USING ERRCODE='check_violation';
    END IF;
    IF NEW.state='rejected' AND NEW.expires_at IS NOT NULL THEN
      RAISE EXCEPTION 'support_grant: rejection has no expiry' USING ERRCODE='check_violation';
    END IF;
  ELSIF (OLD.decided_by,OLD.decided_at,OLD.expires_at) IS DISTINCT FROM (NEW.decided_by,NEW.decided_at,NEW.expires_at) THEN
    RAISE EXCEPTION 'support_grant: decision is write-once' USING ERRCODE='check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER support_grant_guard BEFORE UPDATE ON support_grant FOR EACH ROW EXECUTE FUNCTION support_grant_guard();

-- C1b, counterfactual with the trigger disabled, as nava_app on an approved grant:
UPDATE support_grant SET decided_at=now()+interval '3h', expires_at=now()+interval '7h' WHERE id=:G;   -- succeeds: renewed
```

**main.go** (the first-batch read-only check, condensed)
```go
b := &pgx.Batch{}
b.Queue("BEGIN READ ONLY")
b.Queue("SELECT set_config('app.tenant_id', $1, true)", tenant)
b.Queue("SELECT current_setting('transaction_read_only')")          // "on"
b.Queue("UPDATE support_grant SET state = state WHERE false")        // 25006
// P2: a later conn.Exec write in that transaction -> 25006
// P3: BeginTx(BeginQuery: "BEGIN READ ONLY; SELECT set_config(...)"), then write -> 25006
// P4 control: "BEGIN" instead -> write ok
// P5: write + COMMIT in one batch inside READ ONLY -> 25006, COMMIT skipped, status 'E'
```
Output: `P1 write in same batch: SQLSTATE 25006 …`, `P2 later Exec write: SQLSTATE 25006`, `P3 write: SQLSTATE 25006`, `P4 control plain BEGIN batch write: ok`, `P5 at-commit write: SQLSTATE 25006`.
</details>

VERDICT: CHANGES REQUESTED. Fold in row 1 (the trigger above) and the D4, D5(b) and D7 text. With those changes, the mechanisms I reviewed hold at our pinned versions.

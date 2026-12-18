<!-- Archived from TICK-38 comment 01a289c3-a8b3-791d-8084-a830c218a81d, 2026-12-18T15:27:11Z. -->

**RFC-047 rev 0, critique round 1 (Technical Architect).** One blocking finding: as written, the delete job cannot commit. U1, U2, U3 and U5 hold, with corrections. A spike settled U4, and its answer changes how D9 batches. On Q2 my position is that D15 satisfies I4, provided B1 is fixed.

Checked at `main` 49825d945, Temporal server v1.29.7 / api v1.53.0 (`temporal-server/go.mod`), PostgreSQL 16.10 (`compose.yaml`).

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| **B1** | D14 + D15: `nava_offboard` has INSERT on `platform_audit_log` but no SELECT | **blocking** | `platform_audit_commit_check()` is `SECURITY INVOKER` and probes `platform_audit_log` as the committing role. The table is `FORCE RLS` with policies `TO nava_onboard` only. The migration header says it outright: *"only a role that can read the log (nava_onboard, or a superuser) can commit a checked write"* (`db/migrations/20261204120000_platform_audit_log.sql`, header + lines 75–76). The job's own transactions are already checked today: `tenant_email_domain` DELETE (step 5) and `tenants.state` `deleting→deleted` (step 6) (`20261205120000_tenant_platform_audit_commit_checks.sql`). Each would fail with `23514 platform_audit_missing`. The D15 carve-out inside `audit_commit_check()` is also INVOKER, so it would find nothing either, and every step-3 batch would fail. | Known (source) |
| N1 | D9 "`audit_log` and `audit_chain_head` last" | **non-blocking** | `audit_log` has NO ACTION FKs to `principals` and `entity_definitions` (`20261102233600_audit_log.sql:96–99`). It must be deleted **before** them. The `pg_constraint` sort gets this right, so drop the hard-coded "last". CI-1 should also assert that the FK graph minus self-loops is a DAG. Otherwise one future cycle breaks the sort at delete time. | Known |
| U4 | Batched deletes over self-referencing FKs | **settled by spike, D9 must change** | Spike below, on PG 16.10. A whole-tenant single `DELETE` succeeds for **both** NO ACTION and RESTRICT self-FKs. An arbitrary batch (`LIMIT`) that takes a parent before its child fails with `23503`. Leaves-first batches (depth descending) succeed. The FKs are `NOT DEFERRABLE`, so `SET CONSTRAINTS ALL DEFERRED` doesn't help. Known self-FK: `org_units.parent_id` (`00003_identity_tables.sql:120`). | Known (spike) |
| U1 | Visibility `WorkflowId STARTS_WITH 't:<tenant>:'` | **confirmed sound** | `common/persistence/visibility/store/sql/query_converter.go:88,381–397` (server v1.29.7) rewrites `STARTS_WITH` to `LIKE 'prefix%'` with escaping. The common converter does this for postgres12 (prod) and sqlite (dev). Every platform workflow id carries `t:<tenant>:`: relay starts are denied without it (`authz/authorizer.go:410`), and children and continue-as-new are bound to the same tenant (`authz/commands.go` `checkTarget`). A UUID plus the trailing `:` can't prefix-match another tenant. Use the prefix, not `NavaTenantId`: that search attribute may be unset on commands (`tenantSearchAttrOK` allows unset). | Known |
| D10 | List, then terminate once | **non-blocking** | That isn't a fixpoint. Workflow tasks never touch Postgres, so the fence doesn't stop them. Between the list and the terminate, a run can continue-as-new (`internal/fieldindex/backfill/{workflow,remove,slot}.go` do) or start a child. SQL visibility is also written asynchronously. **Fix:** terminate by `WorkflowId` with an **empty `RunId`**, which hits the current run in the chain. Loop list→terminate until two lists ≥5 s apart both return 0 open runs. Add a continue-as-new-ing run to CI-12. Children: no `ParentClosePolicy` is set anywhere in `internal/` or `cmd/`, so the SDK default `TERMINATE` ends them with their parent. | Known (grep, source); lag value Inferred |
| U2 | Authorizer scoping one identity to Terminate + List | **confirmed sound** | The allow-list is a per-identity map (`authz/policy.go` `allowList`), keyed by certificate CN (`authz/identity.go`). The existing `nava-operator` identity **already** has `TerminateWorkflowExecution` and `ListWorkflowExecutions`, among about 50 APIs, so the new identity strictly narrows. Work: a const, an `Identities` entry, an `allowList` row, and the completeness test in `policy_test.go`. Suggestion: give it a `workloadChecks` entry with `tenantPrefixDenial` on Terminate. Operator's Terminate has no such check today. It can't bind the request to one tenant, so R5 stands. | Known |
| U3 | Archival off, so histories are gone after 7 days | **confirmed sound, with two corrections to D13/R1** | No `archival:` block in `temporal-server/config/production.yaml`, `development.yaml` or `deploy/compose/temporal/config/`. `RegisterNamespace` sets only `WorkflowExecutionRetentionPeriod` (`cmd/server/bootstrap.go:101–104`). (a) Deletion runs at close + 7 d + up to **30 min** of jitter (`history.retentionTimerJitterDuration`, `common/dynamicconfig/constants.go:1713`), so `temporal_history_expires_by` = last terminate + 7 d + 30 min. (b) Backups of the `temporal` and `temporal_visibility` databases contain those histories, so `backups_expire_by` and R1 must cover them too. Proposal: `checkConfig` refuses any archival block, so this stays true. | Known (config); "zero value = disabled" Inferred |
| U5 | Cost of the D15 carve-out on normal writes | **confirmed sound by construction**, if placed as below | Put the carve-out on the **failure path** only, after `IF NOT FOUND` (exact SQL below). A normal write finds its `audit_log` entry and never reaches it, so the success path gains zero instructions. No benchmark is needed, and none was run (it would need a CPU slot). Inside an INVOKER function, `current_user` is `nava_offboard`, which has no memberships and can't `SET ROLE`. Keep `SET plan_cache_mode = force_custom_plan`: `CREATE OR REPLACE` resets `proconfig`, and CI-A3 already catches that. The job pays one missed `audit_log` probe plus one platform probe per deleted row at COMMIT. The platform probe is an Index Only Scan on `_commit_key`, 0.02 ms at 10⁵ rows (A3 spike). That is roughly 0.1–0.2 s per 5,000-row batch, an R8 budget and not a gate. | Placement Known; batch cost Inferred |
| N2 | D13 report as the `detail` of the platform entry | **non-blocking** | `platform_audit_log_detail_size_check`: `detail` ≤ 65,536 bytes. Store counts only, never per-account or per-row lists. `source` CHECK is `('onboarding','system')`: name the job's value. Then `export` (A3-2) and the new source value go into one CHECK change. | Known |
| N3 | D4 export consistency | **non-blocking** | Run the export in one `REPEATABLE READ READ ONLY` transaction, so the rows, the manifest and `head_hash` share one snapshot by mechanism rather than relying on fence completeness. Cost: it holds back xmin for the whole database for the length of the export, which delays vacuum for every tenant. | Inferred |
| N4 | D2 fence on every tenant transaction | **verify-by-spike** | ADR-021: *"The time isn't measured; more than 5% on creating a ticket sends D7 back."* S64 now builds the fence first, so the measurement that could reshape D7 moves into S64. A fail changes the design, so it is a `Design spike` and goes before the fence task. | Known (ADR); cost unmeasured |

## B1 fix (proposed, for the RFC rev 1 / D14 and D15)

```sql
-- nava_offboard may see only its own transaction's platform entries.
-- Enough for both commit checks; reveals no other operator activity.
GRANT SELECT (txid, subject_type, subject_key) ON platform_audit_log TO nava_offboard;
CREATE POLICY platform_audit_log_offboard_own_tx ON platform_audit_log
    FOR SELECT TO nava_offboard USING (txid = pg_current_xact_id());
CREATE POLICY platform_audit_log_offboard_insert ON platform_audit_log
    FOR INSERT TO nava_offboard WITH CHECK (subject_type = 'tenant');
-- both pinned in catalog.AllowList (C1), grants in db/grants.yaml
```

The D15 carve-out in `audit_commit_check()` goes on the failure path only:

```sql
    IF NOT FOUND THEN
        IF current_user = 'nava_offboard' THEN
            PERFORM 1 FROM platform_audit_log
             WHERE txid = v_txid AND subject_type = 'tenant' AND subject_key = v_tenant::text
             LIMIT 1;
            IF FOUND THEN RETURN NULL; END IF;
        END IF;
        RAISE EXCEPTION 'audit_missing: ...' -- unchanged
    END IF;
```

CI-8 gains a case: an `nava_offboard` delete whose platform entry names **another** tenant fails at COMMIT.

## U4 change to D9

For a table with a self-FK, a batch must contain only rows with no remaining children: depth descending (`org_unit_closure` gives depth, or a recursive CTE), 5,000 per batch. Alternatively, one statement per tenant for that table, if the Postgres Specialist accepts the size of the after-trigger queue (all rows' deferred commit-check events are held in memory until COMMIT; Inferred). CI-1 lists the self-FK tables and requires a depth source for each. The other FK actions also need the reverse order: there are 9 `ON DELETE CASCADE`/`SET NULL` FKs, for example `records.assignment_group_id` `SET NULL`. Children-first means they fire on zero rows. In the wrong order, the `SET NULL` would be an audited UPDATE of `records`. I leave the batch shape to the Postgres Specialist; this is the evidence.

<details><summary>U4 spike: code, raw output, how to rerun</summary>

**Hypothesis:** self-FK rows can be deleted in arbitrary batches of N. **Pass:** arbitrary batches succeed. **Result: FAIL.** Arbitrary batches fail; whole-tenant and leaves-first batches pass, for both NO ACTION and RESTRICT.

Setup: `docker run --rm postgres:16.10` (PostgreSQL 16.10, Debian 16.10-1.pgdg13+1, x86_64), 2 tenants × 10-row parent chains. This checks semantics only; nothing was timed.

```sql
CREATE TABLE t_na (tenant_id int, id int, parent_id int, PRIMARY KEY (tenant_id,id),
  FOREIGN KEY (tenant_id,parent_id) REFERENCES t_na(tenant_id,id));
CREATE TABLE t_re (tenant_id int, id int, parent_id int, PRIMARY KEY (tenant_id,id),
  FOREIGN KEY (tenant_id,parent_id) REFERENCES t_re(tenant_id,id) ON DELETE RESTRICT);
INSERT INTO t_na SELECT t, g, NULLIF(g-1,0) FROM generate_series(1,2) t, generate_series(1,10) g;
INSERT INTO t_re SELECT * FROM t_na;
-- A1/A2: BEGIN; DELETE FROM t_na|t_re WHERE tenant_id=1; ROLLBACK;
-- B1/B2: DELETE ... WHERE (tenant_id,id) IN (SELECT ... WHERE tenant_id=1 ORDER BY id LIMIT 5)
-- C1/C2: twice: WITH RECURSIVE d AS (roots dep 0 UNION ALL children dep+1)
--        DELETE ... WHERE tenant_id=1 AND id IN (SELECT id FROM d ORDER BY dep DESC LIMIT 5)
-- D:     SET CONSTRAINTS ALL DEFERRED; then B1
```

```
== A1 NO ACTION, one statement for the whole tenant      -> ok
== A2 RESTRICT, one statement for the whole tenant       -> ok
== B1 NO ACTION, batch parents first, limit 5
ERROR:  update or delete on table "t_na" violates foreign key constraint "t_na_tenant_id_parent_id_fkey" on table "t_na"
DETAIL:  Key (tenant_id, id)=(1, 5) is still referenced from table "t_na".
== B2 RESTRICT, batch parents first, limit 5
ERROR:  update or delete on table "t_re" violates foreign key constraint "t_re_tenant_id_parent_id_fkey" on table "t_re"
DETAIL:  Key (tenant_id, id)=(1, 5) is still referenced from table "t_re".
== C1 NO ACTION, leaves-first batches   left_t1 = 0
== C2 RESTRICT, leaves-first batches    left_t1 = 0
== D  SET CONSTRAINTS ALL DEFERRED + B1 -> same 23503 (FK is NOT DEFERRABLE)
== E  tenant 2 untouched: 1|10, 2|10
```
Rerun: start `postgres:16.10` and pipe the script into `psql -U postgres -X -q`.
</details>

## Spikes still needed

| Spike | Pass / fail | Where |
|---|---|---|
| **S-TA-1 fence overhead** (`Design spike`, needs a CPU slot) | create-ticket p95 with `tenant_fence` vs. without, same data and concurrency. Pass: ≤ 5% (ADR-021's own threshold). Fail: D7 goes back to the Solution Architect. | Before S64's database task |
| **S-TA-2 termination fixpoint** (functional, no slot) | Run against a tenant with a held run, a run on a 30-day timer, a continue-as-new-ing backfill and a coordinator with a child. Pass: 0 open runs in visibility after the job, and tenant B untouched. | Inside S64 task 5, as CI-12 |

## Q2: does D15 satisfy I4?

**Yes, as an amendment to ADR-004 decision 2, not a superseding ADR.** I4 says *"commit with audit in one transaction"* and doesn't name the log. ADR-004-A3 A3-9 already accepts `platform_audit_log` as the same-transaction audit for lifecycle writes on tenant-scoped rows: `tenants.state`, and `tenant_email_domain` inserts and deletes. D15 applies the same mechanism to one more writer. Three conditions:
1. B1 is fixed, otherwise the mechanism never commits.
2. The carve-out is keyed on the role **and** `subject_key = OLD.tenant_id`, as in the SQL above.
3. One residual is recorded as an `AR-` row next to R-A3-1. The platform log has no hash chain, and a D15 entry carries a row count per table, not subject ids. The delete is therefore audited but not tamper-evident: the owner role could alter the counts without trace.

VERDICT: REVISE. B1 is blocking. N1–N3 and the D9/D10/D13 corrections go into rev 1. N4 is a `Design spike` for the plan. U1, U2, U3 and U5 are confirmed sound.

<!-- Archived from TICK-38 comment 01a289ca-8421-7129-9122-e89af33874f9, 2026-12-18T15:34:40Z. -->

## Re-check, round 1: Postgres & Data Modeling (RFC-047 rev 1), blocking items only

| Item | Rev 1 | Resolved? |
|---|---|---|
| **B1** `audit_log` "last" breaks on `audit_log_actor_principal_fkey` / `audit_log_entity_definition_fkey` | D9 step 4 takes the order from `pg_constraint` and has no hard-coded position. It states that `audit_log` comes before `principals` and `entity_definitions`. CI-1 asserts the FK graph minus self-loops is a DAG. This matches the spike's order over the 46 tables. | **Yes** |
| **B2** arbitrary batches fail `23503` on the `org_units` self-FK | D9: self-FK tables are deleted leaves first, each batch limited to rows nothing else references (`NOT EXISTS` on the child index), bounded by tree depth. This is the shape that passed in the spike (10 statements for 1,111 units), and it needs no new grant. CI-1 lists self-FK tables; CI-5 uses a tree of 5,000+ units. | **Yes** |
| **B3** INSERT-only `platform_audit_log` vs the `SECURITY INVOKER` probe gives `42501` at COMMIT | D14 has the spiked policy, `FOR SELECT TO nava_offboard USING (txid = pg_current_xact_id())`, pinned in `AllowList()`. The grant is narrower than the one I spiked: column-level `SELECT (txid, subject_type, subject_key)`. It is enough, because both probes (`platform_audit_commit_check` and the D15 carve-out) reference only those columns. A probe is still index-backed by `platform_audit_log_commit_key`. | **Yes**, see note 1 |
| **B4** zero-row count fails open when a grant has no policy | D13 (i): in the final transaction, before counting, the job asserts the pinned `nava_offboard` SELECT and DELETE policies from `pg_policies`; if one is missing it stops and names the table, with no loop. CI-1 checks the same, and CI-5 counts with an independent role. Both the static and the runtime paths now fail closed. | **Yes** |

**Note 1 (no change needed):** with the column-level grant, the job's platform INSERTs must not use `RETURNING id` or `RETURNING *`. Those need SELECT on columns outside the grant and would fail `42501`. CI-8 covers this anyway, since every delete transaction writes such an entry.

VERDICT: APPROVE

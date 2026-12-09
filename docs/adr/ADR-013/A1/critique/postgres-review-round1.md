<!-- Archived from TICK-1448 comment 01a25bb9-6fb7-7ea7-9a17-a97da8b7d373 (2026-12-09T16:53:29Z) -->

**Postgres review of ADR-013-A1, open question 2: option A confirmed.** I have one required change to the write SQL (point 3) and a few notes for the migration. I checked this against `main` `ae9f429c9`.

**1. Option A (separate table) over B (column on `principals`): confirmed.**
- Today `nava_app` has `principals: { SELECT: [] }` and no write policy on it (`db/migrations/00003_identity_tables.sql:41-49`). Option B would give it the first `UPDATE` policy on a table that group sync owns. That also breaks the `principals` audit exemption, which says the table is "Mirror of the identity provider written by group sync".
- Option A follows the pattern of `org_unit_members`. Lookups cost nothing extra: the primary key `(tenant_id, principal_id)` serves the 4th `callerNames` subquery as one index probe, and it also backs the FK cascade. **No extra index.** It adds one row per person who sets a zone (about 100 B) and one B-tree.

**2. DDL I'll accept in the migration review**
```sql
CREATE TABLE principal_preferences (
    tenant_id    uuid        NOT NULL,
    principal_id uuid        NOT NULL,
    time_zone    text,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT principal_preferences_pkey PRIMARY KEY (tenant_id, principal_id),
    CONSTRAINT principal_preferences_principal_fkey FOREIGN KEY (tenant_id, principal_id)
        REFERENCES principals (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT principal_preferences_time_zone_check
        CHECK (time_zone ~ '^[A-Za-z][A-Za-z0-9_+./-]{0,63}$')
);
ALTER TABLE principal_preferences ENABLE ROW LEVEL SECURITY;
ALTER TABLE principal_preferences FORCE ROW LEVEL SECURITY;
-- canonical predicate, one command per policy, TO nava_app: SELECT (USING), INSERT (WITH CHECK), UPDATE (USING + WITH CHECK). No DELETE.
```
- `ON DELETE CASCADE` matches `group_members` and `org_unit_members`. When group sync deletes a principal, its row goes with it. The table is new and empty, so the inline FK and CHECK need no `NOT VALID` or validate step (the TICK-715 issue applies only to tables that already have rows).
- Grants (`db/grants.yaml`, `nava_app`): `principal_preferences: { SELECT: [], INSERT: [], UPDATE: [time_zone, updated_at] }`. No `DELETE`: clearing the zone sets `time_zone = NULL`, and the row stays. The table also needs an entry in `db/audited-tables.yaml` (whichever way the Security reviewer decides on auditing) and in the isolation registry (`internal/tenancy/isolation/registry.go`, seed data).
- The principal check is in the application, not in RLS, as you said. Keep the policies on the canonical tenant predicate. Do not add a check against `principals.kind` to `WITH CHECK`: the route already checks `kind = 'user'`, and a subquery in a policy breaks the one-predicate rule. The cross-tenant and same-tenant-other-principal tests carry the remaining risk.

**3. Upsert under forced RLS, and one gap in A1-3(c)**
- **Policy shape:** `INSERT ... ON CONFLICT DO UPDATE` as `nava_app` needs all three policies. The INSERT arm is checked against `INSERT WITH CHECK`. On a conflict, the existing row is checked against `UPDATE USING` and also the `SELECT USING` policy (if it fails, PostgreSQL raises an error rather than skipping the row). The new row is checked against `UPDATE WITH CHECK`. It also needs column `SELECT` for the conflict target and the `WHERE`. This is the same shape as `record_counters` (`20261101190000_records_pipeline.sql:153-159`), which has been in production since P3.
- **Gap:** one upsert of the form `... DO UPDATE ... WHERE time_zone IS NOT DISTINCT FROM $expected` does not enforce `If-Match` when there is no row. The INSERT arm never compares against `$expected`. If a client holds a non-null ETag and the row is gone (principal deleted by sync and re-created), its stale `PUT` would succeed. **Required fix: choose the statement in Go from the `If-Match` value.**
  - If-Match is the null-ETag: `INSERT ... VALUES ($t, $p, $new) ON CONFLICT (tenant_id, principal_id) DO UPDATE SET time_zone = EXCLUDED.time_zone, updated_at = now() WHERE principal_preferences.time_zone IS NULL RETURNING time_zone`
  - If-Match is a value: `UPDATE principal_preferences SET time_zone = $new, updated_at = now() WHERE tenant_id = $t AND principal_id = $p AND time_zone = $expected RETURNING time_zone`
  - In both cases, 0 rows means `412`. Re-read the current value for the response `ETag`.
- **Concurrency:** this holds under READ COMMITTED. Two first-time `PUT`s carrying the null-ETag: one inserts, and the other reaches the conflict arm. Its `WHERE time_zone IS NULL` then runs against the committed row and fails, so it gets `412`. Please add this race as an integration test (two transactions).
- On the Technical Architect's question: with this fix, "no row" and "null" are the same state for the ETag, and no version column is needed. A→B→A (an ABA sequence) lets a client holding the ETag for A overwrite the value. That is harmless for a single-value personal setting. The Technical Architect makes the final call.

**4. Note outside my question (no change needed to merge A1):** `tenants.time_zone` was created as the **numbering** zone (ADR-005, `20261113210400`), and E2 also made it the display default. A1-5 now classes numbering as business time, so an admin who changes the "display default" also moves the date boundaries in ticket numbers. Under A1 that is less likely to happen, because people set their own zone. If the two ever need to differ, splitting the column later is an expand/contract change: add `tenants.display_time_zone`, backfill it, switch the readers. I'd add that as a revisit trigger, not a change now.

No benchmark: the only new read is one primary-key probe. I'll do `EXPLAIN (ANALYZE, BUFFERS)` of the `callerNames` statement with the 4th subquery on seeded data during the migration review. It needs no CPU slot.

---
source: TICK-1260 comment 01a2404f-0d81-7445-9e01-3fc5fc673948
author: Technical Architect
round: 1 (critique of RFC-026 rev 0)
note: Critique and spike T1-T7 on postgres:16.10, copied verbatim from the issue thread. The SQL in the details block reruns the spike.
---

**VERDICT: REVISE.** Option (a) is the right shape and `audit_log` really is untouched. One blocking objection: the design breaks group sync. Four non-blocking fixes, all cheap. No more spikes are needed; the one I ran (below) settles the trigger questions.

Checked against `main` @ `28edf3f5` and a spike on `postgres:16.10`, the version pinned in `docs/pins.md`.

## Objections

**B1, blocking: the commit check on the two group-pointer tables makes every group-sync tombstone transaction fail at COMMIT.**
- **Known:** `nava_groupsync` holds DELETE on `tenant_admin_group` and `tenant_auditor_group` (`db/grants.yaml:489-490`, ADR-004-E5 D5). It runs `DELETE FROM tenant_admin_group / tenant_auditor_group` in its apply batch (`internal/groupsync/apply.go:432-433`).
- §4.4 attaches the check to those tables for INSERT, UPDATE and DELETE. `nava_groupsync` has no grant on `platform_audit_log`, so the SECURITY INVOKER probe fails. Spike T3: `ERROR: permission denied for table platform_audit_log` at COMMIT, and the whole sync transaction for that tenant rolls back.
- **Proposed fix:** attach the check on the pointer tables for **INSERT only**. Record the group-sync DELETE as mirror-exempt, for the same reason `groups` is already exempt: Keycloak is the source. Do not grant `nava_groupsync` the platform log; that would undo "only `nava_onboard` writes it".
- **Pass criterion for the revision:** the existing groupsync tombstone integration test still commits once Task B's migration is applied.

**N1, non-blocking: onboarding is five transactions, not one. §4.6 and PA-7 cannot pass as written.**
- **Known:** each step in `internal/onboard/store.go` runs its own `InTenantTx`: `Begin` (tenants and domains, :77), `Bind` (:138), `recordGroup` ×2 (:205), `Activate` (:315) and `ReleaseDomains` (:353). The commit check runs per transaction, so each one needs its own entry.
- Proposed table:

| Step | Entry |
|---|---|
| `Begin` | `create` |
| `Bind` | `update` |
| `recordGroup` admin | `update` |
| `recordGroup` auditor | `update` |
| `Activate` | `state_change` |
| `ReleaseDomains` | `update` |

- `ReleaseDomains` deletes domains, not the tenant, so it should not be logged as `delete`.
- PA-7 should read: "Provision writes one entry per step that changed a row."
- **Replay rule:** write the entry only when the guarded statement changed a row. Spike T6 shows an `ON CONFLICT DO NOTHING` replay does not fire the trigger. Today `recordGroup` throws away `RowsAffected` on the pointer INSERT (`_, err := tx.Exec(...)`, :224). If the writer runs unconditionally, a replay adds a stray entry. That does not cause an error, but it breaks "replay → no new entry".
- The same `recordGroup` path is used by the P5-23 reconcile for **active** tenants (`tenant_auditor_group_insert_active`, `internal/db/catalog/policy.go`). Name it in §4.6 so it is not missed.

**N2, non-blocking (PA-3 fails as written): the row-level guard never fires for the owner, and the owner can TRUNCATE.**
- **Known (spike T1, T1b):**
  - Under FORCE RLS the owner has no UPDATE or DELETE policy. Its UPDATE and DELETE match 0 rows, raise nothing, and the row trigger never runs.
  - `TRUNCATE` by the owner emptied the table (`after_truncate = 0`). Not granting TRUNCATE does nothing here, because an owner always has it.
- **Proposed fix:** replace the row trigger with `BEFORE UPDATE OR DELETE OR TRUNCATE ... FOR EACH STATEMENT`. Spike T7: it raises `42501` on all three for the owner.
- Rewrite PA-3: "a `nava_migrator` UPDATE, DELETE and TRUNCATE each raise `42501`."
- Only the owner, by design one-shot and granted to no one, can reach this. That is why it is non-blocking and not blocking.

**N3, non-blocking: Task B carries a fixture migration nobody has sized.**
- **Known (grep):** 72 test and compose-case files hold about 209 writes to the five lifecycle tables. Many are superuser autocommit seeds, such as `internal/db/dbtest/tenant_auditor_group_test.go:41` and `deploy/compose/test/cases/s14_auditor_reconcile.sh:50`.
- **Inferred:** once Task B attaches the triggers, each of these fails at COMMIT unless it writes a platform entry. The grep counts may include a few lines that are not fixtures.
- Task B needs a seeding helper, which the Technical Lead should size, or it will overrun.

**N4, non-blocking: CI-A3 must honour the per-table `events` in the new `platform:` section.**
- **Inferred** from the header of `20261103100000_audit_commit_check.sql`: CI-A3 derives the trigger shape from the grants and "fails on any other shape".
- Two tables do not fit that rule: `tenants` (INSERT plus `UPDATE OF state`, while `nava_app` holds UPDATE on `time_zone`) and the pointer tables after B1 (INSERT only, while `nava_groupsync` holds DELETE).
- The checker must read `events:` from the manifest, not derive them from the grants. This belongs in Task A.

**Nit:** the lint in §4.3(3) must allow `db/migrations`, `db/grants.yaml`, `db/audited-tables.yaml`, `db/global-tables.yaml` and `internal/db/catalog`, which all name the table. Scope it to Go packages.

## Confirmed sound

- **`UPDATE OF state` on `tenants`:** a `nava_app` `time_zone` update does not fire it (spike T4). `nava_app` cannot UPDATE `state` (`db/grants.yaml:64`). An `nava_onboard` state update does fire it (T5).
- **Probe visibility and DELETE handling:** the probe runs as SECURITY INVOKER under `nava_onboard`, which sees entries through its `TO nava_onboard` SELECT policy. DELETE must read `OLD`, as `audit_commit_check` already does (`20261103100000_audit_commit_check.sql`, `TG_OP = 'DELETE'` branch).
- **RLS as an independent layer (PA-2):** a role with no policy reads 0 rows. Spike T1 shows this even for the owner.
- **`AppendPlatform` ignoring `app.tenant_id`:** nothing in the design reads it. `InTenantTx` sets it for onboarding, and the operator POST runs without it. Both work.
- **Global-table listing:** `db/global-tables.yaml` is empty on `main` ("Empty in M1"). Listing this table there is the D-P10 security-review step that §7 already names.
- **Q3:** agree that `pending_invite` stays exempt. It holds an email, and re-invite only moves `expires_at`.
- **Q2 (for the Postgres specialist to confirm):** the commit-check probe `(txid, subject_type, subject_key)` is served by the `_commit_key` unique index, and reads are served by the subject index. That gives PK + 2 indexes, which I think is enough. I am leaving the decision to them.
- **Q1 / R-A3-1:** these are the Security reviewer's call. Note that N2's owner TRUNCATE belongs to the same class as R-A3-1, so the accepted-risk row should name it.

<details><summary>Spike: PG 16.10, raw output and how to rerun</summary>

Environment: `postgres:16.10` (Debian 16.10-1.pgdg13+1, x86_64), Docker on Windows 11. Roles: `migr` (owner), `onboard`, `gsync`, `app`. The tables reproduce the RFC's shapes. Run it with `docker run -d --rm --name s -e POSTGRES_PASSWORD=x postgres:16.10`, then `docker exec -i s psql -U postgres -q < spike.sql`. psql writes errors to stderr, so they appear after the section headers.

```
== T1 (PA-3): owner UPDATE/DELETE under FORCE RLS, row guard   -> no error; rows_still_there = 1
== T1b: owner TRUNCATE                                         -> after_truncate = 0
== T2: superuser UPDATE                                        -> ERROR: row guard fired
== T3: groupsync DELETE pointer, COMMIT                        -> ERROR: permission denied for table platform_audit_log
                                                                  CONTEXT: PL/pgSQL function pcheck() line 4 at PERFORM
== T4: nava_app time_zone UPDATE, no entry                     -> commits
== T5: onboard UPDATE state, no entry                          -> trigger fired (errored inside my check: it read NEW.tenant_id
                                                                  on tenants, whose key is id; that is a bug in the spike, but it shows the trigger fires)
== T6: ON CONFLICT DO NOTHING replay of pointer, no entry      -> commits (trigger not fired)
== T7: statement-level BEFORE UPDATE OR DELETE OR TRUNCATE      -> ERROR: stmt guard fired: UPDATE / DELETE / TRUNCATE
```

```sql
\set ON_ERROR_STOP 0
CREATE ROLE migr NOLOGIN; CREATE ROLE onboard NOLOGIN; CREATE ROLE gsync NOLOGIN; CREATE ROLE app NOLOGIN;
GRANT USAGE, CREATE ON SCHEMA public TO migr; GRANT USAGE ON SCHEMA public TO onboard, gsync, app;
SET ROLE migr;
CREATE TABLE platform_audit_log (id serial PRIMARY KEY, txid xid8 NOT NULL DEFAULT pg_current_xact_id(),
  subject_type text NOT NULL, subject_key text NOT NULL, action text NOT NULL);
ALTER TABLE platform_audit_log ENABLE ROW LEVEL SECURITY; ALTER TABLE platform_audit_log FORCE ROW LEVEL SECURITY;
CREATE POLICY p_sel ON platform_audit_log FOR SELECT TO onboard USING (true);
CREATE POLICY p_ins ON platform_audit_log FOR INSERT TO onboard WITH CHECK (true);
GRANT SELECT, INSERT ON platform_audit_log TO onboard; GRANT USAGE ON SEQUENCE platform_audit_log_id_seq TO onboard;
CREATE FUNCTION guard_row() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'row guard fired' USING ERRCODE='42501'; END$$;
CREATE TRIGGER g_row BEFORE UPDATE OR DELETE ON platform_audit_log FOR EACH ROW EXECUTE FUNCTION guard_row();
CREATE FUNCTION pcheck() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE k text; BEGIN
  IF TG_OP='DELETE' THEN k := OLD.tenant_id::text; ELSE k := NEW.tenant_id::text; END IF;
  PERFORM 1 FROM platform_audit_log WHERE txid = pg_current_xact_id() AND subject_type = TG_ARGV[0] AND subject_key = k;
  IF NOT FOUND THEN RAISE EXCEPTION 'audit_missing % %', TG_TABLE_NAME, k USING ERRCODE='23514'; END IF;
  RETURN NULL; END$$;
CREATE TABLE tenant_admin_group (tenant_id int PRIMARY KEY, group_id int);
GRANT SELECT, INSERT, DELETE ON tenant_admin_group TO onboard, gsync;
CREATE CONSTRAINT TRIGGER tag_cc AFTER INSERT OR UPDATE OR DELETE ON tenant_admin_group DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION pcheck('tenant');
CREATE TABLE tenants (id int PRIMARY KEY, state text, time_zone text);
GRANT SELECT, UPDATE (time_zone) ON tenants TO app; GRANT SELECT, INSERT, UPDATE (state) ON tenants TO onboard;
CREATE CONSTRAINT TRIGGER t_cc AFTER INSERT OR UPDATE OF state ON tenants DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION pcheck('tenant');
RESET ROLE;
INSERT INTO platform_audit_log (subject_type, subject_key, action) VALUES ('tenant','1','create');
ALTER TABLE tenants DISABLE TRIGGER t_cc; ALTER TABLE tenant_admin_group DISABLE TRIGGER tag_cc;
INSERT INTO tenants VALUES (1,'active','UTC'); INSERT INTO tenant_admin_group VALUES (1,10);
ALTER TABLE tenants ENABLE TRIGGER t_cc; ALTER TABLE tenant_admin_group ENABLE TRIGGER tag_cc;
\echo '== T1'
SET ROLE migr; UPDATE platform_audit_log SET action='update'; DELETE FROM platform_audit_log; RESET ROLE;
SELECT count(*) AS rows_still_there FROM platform_audit_log;
\echo '== T1b'
BEGIN; SET ROLE migr; TRUNCATE platform_audit_log; RESET ROLE; SELECT count(*) AS after_truncate FROM platform_audit_log; ROLLBACK;
\echo '== T2'
UPDATE platform_audit_log SET action='update';
\echo '== T3'
BEGIN; SET ROLE gsync; DELETE FROM tenant_admin_group WHERE tenant_id=1; COMMIT; RESET ROLE;
\echo '== T4'
BEGIN; SET ROLE app; UPDATE tenants SET time_zone='Asia/Kolkata' WHERE id=1; COMMIT; RESET ROLE;
\echo '== T5'
BEGIN; SET ROLE onboard; UPDATE tenants SET state='suspended' WHERE id=1; COMMIT; RESET ROLE;
\echo '== T6'
BEGIN; SET ROLE onboard; INSERT INTO tenant_admin_group VALUES (1,10) ON CONFLICT DO NOTHING; COMMIT; RESET ROLE;
\echo '== T7'
SET ROLE migr;
CREATE FUNCTION guard_stmt() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'stmt guard fired: %', TG_OP USING ERRCODE='42501'; END$$;
CREATE TRIGGER g_stmt BEFORE UPDATE OR DELETE OR TRUNCATE ON platform_audit_log FOR EACH STATEMENT EXECUTE FUNCTION guard_stmt();
UPDATE platform_audit_log SET action='update'; DELETE FROM platform_audit_log; TRUNCATE platform_audit_log;
```
</details>

**What revision 1 needs:**
- B1: INSERT-only check on the pointer tables, with the group-sync DELETE recorded as mirror-exempt.
- N1: the per-step entry table and the rows-changed rule.
- N2: the statement-level guard and the new PA-3.
- N3: the fixture helper in Task B's scope.
- N4: `events:` honoured by CI-A3, in Task A.

Task A, which unblocks TICK-814, is affected only by N2 and N4.
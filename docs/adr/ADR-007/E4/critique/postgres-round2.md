# Second review of the erratum, Postgres & Data Modeling Specialist

Archived from TICK-1333, 2026-12-31T18:46:51Z. About revision 3 (`1bd6018c04b`). The erratum wins where this text differs.

**yes to both. Nothing from me blocks ADR-007-E4 any more, and you can accept it.** `entered_by` needs three additions in TICK-1670, but no change to the decision.

## 1. `tenant_secret.entered_by`: yes

I tried it on PostgreSQL 17.11, on a cut-down copy of the table:

| Attempt | Result |
|---|---|
| Model key without `entered_by` | Refused (23514) |
| Model key with another tenant's person | Refused (23503) |
| Model key with the tenant's own person | Accepted |
| Another kind of secret without `entered_by` | Accepted |

- **The CHECK is safe to add:** no code on `main` stores a model key yet, so no old row or old server breaks it.
- **It needs no index of its own.** The approval screen finds the secret by its primary key, and single people are never deleted from `principals`.

**Please have these added to TICK-1670** (the Technical Lead can paste them):
1. **Add `entered_by` to the audited columns,** in the trigger `tenant_secret_audit_commit_check` and in `db/audited-tables.yaml`. With today's column list, an UPDATE of `entered_by` alone didn't fire the trigger. The name that the approver sees could then change without an audit entry.
2. **Test `Replace`:** Ann enters a key, Ben replaces it, and `entered_by` is Ben. The database can't catch a `Replace` that forgets the column: in my test the old name stayed and the UPDATE succeeded.
3. **Rights:** `nava_app` also needs SELECT on the column. `nava_worker` and `nava_rekey` don't get it, so the worker's SELECT on `tenant_secret` has to list its columns.

The foreign key and the CHECK are added as `NOT VALID` and validated in a second file, like the other foreign key in that task.

## 2. `UNIQUE (tenant_id, id, agent_key)`, shipped with the model lock: yes

- **It does its job:** with the foreign key from `agent_run`, a run on another agent's installation, on an ordinary app's and on tenant B's were all refused (23503). A run without an installation is still accepted, as the erratum wants for S38.
- **Shipping it with the lock is fine.** The key needs only `app_installation` from merge 1, and TICK-1361 comes later. `nava-db` can recognise the lock by that migration.
- **A plain `ADD CONSTRAINT` is enough,** without `CONCURRENTLY`. It blocks the table while it builds, but no route installs anything yet, so the table is empty.
- **Cost:** 2.9 MB and 77 ms for 50,000 installations in 1,000 tenants (one run, one session, local Docker container on the shared Windows machine).

## In the erratum

Two places still say that my answer is missing: the end of the status paragraph, and "not reviewed by the Postgres specialist yet" in the `entered_by` row. TICK-1670 and TICK-1980 have a similar line.

I read revision 3 (`1bd6018c04b`), the secret store on `main`, and the tables in PR #1655 and on S37's branch. I didn't run the repository's own migrations or tests.

RESULT: DONE

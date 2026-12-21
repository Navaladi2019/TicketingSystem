# S33 acceptance kit: tenant onboarding leaves a platform-only audit record

Story TICK-1268 · kit task TICK-1271 (PLAN-005-A3 T-A3-5) · ADR-004-A3 A3-6, A3-11, A3-14, A3-15 · verified 2026-12-05 on a fresh stack, branch `TICK-1271/platform-audit-acceptance-kit` (story branch `TICK-1268/platform-audit-onboarding` at `da5c0bb5` plus this kit).

**Result: PASS.** All four criteria pass. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

As the platform operator, you can see a permanent record of every tenant you onboard: one entry for each onboarding step that changed something (created, sign-in linked, admins group, auditors group, switched live). Sending the same onboarding again adds nothing. Tenants never see these records: not through the database role the API uses, and not in their own audit log or export.

There is no operator read API yet (ADR-004-A3 Task C, backlog). The kit reads the table in the database as `nava_onboard`, the only role allowed to read it.

## Try it (about 10 minutes, most of it image builds)

From the repository root, on the story branch, with Docker and Go:

```sh
make dev-ca                                            # once per checkout: Temporal's dev certificates
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh                   # build, empty volumes, every service healthy
sh scripts/acceptance/platform-audit.sh | tee platform-audit.txt
```

You should see `AC1: PASS` to `AC4: PASS` and a closing `platform-audit: PASS`. The exit status is 0 only then. If another stack holds the default ports, set `COMPOSE_PROJECT_NAME`, `NAVA_CORE_PORT` and `KEYCLOAK_PORT` in the same shell first (`compose.yaml`, header).

The kit needs a stack where Kit P was never onboarded. A second run on the same stack stops at the precondition with `Kit P already has 5 platform_audit_log rows` (the transcript ends with one). Start a fresh stack to run it again.

`platform-audit.sh` runs `TestPlatformAudit` (`tools/acceptance/kittenants/platformaudit_test.go`). It reuses the embedding kits' fixture (`embedding-tenants.sh`). In order, it:

1. Onboards **Kit P** (`kit-p.test`, Idempotency-Key `kit-platform-audit-p`) as `operator@nava.test` (realm `nava-operators`) through `nava-onboard`, the real onboarding path. The tenant id is derived from the operator and the key, so it is `4213b9f0-86c0-569b-b686-cc5285d99a18` on every fresh stack (it was `f7ff993e-7260-5923-a55e-e93ead9662c8` before the operators moved to their own realm, S67).
2. Prints Kit P's `platform_audit_log` rows, read as `nava_onboard` in a read-only transaction in the stack's Postgres container.
3. Replays the onboarding with the same key and body, then runs `nava-onboard reconcile-auditors <Kit P>` twice, and counts the rows again.
4. Runs `SELECT count(*) FROM platform_audit_log` as `nava_app` and as `nava_audit_reader`.
5. Creates the stand-in IdP realm `kit-idp-p` and `auditor@kit-p.test`, links that user to Kit P's IdP, and puts them in `/t/<Kit P>/auditors`. Runs one group sync, signs the auditor in through `nava-web` (PKCE, `organization:t-<id>`, `kc_idp_hint=idp-<id>`), then calls `GET /api/v1/audit/entries` (every page) and `GET /api/v1/audit/entries:export`.
6. Deletes the Keycloak group `/t/<Kit P>/admins` and runs `nava-groupsync --once` until Kit P's `tenant_admin_group` row is gone. Then counts the rows again.

## Acceptance criteria

| # | Criterion | Result | Evidence (`fresh-stack-run.txt`) |
|---|---|---|---|
| AC1 | Onboarding Kit P writes exactly the A3-15 entries: `create`, `update` (bind), `update` per group pointer added, `state_change` (activate), all with subject `tenant` and key = Kit P's tenant id | ✅ | Section "AC1": 5 rows in this order: `create` (domain `kit-p.test`, state `provisioning`), `update` (issuer, org id, IdP alias), `update` (`admin_group_id`), `update` (`auditor_group_id`), `state_change` (`active`). Every row has subject `tenant/f7ff993e-…`, actor and source `onboarding`. No `detail` holds an email address. |
| AC2 | Replaying onboarding, and the auditor reconcile on an already-linked tenant, writes no new entry | ✅ | Section "AC2": the replay answers `200`. Rows 5 → 5 after the replay. Both reconciles report `created=0 unchanged=1 failed=0`, and the rows stay at 5. |
| AC3 | As `nava_app` the table cannot be read (`42501`); Kit P's tenant auditor read and export contain no platform entry | ✅ | Section "AC3": `nava_app` and `nava_audit_reader` each get `ERROR: 42501: permission denied for table platform_audit_log`. The auditor's `/me` is `200` for Kit P. The read returns 4 entries (3 `entity_definition/create`, 1 `acl_policy/publish`). The export returns 5 (the same 4 plus its own `audit_export/export`). Every id is one of Kit P's `audit_log` rows, none is a `platform_audit_log` id, and none has subject type `tenant` or `embedding_client_registry`. |
| AC4 | A group-sync deletion of an admin group pointer succeeds and writes no platform entry | ✅ | Section "AC4": `tenant_admin_group` for Kit P goes from 1 row to 0 after one `--once` cycle, and the admins group is tombstoned in `groups`. `platform_audit_log` stays at 5 rows. |

## How each check can fail

The kit compares values; it does not only print them. AC1 fails on any other action list, order, subject, actor or source, or on an `@` in a `detail`. AC2 fails unless the replay is `200` and the row count is unchanged after the replay and after both reconciles. AC3 fails if either role's `SELECT` succeeds or fails with another code. It also fails if the auditor's read is empty (so a broken read cannot pass), or if any read or export entry is not one of Kit P's own `audit_log` rows. AC4 fails if the pointer is still there after 5 sync cycles, or if the row count changes. A broken setup step (onboarding not `201`, sign-in, group sync) stops the walk with the step named.

## Not included

- **An operator read API.** M1 has none (ADR-004-A3 Task C, backlog). The kit reads the table through the Postgres container as `nava_onboard`.
- **The P5-23 reconcile on a tenant with no auditors pointer.** On a fresh stack every onboarded tenant already has one, so this kit shows only the "already linked, writes nothing" case the criterion names. The case that creates a pointer, with its one entry, is covered by `TestTick1270PA7OnboardingWritesOneEntryPerChangingStep` (`internal/db/dbtest`).
- **`ReleaseDomains`, suspend and offboard.** They are not S33 criteria. `ReleaseDomains` is covered by the same PA-7 test.
- **The other tenant-facing roles** (`nava_worker`, `nava_erasure`, `nava_groupsync`) and the write statements. PA-1 covers them in CI. The kit shows `nava_app`, the criterion's role, and `nava_audit_reader`, the role behind the auditor's read.

## Known limits

- **One run per stack.** AC1 counts every row for Kit P, and AC4 deletes Kit P's admins group. A re-run needs a fresh stack.
- **After AC4, Kit P has no admins group.** That is the point of the check, not a defect. Group sync logs it as an admin group deletion.
- **The group-sync deletion is not audited anywhere in the platform log.** This is by design (A3-11 `mirror_exempt`, accepted risk R-A3-6): Keycloak admin events and the `groups` tombstone are the record.

## TICK-1465 (P15-05): categories API, switch and S59 kit. QA review

PR #1282 into `TICK-1460/s59-category-fields-api`, head `58f539b1a` + QA commit. Reviewed against the task's text and ADR-015 (D11, D12, API test scenarios). Scope: kit, CI and test coverage. Isolation is the Security & Multi-Tenancy Reviewer's.

**VERDICT: CHANGES** (tests only; the code paths walked on the stack behave as specified).

## Evidence

| What | Result |
|---|---|
| `s59.sh` on a fresh stack (`fresh-stack.sh`, images `58f539b1ac8b`) | PASS, 59 checks, twice in a row (`docs/acceptance/S59/fresh-stack-run.txt`) |
| Bruno folder `S59` (`tools/api-test.sh S59`) | 25 requests, 50/50 tests |
| CI run 48847734552 on `58f539b1a` | red: `lint` (gochecknoglobals) and `integration-solo` (`TestCategoriesPublishKeepsClearsAndRefuses`); both test defects, fixed in the QA commit |

## Fixed by QA (test and kit code)

| # | Severity | Where | What |
|---|---|---|---|
| Q1 | Bug | `internal/server/entitytypes_categories_api_integration_test.go:21` | Global fixture without `//nolint:gochecknoglobals`: `make lint` red. |
| Q2 | Bug | same file, `TestCategoriesPublishKeepsClearsAndRefuses` | After "network" is published, every refusal was built from the old categories and enum, so removing "network" (`schema_breaking_change`) answered first: the secret case failed, and the `null`, D3, D2 and `$ref` cases passed for the wrong reason. Now each starts from the stored definition with one defect. |
| Q3 | Bug | `scripts/acceptance/s59.sh`, Bruno S59.11/12 | Expected numbers `CIN-…`; the default format is `CIN0000001`. |
| Q4 | Bug | `s59.sh` setup | `admin@tenant-b.test` is not in the realm: the kit died at setup. Now seeded with S18's `kit.mjs admin-b` plus one group sync; the Bruno folder's description says so. |
| Q5 | Breaks under a shell without `NAVA_IMAGE_TAG` | `s59.sh` AC5 restart | `docker compose up nava-core` would recreate on `nava/*:dev` (a rebuild of another build). The kit now pins the tag of the running `nava-core`. |
| Q6 | Missing test | `s59.sh` AC4 | Audit log and export half of acceptance step 4 was missing. Added as `auditor@tenant-a` with a positive control as the admin. |
| Q7 | Missing test | `s59.sh` AC3, AC5 | "filter misses it while Software" had no control that the filter finds it while Hardware; step 5 only compared published definitions. Added: the filter finds it first; tenant B and tenant A refuse the same ticket under their own required fields; B reads A's ticket: 404. |

## Open (owner: Senior Software Engineer)

| # | Severity | What is missing | Test that closes it |
|---|---|---|---|
| O1 | Missing test | Step 8: two overlapping saves setting the same unique value, one a category change, end in one save and one 412, no deadlock/503, no set-aside value lost. | Pipeline integration test next to `TestConcurrentCategoryChanges`, with an `x-nava-unique` shared field. |
| O2 | Missing test | Records `POST`/`PATCH`/list/read, history, audit log and export through HTTP: one happy path and one refusal each (task table row 4). The kit covers them on the stack; the integration suite must too (house testing rule 2). | `internal/server` integration tests with `WithCategoriesEnabled(true)`. |
| O3 | Missing test | Locked category (`x-nava-immutable` on the selector): every case in the task's row. | Same. |
| O4 | Missing test | Isolation: two tenants, same `schema`, different categories, **both load orders** (D10 cache key) through HTTP. The kit covers one order. | Same. |
| O5 | Missing test | Entity-type rows not covered: replay writes once; root `$ref`, duplicate key, excess depth, over quota, layout missing a required category field; audit entry covers categories; `PUT …/access` mask on a category field 200 and GET-then-PUT stores no computed mask; `capabilities` with a hidden selector; "byte-identical without categories" (today only the absence of the two members is checked). | `entitytypes_categories_api_integration_test.go`. |

## Notes

- CI's `stack` job runs the smoke tier on PRs; no CI job runs Bruno `S59`. The kit and the folder are verified only by this fresh-stack run.
- Handbook pages listed in the PR are the Technical Lead's (TICK-1466).

## Round 2 (`23dca854b`, `d741ddea5`)

- O1–O5 are written. Mutation check: draft PR #1286 put `FOR NO KEY UPDATE` back in `ReadDormant`; `ci` run 48866697071 fails `TestCategoryChangeAndPlainSaveInTheOtherLockOrder` with `lock unique value: ERROR: deadlock detected (SQLSTATE 40P01), want ErrVersionConflict` (and `TestOnlyACategoryChangeSendsDormantData`). The lock-order test catches the lock coming back.
- `ci` run 48866463497 on `d741ddea5`, two test defects, fixed by QA:
  - **Bug:** `TestCategoriesReplayMoreRefusalsAuditAndUnchangedBody` used the case name (`k-root $ref`) as `Idempotency-Key`; the space makes it invalid, so all four cases were 400 `validation_failed` and tested nothing.
  - **Spec drift (test):** `TestLockedCategorySelector` wanted the `field_immutable` pointer at `/category`; records errors point into the body, `/data/category`, as every other `x-nava-immutable` refusal does.
- `stack` (Docker Hub token 500) and the mutant's `isolation` and `TestAlertRules` (Docker Hub 504) were registry faults, not tests.

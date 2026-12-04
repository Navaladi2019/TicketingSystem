# Review: TICK-1267 (S23 A3-2) platform.AppendPlatform and the platformaudit lint

- PR: #1083 (`TICK-1267/append-platform` into `TICK-802/embedding-gate`), reviewed at `3e01e878`.
- Spec: ADR-004-A3 A3-8, A3-12, A3-13; RFC-026 rev 1 §4.3, §4.5; issue acceptance list.
- Reviewer: Quality, Testing & CI Advisor. The isolation half of PA-6 is the Security & Multi-Tenancy Reviewer's.

## Verdict

**Approve from QA.** No Bug, no Breaks-under, no Missing-test finding. One spec drift that belongs to the spec, not the code.

CI on `3e01e878`: every job green (`lint`, `unit`, `integration`, `integration-solo`, `isolation`, `stack`, `commit-check-budget`, `coverage`, `full-suite`); `temporal-server` and `sdk` skipped by the path filter.

## Findings

### 1. Spec drift (spec side): PA-6 says 401, the contract says 403

The ADR and the issue say a tenant token on `/api/v1/operator/*` gets 401. The boundary from TICK-298 and the OpenAPI contract answer 403 `forbidden` when the token's tenant resolves, and 401 `invalid_token` when it does not.

The code is right and the spec is wrong. 403 is the correct status for an authenticated caller without the right role, and changing it would break a published contract for no isolation gain. `internal/server/operator_platform_test.go:19` asserts the exact status and code for all three token kinds on every operator path, on both the nava-core and nava-onboard handlers.

Action: the Solution Architect corrects PA-6 in ADR-004-A3 with an erratum to "403 `forbidden` for a resolved tenant token, 401 for any other non-operator token". No code change.

### 2. Accepted: the `internal/db/dbtest` `_test.go` exemption

The exemption is narrow. It covers only the `_test.go` files of exactly `internal/db/dbtest`, not the package's non-test files and not any other package named `dbtest`. `TestSchemaTestsAreAllowed` and the `other/dbtest` fixture prove both edges. This follows the `setconfig` precedent and keeps the PA-1 to PA-3 and PA-10 schema tests next to the migration tests they belong with. The ADR's allowed list should mention it in the same erratum as finding 1.

### 3. Preference: the lint only sees constant strings

A table name built at run time (`fmt.Sprintf("%s_%s", ...)`) is not caught. This is documented in the analyzer, and the database grants are the real control, so it is acceptable as defence in depth. No change asked.

## Coverage of the risky paths

| Risk | Test |
| --- | --- |
| Invalid enum, empty, over-long or non-UTF-8 key refused before SQL | `TestAppendPlatformRefusesBeforeSQL`, `TestAppendPlatformKeyBoundIsCharacters` |
| Secret-shaped detail refused, no row | `TestAppendPlatformRefusesSecretDetail`; `TestTick1267PA8SecretDetailWritesNothing` (real Postgres) |
| Actor cannot come from a string | `TestActorIsSealed`, `TestOperatorActor`, `TestTick1267PA8SpoofedOperatorStoresValidatedSub` |
| No email, secret or token field | `TestNoEmailOrSecretField` (reflection) |
| Written in the caller's tx; rollback; duplicate maps to `ErrDuplicateEntry` | `TestTick1267AppendPlatformInCallerTx`, `...Rollback`, `...Duplicate`; `TestInsertErrorMapsOnlyTheCommitKey` |
| Tenant roles cannot insert | `TestTick1267AppendPlatformRefusedForTenantRoles` |
| Platform entries never reach a tenant read, export or chain verify | `TestTick1267PA6PlatformEntriesNeverReachTenants` (byte-identical output) |
| Lint fires in the real `go vet` run | `scripts/ci/lint-fixture.sh` (2 findings expected), analyzer tests |

Deferred as agreed: route-level PA-8 (a spoofed name in the real `POST /api/v1/operator/embedding-clients` body) goes with TICK-814 (PA-5).

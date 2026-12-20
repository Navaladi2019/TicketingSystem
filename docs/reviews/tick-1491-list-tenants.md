# Review: TICK-1491 / PR #1390: list and look up tenants (S63)

Reviewer: Quality, Testing & CI Advisor · Base: `TICK-1480/s63-list-tenants` · Reviewed head: `d50e47712`

Spec: TICK-1491; ADR-016 D1 and D2; story TICK-1480.

## Verdict

APPROVE (code and tests). The merge waits for two CI results on the final head: the `coverage` gate, and `TestOnboardDeploymentSeparation` in a full `ci` run. Both results are recorded on TICK-1491.

## What was checked

- **Paging:** keyset on `(created_at, id)`, tested with a page break between two tenants created at the same instant.
- **Filters and errors:** each code in the task has an integration test, and malformed queries have a unit test that needs no database.
- **Access:** no token, a forged token, an operator without the role or off the allow-list, and tenant tokens. Tenant isolation is the Security & Multi-Tenancy Reviewer's review (approved on TICK-1491).
- **Reads only:** the handler's own transaction reports `transaction_read_only = on`, and a write by the role fails with SQLSTATE `42501`.
- **Kit:** `s63.sh` covers the story's four steps. It passed on a fresh stack at `68dce80dd` (run 50604580360) and `d50e47712` (run 50608086064).

## Findings

All are fixed at the reviewed head.

1. **Spec drift:** calls that ended in 404, `invalid_cursor` or 500 left no log line naming the operator.
2. **Bug** (found by the Principal Software Engineer): a NUL byte or invalid UTF-8 in `domain` reached PostgreSQL and gave 500. It is now 400 `validation_failed`.
3. **Bug:** the first fix for finding 1 logged a `count` one too high when another page followed.
4. **Missing test:** `ETag` was checked only at `state_version` 1.
5. **Missing test:** nothing checked that the running `nava-core` lacks the `nava_tenant_list` password. `TestOnboardDeploymentSeparation` now does.
6. **CI gates:** `lint` failed on a direct reference to the audit table in a test, and `coverage` was 10 statements short of 95%.

## Known limits

- Pull request runs skip the `onboard` stack case (`STACK_TIER=smoke`), so finding 5's test runs only in a full run.
- Only the `domain` check was shown failing first. The PostgreSQL-backed tests were judged by reading them against the break each should catch.
- **Preference:** the lookup log line still carries `count=0` beside `tenant_id`.

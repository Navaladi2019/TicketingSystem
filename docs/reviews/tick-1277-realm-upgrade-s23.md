# Review: TICK-1277 / PR #1089: realm upgrade step for the S23 Keycloak roles and registration policies

Reviewer: Quality, Testing & CI Advisor · Base: `TICK-802/embedding-gate` · Head reviewed: `d453c825`

Spec: task TICK-1277 (scope items 1 to 5 and the PR #1088 review carry-over); ADR-007 and ADR-007-A1.

## Verdict

APPROVE. No Bug or Breaks-under finding remains open. `ci` is green on `d453c825`, including `stack`, which runs the new Keycloak-backed tests. `acceptance-s23` (`make acceptance-s23`, new workflow) is green on the earlier heads and runs again on this one.

## What was checked

- `tools/realm-upgrade/realm-upgrade.mjs` reads the delta from the shipped `realm-nava.json`, so there is no second copy. It adds the onboarding service account's `realm-management` roles, and it creates or aligns `ClientRegistrationPolicy` components matched by name and subType. It removes nothing. It fails with exit 1 when `KEYCLOAK_ADMIN_PASSWORD` is missing. There is no default password.
- Idempotency: config is compared by value, ignoring both key order and array order. Keycloak stores component config as a multivalued map and returns the values of a key in no fixed order. A second run, and a run on a fresh S23 realm, print `no changes`. Both cases are tested.
- Tests (`internal/identitystack/realm_upgrade_test.go`, `identitystack` tag, CI `stack` job): the pre-S23 fixture is imported as a throwaway realm, the step runs, and the test checks that the roles and policies equal the shipped file and that a second run changes nothing. A separate test runs the step on a fresh S23 realm. The import rewrites the realm files' fixed-id prefix, because Keycloak ids are global and realm `nava` already holds them, while a client's flow-binding override references the direct-grant flow by id.
- Kit: `docs/acceptance/S23/tools/run-kit.sh` runs the shipped step, and `realm-delta.mjs` is deleted. The kit upgrades a pre-S23 stack in place, runs the step, then registers a host app. That covers the "201 after the step" criterion end to end.
- Runbook: `docs/operator/onboarding.md` says when to run the step.
- CI: new workflow `.github/workflows/acceptance-s23.yml`, a single step running `make acceptance-s23`, with the same shape as `acceptance-s21`.

## Findings (all resolved on this PR)

1. **Bug** (fixed, `ac5bde8c`, `eefffdc0`): the test's realm import returned 409 because of the global fixed ids (users, organizations, the direct-grant flow).
2. **Bug** (fixed, `39ec3475`): the step compared multivalued policy config in array order. Every run sent a PUT and logged a false change. The step was not idempotent.
3. **Bug** (fixed, `d453c825`): `realm-nava.json` set `consent-required-for-all-mappers` on both `Allowed Protocol Mapper Types` policies. Keycloak 26.8.1 has no such property for that provider and drops it, so an exact comparison could never converge. No behaviour changes, because Keycloak never stored the key. Consent stays enforced by the separate `Consent Required` policy.
4. **Missing test** (accepted): "500 without the step" on a live stack is not asserted separately. It rests on the service account lacking the roles, which the test checks on the pre-S23 realm.
5. **Preference** (open, optional): a realm file without the service-account user or the `realm-management` client fails with a TypeError rather than a clear message.

## Handbook

For TICK-820: the `adr-007` and `adr-007-a1` pages and the operator onboarding page should mention the upgrade step and the realm-file change.

## How to run

- Unit and lint: `task test`, `task lint`.
- Keycloak-backed tests: the GitHub `ci` workflow, job `stack` (identity cases).
- S23 kit: the GitHub `acceptance-s23` workflow, or `make acceptance-s23` on a laptop with Docker.

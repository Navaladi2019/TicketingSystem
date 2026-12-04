---
type: review-standard
subsystem: identity (internal/identity, internal/identitystack, deploy/compose/keycloak, scripts/ci/identity-attacks.sh)
owner: Technical Lead
source: TICK-852 QA review (PR #1062), TICK-820
date: 2026-12-05
---

# Review standard: identity and Keycloak

These rules bind every review of a change to the identity port, its Keycloak adapter, the Keycloak integration suite or the realm file. They add to `review-standard-core.md` and the `change-review` skill; they do not replace either.

## Rule 1: a change to identity, the Keycloak stack or its test script needs `ci:full`

`TestCI5` and `TestE14` (ADR-007-A1 CI-E14a to d, CI-E15: Keycloak's `organization:<alias>` answers and the E14 invariant that no issued token names an organization the user is not in) run only in the CI-5 stream of `scripts/ci/identity-attacks.sh`. That stream needs the stack's Keycloak and runs only on a **full** CI run: a pull request labelled `ci:full`, the daily run on `main`, or a manual run (`.github/workflows/ci.yml`, `CI_FULL`). A task PR into a story branch is a fast run and skips it.

The same full run is the only place the Keycloak adapter's security properties are checked against a real Keycloak (`TestEnsureHostClientNeverAdoptsAnUnmarkedKeycloakClient`, `TestOnboardingAccountRegistersOnlyTheHostShape`, the `TestCI5` catalogue). So any pull request that touches one of these must carry the **`ci:full`** label before review is complete:

- `internal/identity/` (the port, the Keycloak adapter, `contracttest/`)
- `internal/identitystack/` (the stack tests)
- `deploy/compose/keycloak/` (the realm and every other import file, the image build)
- `scripts/ci/identity-attacks.sh` (its `-run` filter decides whether `TestCI5` and `TestE14` run at all)

These paths are also in the `security` list of `docs/delivery/review-paths.yaml`, which already says identity and Keycloak changes should carry `ci:full`; if the two lists ever differ, the longer one applies.

The reviewer checks the label is there and that the `stack` job's CI-5 stream passed on the PR, and names the run in the verdict. Without it the verdict is `VERDICT: CHANGES` ("add `ci:full`"), whatever the code looks like. The Quality, Testing & CI Advisor's CI confirmation for such a PR must include that job.

## Rule 2: a realm change ships its upgrade path

Keycloak imports `realm-nava.json` only into a realm that does not exist yet. A PR that changes the realm file must say how an existing stack gets the change (an idempotent upgrade step, or why none is needed). S23 found this the hard way (TICK-1277).

## Rule 3: tenant only from the signed claim

A change in this area never lets a header, a body, a scope parameter or a client id choose the tenant (ADR-001 I2). `Principal.ClientID` is set only by the resolver from the verified `azp`, and the client gate may only refuse. Mention the Security & Multi-Tenancy Reviewer on every such change.

Handbook: `docs/handbook/src/system/keycloak.md`.

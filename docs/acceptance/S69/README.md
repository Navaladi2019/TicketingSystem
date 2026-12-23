# S69 acceptance kit: outside users are limited to their own tickets

Story TICK-1504 · design [ADR-017](../../adr/ADR-017-outside-users.md) D1, D8, D9, D16, D17 · plan [PLAN-017](../../delivery/plan-adr-017.md).

**Result: PASS**, 23 December 2026, on a fresh stack in GitHub Actions ([run 51315333729](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51315333729), workflow `acceptance-s69`, PR #1426 at `9ddcafcfb`). All three criteria and the tenant check pass. Transcripts: [`fresh-stack-run.txt`](fresh-stack-run.txt), ending in `s69: PASS`, and [`s69-tests-run.txt`](s69-tests-run.txt), the 32 unit tests by name.

*Outside user* = a customer, partner or guest. *Staff* = everyone who signs in today.

## What you can now do

Nothing new on screen. The server now knows what an outside user is, and that one may only ever see the tickets they raised, whatever a tenant's access rules say. No outside user can exist or sign in until story S70, and staff see no change.

## Try it

From the repository root, on the story branch, with Docker, Go, Node.js and Python 3 (on Windows, Git Bash). **Use a stack you throw away:** the kit writes outside users as the database superuser, because no part of the product can.

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh     # deletes the stack's data and starts it empty
sh scripts/acceptance/s69.sh             # ends with "s69: PASS"
```

On a stack that already has the seed data, `sh scripts/acceptance/s69.sh c3` runs only criterion 3 and the tenant check. `sh scripts/acceptance/s69-tests.sh` runs the criterion 1 unit tests and needs no stack.

## Acceptance criteria

### 1. The outside-user tests pass in GitHub Actions

The full `ci` run [51277376541](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51277376541) on `ad24938b0` is green. Everything merged into the story branch after it, up to `9baae019e`, is under `docs/`.

- **Database tests** are named in that run's `integration` and `integration-solo` logs, or in its `isolation-report` artifact.
- **Unit tests** are reported there per package only, so `s69-tests.sh` runs them again by name.

| Test | Database tests (run 51277376541) | Unit tests by name (`s69-tests.sh`) |
|---|---|---|
| CI-X2, kinds never mix | `TestPrincipalOfCarriesKindAndNoExternalGroups`, `TestTICK1512Shape`, `TestTICK1512NobodyCreatesAnExternalPrincipal` | `TestUnknownKindPlansNothing`, `TestResolveRefusals`, `TestResolveCarriesTheKind` |
| CI-X3, own tickets only | `TestExternalCallerSeesOnlyItsOwnRecords`, `TestExternalListUsesTheRequesterIndex`, `TestPolicyRefKeepsTheFloor`, `TestExplainAppliesTheOwnTicketsFloor`, `TestExternalCallerStaysInItsTenant`. Isolation report, section I5: "own-tickets floor", 308 documents, 492,800 checks agree; the mutants `floor_removed` and `floor_after_all_rows` are both caught | `TestFloorHoldsForEveryPolicy`, `TestFloorMutantsAreCaught`, `TestFloorRendersOneBranch`, `TestFloorOnEveryOp`, `TestStaffSQLGolden` and four more |
| CI-X4, operations and fields | `TestExternalUnmarkedWritesWriteNothing`, `TestExternalUnlistedFieldsAreHiddenAndRefused`, `TestExternalUnlistedTypeAnswersAsUnknown`, `TestExternalListSeesOnlyOwnTicketsAndRefusesHiddenFields`, `TestExternalHistoryHidesALinkToAHiddenType` | `TestExternalMarkedOperationsAreExactlyE16`, `TestExternalCallerIsRefusedEveryUnmarkedOperation`, `TestExternalGateRefusesEveryOtherKind` and the seven field tests in `internal/authz` |
| CI-X13, publishing | `TestPublishRefusesAnExposedWritableUniqueFieldEvenWhileAccessIsOff`, `TestPublishRefusesAListedTypeWithNoRequesterColumn`, `TestPublishIgnoresAnotherTenantsExternalAccessSettings`, `TestCreateRefusesAListedTypeWithAWritableUniqueField`, `TestCreateRefusesAListedTypeWithNoRequesterColumn` | `TestUniqueAndWritableIsRefused`, `TestAppliesWhileAccessIsOff`, `TestListedTypeNeedsARequesterColumn` and one more |
| CI-X15, client id | none: no database part in S69 | `TestVerifyMatrix`, `TestPortalClientIDPairings`, `TestOnlyPortalsessionAssignsThePortalClientID`, `TestFirstPartyClientsRefusesThePortalClientID`, `TestValidateRegistrationRefusesThePortalClientID`, `TestRunRefusesThePortalClientIDAsFirstParty` |
| CI-X5 again, group sync | `TestTICK1510OldBuildReadsStaffOnly`, `TestTICK1510GroupSyncNeverTouchesOutsideUsers`, `TestTICK1510GroupSyncNeverMakesStaffExternal`, `TestTICK1510TenantWall`, `TestTICK1510GatePinsThePolicies`, now on the S69 schema | none |

### 2. Staff notice nothing

`s69.sh` runs the four kits on the fresh stack, in this order: S3 (its script and its Bruno folder), S9 (Bruno folder and database checks), then the S30 kit, which ends with the whole S10 folder.

| Kit | Result |
|---|---|
| S3 | Script passes; Bruno 21 of 21 requests, 62 of 62 tests |
| S9 | Bruno 24 of 24 requests, 78 of 78 tests; all database checks pass |
| S30 | Bruno 47 of 47 requests, 145 of 145 tests; its last check (D6) passes |
| S10 | Bruno 79 of 79 requests, 257 of 257 tests |

The S3 script's own seed step stopped working when S33 made tenant rows need an audit entry. It now uses the shared `seed.sh`, and it expects tenant A's admin to have the admin's own groups, which that seed creates, instead of none. Its other checks are unchanged.

The first run ([51292349726](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51292349726)) failed on one S30 request, S30.9: it expected four default access rules and the stack has six. The two extra ones, `default_requester_reopen` and `default_requester_cancel`, have been on `main` since TICK-1405 (10 December), not from S69. S30.9 now expects the six by name.

### 3. No request can act as an outside user

| Tried on the stack | Result, as required |
|---|---|
| A valid tenant token whose person is turned into an outside user | `401 tenant_unresolved`: an outside user has no Keycloak id, so nobody is found |
| The same, with the database rule that forbids the Keycloak id removed for the test | `401 tenant_unresolved`, logged reason `principal kind may not sign in`; also on the ticket list and on creating a ticket, which writes nothing |
| A token Keycloak signed for a client named `nava-portal` | `401 invalid_token`, logged reason `azp`. The same client under another name gets as far as `403 client_not_enabled` |
| Starting `nava-core` with `nava-portal` as one of our own clients | It does not start |
| Headers, query and cookies that claim to be an outside user | Alice's answer does not change by a byte; the cookies alone get 401 |
| Every database role inserts an outside user, or turns staff into one | All 14 roles refused. Control: `nava_groupsync`, and only it, can insert staff |

## Isolation check

- Bob (tenant B) opens, changes and reads the history of Alice's new ticket (tenant A): each gets the same bytes as a ticket that does not exist, and the ticket is unchanged.
- With an outside user in each tenant, the API's database role sees only its own tenant's. Tenant B cannot see or change tenant A's outside-access settings.

## Not included

- Outside users signing in, the portal and the screens: S70 and later. So the own-tickets limit itself cannot be shown on a stack yet; criterion 1's tests are its proof.
- The rest of CI-X2, CI-X13 and CI-X15 (identities, settings screens, session cookies), which need S70's tables and service.

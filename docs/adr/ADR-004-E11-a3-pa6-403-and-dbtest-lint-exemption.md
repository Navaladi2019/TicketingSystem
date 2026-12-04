---
type: adr-erratum
id: ADR-004-E11
title: "Erratum E11 to ADR-004-A3: PA-6 is 403 for a tenant token that resolves; the A3-8 lint allows the _test.go files of internal/db/dbtest"
status: ACCEPTED
accepted: 2026-12-04 (Solution Architect verdict, TICK-1273 thread 01a241ae-0144-79fc-b2f2-635a377c8cbf)
date: 2026-12-04
issue: TICK-1273
rfc: none (erratum raised from the TICK-1267 review of PR #1083; decision by the Technical Lead, TICK-1267 comment 01a24187-70ef-7756-9d6e-11138e0330c7; QA concurrence, comment 01a24186-e338-7780-90e2-b50fff383e0a; the options are recorded below)
supersedes: "the PA-6 sentence 'A tenant token on /api/v1/operator/* gets 401.' and the A3-8 allowed-package sentence in [[ADR-004-A3-platform-audit-sink]]"
amends: "[[ADR-004-A3-platform-audit-sink]] A3-8 and acceptance test PA-6; the matching sentence in docs/adr/ADR-004-A3-explained.html (table row 3) by reference"
source: "TICK-1267 (S23 A3-2), PR #1083: the Principal Software Engineer's two open calls (comment 01a2417d-4c0d-7293-a0c9-d55fce2ede4a)"
deciders: Solution Architect (author, verdict); Technical Lead (decision on both calls); Quality, Testing & CI Advisor (concurred); Technical Architect (critique); CTO (tie-break if contested)
---

# ADR-004 erratum E11: two corrections to A3 (PA-6 status code, A3-8 allowed set)

> **Status: ACCEPTED (rev 2), 2026-12-04**, by the Solution Architect on TICK-1273 after the Technical Architect's critique (comments `01a2418f-d124` and `01a24190-874c`): E11-1 and E11-2 confirmed sound, no blocking finding. Rev 1 named `internal/audit/platform/platformtest` exactly instead of all subpackages (Technical Lead, TICK-1267 comment `01a24189-1c4e`). Rev 2 takes the critique's finding #3, option (b): the residual now states that a direct reference to an exported constant also escapes the lint. Nothing was contested, so no CTO tie-break was needed. No human sign-off is required under the current policy.
>
> **Numbering.** ADR-004-E10 is the highest ADR-004 erratum on `main`, so this is E11. It corrects amendment A3, so the slug carries `a3`, as ADR-001-E3 does for Annex A.3.
>
> **Invariants source.** The project description defines no invariants. As in ADR-004, A3 and E1–E10, this erratum is checked against [[ADR-001-platform-blueprint]] §1 I1–I9. Against any separate list of eight, these checks are incomplete.

## Decision

**The words change; the code does not.** PR #1083 (TICK-1267) already behaves as written below. ADR-004-A3's text is not edited; this file sits beside it, and where the two differ, this file wins.

### E11-1 · PA-6, the status code

PA-6's last sentence

> A tenant token on `/api/v1/operator/*` gets 401.

reads from now on

> No token other than a valid operator token is ever served on `/api/v1/operator/*`; every such request is refused before any handler runs. A tenant token whose tenant **resolves** gets **403 `forbidden`**: the caller is authenticated but lacks the `nava-operator` role. A tenant token whose tenant does **not** resolve, and any token that does not validate, gets **401 `invalid_token`**. Both holds on `nava-core` and on `nava-onboard` (`OperatorOnly`), on every operator path, including one that does not exist.

The first sentence of PA-6 (no platform entry in a tenant auditor's read or export; tenant chain verification byte-identical) is unchanged.

### E11-2 · A3-8, the allowed set

The A3-8 sentence

> A lint fails if a Go package other than `internal/audit/platform`, `cmd/nava-onboard` or `internal/db/catalog` (or their tests) names `platform_audit_log`.

reads from now on

> A lint (`tools/navalint/platformaudit`) fails if Go code names `platform_audit_log`, except in:
> - `internal/audit/platform`, with its tests;
> - `internal/audit/platform/platformtest` (the fixture helper), with its tests. **No other subpackage** of `internal/audit/platform` is allowed: packages are matched by full import path, so adding one needs a further erratum;
> - `cmd/nava-onboard`, with its tests;
> - `internal/db/catalog`, with its tests;
> - **the `_test.go` files of `internal/db/dbtest` only**: T-A3-1's schema tests (PA-1 to PA-3, PA-10), which must name the table to prove its grants, guards and policies. The package's non-test files are not exempt, and no other package named `dbtest` is.
>
> The lint reads only Go string **constants** (constant expressions are folded, so `"platform_" + "audit_log"` is caught). A table name built at run time is not caught, and neither is a direct reference to a constant exported by an allowed package (for example `catalog.PlatformAuditTable` passed to `fmt.Sprintf` or assigned to a variable) unless the reference is part of a constant expression: the analyzer inspects literals and constant `+` expressions, not selector expressions. Comments, migrations and YAML manifests are not linted. **The lint is defence in depth; the database grants and RLS (A3-6, A3-7) are the control.**

The rest of A3-8 (only `cmd/nava-onboard` holds a `nava_onboard` pool behind `ResolveOperator`; `internal/audit/read` and `export` query `audit_log` only) is unchanged.

## Context

- **PA-6.** A3 wrote "401" for any tenant token. The operator boundary built in TICK-298, and the OpenAPI contract (`api/paths/operator.yaml`: "a tenant token is refused with 403" on every operator operation, with a `403` response), distinguish an authenticated caller without the role (403) from a caller who is not authenticated (401). That is the standard HTTP split (RFC 9110 §15.5.2 and §15.5.4). Changing the boundary to 401 would break the published contract for one acceptance sentence, and would make a valid-but-wrong-audience token indistinguishable from a forged one in the logs and metrics. The A3 author did not intend a contract change; the sentence was imprecise.
- **A3-8.** T-A3-1 (TICK-1266) put the migration's schema tests in `internal/db/dbtest`, beside every other RLS and grant test. They must name the table. The alternative is moving them into `internal/db/catalog`, splitting the schema tests across two packages for a lint rule. The `setconfig` analyzer already exempts exactly this file set (`_test.go` of `internal/db/dbtest`, not its non-test files, not another `dbtest`) for the same reason. A3-8 also did not say whether subpackages of `internal/audit/platform` are inside the allowed set. PR #1083's first cut allowed every subpackage (prefix match). Rev 1 narrows that to `platformtest` alone, on the Technical Lead's review (TICK-1267 comment `01a24189-1c4e`): a blanket prefix would let a future reader in a new subpackage name the table with no decision, which is what A3-8 exists to stop. `internal/audit/platformx` and `internal/audit/platform/other` are both reported.
- Decision: Technical Lead on TICK-1267 (keep 403; keep the `dbtest` exemption; name the platform subpackage exactly). QA and the Security & Multi-Tenancy Reviewer concurred. No dissent.

## Consequences

- No migration, grant, policy or route change. PR #1083 keeps 403 and the `dbtest` exemption. Its `Allowed` function changes from a prefix match to the exact `platformtest` path, with a test that `internal/audit/platform/other` is reported: that is the Technical Lead's should-fix on PR #1083, not a new task.
- PA-6 is pinned by `TestTick1267PA6TenantTokenNeverReachesOperatorRoutes` (`internal/server/operator_platform_test.go`): for both handlers, every operator path including the TICK-814 registry route and a non-existent `/api/v1/operator/platform-audit`, three token kinds, the exact status and error code, and the onboarder never runs.
- E11-2 is pinned by the analyzer's own tests in `tools/navalint/platformaudit` (`TestSchemaTestsAreAllowed` and the `other/dbtest` fixture prove both edges of the exemption) and by the lint-fixture gate (`internal/platform/lintfixture/platformaudit.go`, `scripts/ci/lint-fixture.sh`), which proves the analyzer fires in the real `go vet` run.
- **Handbook:** `docs/handbook/src/adr/adr-004-a3.md` should mention E11 (403 for a resolved tenant token; the dbtest exemption). That is the Technical Lead's handbook task; a page `adr-004-e11.md` follows the E10 precedent.

## Invariants (ADR-001 I1–I9)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Unchanged. A tenant token is still never served on an operator route (403 or 401, both refusals before any handler). Tenants still have no grant on, and no RLS policy for, `platform_audit_log` (A3-6). |
| I3 / D28 | Unchanged. The exemption is a lint scope; it grants nothing. Test code in `internal/db/dbtest` reaches the table only through roles the manifest gives it. |
| I2, I4–I9 | Not touched. |

## Rejected options

| Option | Why rejected |
|---|---|
| Change the boundary to answer 401 for every non-operator token, as A3 literally said | Breaks the published OpenAPI contract and TICK-298's boundary for one sentence. Loses the 401/403 distinction operators use to tell a wrong-audience token from a forged one. No security gain: both are refusals before any handler. |
| Keep PA-6 as "refused, status unspecified" | Weaker than what the code proves. The test pins the exact status and code; the ADR should state what is pinned. |
| Move the schema tests into `internal/db/catalog` instead of exempting `dbtest` | Splits the RLS and grant tests across two packages for a lint rule, and puts test-only seeding in the package that defines the production pins. The `setconfig` precedent already accepts this exact exemption. |
| Allow every subpackage of `internal/audit/platform` (rev 0 of this erratum, and PR #1083's first cut) | A later reader in a new subpackage could name the table without review. A3-8 lists packages so that adding one is a decision. |
| Exempt all of `internal/db/dbtest` (non-test files too) | Its non-test files are shared helpers that other packages import; naming the table there would give every test package an indirect path to it. Only the schema tests need it. |
| Make the lint resolve run-time strings | Not decidable statically. The grants and RLS are the control; the lint only keeps code honest. |

## Accepted residual

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| RS-E11-1 | The lint does not see a table name assembled at run time (for example from a format string or a config value), nor a direct reference to an exported constant of an allowed package such as `catalog.PlatformAuditTable` (Technical Architect spike, TICK-1273 comment `01a2418f-d124`). Code outside the allowed set could name the table that way without a lint failure. | Security & Multi-Tenancy Reviewer | A second service is given a `nava_onboard` credential, or a tenant-facing role is proposed for any privilege on `platform_audit_log`. Until then the grants (PA-1, PA-2, PA-9) refuse every tenant-facing role whatever the code says. The cheap hardening is the 7-line `SelectorExpr` case in the critique (option a). |

## Competitive Gate (ADR-008)

**Result:** N/A. This erratum corrects the wording of an internal acceptance test and a code lint's scope. It changes no behaviour, no tenant-visible capability and no product axis a customer compares.

## Response to the critique (rev 2)

| # | Technical Architect finding | Response |
|---|---|---|
| 1 | E11-1 confirmed sound | No change. |
| 2 | E11-2 exemption and exact allowed set confirmed sound | No change. |
| 3 | Non-blocking: the lint also misses a direct reference to an exported constant (`catalog.PlatformAuditTable`), so the residual was understated | **Taken, option (b):** E11-2 and RS-E11-1 now say so, and `AR-TICK-1273-01` matches. Option (a), the analyzer fix, is not taken in this erratum: PR #1083 merged before the verdict, an erratum records what is built, and the grants and RLS stay the control, so the gap is Info. Option (a) is named as the fix in RS-E11-1's revisit line. The same shape in `setconfig` is already covered by `AR-005`. |

## Recorded dissent

None. The Technical Lead decided all three points on TICK-1267; QA and the Security reviewer concurred.

## Evidence

- PR #1083 (`TICK-1267/append-platform`), CI green on `3e01e878` (QA review, TICK-1267 comment `01a24186`): `lint`, `unit`, `integration`, `isolation`, `stack` and `full-suite` passed.
- `internal/server/operator_platform_test.go`, `TestTick1267PA6TenantTokenNeverReachesOperatorRoutes` (E11-1).
- `tools/navalint/platformaudit/platformaudit.go` (`Allowed`, `SchemaTestPkg`) and its tests, `TestSchemaTestsAreAllowed`, fixture `testdata/src/other/dbtest` (E11-2). The exact-path fix on PR #1083 adds a test that `internal/audit/platform/other` is reported.
- `tools/navalint/setconfig/setconfig.go`, `PolicyTestPkg`: the precedent for the `dbtest` `_test.go` exemption.
- `api/paths/operator.yaml`: every operator operation declares `403` for a tenant token.

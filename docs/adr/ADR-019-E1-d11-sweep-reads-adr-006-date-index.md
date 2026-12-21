---
type: adr-erratum
id: ADR-019-E1
title: "Erratum E1 to ADR-019: D11's date sweep is a second reader of ADR-006's side tables, so ADR-019 amends ADR-006 D7, for one function (pageSQL)"
status: ACCEPTED
date: 2026-12-19
issue: TICK-1615
rfc: none (records what D11 already says; source: TICK-1613 review NB-2, PR #1366 / TICK-1577)
supersedes: none
amends: "[[ADR-019-tenant-ontology]] front matter `amends:` and 'Parent records' (adds ADR-006 D7); [[ADR-006-filterable-tenant-fields]] D7 (one named exception, `pageSQL` in `internal/datesweep/sweep.go`). No decision changes."
---

# ADR-019 erratum E1: the date sweep reads ADR-006's date index

> **Status: ACCEPTED, rev 1** (2026-12-19). The Technical Architect's critique (TICK-1615, comment 01a28b4d) raised nothing blocking; their E1-2 text is taken as written, so nothing is contested and no CTO tie-break is needed. Number E1 is confirmed: `main` has no ADR-019 erratum, and the open ADR-019 PRs are amendments A1–A3.
>
> **Rev 1 changelog (Technical Architect).**
> - **E1-2:** the exception is pinned to the function `pageSQL` and its shape (`rfv_ts` and `px_ts_1` only, select list exactly `(date, record_id)`), not to the whole file. Per-file allow-listing would let any `rfv_*` or `px_*` literal in `sweep.go` pass.
> - **Consequences:** the D7 tests pin `pageSQL`, and a unit test pins the select list. Both land on PR #1366 before it merges.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9: I1 (tenants apart) is touched and holds; nothing else is touched.

## In plain words

- **ADR-006 D7** says the side tables (`rfv_*`, and the promoted columns `px_*` after ADR-006-A3) are read only inside the one list statement that carries the caller's row ACL. A static test (`internal/fieldindex/d7_test.go`) enforces it with per-file allow-lists.
- **ADR-019 D11** says the hourly date sweep finds due records with "ADR-006's date index: `rfv_ts`, or `px_ts_1` if the field was promoted". That is a read outside the list statement, so it is an exception to D7. D11's text made it, but ADR-019's `amends:` header did not list ADR-006 D7, and ADR-006 carried no "Amended by" line.
- **PR #1366** (TICK-1577, P19-04) adds the reader and puts its file on both allow-lists. The Technical Architect (TICK-1613, NB-2) and the Security & Multi-Tenancy Reviewer accepted it on D11's wording.
- **This erratum only writes that down,** so that the next function or file wanting to read a side table cannot cite PR #1366 as precedent. It must bring its own ADR.

## Decision

| # | Decision |
|---|---|
| **E1-1** | **ADR-019 amends ADR-006 D7, for exactly one reader:** `pageSQL` in `internal/datesweep/sweep.go`, the sweep's page query (scope: E1-2). It is a **platform read** (the `nava_worker` pool, no caller ACL, because no user is asking), names `tenant_id = $1` beside RLS, reads `rfv_ts` by `field_id` or `records.px_ts_1` by entity type according to the index's `storage`, and **only `(date, record_id)` leaves the query**. No value reaches a payload, export, log or facet; records found are then handled by the D11 start path. |
| **E1-2** | **The exception is one function, not a file, package or kind of job:** `pageSQL` in `internal/datesweep/sweep.go`. It may name `rfv_ts` and `records.px_ts_1` and no other side table or slot, and it selects exactly `(date, record_id)`. The D7 tests enforce this at function level, the same way they pin ADR-010-A5's readers. Changing the predicates or the paging is not an amendment. Each of these needs its own ADR amendment and allow-list entry: another function or file reading `rfv_*`/`px_*`, another table or column, or a wider select list. |
| **E1-3** | **Records updated:** ADR-019's `amends:` and "Parent records" now list ADR-006 D7; ADR-006 D7 carries "Amended by ADR-019 D11 (erratum E1)". Both `.html` companions say the same. |

## Why this holds

- **Tenants apart (I1):** the query runs inside one tenant's sweep, with the tenant from the worker guard's context, an explicit `tenant_id` predicate and RLS forced. The Security reviewer found no cross-tenant path.
- **Why D7 existed:** to stop a side table becoming a second way to see a value past the caller's ACL and masks. The sweep has no caller and returns no value, only which records are due, which the start path then treats as any system-started workflow.

## Competitive Gate (ADR-008)

**Result:** N/A. This erratum records an exception that ADR-019 D11 already made, and narrows how a static test enforces it. It changes no behaviour, no tenant-visible capability and no product axis a customer compares. ADR-019's own gate result stands.

## Consequences

- No design change. Enforcement is pinned to `pageSQL`: PR #1366 (still open) replaces its per-file entries for `sweep.go` in `allowedFiles` and `pxAllowed` (`internal/fieldindex/d7_test.go`) with a function-level check (`pageSQL`, literals `rfv_ts` and `px_ts_1` only), and adds `TestPageSQLSelectsOnlyDateAndRecordID` in `internal/datesweep`. PR #1366 must not merge with the per-file entries.
- **Revisit trigger:** a wider select list in `pageSQL`, another table or column, or another function or file reading `rfv_*`/`px_*` needs a new amendment.

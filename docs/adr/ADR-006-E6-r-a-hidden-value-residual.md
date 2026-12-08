---
type: adr-erratum
id: ADR-006-E6
title: "Erratum E6 to ADR-006 (amends R-a as rewritten by A3): the hidden-value page on side tables is an accepted residual, promotion is its remedy, and the narrower D7 candidate from TICK-1108 is not built"
status: ACCEPTED
date: 2026-12-06
issue: TICK-1296
rfc: "RFC-028 rev 1 (TICK-1296); Technical Architect critique round 1 (no blocking findings) and Security & Multi-Tenancy critique round 1 (APPROVE, S-1, S-2). Archived in docs/adr/ADR-006/E6/"
supersedes: none
amends: "[[ADR-006-A3-promoted-filter-slots]] R-a row and A3-8; [[ADR-006-A1-d13-fanout-bands-350ms]] A1-6 (record only)"
source: "TICK-1108 spike, PR #1125 (docs/data/tick-1108-adaptive-shape.md, raw tables and plans.md.gz); TICK-1039 arms (docs/adr/ADR-006/spikes/a3-promoted-slots/tick1039-arms.md); T9 / TICK-1214 (docs/adr/ADR-006/spikes/a3-promoted-slots/t9/raw.md)"
deciders: Solution Architect (author; verdict ACCEPTED 2026-12-06); Technical Architect (critique); Security & Multi-Tenancy Reviewer (critique); CTO (tie-break only if contested); Technical Lead (requester)
---

# ADR-006 erratum E6: the hidden-value residual

> **Status: ACCEPTED** (rev 1, 2026-12-06), the Solution Architect's verdict on TICK-1296 after the comprehension Goldfish on this text. RFC-028 rev 0 was critiqued on TICK-1296 by the Technical Architect (no blocking findings; text fixes taken) and by Security (APPROVE; S-1 and S-2 taken). Nothing was contested, so no CTO tie-break is needed.
>
> **What this erratum is.** It records evidence and a "no". Nothing is built: no code, no migration, no plan. Number E6 is assumed: E5 is the highest ADR-006 erratum on `main`, and RFC-027 (TICK-1294) has reserved A4.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9.

## In plain words

- **The problem.** An agent filters a list on a custom-field value that sits almost entirely on tickets the agent can't see. On side tables the database reads every ticket that holds the value and throws each invisible one away. TICK-1108 measured about **3.5 µs per such ticket**: under 150 ms up to about 15,000 tickets, about 250 ms at 26,000, about 2 s at 200,000.
- **The fix we already have.** A3's promoted slots put the field on `records`, in an index ordered by value and then by assignment group. The database jumps straight to the agent's own groups and never touches the invisible tickets. Measured at 27–107 ms p95 (1–2 ms inside the database). The catch: an operator must promote the field, so a tenant sees the slow list first.
- **What we are not building.** A cleverer query shape for side tables (TICK-1108's candidate). Its one big win came from a wrong planner estimate, it needs a statistic nobody has measured, and promotion is 5–10× faster.
- **Codes used below:** *side rows (S)*: the value's rows in a side table `rfv_*`. *Slot*: an A3 promoted column `px_<s>`. *R-e, R-h*: A3's residuals for range/`in` filters on slots and for the region ACL branch. *Slow-list log*: A1-4's per-tenant `records list slow` line.

## Decisions

| # | Decision |
|---|---|
| **E6-1** | **R-a gains a hidden-value clause (accepted residual).** Text below. Performance only, no cross-tenant effect. |
| **E6-2** | **Its remedy is A3 promotion, for equality filters (measured).** The slot group index `(tenant_id, entity_definition_id, px_<s>, assignment_group_id, px_list_at, id)` makes the group a seek key right after the value, so the page reads only the caller's *visible* matches. TICK-1039: 27.2 / 30.5 ms p95 for "none visible" with 3- and 25-group agents (D7: 124.8 / 2,223.2 ms). T9 on the shipped partial index, reference host: 48.6–107.0 ms p95, 1.1–2.4 ms server time, plan sorts 0 rows. TICK-1108's statement that a promoted column "is no fallback for this class" is **corrected**: it assumed an index without the group key. |
| **E6-3** | **A1-6 option (a) is not built.** A3-8 closed it on TICK-1039 (2 of 11). TICK-1108 confirms it independently: 8 of 21 cells within 150 ms p95 at 8 clients, against 9 for today's SQL. |
| **E6-4** | **The narrower D7 candidate is not adopted.** (Side page when S ≤ about 30k, separate count choice, S from a `(field_id, value)` statistic.) (1) Under the rule fixed before the run, on the true S, the TICK-1022 cell takes 1,537 ms; its 244 ms came from a 2× under-estimate, and the 30k threshold was chosen after the run. (2) The statistic is unmeasured; the planner's S is 2–15× off on shared `rfv_*`. (3) Above the threshold it still walks. (4) Promotion is measured at 5–10× its speed on the same cell. (5) It replaces D7's single `EXISTS` with two page shapes, three count shapes and a selector. |
| **E6-5** | **Revisit triggers for E6-4** (new RFC, not an erratum): (a) the slow-list log shows the hidden-value signature for one tenant and type — `storage=side`, `row_acl=true`, `op` containing `eq`, `count` < 51, `duration_ms` > 350 — and promotion cannot fix it (array or `bool` field, slots of that type full, or a range/`in` filter outside R-e); (b) RFC-027's request-time probe is accepted and built (it gives an exact S up to K with no statistic). The log carries no field id (A1-4 by design); the operator learns the field from the tenant. |
| **E6-6** | **Condition on any reopened selector (Security S-2).** S comes from an exact count inside the tenant under RLS, never from `pg_stats` or extended statistics, which are computed across tenants on the shared `rfv_*` tables. Any selector RFC gets a security review before acceptance. |
| **E6-7** | **Kept separate from RFC-027 / TICK-1294.** That is a band (i) count plan that changes between stacks; this is the page cost under an ACL. TICK-1108's points 1 and 3 are supporting evidence there only. |

**Not changed:** D7's single `EXISTS`, RLS, CI-2, the row-ACL compiler, the 1,001 cap, A2 / E2, A3-7's band lines, R-e, R-h.

## R-a, as amended by E6 (replaces A3's R-a row)

| Risk | Text | Owner | Trigger → action |
|---|---|---|---|
| R-a | On side tables, band (iii) misses 150 ms (209–422 ms at 6% visible, and more with broader ACLs). **Hidden value (E6):** a filter value whose side rows mostly lie outside the caller's row ACL costs about 3.5 µs per side row on the page, in every side-table shape measured (TICK-1108, 4 vCPU host): under 150 ms p95 up to about 15k side rows, about 250 ms at 26k, about 2 s at 200k (all buffers cached; a floor, since a non-resident heap pays a read per probe). No side-table shape bounds it; A1-6 (a) and the narrower D7 candidate are not built. The remedy is promotion, per (tenant, type, field). Promotion removes the hidden part: on the slot, the page reads only the caller's visible matches of the value (TICK-1039, T9: 27–107 ms p95). Broad visible matches across many groups stay in R-e (T9 U2); ranges and `in` on a slot are R-e; the region branch is R-h; unpromotable fields keep the side-table cost. Performance only, no cross-tenant effect | Technical Lead | A1-4 alert plus the slow-list log → operator promotion (A3-3); no new shape is built. Revisit E6-4 on E6-5 |

## Security

- **Cross-tenant:** none (Security, confirmed in code at `f76facac`). Every side and slot key starts with `tenant_id`; RLS is forced; `field_id` belongs to one tenant by FK. Tenant B affects only shared load.
- **Inside the tenant (S-1, Low):** page latency is an aggregate timing oracle on the row ACL — an approximate count of hidden records holding a value of a field the caller may read; never a row, id or value. Masked fields fail first (`400 masked_field`, CI-8 row 2). Today's D7 already has it; promotion removes it for equality with a group ACL. **AR-TICK-1022-01** is extended in this change and rated Info (count) / Low (page).

## Rejected

| Option | Why not |
|---|---|
| Build A1-6 (a) as written | 8 of 21 cells; estimate 2–15× off (TICK-1108); 2 of 11 (TICK-1039) |
| Build the narrower D7 candidate | E6-4 |
| Side page only when S ≤ 15k | Fixes the anti-correlated `pk=50` cells but still needs a correct S, leaves the 26k TICK-1022 cell untouched; promotion already covers the anti-correlated class (63–77 ms) |
| Fold into RFC-027 | Different question and instrument (E6-7) |
| Log the field id in the slow-list line | Changes A1-4; not needed for E6; not proposed |

## Recorded dissent

Promotion needs an operator and a measured slow list, so the first tenant to hit the 1.3 s page sees it in production. Accepted as the residual: the candidate's prevention rests on an unmeasured statistic and a post-hoc threshold, so it is not established either. No reviewer contested this.

## Follow-ups

- **CTO:** `docs/cto/risks.md` R-006 still says "run the A1-6 spike as TICK-1108 … pre-decided fallback is (b)". Update to: mitigated by A3 promotion for equality / group ACL; residual per R-a (E6); TICK-1108 done.
- **Technical Lead (handbook):** the R-a row on `adr-006-a3` and the D13 benchmark page gain the hidden-value clause; a page for E6.
- No Plan and no Design spike: nothing is built.

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moves backwards). Nothing is built, so no product behaviour changes. X3 (speed): E6 records where the side-table list is slow (a hidden value, about 3.5 µs per side row) and states that promotion is the measured remedy (27–107 ms p95), so CP-FW-01 is not over-claimed for side-table fields.

## Evidence

| Source | Path |
|---|---|
| TICK-1108 spike (archived copy) | `docs/adr/ADR-006/E6/spike-tick-1108/` (plans: `docs/data/tick-1108-adaptive-shape/plans.md.gz`) |
| TICK-1039 arms | `docs/adr/ADR-006/spikes/a3-promoted-slots/tick1039-arms.md`, `tick1039-arms-explain.md` |
| T9 | `docs/adr/ADR-006/spikes/a3-promoted-slots/t9/raw.md` |
| RFC-028 rev 1 / rev 0 | `docs/adr/ADR-006/E6/RFC-028-r-a-hidden-value-residual.md`, `docs/adr/ADR-006/E6/rev-0/` |

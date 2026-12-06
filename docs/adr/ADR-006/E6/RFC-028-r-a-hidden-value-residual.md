---
type: rfc
id: RFC-028
title: "R-a's hidden-value residual from TICK-1108: accept it on side tables, keep promotion as its remedy, and do not build the narrower D7 candidate"
status: REVISED (rev 1) — cleared: Technical Architect round 1 (no blocking; text fixes 5–7 taken), Security round 1 (APPROVE; S-1, S-2 taken)
date: 2026-12-06
issue: TICK-1296
target: ADR-006-E6 (erratum to ADR-006 R-a as rewritten by A3; no design change)
source: "TICK-1108 spike, PR #1125 (docs/data/tick-1108-adaptive-shape.md and its folder); TICK-1039 arms (docs/adr/ADR-006/spikes/a3-promoted-slots/tick1039-arms.md)"
author: Solution Architect
reviewers: Technical Architect (critique); Technical Lead (delivery); CTO (tie-break)
---

# RFC-028: the hidden-value residual from TICK-1108

> **Invariants.** The project description is empty, so no invariants are loaded and the invariant check is **incomplete**. As in ADR-006, A1 and A3, this RFC is checked against ADR-001 §1, I1–I9.
>
> **Rev 1 changelog** (TICK-1296: TA critique 13:37Z, Security critique 13:37Z). E6-2's evidence now cites both TICK-1039 (3- and 25-group agents) and T9 on the partial index; §10.1–10.2 removed (measured). "Non-group branches" narrowed to the region branch (TA 6). R-a text says promotion bounds the page by the caller's *visible* matches, and the 3.5 µs is a cached floor (TA 1, 5). Trigger 3 restated in fields the slow-list log carries (TA 7). Trigger 2 gains Security's S-2 condition. §8 takes Security's S-1 text and rating.
>
> **Numbering.** The repo has RFCs up to RFC-026. RFC-027 is on TICK-1294 and reserves ADR-006-A4. I assumed **RFC-028** and **ADR-006-E6** (the highest erratum in `docs/adr/` is E5).

## In plain words

When an agent filters a list on a custom-field value that sits almost entirely on tickets that agent cannot see, the list gets slow. With today's side tables, the database must read every ticket holding that value and then throw each one away. TICK-1108 measured the cost: about 3.5 µs per such ticket. That stays under 150 ms up to about 15,000 tickets, reaches about 250 ms at 26,000, and about 2 s at 200,000.

We already have the fix for the common case. A3's **promoted slots** put the field on `records` itself, in an index ordered by value and then by assignment group, so the database jumps straight to the agent's own groups. TICK-1039 measured exactly this case on that index at **27–31 ms**, and T9 re-measured it on the shipped index on the reference machine at 49–107 ms p95 (1–2 ms inside the database). The cost is that an operator has to promote the field first, so a tenant hits the slow list before it is fixed.

TICK-1108 also tested a cleverer query shape for side tables. It loses as written (8 of 21 cells within 150 ms, against 9 for today's query). A narrower version could bring the worst page from 1.3 s to about 250 ms, but only because the planner's row estimate happened to be wrong. It would need an unmeasured statistic, and it adds a second query shape to the compiler for a case promotion already solves. **I recommend we record the residual and not build that shape.**

## 1. Decision asked for

| # | Proposal |
|---|---|
| **E6-1** | **R-a gains a third clause, the hidden-value page on side tables (accepted).** Text in §4. Performance only, no isolation effect. |
| **E6-2** | **The remedy for E6-1 is A3 promotion, for equality filters (measured).** On the slot the page reads only the caller's *visible* matches of the value; the hidden part costs nothing. TICK-1108's claim that a promoted column "is no fallback for this class" is **corrected**: it assumed an index of `(value, order key)`, while A3-1 / E3's slot index is `(tenant_id, entity_definition_id, px_<s>, assignment_group_id, px_list_at, id)`. For a group-membership ACL, the group is a seek key right after the value. |
| **E6-3** | **A1-6 option (a) is not built.** A3-8 already closed it on TICK-1039 (2 of 11). TICK-1108 is a second, independent confirmation (8 of 21 measured cells within 150 ms p95 at 8 clients, `vacuum` state; today's SQL passes 9). Recorded so nobody reopens it from the old R-006 pointer. |
| **E6-4** | **The narrower D7 candidate (TICK-1108 "Recommendation") is not adopted. Decision: no.** Reasons in §3; dissent in §6; revisit triggers in §5. |
| **E6-5** | **No fold into RFC-027 (TICK-1294).** Different question, different band; reasons in §7. |

**Not changed:** D7's single `EXISTS`, RLS, CI-2, the row-ACL compiler, the 1,001 cap, A2 / E2 count budget, A3-7 band lines, R-e, R-h. No code, no migration, no plan.

## 2. Evidence

| Source | What it shows | Known / inferred |
|---|---|---|
| TICK-1108 point 1 | Side drive: one Index Only Scan on `rfv_num_value`, then one `records_pkey` probe per id with the ACL as a heap filter. 92 ms at 26,359 ids, 675 ms at 199,621, whatever the ACL. ≈ 3.5 µs per side row single-client | Known (4 vCPU host) |
| TICK-1108 point 5 / diagnostic cell | a50 `pw=1` (200k side rows, 0 visible): 675–741 ms single-client, ≈ 2 s p95 in every side-table shape | Known |
| TICK-1039 arms, `(b) + group` | "none visible, a6": **27.2 ms**; "none visible, a50": **30.5 ms**; "19,999 invisible": 29.6 / 31.0 ms p95 on the full index. Agents with **3 and 25 groups**; `assignment_group_id = ANY(…)` is in the Index Cond (`tick1039-arms-explain.md`). Same fixture class, D7 at 124.8 / 2,223.2 ms | Known |
| T9 (TICK-1214), A3-1's **partial** slot index, 16-CPU reference host | none visible a6 / a50: **48.8 / 48.6 ms** p95; 19,999 invisible: 53.0 / 107.0 ms; server time 1.1–2.4 ms (`docs/adr/ADR-006/spikes/a3-promoted-slots/t9/raw.md`). p95 carries a ≈ +45 ms host offset. The plan sorts 0 rows, so the E3 order key (`px_list_at`) does not enter | Known (numbers, plan); inferred (key irrelevance, from the plan) |
| A3-1, E3 (P-1, P-2 adopted) | Slot group index carries `assignment_group_id` right after `px_<s>` | Known (accepted ADR text) |
| TICK-1108 point 3 | Planner side-row estimate 2–15× off on shared `rfv_*` (stats on `value` mix every field of the tenant) | Known |
| TICK-1108 a50 `pk=10` row | Pre-stated rule (T = 20k) on the estimate (13k) picks side → 244 ms p95. Same rule on the true count (26k) walks → **1,537 ms** | Known |

**Why the slot index bounds the hidden value (mechanism).** With `px_<s> = $v AND assignment_group_id = ANY($g)`, both are leading equality keys after `(tenant_id, entity_definition_id)`. The scan visits only entries of the caller's groups that hold the value. Zero visible rows means an empty range, not a walk. When some rows are visible, the page reads those and sorts them: broad visible matches across 13–25 groups read every visible match (T9 U2, 161–202 ms at 4.8k–20k visible). That part is the R-e class, not the hidden-value class.

**Where it does not (inferred, not measured).**
- **Range and `in` filters on a slot.** After a range on `px_<s>`, the group is an index filter, not a seek key: the scan reads every index entry in the range, but without heap probes. Cheaper per row than the side drive; not measured for the hidden case. This is already R-e (E4-6, "ranges and `in` lists … at any match share").
- **The region ACL branch.** Requester, assignee and share arms seek on their own indexes (`records_list_requester`, `records_list_assignee`, `record_shares_principal`; T9 U5, 117–121 ms). The **region** branch has no seek key: R-h (E4), unmeasured.
- **Fields that cannot be promoted**: array fields (`ord > 0`), `bool`, a type whose slots of that value type are full (A3-3 quota).

These three stay in the residual with no remedy beyond the side-table cost of E6-1.

## 3. Why not the narrower D7 candidate (E6-4)

The candidate: side page when S (the value's side rows, counted exactly) ≤ ≈ 30k, else walk; count chosen separately; S from a new multi-column MCV statistic on `(field_id, value)` per side table.

1. **Its one big win is not evidence for the rule.** The 244 ms on the TICK-1022 cell came from a 2× under-estimate. The rule fixed before the run, on the true S, gives 1,537 ms. The 30k threshold is chosen after the run to include 26,359; TICK-1108 itself would have to label it post-hoc.
2. **Its input does not exist.** The planner's S is unusable (point 3). The MCV statistic is unmeasured: whether it gets `(field_id, value)` frequencies right for values below the MCV list cut-off is exactly what a `Design spike` would have to show. An exact count instead is one more statement per request.
3. **It bounds only up to the threshold.** Above ≈ 30k side rows it walks, and the walk for a hidden value reads the whole visible set (point 2: 232 ms a6, 571 ms a50). So the 2 s class stays residual anyway.
4. **The class already has a measured remedy at 5–10× the speed** (§2: 27–31 ms vs ≈ 244 ms).
5. **Cost.** It replaces D7's single `EXISTS` with a branched shape: two page shapes, three count shapes, a selector, statistics objects in a migration, and a page-id equivalence test across every arm, plus CI-2 review of each. Under the pre-stated rule it regresses three cells against today (a6 `pk=10`, a6 `pk=20`, m2 `pk=10`, by 106–166 ms p95); the separate count choice is meant to fix a6 `pk=20`, but that variant was not run as one rule.

Rejected alternative within this decision: **build only the side page when S ≤ 15k** (the safe end). It does fix the anti-correlated `pk=50` cells (open 331 → 128 ms, a50 230 → 136 ms), but it still needs a correct S (reason 2), leaves the TICK-1022 cell (26k) untouched, and the anti-correlated class already has its measured remedy in promotion (TICK-1039: 63–77 ms).

## 4. Proposed R-a text (replaces the A3 R-a row; first sentence unchanged from A3)

| Risk | Text | Owner | Trigger → action |
|---|---|---|---|
| R-a | On side tables, band (iii) misses 150 ms (209–422 ms at 6% visible, and more with broader ACLs). **Hidden value (E6): a filter value whose side rows mostly lie outside the caller's row ACL costs about 3.5 µs per side row on the page, in every side-table shape measured (TICK-1108, 4 vCPU host): under 150 ms p95 up to about 15k side rows, about 250 ms at 26k, about 2 s at 200k (all buffers cached; a floor, since a non-resident heap pays a read per probe). No side-table shape bounds it; A1-6 (a) and the narrower D7 candidate are not built (E6-3, E6-4).** The remedy is promotion, per (tenant, type, field). Promotion removes the hidden part: on the slot, the page reads only the caller's visible matches of the value (TICK-1039, T9: 27–107 ms p95, 1–2 ms server). Broad visible matches across many groups stay in the R-e class (T9 U2); ranges and `in` on a slot are R-e; the region branch is R-h; unpromotable fields keep the side-table cost. Performance only, no isolation effect | Technical Lead | the A1-4 alert plus the per-tenant slow-list log → operator promotion (A3-3); no new shape is built. **Revisit E6-4** on any trigger in §5 |

## 5. Revisit triggers for E6-4

Reopen the side-page question (new RFC, not an erratum) when any of these holds:
1. **A tenant's slow-list log shows the hidden-value page over 350 ms and promotion cannot fix it**: the field is an array or `bool`, the type's slots of that value type are full, or the filter is a range or `in` that R-e does not cover.
2. **RFC-027's request-time probe (P1) is accepted and built.** It counts matches exactly up to K. That removes reason 2 of §3 (no statistic needed), and the side page at S ≤ K becomes a small extension of the same selector rather than a new one.
3. **The hidden-value signature in the slow-list log** (`internal/server/records_list_watch.go`): for one tenant and type, lines with `storage=side`, `row_acl=true`, `op` containing `eq`, `count` < 51 (page not full) and `duration_ms` > 350. The log carries no field id, value or side-row count (A1-4 by design), so the operator learns *which* field to promote from the tenant's report or by asking the tenant. Logging the field id (a UUID) would change A1-4 and is **not** proposed here.

**Condition on any reopened selector (Security S-2).** S must come from an exact count inside the tenant, under RLS (as RFC-027's P1 does), never from `pg_stats` or extended statistics: those are computed across all tenants on the shared `rfv_*` tables, so tenant B's value frequencies would move tenant A's plan choice. Any selector RFC needs a security review before it is accepted, because a switch at a threshold turns the S-1 oracle's gradual slope into a step.

## 6. Recorded dissent (to be confirmed or replaced by the critique)

- **Spike author / Technical Lead position (anticipated):** promotion needs an operator and a measured slow list, so the first tenant to hit the 1.3 s page sees it in production before anyone acts; the candidate would have prevented that for S ≤ 30k. **Answer:** true, and accepted as the residual. A2 already bounds the count; the page is the user-visible cost; the alert fires at > 1% over 350 ms for 1 h. The candidate's protection rests on an unmeasured statistic and a post-hoc threshold (§3.1–3.2), so its prevention is not established either.

## 7. Overlap with TICK-1294 / RFC-027 (E6-5)

Keep separate.
- **Different question.** RFC-027 is about a **count** plan that changes between fresh stacks in band (i), no ACL (admin `priority=1`). This is the **page** cost of a value outside the ACL. Neither fix changes the other's numbers.
- **Different instrument.** RFC-027 is a design change (A4) with its own Design spike; this is an erratum recording evidence and a "no".
- **Shared evidence, offered to RFC-027:** TICK-1108 point 3 (planner S 2–15× off on shared `rfv_*`) independently supports RFC-027's probe over `pg_stats`. TICK-1108's 3.5 µs per side row gives ≈ 29 ms single-client for a driven arm at K = 8,192, consistent with the Postgres specialist's derived 15–25 ms. Neither is a substitute for S-1294's own cells.

## 8. Invariant check (incomplete: no project invariants loaded)

ADR-001 I1–I9: no change. Tenant scoping (RLS on `records` and `rfv_*`), the row-ACL compiler, CI-2 and D1 are untouched; nothing new is built. **Cross-tenant:** none (Security, confirmed in code): every side and slot key starts with `tenant_id`, RLS is forced, and `field_id` belongs to one tenant by FK. Tenant B can affect only shared load. **Inside the tenant (S-1):** page latency is an aggregate timing oracle on the row ACL. It grows about linearly with the side rows of the filter value outside the caller's ACL, so it reveals an approximate count of hidden records holding a value of a field the caller may read; never a row, id or value. Masked fields return `400 masked_field` first (CI-8 row 2). Today's D7 already has it; E6 adds no mechanism; promotion removes it for equality with a group ACL. **AR-TICK-1022-01 is extended** with Security's text, rated **Info (count) / Low (page)**.

## 9. Follow-ups if accepted

- `docs/cto/risks.md` R-006 (CTO owns): its pointer says "run the A1-6 spike as TICK-1108 … pre-decided fallback is (b)". After E6: status **Mitigated by A3 promotion for equality / group ACL; residual per R-a (E6)**, TICK-1108 done. CTO to edit.
- `docs/security/accepted-risks.md` AR-TICK-1022-01: page clause and Info / Low rating (S-1), in the E6 PR.
- Handbook: `docs/handbook/src/adr/adr-006-a3.md` (R-a row) and the ADR-006 D13 / benchmark page gain the hidden-value clause. Technical Lead to update; named in the PR description.
- No `Plan ADR-006-E6` is needed: nothing is built. No `Design spike` is created (E6-4 is "no").

## 10. Assumptions not verified

1. That ≈ 3.5 µs per side row on a 4 vCPU host is within 2× of the reference machine. The 15k figure is this host's.

## Critique — round 1 (summary; full text on TICK-1296)

**Technical Architect (13:37Z), no blocking findings, no spike.** Confirmed: 3.5 µs per side row (cached floor, 0 reads, ≈ 6.2 buffers per row); "build nothing" (slot indexes, promote endpoint, branched page, alert and slow-list log are on `main`); §10.2 already measured (3- and 25-group agents); §10.1 holds for the hidden cell (T9, plan sorts 0 rows); E6-4 "no". Non-blocking: (5) promotion bounds by visible matches, not "the page"; (6) only the region branch lacks a seek key; (7) trigger 3 not observable in the slow-list log.

**Security & Multi-Tenancy Reviewer (13:37Z), VERDICT: APPROVE.** No cross-tenant path. S-1 (Low): extend AR-TICK-1022-01 with honest page text, rating Info / Low. S-2 (Low, theoretical): a statistics-driven selector would let tenant B's frequencies move tenant A's plan; any reopened selector uses an exact in-tenant count and gets a security review.

## Response — round 1

| Item | Label | Resolution |
|---|---|---|
| TA 1 (cached floor) | non-blocking | **Accepted.** R-a text says so (§4). |
| TA 3, 4 (§10.1, §10.2) | confirmed | **Accepted.** Evidence row added (§2); assumptions removed (§10). |
| TA 5 (visible matches) | non-blocking | **Accepted** in the TA's words (E6-2, §2, §4). |
| TA 6 (non-group branches) | non-blocking | **Accepted.** Only the region branch stays residual (§2). |
| TA 7 (trigger 3 unobservable) | non-blocking | **Accepted.** Trigger restated in the log's fields; the field id is not added to the log (an A1-4 change nobody asked for). |
| S-1 | Low | **Accepted.** AR-TICK-1022-01 extended with Security's text; Info / Low. |
| S-2 | Low | **Accepted** as a condition on revisit trigger 2 (§5). |

No item was rejected or contested, so no CTO tie-break is needed.

---
type: plan
id: PLAN-007-A3
title: Implementing ADR-006 amendment A3 (promoted filter slots and the D13 band lines)
adr: "[[ADR-006-A3-promoted-filter-slots]] (ACCEPTED with conditions, rev 3, 2026-11-28, TICK-1206; PR #993 merged at a9bbf659)"
issue: TICK-1211
status: DRAFT (awaiting the Solution Architect's PLAN VERDICT on TICK-1211)
date: 2026-11-28
owner: Technical Lead
---

# PLAN-007-A3: ADR-006 amendment A3

## Summary

**What ships:** five shared, typed slot columns on `records` with partial indexes (A3-1), slot assignment as registry configuration (A3-2), an audited operator promotion with a quota (A3-3), the state-keyed dual-write triggers (A3-4), the promote and demote workflows (A3-5), the slot predicate in the list compiler (A3-6), and the S22 and S29 reworks. It lands as a new story, **S21d (TICK-1212)**, after two design spikes and an erratum.

| Item | Issue | Role / owner | Outcome | Contract tests (red first) |
|---|---|---|---|---|
| SP-4 | TICK-1213 (S21b) | `postgres-dev`, Design spike | ADR §3 (a)–(e): P-1, P-2, P-3 scored; §7 lines 1a and 3 settled | verdict lines for 1a, 3, P-1, P-2, P-3 |
| T9 | TICK-1214 (S21b) | `postgres-dev`, Design spike | A3-7 band reruns; 11 `pk` fixtures on the partial slot index (U1, U2, U5) | verdict lines per band and U1/U2/U5 |
| E-1 | TICK-1215 | Solution Architect | One erratum recording P-1, P-2, P-3 adopted or not (and §9.1 if it fires) | md + html merged |
| T1 | TICK-1216 | `postgres-dev` | 5 `px_*` columns (+ `px_list_at` if P-1), partial indexes per E-1, grants, `derived` audit class | **CI-A3-4**; Security signs off (condition 3) |
| T2a | TICK-1217 | `postgres-dev` | `storage`, `slot`, `promoting`/`demoting`, type CHECK, unique slot key | **CI-A3-6** |
| T2b | TICK-1218 | `backend-dev` | Operator promote/demote route, audited, quota 422, outbox row | API scenarios 1–8 |
| T3 | TICK-1219 | `postgres-dev` | BEFORE trigger (A3-4), D4 AFTER predicate | **CI-4 for slots**; **CI-A3-7** if P-1 |
| T4 | TICK-1220 | `core-dev` | `FieldIndexPromote` / `FieldIndexDemote` | **CI-A3-3**, **CI-A3-5** both directions |
| T5 | TICK-1221 | `backend-dev` | Slot predicate in the one list statement (+ P-1 order key, P-3 shape rule per E-1) | **CI-A3-1**, **CI-A3-2**, widened D7 static test, **CI-1** `EXPLAIN` per operator as `nava_app` |
| T6 | TICK-1222 | `core-dev` | S22 rework: unflag of a promoted field; quota counts promoted fields | `px_<s> IS NULL` for every row before `slot` clears |
| T7 | TICK-1223 | `backend-dev` | S29 rework: D12 window `<stored>` on the slot | window results equal; rewrite fills the slot |
| T10 | TICK-1224 | `qa` | S21d acceptance kit on a fresh stack | the story's 5 criteria |
| T11 | TICK-1225 | Technical Lead | Handbook update (last) | build clean |
| T8 | TICK-1226 (S21b) | `backend-dev` | Slow-list line gains `storage` | off the critical path |

**Order:** SP-4 and T9 first (both `Design spike`, under S21b). Then E-1. Then T1 → T2a → T2b → T3 → T4 → T5, with T6 after T4 and T7 after T5, then the kit and the handbook. S21d's story branch is cut only after S22 and S29 merge into `main`.

**The one risk that matters most:** condition §9.1. If SP-4 (d) fails §7 line 1a (insert with 1 promoted field, 88.4% measured against 90%) or line 3 (delete, never measured), A3 reopens through an erratum, and T1 to T7 do not start. Recovery: SP-4 stops and goes `blocked`, the Solution Architect writes the erratum (option D with a spike, or the cost accepted as a residual), and the Technical Lead re-plans. **Second risk:** the host gate. SP-4 and T9 need CTO-granted idle windows (two to three in all). Every contended run is repeated, so the spikes can take days of calendar time for one or two agent-days of work.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-7A3-1** | **T1 to T7 land in a new story, S21d (TICK-1212), not inside S22 and S29.** S22's kit is in review and S29 is finishing on the shared branch `TICK-740/search-finish`. A3's chain is spikes, an erratum and seven code tasks. Putting T6 and T7 under TICK-740 and TICK-915 would hold both stories for weeks. No field can be promoted before T2b, so S22 and S29 are correct as shipped. T6 and T7 are titled "S22 rework" and "S29 rework", and S21d's handbook task updates the S22 and S29 story pages. |
| **D-7A3-2** | **SP-4 and T9 are S21b (TICK-1006) children on `TICK-1006/d13-watch`.** The TICK-1009/1039/1205 harness and churned heap live there (PRs #920, #995). They touch only `scratch/` and `docs/`, so they overlap no story and can start now. |
| **D-7A3-3** | **One erratum, E-1 (TICK-1215), records all three results.** §9.2 asks that "each result is recorded as an erratum". One erratum with a verdict line per proposal meets that and gives T1 and T5 one document to build from. The Solution Architect may split it into three. E-1 depends on SP-4 and on T9's U1 line, so the index shape is stated once. T1 and T5 depend on E-1 being merged. |
| **D-7A3-4** | **ADR §8's T2 is split into T2a (registry schema, `postgres-dev`, CI-A3-6) and T2b (operator route, `backend-dev`).** Schema goes to the Postgres specialist under the routing rule, and the whole of T2 is more than one run. The order is kept: T1 → T2a → T2b → T3. T3 depends on T2b to keep the ADR's order, although its real prerequisite is T2a. |
| **D-7A3-5** | **Unflag path (A3-5, T6): `storage = side` plus barrier, then a direct sweep, inside `FieldIndexRemove`.** S22's unflag already sets `state = 'removing'`. In that state D4's AFTER trigger writes no side rows, and after `storage = 'side'` plus the D9 barrier the BEFORE trigger stops filling `px_<s>`. So one NULL sweep suffices. Demote-then-remove would rebuild every side row of the type (400k on the 400k type), then purge them all. T6 asserts `px_<s> IS NULL` for every row of the type before `slot` is cleared, and reuses T4's batch activity, so it also depends on T4. |
| **D-7A3-6** | **Q1 (quota): A3-3 stands as written.** 2 `num`, 2 `text`, 1 `ts` per type; at most 10 promoted fields per tenant; it is a platform setting. Trigger to revisit: R-d (AR-TICK-1206-04), a third promotion request on one type, which leads to a platform migration adding a slot, through an RFC. |
| **D-7A3-7** | **T7 also depends on T5.** ADR §8 says T6/T7 depend on T2/T3. T7's `<stored>` term *is* T5's slot predicate, and both edit the list compiler, so building T7 before T5 would duplicate it. |
| **D-7A3-8** | **T8 (TICK-1226) sits in S21b, after TICK-1007 and after S21d merges into `main`.** The slow-list line it extends is TICK-1007 (S21b, not built yet). S21d does not wait on T8. S21b does, but S21b's code tasks already wait on S21d for file overlap (D-7A3-9), so T8 adds no wait to any critical path. |
| **D-7A3-9** | **Story overlap.** S21d edits `internal/records/store/list.go`, the field-index migrations and workflows, the quota and the D12 window, so its branch `TICK-1212/promoted-slots` is cut only after `TICK-740/search-finish` (S22 + S29) merges into `main`. Two backlog stories also touch the list code: S21b's code tasks (TICK-1007, TICK-1008, TICK-1010, TICK-1011) and TICK-1159 (Story S21c, the 40% band under a row ACL). Both stay in `backlog` while S21d is open. S21d goes first because it is the A3 remedy and both others build on the same compiler. Trigger to revisit: SP-4 stops under §9.1, or S21d is blocked for more than one week; then S21b goes first, and T8 still waits in S21b. |
| **D-7A3-10** | **Reviewers.** SP-4, T9: the Technical Architect (evidence) and the Technical Lead. T1: the Technical Lead plus the Security & Multi-Tenancy Reviewer, who signs off the `derived` class and the `px_*` grants (condition 3). T3: the Technical Architect for the trigger predicates (re-check fix 1). T4 and T6: the Technical Lead (`change-review`, core-dev), plus Security for T4's I4 sweep. T2b, T5 and T7: Security for the cross-tenant and masked-field tests. |
| **D-7A3-11** | **Stop rules are in the task bodies, not left to judgement.** SP-4 (d) fails 1a or 3 → stop, `blocked`, mention the Solution Architect (no work-around in a task). T9 shows the partial index is not chosen (U1) → stop and mention the Solution Architect; that changes A3-1. A miss on T9's 2–5% no-ACL rerun moves that range under band (iii) and never earns a higher line. |
| **D-7A3-12** | **Residuals.** `AR-TICK-1206-01` to `-04` stay as accepted. E-1 updates `-03` (R-e narrows only if P-1 is adopted) and `-02` if SP-4 (e) measures the demote direction. The S21d handbook task re-checks all four against the merged state. |
| **D-7A3-13** | **No grooming meeting.** Every task comes from an amendment that went through two critique rounds, and the open points are settled by spikes, not by discussion. The comprehension Goldfish on S21d is posted on TICK-1212 before the story leaves `backlog`, and the readiness Goldfish runs on T1 when E-1 has merged (T1's body depends on E-1's answer). The Solution Architect's verdict is the check. |
| **D-7A3-14** | **Scope guard (milestone 1).** No per-field or per-tenant DDL (I8), no merge shape outside `authz.ReadBranches`, no slot beyond the five in A3-1. Anything A3 does not cover goes back to the Solution Architect as an RFC. |

Also done in this plan: **TICK-1203 is cancelled** as superseded (TICK-1205 plus SP-4 (d)) and dropped from TICK-1204's "Depends on". **S22 had no Handbook update task**, so the handbook gate could not pass. TICK-1227 now fills that gap. It is outside A3, but S22 needed it.

## Task graph

```mermaid
flowchart LR
    ADR[ADR-006-A3 rev 3<br/>ACCEPTED, a9bbf659]:::done
    SP4[TICK-1213 SP-4<br/>Design spike]:::spike
    T9[TICK-1214 T9<br/>Design spike]:::spike
    E1[TICK-1215 E-1<br/>erratum, SA]
    S2229{{S22 + S29 merged<br/>into main}}
    T1[TICK-1216 T1<br/>px_* columns, grants]
    T2a[TICK-1217 T2a<br/>registry]
    T2b[TICK-1218 T2b<br/>operator promote]
    T3[TICK-1219 T3<br/>triggers]
    T4[TICK-1220 T4<br/>promote/demote]
    T5[TICK-1221 T5<br/>compiler]
    T6[TICK-1222 T6<br/>S22 rework]
    T7[TICK-1223 T7<br/>S29 rework]
    K[TICK-1224 kit]
    H[TICK-1225 handbook]
    T8[TICK-1226 T8<br/>S21b telemetry]
    ADR --> SP4 & T9
    SP4 -->|"(d) passes 1a and 3"| E1
    T9 -->|U1| E1
    SP4 & T9 & E1 & S2229 --> T1
    T1 --> T2a --> T2b --> T3 --> T4 --> T5
    E1 --> T5
    T2b & T3 & T4 --> T6
    T2b & T3 & T5 --> T7
    T5 & T6 & T7 --> K --> H
    H --> ACC[S21d acceptance TICK-1212]
    ACC -. merged into main .-> T8
    classDef done fill:#bbf7d0,stroke:#15803d
    classDef spike fill:#fde68a,stroke:#b45309
```

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section Spikes (S21b)
    TICK-1213 SP-4                      :sp4, 2026-11-30, 3d
    TICK-1214 T9                        :t9, 2026-11-30, 2d
    section Erratum
    TICK-1215 E-1                       :e1, after sp4 t9, 1d
    section S21d
    TICK-1216 T1                        :t1, after e1, 1d
    TICK-1217 T2a                       :t2a, after t1, 1d
    TICK-1218 T2b                       :t2b, after t2a, 1d
    TICK-1219 T3                        :t3, after t2b, 1d
    TICK-1220 T4                        :t4, after t3, 2d
    TICK-1221 T5                        :t5, after t4, 2d
    TICK-1222 T6                        :t6, after t4, 1d
    TICK-1223 T7                        :t7, after t5, 1d
    TICK-1224 kit                       :k, after t6 t7, 1d
    TICK-1225 handbook                  :h, after k, 1d
```

The dates are guesses. They assume S22 and S29 merge into `main` before E-1 lands, and that each spike gets a clean host window on the first try. Each contended window adds about a day.

## Estimates

| Task | Range | Assumption |
|---|---|---|
| SP-4 | 1.5–2.5 agent-days + 2 windows (**guess**) | (d) is 30 write runs (5 writes × 2 arms × 3 reps) |
| T9 | 1 agent-day + 1 window (**guess**) | Same harness as TICK-1009/1039 |
| E-1 | 0.5–1 agent-day + one critique | — |
| T1 | 0.5–1 | `CONCURRENTLY` files follow the repo's existing pattern |
| T2a | 0.5 | — |
| T2b | 1 | The S22 `operator_limits.go` route is the template |
| T3 | 1 | D4's trigger is the template |
| T4 | 1.5–2 (**guess**) | The race tests cost most; demote may be a second PR |
| T5 | 1–1.5; +1 if P-3 (**guess**) | — |
| T6 | 1 | Reuses T4's batch activity |
| T7 | 0.5–1 | No change expected in the S29 rewrite, only tests |
| T10 kit | 1 | The S21 kit seed is reused |
| T11 handbook | 0.5–1 | — |
| T8 | 0.5 | After TICK-1007 |

Critical path: SP-4 → E-1 → T1 → T2a → T2b → T3 → T4 → T5 → T7 → kit → handbook, about 12–15 agent-days, plus the host windows and the wait for S22/S29 to merge.

## Story overlap

S21d's expected files: `db/migrations/` (new files only), `db/grants.yaml`, `db/audited-tables.yaml`, `internal/fieldindex/` (state, coordinator, `quota.go`, `backfill/` promote/demote/remove), `cmd/nava-worker/`, `internal/entitytypes/fieldindex.go`, `internal/server/operator_limits.go` (or a sibling), `api/paths/operator.yaml`, `api/openapi.bundled.yaml`, `api/api.gen.go`, `internal/platform/problem`, `internal/records/store/list.go`, `internal/server/records_list_backfill.go`, `internal/fieldindex/d7_test.go`, `internal/authz/` (only if P-3), `docs/acceptance/S21d/`, `docs/acceptance/guide/bruno/S21d/`, `docs/handbook/src/`, `docs/security/accepted-risks.md`. Overlaps: S22/S29 (`TICK-740/search-finish`): S21d waits for their merge. S21b code tasks and TICK-1159: they wait for S21d (D-7A3-9). SP-4 and T9: `scratch/` and `docs/adr/ADR-006/spikes/` only, no overlap.

## The cut

- **P-1, P-2, P-3 are not built unless E-1 adopts them.** T1 and T5 carry both variants in their bodies and build only the one E-1 states.
- **R-e stays for sorts other than `updated_at`, and for broad ranges and `in` lists**, even if P-1 is adopted (A3 §3 scope). The fallback for that shape is A1-7 S2's visible-set cap. Owner: the Solution Architect. Trigger: the slow-list line with `storage = slot` (T8).
- **No `bool` slot** (Q2). Trigger: telemetry shows a rare-bool miss (R12).
- **The demote sweep's cost (R-c) is measured only if SP-4 (e) has time.** Otherwise it stays in AR-TICK-1206-02 with its trigger.
- **Nothing weakens an invariant.** I1: slots live in `records` under forced RLS, and every index leads with `tenant_id`; CI-A3-1 proves it. I3: column grants plus CI-A3-4, signed off by Security. I4: CI-A3-3. I5: CI-A3-2 and the widened D7 test. I8: one platform migration and no per-tenant DDL.

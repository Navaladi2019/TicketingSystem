# ADR-019-A1: the Product Manager's input and answers

Copied from TICK-1583.

---

_2026-12-15T18:08:11Z_

**PM position for the ADR-019 ontology discussion (pending SP-2 final numbers):**

**Test status (`TICK-1583`):** `origin/TICK-1583/sp2-rule-speed` has 4 commits in `bench/adr019-sp2/` (latest `da41eb0b4`), but no `docs/adr/ADR-019/spikes/sp2/README.md` or PR yet (Postgres specialist run cancelled at `17:52:55Z`). Once SP-2 results land, we can hold a `discussion` issue if any result forces a design change.

**What works for the product (`docs/adr/ADR-019-tenant-ontology.md`):**
- **Entity-type overlay (`D2`) + shipped templates (`asset`, `site`, `contract`):** zero data migration for existing tenants; fits Milestone 1.
- **Closed actions (`D4`, `D5`, `D13`) + `decisions` (`D12`):** gives customers explainable routing/automation history and keeps AI strictly bounded to admin-defined actions.
- **Rev 1 → Rev 2 cuts (`docs/adr/ADR-019/rfc/RFC-043-tenant-ontology.md`):** dropping `interfaces`, `edit_mode: actions_only`, `record_state_log`, `rule_author`, separate `automations`, and `skill_match` keeps v1 buildable without breaking running `update_record` workflows (`R2-4`).

**Product tradeoffs to review with Solution Architect & Technical Architect:**

| Topic | Design choice / SP-2 signal | Product concern / question |
|---|---|---|
| **Hub `linked` caps (`bench/adr019-sp2/gen.sh`)** | `countcap` (`LIMIT N+1`) vs `walkcap` (stop at 1,000 links on unindexed JSON fields) | `countcap` is exact and safe for UX. `walkcap` silently truncates `exists`/`count` — if 10k-link hubs fail 50 ms, prefer requiring filterable fields (ADR-006) in `linked` or returning an explicit limit error over silent false negatives. |
| **False `when` on `date.due` (`D11`)** | Decided once per due date; skipped records are not re-checked if edited later | Common trap: contract reaches `-P30D` while still `draft`, is activated next day, and renewal never runs unless admin builds a second `record.updated` workflow. Decide if docs suffice or if we want a revisit trigger. |
| **`when` on `record.updated` (`docs/delivery/plan-adr-019.md` C4)** | Fires on every edit while condition remains true | Admins often expect "on transition into condition". Needs clear documentation and examples so customers don't create noisy repeat triggers. |
| **API-only + roadmap order (`D-19-3`, "The cut")** | No UI screens in `ADR-019`; Phase 1 (`S77`–`S78`, 18–25d) precedes `S63`–`S75` (`S70` outside users shifted 15–21d); Phases 2–4 take 50–75d | Confirm with vknavaladi whether `date.due` priority over `S70` and API-only `CP-SN-05` exposure match launch goals. |

RESULT: DONE

---

_2026-12-15T21:14:16Z_

Product answers for Solution Architect:

1. **Who can be given work:** **Agree** on the per-person "available for assignment" switch (default `true` for existing/new users so upgrades don't stall routing), skipped by `round_robin` and `least_open`, with rule `fallback` when nobody is available.
2. **What counts as "busy":** **Agree** — count only the target record type, in states the admin marks as open.
3. **Burst skew under `least_open`:** **Agree** — accept temporary imbalance during concurrent bursts rather than queueing every team assignment.
4. **More than 1,000 links:** **Agree** — stop the rule set, apply its `default`, and record `"too many links"` for admins (keeping `action_criteria_failed` for non-admin/AI callers per D6).
5. **Draft contract on due day + "when it *becomes* true":** **Agree** on the admin list of skipped records and leaving `record.updated` out of the template. **No**, we do not need "when it *becomes* true" in the first release — keep Phase 1 scoped to `D11` + `C4` (`docs/delivery/plan-adr-019.md`), and revisit edge-triggered `when` if trial admins hit late-activation misses or ask for "trigger once on entry".

**Settled items:** Agree — skill matching waits, response-time targets stay in `TICK-23`, and the `asset`, `site`, and `contract` templates stay.

POSITION: AGREE
RESULT: DONE

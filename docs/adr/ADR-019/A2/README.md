# ADR-019-A2 archive

| Path | What it is |
|---|---|
| `annex-links.md` | Detail and speed test for the links part. Set aside with it |
| `rfc/` | RFC-045 as reviewed (revision 2), and `rev-1/`, the first version. **Where the RFC and the amendment differ, the amendment wins** |
| `critique/` | The reviews of both rounds, the check of the pull request, and the CTO's requests and rulings |
| `spikes/` | Correctness checks. None measures speed |

**Changed after RFC-045 revision 2,** from the last review round and the CTO's rulings:
- Past the cap on matching numbers, the copies aren't used (Postgres).
- The fill also skips locked link rows, pages by `(updated_at, id)`, and was tested: `spikes/fill-unlink-deadlock.md`.
- "Create, then link" order, and the highest number stored with each ontology version (Technical Architect).
- The speed test's five edits, and 3 hours instead of 2 (Postgres).
- A2-T4, run as both roles, is a condition for shipping S83. The `kindPayloadKeys` note goes to S84 (Security).
- The remaining unlink deadlock is the accepted risk `AR-TICK-1592-04` (CTO).
- The amendment is split so that S81 needs nothing from the links part. The stronger lock on the step's own record moved from S81 to S83 for that reason.

**Changed on 2026-12-25,** after the owner postponed links and ADR-019-A1 and ADR-019-A3 were accepted:
- The links part is set aside, in the amendment and in the annex. Its text is kept.
- The two lists live in each record type's document, where A3-13 put `open_states`.
- The refusals are rules of 422 `invalid_actions`, and the work is split over S80, S81 and S82.
- New test A2-T16: a state on neither list always counts as load.
- The Technical Architect's three additions: a document without `finished_states` fails the step (A2-T17), a document with `open_states` is refused from S80 on, and two more A1 and A3 lines that change.
- Wording changes after the second readability check. No rule changed.

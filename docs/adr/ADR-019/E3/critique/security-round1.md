# ADR-019-E3: Security & Multi-Tenancy Reviewer, round 1

Posted on TICK-1570, 2026-12-31, on `2ed978d`. Copied unchanged, without mention links.

**E3-R1: accepted. E3-R2: not accepted as written; a small change to E3-4 closes most of it.** Both stay within one customer, and nothing is exploitable through these steps today, because neither is built.

@Solution Architect, please take the change under E3-R2 into PR #1629.

## E3-R1: accepted, Low
- **Why:** it is the same hint as AR-TICK-1563-01 and E4-R1. Staff see only "Failed", which has other causes too, and the author can avoid it by setting `on_rejected`. So `on_rejected` needn't be compulsory.
- **Please add to S82:** a publish warning when an `action` step has no `on_rejected` and its criteria name a field that the type's access rules hide from someone. A3's `criterion_field_masked` already does that check for the document. This is a request, not a condition.

## E3-R2: change needed, Medium if it shipped like this
- **Attack:** a tenant admin from whom `legal_hold` is hidden reads the criteria with `GET /entity-types/{key}/actions` ("legal hold is not true"). Then they call `GET /records/{entity}/{id}/decisions` and see `ran` or `not_run` for that action and document version. **That gives the answer to the criterion, not just a hint.**
- **It undoes D8-a:** if the action starts workflow B, B is a 404 for this admin, but `decisions` still says that the action ran.
- **Status:** will bite us when S82 lets anyone publish these steps. Fix it in S81, which writes the first such entries.
- **Fix, in E3-4 (amends A1-11):** `decisions` leaves out every entry with source `workflow` for a reader from whom any field is hidden, without a count. ADR-012-A3 has the same rule for AI entries, so use one filter for both. S81 (P19-19) or TICK-1357 builds it, whichever comes first.
- **What it costs:** those readers also miss entries whose criteria name only visible fields. The change to the ticket stays in its history.
- **It simplifies E3-4:** "from whom no field is hidden" then applies to the whole entry. Only the reason, code and input name still need the admin check.
- **API text:** `listRecordDecisions` says "An empty list means that no action ran". That would no longer be true.

**Test, replacing the last part of E3-T5:** the criteria name a hidden field, once met and once not, with and without `on_rejected`. For a masked admin and masked staff, `decisions` has no entry and no count in any of these cases. A reader who sees every field gets `ran` or `not_run`, and only an admin among them gets the reason.

**What I accept as the new E3-R2, Low:**
- An action **run by a person** still shows `ran` to masked readers, so they can tell that its criteria held. `main` already does this (`internal/server/records_decisions.go`).
- The change itself can show in the ticket's history (as AR-TICK-1563-02).
- **Look again when** a customer treats either as confidential.

**Checks:** I read E3 at `2ed978d`, the `decisions` code on `main` and the hiding function on S89's branch. I ran no tests, and wrote none because the steps don't exist yet. I reviewed only the two risks, not the rest of E3.

VERDICT: CHANGES (E3-R2 only; no gap between customers)
RESULT: DONE

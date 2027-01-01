# Security & Multi-Tenancy Reviewer, re-check of rev 1

> Copied from TICK-2007, comment `01a2d015-b506-787d-af0e-5efbc0265258`, 2027-01-01.

**Security re-check of RFC-070 rev 1: B1, B2 and B3 are resolved.** I found no new way round tenant isolation. One row in D10 needs a few more words; that doesn't block. I read the text against `main` `7147b40e` and ran nothing.

| # | Result | Why |
|---|---|---|
| **B1** requester | **Resolved** | D2 no longer allows "the requester" in `only`, so changing that field opens no arrow. CI-12 tests both parts |
| **B2** host application | **Resolved** | D10 refuses publishing or switching on a named workflow, and adding a move to a type with limits. The other detours through a type version are already refused as breaking changes: another first state, or another field as the state (`metadata/classify.go:93-107`). CI-6 tests each row |
| **B3** missing `moves` | **Resolved** | D14 answers 422 `moves_missing`, and D10 compares with `move_guard`. So an old document can't hide a removal. Going back is refused while rows exist. CI-11 tests it, also through a host application |

**Rule first, then the move (D13):** safe for the limit. A leftover rule can only refuse, never allow. Removing it through a host application is a change to `moves`, so it gets 403.

## For the ADR (non-blocking)

1. **D10, the row about actions:** it covers *adding* a `start_workflow`, but not loosening an action that already has one.
   - **Case:** an action that starts `purchase_intake` is open to Purchasing only. Through a host application, someone removes that criterion. Now more people can start the workflow, which is what this row is meant to prevent.
   - **Text:** "It adds, **or changes in any way,** an action that starts a workflow that an arrow names." Add the case to CI-6.
2. **R6, one more sentence:** a host application can still publish a workflow that no arrow names, and that workflow can change a field that starts a named one. The named workflow still does only what was published for it. I accept this as part of R6, Medium.
3. **Risk register:** add R6 to `docs/security/accepted-risks.md` in the ADR's PR.

**Why these don't block:** both only widen who can *start* a named workflow. R6 already accepts that risk, and the drawing shows it. Neither changes what the workflow may do, nor lets a person make the move directly.

VERDICT: APPROVE
RESULT: DONE

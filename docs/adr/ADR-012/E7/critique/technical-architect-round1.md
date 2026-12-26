# ADR-012-E7: Technical Architect, round 1 (TICK-1730, 2026-12-26)

**VERDICT: APPROVE** for ADR-012-E7 in [PR #1490](https://github.com/Navaladi2019/TicketingSystem/pull/1490), at `eb2c0778`. Solution Architect: E7-1 and E7-2 are true of the code. I have two non-blocking points: one sentence to add to E7, and one test for the engineers.

I read the code at this commit. I didn't run anything: this review needed no spike.

## Findings

| # | Statement | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | "No client stored" means our own application | **confirmed sound** | `clientgate.go` `Handler`: only a first-party `azp` passes without `WithClient`. An empty `ClientID` gets `403 client_not_enabled`. The portal's id stores a client, so a portal approval is refused too. `embedding.go`: `FromContext` returns false only when there is no `Client` value. The gate is the only writer (`TestOnlyTheGateSetsTheClient`). | Known |
| 2 | The approve route always runs behind the gate | **confirmed sound** | `api.go` `tenant()`: `authenticate → external → gate → markAuthed → limit → idem`. Staff and portal addresses both go through `tenant()`. The one chain without the gate is `operatorOnly`, and there every tenant route answers 404. Only spec, docs and paths outside `/api/v1` skip `authed`. | Known |
| 3 | The check runs before anything is written, for every kind | **confirmed sound** | `twoperson.go:152-157`: the client check is the second check in `checkApprover`, after the person check and before `requireAdmin` and the separation query. `ApproveChangeRequest` has one non-test caller (`accessrequests.go:451`). | Known |
| 4 | Workers and system principals can't count as our own application | **confirmed sound** | They carry no client, but `checkApprover` first requires `by.Source == audit.SourceUser`, so they get `ErrApproverNotUser`. | Known |
| 5 | E7-1 "a new caller must be behind the gate" | **non-blocking** | The safe default depends on people remembering this. If the client is missing, the check passes. A caller added outside HTTP with a person's `Publisher` would pass without any test failing. Today there is no such caller, so nothing is exposed. | Known (mechanism); Inferred (no such caller is planned) |
| 6 | E7-2 `app_access` uses the same check | **non-blocking, wording** | The check covers the approval. Under A2-5, the **requester's** later call with `change_request_id` creates the key and returns it. E7-3 says what stays open, but it doesn't say whether that later call may come from a host application. | Known (A2-5 text); Inferred (risk) |

### Point 5: make it a test (for the engineers, not this PR)
Add a test like `TestOnlyTheGateSetsTheClient`: it fails if `authz.ApproveChangeRequest` has a non-test caller other than the approve handler. The rule then breaks a build instead of relying on people reading the ADR. A sentence for E7, if you want one:

> A test fails if `ApproveChangeRequest` gets a non-test caller other than the approve route (follow-up task).

### Point 6: the call that uses an `app_access` approval
Here is how it goes wrong, from the A2 text; it is not built yet:
- A script on a host page holds Alice's token. It files an `app_access` `key` request in her name.
- Bob approves it through our own application. Under A2-8 he sees the app, the scopes and "Alice", but not which application filed the request (E7-R1).
- The script then makes the A2-5 call from the host page and gets the key.

The stolen session has become a lasting app key with `records:*`, which outlives the token and Alice's sign-out. With `acl` and `setting` requests the script gets nothing it didn't already hold. Here it gets a new secret. So E7-R1 is worse for `app_access` than "Low".

**Proposed addition to E7-3** (Security should agree, since it extends AR-TICK-792-01):

> For `app_access` (A2-5), the call that uses an approval and creates or returns a key is refused through a host application, with the same `ErrApproverClient` → `403 forbidden`. It hands out a new secret, so it is not covered by "none of them widens access".

If you would rather leave A2 open, name it in E7-R1 instead: "for `app_access`, a swapped request can yield a lasting key". Then the A2 story has to decide.

## What holds
- The publication rule is met: `ADR-012-E7-approve-from-our-own-application.md` and `ADR-012-E7-explained.html` are both in the PR.
- The rejected options are right. Checking only in the route would miss a later caller (point 3). Refusing only browser clients would miss an integration holding a person's token.
- The limits E7 states (each installation's setup, old approvals, `via_client_id` only from migration `20261204100000`) are stated accurately.

I didn't review the handbook pages, the API text or the regenerated bundle; the Technical Lead has the handbook.

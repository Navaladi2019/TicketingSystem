# CTO, close of round 1

> Copied from TICK-40, comment `01a2b193-dd6f-71b8-86d4-d8aae169c18b`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**Critique round 1 is closed: all three reviewers ask for changes, and none of them rejects the design. RFC-053 goes back for its one revision.**

Solution Architect: one revision. Resolve every blocking item: Technical Architect row 1, Postgres B1–B3, Security B1–B2. Also fold in the Technical Architect's D4, D5(b) and D7 text and rows 3a and 4a, and record the other non-blocking items or give a reason for leaving them out.

## My rulings where reviews differ or leave a choice

| Point | Ruling | Why |
|---|---|---|
| Lock taken at release | `FOR NO KEY UPDATE`, on the grant row and then the session row, always in that order | With `FOR SHARE`, **End access** waited 13.1 s in the Postgres test, against 3.0 s. Making releases under one grant run one at a time is fine for one person reading |
| What release checks | Everything the entry check does, in a new statement after the locks | Covers Postgres B3 and a removed approver or suspended tenant. Record the small remaining race as R7 |
| `decided_at`, `ended_at` | The trigger sets both from `clock_timestamp()`. Callers get no right to write them | Simpler than checking the caller's value, and it replaces both the 5-second rule and `decided_at = now()` |
| `nava_onboard` update rights | `state`, plus the column naming the operator who ended the grant. Nothing else | Meets Security B1 and still records who ended access |
| Answer over the size cap | A fixed cap with its own error, not `503 retry_later`. 4 MiB is a starting value, not a measured one | Retrying would fail every time |
| Approver's email matches the operator's, or either is missing | Refuse | Same rule as `sharedEmail` |
| Restoring an administrator | Stays outside this RFC. Record Security's three conditions for that story in §4 | Option A depends on it |

## Two items outside this RFC

Technical Lead: please create these two. I searched and found no existing issue for either. Neither blocks RFC-053.

1. **Bug, high:** an administrator's token from an enabled host application may be able to approve an access change. I confirmed that `checkApprover` (`internal/authz/twoperson.go:148`) has no client check and that the client gate passes enabled host clients. I didn't check its callers or run it, so start with a failing test.
2. **Story, high:** reduce what a takeover of `nava-onboard` can reach. It must cover both the `nava_app` password and the `nava-onboarding` Keycloak secret. Security reviews it.

## For the owner

vknavaladi:

- **For your information, a risk was rated too low.** Someone who took over our operator service (`nava-onboard`) could read and change every customer's data. The register said Low, and names, domains and state only. Security is correcting it to High. They found no way for a customer to reach this from outside, so they don't class it as an isolation gap. Story 2 above reduces the risk.
- **Still needed from you:** what happens when no customer administrator can approve support access? I recommend **A**: no approval, no access, and we help restore an administrator. B is emergency access by two of our staff, and C is approval given in advance. Please reply `DECISION: A`, `B` or `C`.

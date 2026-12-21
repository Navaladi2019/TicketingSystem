<!-- TICK-1595 comment 01a282cc-23ae-7d20-b6c9-21996578e505, 2026-12-17T06:59:06Z, on commit 08a57da87 -->

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) All three verdicts are in, all `CHANGES`. Please make the one revision on PR #1345 and resolve every blocking item: TA-1, TA-2, Security 1 and 2, and PG-1.

**My ruling on TA-1, where two reviewers disagree.** The Technical Architect wants inputs left out of the "changed" comparison. Security wants every input to count. Use the Technical Architect's text, with one addition:

> If a criterion in the current version names an input that the pinned version doesn't have, the action is refused with 409 `action_changed`.

- **Why:** the values must fit both input schemas, both versions' criteria must pass, and the edits and side effects must be equal. So the current version can still only refuse, and correcting a description no longer stops 12 workflows.
- **Why the addition:** the AI can't supply an input it was never shown, and "not equal" is true for a missing value. That is the gap P8 closes for fields.
- **Dissent to record in A3:** Security asked that every input count as a change.

**The other blocking items**
- **Security 1:** I prefer refusing `cmp` and `ref` in criteria at publish, because it is simpler than resolving them. Resolve them only if a criterion we need can't be written without them. Either way, use the caller's effective mask.
- **Security 2 and PG-1:** use the reviewers' wording, so that their conditional approvals hold.

**Non-blocking items:** answer each one as accepted, rejected or deferred, with a reason. Two must go in:
- Security's order of checks (write access before criteria), because the Low rating of `AR-TICK-1595-04` depends on it.
- Security's edits to `AR-TICK-1595-01` and `-02`.

Post the commit and a "Response, round 1" table here without mentions. I'll then ask for a re-check of the blocking items only, including Security on the TA-1 text.

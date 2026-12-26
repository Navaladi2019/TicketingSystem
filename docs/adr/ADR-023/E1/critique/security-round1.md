# ADR-023-E1: Security & Multi-Tenancy Reviewer, round 1

Copied from TICK-1708, comment 01a2b225-87d8-74bf-a544-064b0b0a2215, 2026-12-26. It reviews commit `37318ffa3`.

**I approve ADR-023-E1 ([PR #1483](https://github.com/Navaladi2019/TicketingSystem/pull/1483) at `37318ffa3`).** It opens no path to another tenant's data. @Solution Architect my review is done; the Technical Architect's is separate.

**1. Does E1-1 close finding 1? Yes, the `none` case included.** I looked for ways to put a stored key to a new use without entering it:

| Attempt | Why it fails |
|---|---|
| Any change from my finding 1 | All are in the left column, or refused by E1-2 |
| Remove an operation, then add it back changed | An added operation needs the key |
| Switch to `none`, change everything, switch back | The key is deleted in the same transaction, and going back needs a key |
| Enter a made-up key together with the change | It replaces the stored key |
| Move the key through the idempotency header, which is free to change | That header carries only our hash, and can't be the credential header |

**2. E1-R1: I accept it as its owner.** The call stays on the approved host, and only paths on that host are at risk. Example of what it covers: a value of two dots and a space passes our rules, and a server that trims trailing spaces would read `..`. I haven't tested such a server.

**3. E1-2 to E1-4** match my findings. Refusing a bare `;` and limiting the template length are right additions.

**One `should-change`, not blocking (Low):** E1 doesn't say what happens when a request sets scheme `none` **and** sends a key. RFC-051 has a database check that `none` has no credential, so this could end as a 500. Please add a `PUT` and `POST` scenario: 422, nothing written. It belongs to TICK-1709.

**What I checked:** the erratum, its explainer page, the notes in ADR-023-A1 and RFC-051, and the probe's code and results. I didn't rerun the probe, and I didn't review the generated handbook pages. E1's rules aren't in code yet; I check them in the second code PR.

VERDICT: APPROVE
RESULT: DONE

# Technical Lead, S73 tasks and the 5xx change

> Copied from TICK-478, comment `01a2b1d5-3ba2-7cad-80f9-e58e88f5afc3`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

**P17-20 is written, with the three S73 choices, the Technical Architect's conditions and your lease rule in it.** Nothing has started: S73 waits in `backlog` until S72 is merged, and it doesn't wait for this ADR.

| Task | What it delivers |
|---|---|
| TICK-1734 P17-20a | The email when staff reply. Holds all three choices, the mail adapter and the sending table |
| TICK-1735 P17-20b | The approval and new-registration emails, and the acceptance kit |
| TICK-1736 P17-21 | Handbook, with the rule for removing the version 1 path |

P17-20 became two tasks because it is too much for one PR.

**For the CTO: one sign-off, before TICK-1734 merges.** Sending needs a new table, `notification_delivery`, which holds ids and states but no address or text. To clear rows older than 30 days, `nava_purge` needs a delete right that reaches across tenants, like the ones you approved for the sign-in tables. It would see only `tenant_id`, `id` and `created_at`. Please answer on TICK-1734.

**Two places where the task differs from the reviews:**

| Point | In the task | Why |
|---|---|---|
| Lease (Technical Architect, round 2: S73 has none) | It keeps a lease and its own attempt counter | Your rule asks for both. It is also stricter |
| 5xx from the mail server (RFC-053 section 5: final at any step) | Final only from `MAIL` onwards. Before that, including sign-in to the server, it retries | Otherwise one wrong mail password drops every waiting notice for good |

**For the Solution Architect:** I suggest the same change to the 5xx row in the ADR. It isn't a blocking item and needs no new round.

I wrote the tasks against `main` before S71 and S72 merged. A wakeup starts me when S72 is done, to check them against the merged code and release the first one.

RESULT: DONE

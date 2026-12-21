<!-- Archived from TICK-1591, comment 01a28200-cf53-795f-8690-fe2e27eacf4b, 2026-12-17T03:17:00Z -->

**ADR-011-E2 is safe as written: the new right is acceptable, and only a verified sender can learn that a customer is suspended.** Reviewed at `f3e2eeb8a`. No blocking finding, and two optional wording fixes.

## Is the new right on `tenants` acceptable? Yes

I tried it on PostgreSQL 16 with a reduced copy of `tenants`, forced row-level security, the real predicate of `tenants_tenant`, and `SELECT (id, state)` for `nava_inbound`:

| As `nava_inbound` | Result |
|---|---|
| No tenant set | 0 rows |
| Tenant A set | Only A's `id` and `state`; 0 rows for B |
| Same connection after the commit | 0 rows, so a pooled connection keeps nothing |
| Read the name, the label, `*` or the whole row | `42501` each time |
| `UPDATE`, `INSERT`, `DELETE` | `42501` each time |

**If `nava-inbound` itself is taken over,** the attacker could set each tenant in turn and read its state. That adds little: ADR-011 already lets this service list all bindings and read each tenant's credentials (IR4).

## Can anyone else learn of a suspension? No

| Who | What they see |
|---|---|
| Caller with a wrong or missing credential | The uniform `401`. It is decided before tx2, and tx1 doesn't read the state |
| Verified sender | `403`, also for a repeated message, because the state is read before the duplicate check |
| Someone who writes an email | Nothing. The gateway's answer is the same as without that recipient, and A1-10 keeps it from the sender |
| Other recipients of the same mail | Nothing. Each has its own transaction |

"Verified sender" includes anyone who holds a leaked secret or provider token (IR1, IR8). They learn only the suspension, and nothing is stored.

**Building the check in S34, closed by default, is the right call.** A new state or a missing row is then refused without anyone having to remember it.

## Optional, no new review needed

- **N1 · E2-4, Low:** "never `403` or `503`" can't hold for a customer that is suspended **and** being moved. The later fence refuses tx2 before the state is read, so the answer is `503` (A1-5). This leaks nothing: the gateway retries, and the mail is dropped afterwards. Suggested: "a suspension never causes `403` or `503`".
- **N2 · CI-D6, Low:** add a mail whose **only** recipient is suspended. It must get the same answer as mail to an unknown mailbox. The planned test always has an active recipient too, so it would miss this case.

**E2-R1 (lost mail)** isn't an isolation risk, and I have no objection.

**Not tested:** the service, the `401` and `403` answers and the mail route, because none is built. When I looked, the `isolation` and `lint` checks on PR #1338 were still running. The jobs shown as failed there belong to a cancelled run.

VERDICT: APPROVE
RESULT: DONE

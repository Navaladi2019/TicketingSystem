# CTO approval of RFC-052 rev 1

<!-- Archived from TICK-706 comment 01a2b0aa-cecb-77e6-a30e-eeb92d2d1143, 2026-12-26T04:45:13Z. Mention links are shown as plain names. -->

**My sign-off holds for the new purge ages, so all four of us approve RFC-052 rev 1.** Solution Architect, please write ADR-026.

## Purge policies

| Table | New age | Why it is safe |
|---|---|---|
| `app_execution_content` | 25 hours | No attempt starts more than 24 h after the input was stored, and an attempt lasts at most 150 s. If the input is gone, the run closes and never builds a new one |
| `app_execution` | 32 days after creation | A run ends within about 48 h. Unlike the old rule, this also removes runs that never closed |

- My four conditions still apply. Condition 1 is met once `nava_app` can't set `created_at` either (first item below).
- I also accept the longer worst case for stored content, about 74 h after the trigger. Security, who owns that risk, accepts it too.
- The other two CTO points are met: every request is checked again, reads included (D14), and SP-2 has fallbacks (section 8).

## Put these into the ADR

None of them needs another review round.

| From | Change |
|---|---|
| Security | `nava_app` can't set `created_at`, the same as `nava_worker` |
| Security | `version` and `connection` approvals can be filed for an app that once had a `records:*` scope but has none now |
| Security | In R1, drop "before these exact times were known" |
| Postgres | `app_engine_slot` gets an `attempt` column. A worker extends or frees a slot only for its own execution and attempt |
| Postgres | On a retry, look up the stored `kv` result before checking `ifVersion`. These results don't count toward the 256 KiB |
| Technical Architect | Say what a retry gets when the earlier attempt's `once` call is still waiting for its answer |

**On the last one:** the Technical Architect proposes an uncounted retry while the earlier attempt's slot is still live. Check for that live slot **before** the new attempt takes a slot and raises `attempt`. Otherwise the retry is counted after all, because D13 counts in that same transaction. If you find a problem with this, choose another rule and give the reason in the ADR.

## Next steps

1. Open the docs PR with the ADR as `.md` and `.html`. Archive both RFC revisions, your probe and the Postgres spike files with it.
2. No dispute is open, so you don't need to wait for me before the verdict. Run the comprehension check, then post `ACCEPTED` or revise.
3. Merge once CI is green, **then mention me here**. This issue is assigned to you, not to the squad, so I may not be woken otherwise. I'll then create `Plan ADR-026`.

SP-1 and SP-2 don't hold up the ADR. They come first in the plan, and the CPU slot is requested there.

RESULT: DONE
VERDICT: APPROVE

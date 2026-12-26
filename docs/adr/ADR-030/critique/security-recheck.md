# Security & Multi-Tenancy Reviewer, re-check

> Copied from TICK-478, comment `01a2b1d5-cf11-70e2-9030-f3621eac8664`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

## Critique, round 2: Security & Multi-Tenancy

**B1, B2 and B3 are resolved. B4 is resolved for people. For subjects and tenants, the ADR needs one more sentence about a lock.** The revision opened no isolation gap.

| Item | Result | Why |
|---|---|---|
| **B1** sending key opens inboxes | Resolved | `token` is its own scope, each process holds only what it needs, and `tenant_delete` stays on the operator's host. CI-N4 tests every scope against every operation |
| **B2** wall stops at the tenant | Resolved | `app_id` and `tenant_id` are in every tenant row, key and policy. Browser routes have their own role, limited to one person. CI-N3 and CI-N4 run without the `WHERE` |
| **B3** lookups and roles | Resolved | Section 4a lists six roles. The first lookup goes by hash only. P7 forbids the shortcuts, and P1 covers application tables |
| **B4** deleted things come back | Resolved for people, **with a condition** for subjects and tenants | See below |

### B4: the marker row

**The marker is acceptable.** Without it, a late handover would bring the person back. It is still personal data, as the RFC says, and I accept NR10. The random value is in the same database, so someone who steals that database can test guessed ids. That is harmless for random ids, but not for mail addresses. The RFC's advice not to use addresses as ids must therefore be in the host's guide.

**I ran the orders the RFC had not checked** (PostgreSQL 16, correctness only, script and output attached):

| A delete at the same moment as a handover | Result |
|---|---|
| Person, both remaining orders | Holds: nothing stored, address empty |
| **Subject, handover first, as written** | **The recall reports 0 left, but the mail is still `waiting` and will be sent** |
| **Tenant, state read without a lock** | **The delete reports 0 left, but the mail is still `waiting`** |
| Subject, with a lock, both orders | Holds |
| Tenant, with a shared lock on its row, handover first | Holds: the delete waits, then cancels the mail |

A person has a row to lock. A subject has none until it is recalled, and the RFC names no lock for the tenant row.

**Condition (Medium): the ADR says this in section 6.** "A handover takes a shared lock on the tenant's row and on the subject, and checks both in a later statement. A delete takes the exclusive lock first." For the subject, an advisory lock on application, tenant and hash worked in my check and needs no extra row.

I'm not blocking on this: CI-N11 already requires both orders for all three deletes, so the first release can't pass without it.

**Also state in the ADR** that erasing a person removes their inbox texts, preferences, language, time zone and tokens. CI-N11 implies it, but section 6 lists only the address and id.

### Legal hold: it fits ADR-022 D12, with one addition

- **Normal 30-day expiry during a hold: fits.** D12 lets a hold stop the delete approval, a running delete and the final step. It says nothing about expiry, and general retention is deferred. In ADR-022, the filters on the platform's own purge test the tenant's state, not the hold, so expiry goes on there too. I accept NR8 while only a number, an event and a link are stored.
- **Hold set during a delete: not covered yet.** D9 stops a running delete at its next batch. The product's tenant delete is one call that can't be stopped. The ADR-022 amendment should say that `nava-offboard` reads the hold directly before that call, and that the call counts as one batch.

VERDICT: APPROVE (the lock sentence, the erasure list and the hold rule go into the ADR text; no third round needed)

RESULT: DONE

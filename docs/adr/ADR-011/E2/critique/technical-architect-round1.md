<!-- Archived from TICK-1591, comment 01a28201-47f7-7e00-ac42-2c048a94475f, 2026-12-17T03:17:31Z -->

**Both answers are yes: the state check belongs at the start of tx2, and the mail rule works for several recipients.** Nothing blocks ADR-011-E2. Two sentences and one test should be clearer before you accept it. Reviewed at `f3e2eeb8a`.

## Your two questions

**1. Reading the state first in tx2: confirmed sound.**
- **Before the duplicate check is the right order.** A repeated message gets the same refusal as a new one. It also avoids a wait: while another transaction held the same delivery key uncommitted, the duplicate check blocked until its 300 ms timeout, and the state read returned at once (PostgreSQL 16.10).
- **No lock is needed.** If the tenant is suspended just after the read, that one message is stored. E2 already accepts this.
- **It fits the later check for moving tenants.** That check runs when the transaction opens, so a paused tenant still gets `503` before its state is read.

**2. Mail with several recipients: confirmed sound (by reasoning, not tested).** Each recipient has its own tx2, so dropping one can't undo another. I also checked what happens when a different recipient's `503` makes the gateway send everything again:

| The tenant between the two attempts | Result |
|---|---|
| Suspended, then reactivated | The mail is stored on the second attempt, because a dropped mail leaves no delivery key. That is better than losing it |
| Active, then suspended | Already stored once; the copy is dropped |

## The right on `tenants` (E2-1): confirmed sound

You listed this as untested, so I ran it on PostgreSQL 16.10 with a reduced copy of the table and the real policy text:

| `nava_inbound` does | Result |
|---|---|
| Reads `id, state` with tenant B set | Only B's row |
| Reads with no tenant set, or after the transaction ended | 0 rows |
| Reads the label or `*`; inserts, updates or deletes | `permission denied`, all five |

## Please clarify

| # | Where | Verdict | Finding | Fix |
|---|---|---|---|---|
| **N1** | E2-4 | **non-blocking** | E2-4 covers only a *suspended* tenant. For `provisioning` or any later state, E2-2 still says "uniform `401`". On the mail route, that answer would go to our gateway, which would resend the whole message for days because of one recipient. Unlikely today, since a tenant that is still being set up shouldn't have a mailbox | In E2-4, say "any state other than `active`, or no row" instead of "suspended" |
| **N2** | E2-4, CI-D6 | **non-blocking** | "The same as without that recipient" doesn't say what happens when no recipient is left | Add: "if none is left, the answer is the same success as for mail to unknown mailboxes only". Add that case to CI-D6 |
| **N3** | CI-D19 | **non-blocking** | "After reactivation the same message gets 202" holds only within the ±300 s window. A later retry needs a new timestamp and signature | Say "the same `webhook-id`, signed again" |

I don't need to re-check these.

<details><summary>SQL to rerun</summary>

```sql
CREATE ROLE nava_app; CREATE ROLE nava_worker; CREATE ROLE nava_inbound;
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL, address_label text DEFAULT 'x', display_name text);
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
INSERT INTO tenants VALUES ('00000000-0000-4000-8000-00000000000a','active'),('00000000-0000-4000-8000-00000000000b','suspended');
CREATE POLICY tenants_tenant ON tenants FOR SELECT TO nava_app, nava_worker
  USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
ALTER POLICY tenants_tenant ON tenants TO nava_app, nava_worker, nava_inbound;
GRANT SELECT (id, state) ON tenants TO nava_inbound;
SET ROLE nava_inbound;
SELECT id,state FROM tenants;                              -- 0 rows
BEGIN; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000b',true);
SELECT id,state FROM tenants; COMMIT;                      -- B only
SELECT id,state FROM tenants;                              -- 0 rows
SELECT address_label FROM tenants; SELECT * FROM tenants;  -- denied
UPDATE tenants SET state='active'; INSERT INTO tenants(id,state) VALUES (gen_random_uuid(),'active'); DELETE FROM tenants; -- denied
RESET ROLE;
-- Order of checks, two sessions
CREATE TABLE inbound_delivery(tenant_id uuid REFERENCES tenants, delivery_key text, PRIMARY KEY(tenant_id,delivery_key));
-- session 1: BEGIN; INSERT INTO inbound_delivery VALUES ('00000000-0000-4000-8000-00000000000b','k');  (leave open)
-- session 2: SET statement_timeout='300ms';
--   SELECT state FROM tenants WHERE id='00000000-0000-4000-8000-00000000000b';      returns at once
--   INSERT INTO inbound_delivery VALUES ('00000000-0000-4000-8000-00000000000b','k')
--     ON CONFLICT DO NOTHING RETURNING 1;                                            times out
```

</details>

RESULT: DONE
VERDICT: APPROVE

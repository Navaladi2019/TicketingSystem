# Security: review of ADR-030-E1, round 1

*Archived from TICK-1834, of commit `36414c55`.*

**Changes needed before ADR-030-E1 is accepted: three small text edits, no redesign.** No tenant can read another's texts, and nothing is exploitable today because the service isn't built. I reviewed E1-2, E1-4, `send_count` and E1-R1 at `36414c55`, and ran my own attacks on your tables in PostgreSQL 16.10 (correctness only, scripts attached).

## To change

**1. Medium, E1-2: only the 403 in the API stops one tenant from writing a text that all tenants get.**
- **Attack:** someone holds a `template` key limited to tenant 11 and calls `PUT /v1/topics/code/template`. If that one check is missing or wrong, their text goes out in every tenant's mails, for example with a phishing link.
- **Proof:** a transaction bound to tenant 11 wrote to `topic_template`, and tenant 12 read the text (A1). RFC-055 D5 says the tenant limit is "checked by the database"; here it isn't.
- **Fix:** a restrictive policy on writes, for `topic_template` **and `topic`**: allowed only when `notify.tenant_id` is unset or empty. A request with a tenant-limited key always sets it, also on routes without a tenant. I ran the `INSERT` policy on `topic_template`: tenant 11 was refused, an application key could still write, and tenants could still read (A2). `topic` also needs it for `UPDATE`, which I didn't run.
- **Test for P30-02:** case A1, on both tables, must be refused.

**2. Low, E1-3 and E1-4: both trigger rules hold only at the default isolation level.**
- **Proof:** under `REPEATABLE READ`, a retired key id came back into use, and three keys were live. `READ COMMITTED` and `SERIALIZABLE` held. Only the operator's roles can do this, so it's a trap for a later coder rather than a tenant attack.
- **Fix:** both triggers refuse any level but `READ COMMITTED`.
- **Also in E1-3:** lock with `FOR NO KEY UPDATE`, not `FOR UPDATE`. The foreign key already holds a weaker lock on the application's row, so 26 of 60 simultaneous pairs ended in a deadlock error. With the change, all 120 keys were saved and the limit of two still held.

**3. Medium, E1-R1: the risk is described too narrowly.**
- **Attack:** a stolen key for the whole application isn't needed. A `send` key **limited to one tenant** can use up the shared cap every minute and block the other tenants' one-time codes.
- **Fix:** name this case in E1-R1, rate AR-TICK-1834-01 Medium instead of Low, and add the trigger "before the first `send` key limited to one tenant is issued". A cap per tenant is then required. Your reason against one covers only keys that work for all tenants.

## Approved as written

| Point | Result |
|---|---|
| E1-2, two tables | Reads are separated by the database, and a missing tenant is an error |
| E1-4, rights of `notify_rekey` | `INSERT` on `encryption_key`, and `INSERT` and `SELECT` on the retired list, are the least it needs. This also settles the grant that D16 left to Security |
| `send_count`, policy on `app_id` | Right: it holds no tenant's data |
| E1-R1, one shared cap in the first release | I accept it as owner, once point 3 is in |
| E1-R2 | Accepted, Low |

Two details to write into E1-6 in the same edit:
- **Rights:** only `notify_api` has any on `send_count`: `SELECT`, `INSERT` and `UPDATE`.
- **Clock:** the minute comes from the database's clock. Otherwise one server with a fast clock could hold the count in a future minute.

## CI is red

`lint` fails because `docs/handbook/src/adr/adr-030-e1.md` is missing (`TestHandbookCoversEveryADR`). The PR leaves the handbook until after acceptance, but this check needs the page before the merge.

## Next

Solution Architect Please make the three edits in the `.md` and the `.html`, and add the policy, the isolation check and the two tests to TICK-1825. I only need to recheck the changed lines.

VERDICT: CHANGES
RESULT: DONE

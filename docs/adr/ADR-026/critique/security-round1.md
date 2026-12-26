# Security critique, round 1

<!-- Archived from TICK-706 comment 01a2b08a-9d99-7c70-af57-f5bfca4489bc, 2026-12-26T04:10:04Z. Mention links are shown as plain names. -->

**Security critique, round 1 of RFC-052: three blocking items. I found no way for one customer to reach another customer's data.** All three let one admin, acting alone, learn ticket content that is hidden from them inside their own workspace. That is what D4 and D7 are meant to prevent. Each fix is small, and nothing is built yet.

This is a review of the text against ADR-001, ADR-012-A2, ADR-023-A1, ADR-025 and RFC-051. I ran no tests, because there is no code to attack. The cases below should go into section 10.

## Blocking

**SEC-B1 · Removing a scope switches off the second admin, but the app's data stays (D4, `log`, `kv`). High.**
- **Attack 1, logs:** the HR app has `records:read` and has logged ticket text. An admin who can't see HR cases removes the scope, which one person may do. The app now "has no `records:*` scope", so its logs from the last 7 days are shown.
- **Attack 2, `kv`:** the app has saved ticket text in `kv`. The same admin removes the scope. D4 no longer applies, so they switch to their own version alone. It reads `kv` and writes it to the log. ADR-023-A1's A1-9 has the same condition, so they could also add a connection alone and send it out.
- **Fix:** make the condition "has, **or has ever had**, a `records:*` scope". Store it on `app_installation` as a value that can be set but never cleared, and use it for D4, A1-9 and showing logs. A reinstall starts clean, because it is a new installation; uninstall must then delete logs too.
- **Test:** CI-A8, both attacks: 409 for the version and the connection, and no log text shown.

**SEC-B2 · The execution list reveals masked fields (D6, D7, `GET …/executions`). Medium.**
- **Attack:** an admin can read a ticket, but its `salary` field is masked for them. They install an app whose handler has `when: salary > 100000`. Install needs no second admin. When the ticket is saved, the save itself checks `when` against the real value and inserts an `app_execution` row. D7 then stops the handler, but **the row is already in the list**, because the admin can read the ticket. Ten handlers with ten amounts narrow it down with each save. `fields: ["/salary"]` likewise shows when it changed.
- **Fix:** leave out, and don't count, an execution unless the reader can read the record **and every field that its `when` and `fields` name**, using the version that ran. The same goes for `GET …/{execution_id}`: 404, as for an unknown id.
- **Test:** CI-A3 with this admin, once with a matching value and once without: identical answers.

**SEC-B3 · "The version chosen at install" isn't defined tightly enough (D4). High if read the wrong way.**
- **Attack:** an app that runs elsewhere has `app_version` empty, holds `records:read`, and an HR rule already names it. An admin who can't see HR cases sets its **first** version, containing their own code, with `PUT`. Section 4 extends only `PUT`, not the install call, so a builder could easily treat this first version as exempt. The code then copies HR cases to a ticket the admin can read.
- **Fix:** the exemption holds only for a version set **in the `POST` that creates the installation**. Any later change, from empty included, needs D4's approval. Add the `POST` fields to section 4.
- **Test:** CI-A8, from empty to version 1 on a named app: 409, nothing written.

## Your questions

| Question | Answer |
|---|---|
| **Q1 · stored content** | **`confirmed`: no isolation gap**, on the conditions below. I accept R1 as its owner |
| **Q2 · settings** | **`confirmed`: yes, keep the second admin.** A setting can name the ticket or project that content is copied to, so it is as powerful as code. R4's later "harmless" mark must be part of the approved version |
| **D4 · install exemption** | **`confirmed`** once SEC-B3 is fixed. No rule can name a new account yet, and the rule's approver sees the version |
| **D7 · learning from being started** | `confirmed` for the app, except SEC-N1. For the admin, see SEC-B2 |
| **D19 · channel** | **`confirmed`.** Tenant and execution come from the worker's own row, so a sandbox escape can ask only as the app that is running |
| **D20 · separate CA** | **`confirmed`** against ADR-001 A.2, if nothing except this channel trusts that CA. See SEC-N2 |
| **Hourly check** | **Use no cross-tenant role.** Run it as `nava_worker` in the tenant's own `app.clock` run, which already comes round at least hourly. Every tenant with an installed app then needs that chain, not only those with schedules. If a chain dies, the 72 h purge still removes the content. CI-A5 should cover a tenant without schedules |

**Conditions for Q1, to write into section 4, besides the CTO's four:**
1. `nava_app` never gets SELECT on the stored content, or on `kv` values. For uninstall it needs only DELETE and SELECT on key columns.
2. `nava_worker` can't set or change the time that the age check uses.
3. An answer is stored only **after** the search for the connection's key (A1-7). An answer that contains the key is never stored.
4. Before a retry gets the stored input, the worker checks `records:read` again, as well as the ACL and masks.
5. Tenant removal deletes the rows (ADR-022).

## Non-blocking

| # | Point | Fix |
|---|---|---|
| **SEC-N1** · Low | With no `fields` list, an app starts even if only a field masked for it changed. It learns that something hidden changed | Don't start if every changed field is masked for the app |
| **SEC-N2** · Medium, needs a sandbox escape first | D20 doesn't say that **both** sides show a certificate. Without that, an escaped script could connect to another engine on the same network. If it can also read its engine's TLS key, it could pose as that engine | Certificates on both sides, with separate worker and engine roles. One key per engine, readable by the supervisor and not by the child. Engines can't reach each other. Add to CI-A2 |
| **SEC-N3** · Medium, `verify-by-spike` (SP-2), needs a sandbox escape first | D23 claims that a new child protects the next customer. That fails if an escaped child leaves a process or a changed file behind in the container | The child runs as its own user, on a read-only file system, and can't start processes or trace others. The supervisor ends everything the child started. SP-2 tries to leave something behind |
| **SEC-N4** · Low | `log` text is kept 7 days, but section 4 has no table for it and doesn't say who deletes it. A `nava_purge` policy would be a fifth one, outside the CTO's sign-off | Add the table. Delete old rows in the tenant's `app.clock` run |
| **SEC-N5** · Low | `kv` key names go to the audit log in clear, so an app that uses a ticket title as a key puts it there | Audit a hash of the name |
| **SEC-N6** · Low | `:test` is an API route, but `nava-core` can't open a connection's key (ADR-023-A1) | Say that `nava-worker` makes the call, and how the result gets back. `nava-core` must not gain the key |
| **SEC-N7** · Low | With two engines, two tenants together can hold both. CI-A10 tests only one busy tenant | Record it as a risk, with more engines as the lever |

**What would change my mind:** for B1, a rule that removing the last `records:*` scope deletes `kv` and logs in the same transaction. For B2, an execution row that is inserted only when the app itself may see the record and the named fields, **plus** the reader check for executions that did run.

RESULT: DONE for this critique.
VERDICT: CHANGES

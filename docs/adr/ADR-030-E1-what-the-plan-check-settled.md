---
type: adr-erratum
id: ADR-030-E1
title: "Erratum E1 to ADR-030: keys, shared texts, the sending cap, links, and mail without TLS"
status: ACCEPTED
date: 2026-12-27
accepted: 2026-12-27 (Solution Architect verdict, TICK-1834, PR #1501)
issue: TICK-1834
rfc: "none (settled in the plan check, PLAN-030 C1 to C5 and D-30-11, on TICK-1791)"
supersedes: none
amends: "[[ADR-030-notification-product]] D4, D5, D11, D14, D16, D17, NR1 and the API scenarios; RFC-055 sections 4a and 8"
evidence: "docs/adr/ADR-030/E1/spikes/README.md"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES on E1-2, E1-3, E1-4 and E1-R1, re-check APPROVE; accepts E1-R1 and E1-R2 as owner)"
---

# ADR-030 erratum E1: what the plan check settled

**Status: ACCEPTED, 2026-12-27** by the Solution Architect, after one revision, the approval of the Technical Architect and the Security & Multi-Tenancy Reviewer, and the comprehension check.

**What changes:** seven details in the design of our planned notification service, which sends emails and fills inboxes for other applications. They cover how encryption keys are replaced, who may create the keys with which applications sign in, message texts that all customers of an application share, a limit on how much one application may send, links in messages, and when an email may travel unencrypted.
**Why:** checking the delivery plan showed that the design left these open or said something else. Its text wins over the task texts, so an engineer who follows it would undo what was settled. One planned database table would even have let one customer's texts be read by another.
**What you'll see when it's done:** nothing yet, because the service isn't built. In the finished service, an application above its limit is told to try again later, and the service refuses to start if it would send email unencrypted to another machine.

**Codes used below:**
- **[ADR-030](ADR-030-notification-product.md)** = the design of the notification service; **D*n***, **P*n***, **NR*n*** and **CI-N*n*** are its decisions, ground rules, risks and tests. **[RFC-055](ADR-030/rfc/RFC-055-notification-product.md)** = the proposal behind it; its sections 4a, 5, 6, 7, 8 and 10 are binding. **PLAN-030** = its delivery plan; **C1 to C5** and **D-30-11** are points in it. **P30-*n*** = a task of that plan. **SP-1** = the speed test before the scheduler is built.
- **Application** = a program that uses the service, our ticket platform is the first. **The host's guide** = the manual for developers of such applications. **Subject**, among locks = the thing a notification is about, such as one ticket. **Event** = one thing that happened in an application. **Delivery** = one message to one person by mail or inbox. **Tenant** = one customer of an application. **Topic** = a kind of notification. **Template** = a topic's text, with gaps for values. **Handover** = an application giving an event and its people to the service. **Entry** = one person's part of a handover. **Secret topic** = one for one-time codes and reset links.
- **API key** = what an application's server signs in with; its **scopes** say what it may do (`send` = hand over events, `template` = change texts), and its **tenant limit**, if it has one, ties it to one tenant. **Encryption key** = what stored texts are encrypted with; `encryption_key` lists the ids in use.
- **`serve`**, **`work`**, **`migrate`** = the service's commands for the API, for sending, and for changing the database. **Operator** = whoever runs an installation. **`notify_owner`**, **`notify_api`**, **`notify_worker`**, **`notify_rekey`** = database roles: owner of the tables, API, sending, change of encryption key. **Policy** = the rule by which the database hides rows; a **setting** (`notify.app_id`, `notify.tenant_id`) tells it for whom. **Loopback** = the address by which a machine reaches itself.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 and the product's P1–P8 instead: all hold. E1-2 repairs a breach of I1 (tenants apart) in the plan's first text; ADR-030 itself had no place for shared texts.

## Decision

| # | Decision | Corrects |
|---|---|---|
| **E1-1 · operator commands** | `notify_owner` is used by `migrate` **and by `notify app create`, `app key new` and `app key revoke`**, on the operator's host only. No running service has its password. These commands set `notify.app_id`, so forced row security binds them too; a new application's id is taken from its sequence first. Creating and revoking a key each write one log line, ids only. | RFC-055 4a, "`migrate` only" |
| **E1-2 · shared texts** | A text can be shared by all tenants of an application: `PUT /topics/{key}/template`, scope `template`. **Two tables.** `topic_template` holds shared texts, belongs to the application and has no tenant column. `tenant_topic_template` holds a tenant's own texts, with `app_id` and `tenant_id` in every key, foreign key and policy; a query on it without both settings is an error. **Order:** first the exact language, then its base language, then the default (`en`, unless the operator sets another for the installation); at each step the tenant's own text comes before the shared one. Neither table is encrypted, and both follow the rules for templates: gaps take values and nothing else (D11), and a secret topic's subject has no gaps (D17). **Only the application writes for everyone:** an API key with a tenant limit gets 403 on shared texts and topics, **and the database refuses it too.** Sign-in with such a key always sets `notify.tenant_id`, also on routes without a tenant. On `topic` and `topic_template`, a restrictive policy lets `INSERT` and `UPDATE` through only when that setting is absent or empty. It has only a `WITH CHECK`, so a refused update is an error and not "0 rows". | D4, D11, D16; API table |
| **E1-3 · two valid keys** | "Two valid at once" counts API keys that aren't revoked and have the **same application, the same set of scopes and the same tenant limit** (none is a value too). **A unique index enforces it:** each key has a `slot`, 1 or 2, and `(app_id, scopes, tenant_id, slot)` is unique among keys that aren't revoked (`NULLS NOT DISTINCT`). `app key new` takes the lowest free slot. If another command took it first, it looks once more; if none is free, it fails. A CHECK keeps `scopes` sorted, without repeats and not empty. This holds at every isolation level and locks nothing on the application. | D5, which says only "two valid at once" |
| **E1-4 · adding an encryption key** | `notify_rekey` also gets `INSERT` on `encryption_key`, used by `notify key add <id>`. It still can't change a row there. **Every id ever added is kept in `encryption_key_used`,** with the id as its primary key. A trigger after the insert writes it there, with the caller's rights. So adding an id again is an error, while its delete is being committed and at any later time. `notify_rekey` has only `INSERT` on that table, and no other running role has any right. | D16, which left to the first task which role adds the row |
| **E1-5 · link and name** | `link` is a reserved, optional value in a person's entry. Allowed: an `https` address with a host, or a path on the application's own site, which starts with exactly one `/`. Anything with a backslash or a control character is refused, and so is `//host`, which browsers read as another site. Otherwise the whole handover is 422, and the answer doesn't repeat the value. It is encrypted with the rest of the entry. **A template has a `name` per language,** which people see when they mute a topic. It is plain text, and a gap for a value in it is 422. | RFC-055 8 |
| **E1-6 · the sending cap** | Above the cap, a handover answers **429 with `Retry-After` and writes nothing.** Details below. | API table, which has no 429; NR1, which names a cap but no answer |
| **E1-7 · mail without TLS** | Every mail needs TLS 1.2 or later with a verified certificate, secret or not. **One exception, for ordinary mail only:** the operator sets TLS to `none`, and the mail server's address is loopback (`127.0.0.0/8` or `::1`). A name counts only if every address found for it is loopback. `serve` and `work` check this at start and refuse to run otherwise, also if a mail user or password is set together with `none`. `work` checks again **at the moment it connects, on the address it connects to** (in Go: `net.Dialer.Control`), not by looking the name up separately, because the answer could change in between. If that address isn't loopback, nothing is sent, and the outcome is `retry` with an alert. With this setting a secret isn't sent: `retry` with an alert until it expires, as D17 says for any missing TLS. No setting accepts a certificate that can't be verified. | D14 and D17, which settle TLS for secrets only |

### The sending cap (E1-6)

- **What counts:** people who are new to an event. A repeated handover with only known people is never refused for the cap.
- **Where:** a table `send_count`, one row per application: the current minute and the number so far. It is under forced row security on `app_id` and holds no tenant's data. `notify_api` can't count the deliveries themselves, because it sees one tenant at a time. A count in memory would give each `serve` process a cap of its own.
- **When:** in the handover's transaction, as its **last** statement, after the locks of D12 (tenant, subject, people, deliveries, texts). Above the cap the transaction is rolled back, the count included.
- **Why it can't deadlock:** whoever holds this row waits for no other lock until the commit. Two rules keep that true. `notify app create` creates the row, so a handover only updates it and no foreign key is checked. And no table that a handover writes has a deferrable constraint or a deferred trigger, which would run after the last statement. If the row is missing, the handover fails; it is never let through uncounted.
- **Rights:** `notify_api` has `SELECT`, and `UPDATE` on the two counting columns. No other running role has any. `UPDATE` alone isn't enough, because the statement reads the count.
- **The clock** is the database's: `date_trunc('minute', statement_timestamp())`. The stored minute never goes back. `Retry-After` comes from the same value.
- **How much:** one number per installation, for every application, set by the operator. It has a default and can't be switched off. **Less than 100 is refused at start,** because one handover may name 100 people and would otherwise never get through. There is no upper limit: the operator may raise it as they need. P30-08 proposes the default, and Security reviews it.
- **A minute, not an hour:** after a single burst, one-time codes wait for a minute at most. Someone who uses up the cap again every minute can hold them up for longer (E1-R1).
- **The caller tries again** after the seconds in `Retry-After`, which last until the next minute. 429 is never final. Each refusal raises a metric and writes one log line per application and minute, ids only.
- **The cost:** handovers of one application wait for each other from this statement until their commit is on disk. **Not measured.** The speed test SP-1 gets one more mark, which can't reopen D3 (PostgreSQL as the scheduler): one application, 16 callers at once, one person per handover, at least 300 handovers a second with a p95 of at most 50 ms (proposals until measured).
- **If it misses that mark:** several rows per application instead of one, chosen by a hash of the tenant, each with an equal part of the cap. A tenant then reaches only its part, and the cap must be at least 100 per row. P30-08 then checks that at start.

## Evidence

[Checks on PostgreSQL 16.10](ADR-030/E1/spikes/README.md), correctness only. The first draft was attacked by both reviewers; the last column is this text.

| Rule | What went wrong without it | With it |
|---|---|---|
| E1-2, two tables | A query without `WHERE` returned another tenant's text | Only the tenant's own and the shared texts. Reading `tenant_topic_template` without a tenant is an error |
| E1-2, restrictive policy | A transaction bound to tenant 11 wrote a text that tenant 12 then read | Insert and update refused, on both tables; reading still works |
| E1-3, unique index | The first draft's trigger let three keys live under `REPEATABLE READ`, and 26 of 60 simultaneous pairs ended in a deadlock | Two at `READ COMMITTED` and `REPEATABLE READ`; all 120 keys of the pairs saved |
| E1-4, ids kept when added | With the first draft's trigger, a deleted id came back under `REPEATABLE READ` | Refused at both levels |
| E1-6, update only | The first insert of a count waited 2 s for a lock on the application | The update didn't wait. Two tenants at once, together above the cap: one was refused and saved nothing |

**Not verified:** E1-1, E1-5 and E1-7 are reasoned, not run. Their tests come with the code. No speed was measured.

## Tests

| # | Test | Task |
|---|---|---|
| 1 | Every case of the evidence table, on the real tables, PostgreSQL 16 and the newest supported version, at `READ COMMITTED` and `REPEATABLE READ`. The key tests must fail when the unique index or the primary key is dropped. A tenant's transaction that writes `topic` or `topic_template` is refused, by insert and by update | P30-02 |
| 2 | A list of deferrable constraints and deferred triggers on the tables a handover writes: empty. Rights on `send_count` and `encryption_key_used` as above | P30-02 |
| 3 | `notify app key revoke` with another application's id changes nothing and fails. One log line for each key created or revoked | P30-04 |
| 4 | Which text is used: every combination of own and shared, exact, base and default language. A tenant never gets another tenant's text | P30-10 for mails, P30-14 for names and inbox |
| 5 | `link`: `https://a.example/x` and `/x` are accepted. `http:`, `javascript:`, `//a.example`, `/\a.example`, `https:` without a host, and a line break are 422, and nothing is stored (adds to CI-N14) | P30-08 |
| 6 | A cap below 100: `serve` doesn't start. Two handovers at the same moment, together above the cap: one is 429 and leaves no row. The same one succeeds in the next minute. A repeat of an accepted one isn't refused while the cap is reached | P30-08 |
| 7 | TLS `none`: an address that isn't loopback, a name with one loopback and one other address, or a password: `serve` and `work` don't start. A name that is loopback at start and another address at the next connection: nothing is sent | P30-09 |

**API scenarios added or changed**

| Operation | Scenarios |
|---|---|
| `PUT /topics/{key}/template` (new) | 200 with the version; the same text again makes no new version; 401 without or with a revoked key; 403 without the scope `template`, and for a key with a tenant limit, which the database also refuses if that check is missing; 404 for an unknown topic and, with the same answer, for another application's; 422 for a template that does more than insert values, a gap in `name`, or, on a secret topic, a gap in the subject; 422 writes nothing |
| `PUT /tenants/{t}/topics/{key}/template` | As in ADR-030, and 422 for a gap in `name` |
| `POST /tenants/{t}/events` | Also 422 for a wrong `link`, and 429 above the cap; both write nothing |

**For tasks already written:** P30-02 takes E1-2, E1-3, E1-4 and `send_count` (its text is updated). P30-04: `app create` adds the row in `send_count`, `app key new` picks the slot, sign-in sets the tenant for keys with a limit, and a gap in `name` is refused. SP-1 gets the new mark. P30-08, not written yet, takes E1-5 and E1-6. P30-09 checks the address when it connects. P30-03's commands stay as they are.

**Mail in tests:** a catcher in another container isn't on loopback. Tests put it into the same network namespace (`network_mode: "service:<the notify container>"`), or use TLS with a test certificate authority.

**The host's guide says:** use a full `https` link if the topic sends mail, because a path means nothing in a mail program.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E1-R1 (Medium) | The cap is shared by all tenants of an application. A busy tenant, or a stolen `send` key, can use it up every minute and hold up the others' handovers, one-time codes included, until the key is revoked. **A key limited to one tenant is enough for that,** so one tenant could block the others. In the first release our platform is the only application and uses no such key | Security & Multi-Tenancy Reviewer | **Before the first `send` key limited to one tenant is issued:** a cap per tenant is then required. Also: a 429 that no attack or fault explains, or a second company is served |
| E1-R2 | Whoever has `notify_owner`'s password can create an API key for any application. It exists only on the operator's host, and that role owns the tables anyway | Security & Multi-Tenancy Reviewer | Someone other than the operator needs to create keys |

## Rejected options

| Option | Why |
|---|---|
| One table with an optional tenant | A forgotten `WHERE` shows another tenant's texts, and a column that can be empty can't be in the primary key |
| One table with a policy that lets through "no tenant or mine" | The runner-up: it keeps tenants apart too. But a missing tenant setting would have to be allowed for shared texts, so it would no longer be an error everywhere, and one wrong policy would open both |
| Copy a shared text to every tenant | Each change would be written once per tenant, and new tenants would start without texts |
| Two keys per application, whatever their scopes | Our ticket platform needs five, one for each service that holds one |
| A role of its own for creating API keys | One more password on the same host, held by the same person |
| Count the cap in memory, or by reading deliveries | See E1-6 |
| A cap per tenant now | It wouldn't stop a stolen key that works for all tenants, the only kind the first release has. Required later, see E1-R1 |
| Triggers that count live keys and look for retired ids (this erratum's first draft) | They hold only at one isolation level, or need a guard and a lock mode that a later change can break. An index and a primary key can't be forgotten |
| Let the operator allow unencrypted mail on a private network | Addresses and texts could be read on the way, and the program can't tell whether a network is private |

**Dissent:** none open.

## Response, round 1

| Finding ([Technical Architect](ADR-030/E1/critique/technical-architect-round1.md)) | Answer |
|---|---|
| 1 to 4. Two live keys only at one isolation level; lock mode; unsorted scopes | **Accepted:** the unique index and the CHECK, in E1-3 |
| 5. Keep every id ever added | **Accepted** in E1-4 |
| 6. The first count inserts a row and waits | **Accepted, with one change:** `notify_api` needs `SELECT` as well as `UPDATE`. With `UPDATE` alone the statement was refused |
| 7, 8. Deferred constraints; the database's clock | **Accepted** in E1-6, test 2 |
| 9. The cost of one row | **Accepted:** a mark in SP-1 and the fallback. Added: the cap is then at least 100 per row |
| 10, 11. Check the address when connecting; mail catchers | **Accepted** in E1-7, test 7 and "Mail in tests" |

| Finding ([Security](ADR-030/E1/critique/security-round1.md)) | Answer |
|---|---|
| 1. Only the API stops a tenant from writing shared texts | **Accepted** in E1-2, for `topic` too, insert and update both tried |
| 2. Triggers hold only at the default isolation level; deadlocks | **Accepted, with another fix:** no trigger decides any more, so there is no level to guard and no lock on the application |
| 3. E1-R1 is too narrow | **Accepted as written:** Medium, with the new trigger |
| Rights and clock of `send_count` | **Accepted,** without `INSERT`, because `app create` adds the row |
| Handbook page missing, CI red | **Added** |

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. It corrects inner workings of a product that isn't built. I1–I9 are unchanged.

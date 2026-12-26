---
type: adr-erratum
id: ADR-030-E1
title: "Erratum E1 to ADR-030: keys, shared texts, the sending cap, links, and mail without TLS"
status: PROPOSED
date: 2026-12-27
issue: TICK-1834
rfc: "none (settled in the plan check, PLAN-030 C1 to C5 and D-30-11, on TICK-1791)"
supersedes: none
amends: "[[ADR-030-notification-product]] D4, D5, D11, D14, D16, D17, NR1 and the API scenarios; RFC-055 sections 4a and 8"
evidence: "docs/adr/ADR-030/E1/spikes/tables-and-keys/README.md"
deciders: "Solution Architect (author); Technical Architect (review open); Security & Multi-Tenancy Reviewer (review open, E1-2 and E1-4)"
---

# ADR-030 erratum E1: what the plan check settled

**Status: PROPOSED, 2026-12-27.** Waits for the Technical Architect and, for E1-2 and E1-4, the Security & Multi-Tenancy Reviewer.

**What changes:** seven details in the design of our planned notification service, which sends emails and fills inboxes for other applications. They cover who may create the keys with which applications sign in, message texts that all customers of an application share, a limit on how much one application may send, links in messages, and when an email may travel unencrypted.
**Why:** checking the delivery plan showed that the design left these open or said something else. Its text wins over the task texts, so an engineer who follows it would undo what was settled. One planned database table would even have let one customer's texts be read by another.
**What you'll see when it's done:** nothing yet, because the service isn't built. In the finished service, an application above its limit is told to try again later, and the service refuses to start if it would send email unencrypted to another machine.

**Codes used below:**
- **[ADR-030](ADR-030-notification-product.md)** = the design of the notification service; **D*n***, **P*n***, **NR*n*** and **CI-N*n*** are its decisions, ground rules, risks and tests. **[RFC-055](ADR-030/rfc/RFC-055-notification-product.md)** = the proposal behind it; its sections 4a, 5, 6, 7, 8 and 10 are binding. **PLAN-030** = its delivery plan; **C1 to C5** and **D-30-11** are points in it. **P30-*n*** = a task of that plan. **SP-1** = the speed test before the scheduler is built.
- **Application** = a program that uses the service, also called its host; our ticket platform is the first. **The host's guide** = the manual for its developers. **Event** = one thing that happened in an application. **Delivery** = one message to one person by mail or inbox. **Tenant** = one customer of an application. **Topic** = a kind of notification. **Template** = a topic's text, with gaps for values. **Handover** = an application giving an event and its people to the service. **Entry** = one person's part of a handover. **Secret topic** = one for one-time codes and reset links.
- **API key** = what an application's server signs in with; its **scopes** say what it may do, and its **tenant limit**, if it has one, ties it to one tenant. **Encryption key** = what stored texts are encrypted with; `encryption_key` lists the ids in use.
- **`serve`**, **`work`**, **`migrate`** = the service's commands for the API, for sending, and for changing the database. **Operator** = whoever runs an installation. **`notify_owner`**, **`notify_api`**, **`notify_worker`**, **`notify_rekey`** = database roles: owner of the tables, API, sending, change of encryption key. **Policy** = the rule by which the database hides rows; a **setting** (`notify.app_id`, `notify.tenant_id`) tells it for whom. **Loopback** = the address by which a machine reaches itself.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 and the product's P1–P8 instead: all hold. E1-2 repairs a breach of I1 (tenants apart) in the plan's first text; ADR-030 itself had no place for shared texts.

## Decision

| # | Decision | Corrects |
|---|---|---|
| **E1-1 · operator commands** | `notify_owner` is used by `migrate` **and by `notify app create`, `app key new` and `app key revoke`**, on the operator's host only. No running service has its password. These commands set `notify.app_id`, so forced row security binds them too; a new application's id is taken from its sequence first. Creating and revoking a key each write one log line, ids only. | RFC-055 4a, "`migrate` only" |
| **E1-2 · shared texts** | A text can be shared by all tenants of an application: `PUT /topics/{key}/template`, scope `template`. **Two tables.** `topic_template` holds shared texts, belongs to the application and has no tenant column. `tenant_topic_template` holds a tenant's own texts, with `app_id` and `tenant_id` in every key, foreign key and policy; without both settings, a query is an error. **Order:** first the exact language, then its base language, then the default; at each step the tenant's own text comes before the shared one. Neither table is encrypted, and both follow the rules for templates: gaps take values and nothing else (D11), and a secret topic's subject has no gaps (D17). An API key with a tenant limit can't write shared texts: 403. | D4, D11, D16; API table |
| **E1-3 · two valid keys** | "Two valid at once" counts API keys that aren't revoked and have the **same application, the same set of scopes and the same tenant limit** (none is a value too). Scopes are stored sorted, without repeats. A trigger enforces it on insert and update. **It locks the application's row before it counts,** or two inserts at once give three keys. | D5, which says only "two valid at once" |
| **E1-4 · adding an encryption key** | `notify_rekey` also gets `INSERT` on `encryption_key`, used by `notify key add <id>`. It still can't change a row there. Deleted ids are kept in `encryption_key_retired`, on which `notify_rekey` has `INSERT` and `SELECT` only, and no other running role has any right. One trigger writes the id there on delete. Another refuses a retired id, and **it runs after the insert, not before:** an insert that waits for a running delete would otherwise bring the id back. Both run with the caller's rights. | D16, which left to the first task which role adds the row |
| **E1-5 · link and name** | `link` is a reserved, optional value in a person's entry. Allowed: an `https` address with a host, or a path on the application's own site, which starts with exactly one `/`. Anything with a backslash or a control character is refused, and so is `//host`, which browsers read as another site. Otherwise the whole handover is 422, and the answer doesn't repeat the value. It is encrypted with the rest of the entry. **A template has a `name` per language,** which people see when they mute a topic. It is plain text, and a gap for a value in it is 422. | RFC-055 8 |
| **E1-6 · the sending cap** | Above the cap, a handover answers **429 with `Retry-After` and writes nothing.** Details below. | API table, which has no 429; NR1, which names a cap but no answer |
| **E1-7 · mail without TLS** | Every mail needs TLS 1.2 or later with a verified certificate, secret or not. **One exception, for ordinary mail only:** the operator sets TLS to `none`, and the mail server's address is loopback (`127.0.0.0/8` or `::1`). A name counts only if every address found for it is loopback. `serve` and `work` check this at start and refuse to run otherwise, also if a mail user or password is set together with `none`. `work` checks the address again on each new connection; if it is no longer loopback, nothing is sent, and the outcome is `retry` with an alert. Secrets are never sent with this setting (D17). No setting accepts a certificate that can't be verified. | D14 and D17, which settle TLS for secrets only |

### The sending cap (E1-6)

- **What counts:** people who are new to an event. A repeated handover with only known people is never refused for the cap.
- **Where:** a table `send_count`, one row per application: the current minute and the number so far. It is under forced row security on `app_id` and holds no tenant's data. `notify_api` can't count the deliveries themselves, because it sees one tenant at a time. A count in memory would give each `serve` process a cap of its own.
- **When:** in the handover's transaction, as its **last** statement, after the locks of D12 (tenant, subject, people, deliveries, texts). Whoever holds this row waits for no other lock, so it can't be part of a deadlock. Above the cap the transaction is rolled back, the count included.
- **How much:** one number per installation, for every application, set by the operator. It has a default and can't be switched off. **Less than 100 is refused at start,** because one handover may name 100 people and would otherwise never get through. There is no upper limit: the operator may raise it as they need. P30-08 proposes the default, and Security reviews it.
- **A minute, not an hour:** a cap that was reached holds up one-time codes for a minute at most.
- **The caller tries again** after the seconds in `Retry-After`, which last until the next minute. 429 is never final. Each refusal raises a metric and writes one log line per application and minute, ids only.
- **The cost:** handovers of one application wait for each other while they commit. How much that slows them is **not measured**. SP-1 measures claiming, not handovers.

## Evidence

[Check on PostgreSQL 16.10](ADR-030/E1/spikes/tables-and-keys/README.md), correctness only:

| Rule | Without it | With it |
|---|---|---|
| E1-2, two tables | A query without `WHERE` returned another tenant's text | Only the tenant's own and the shared texts; without a tenant, an error |
| E1-3, lock before counting | Three live keys | The third was refused |
| E1-4, check after the insert | A deleted id was in use again | Refused |
| E1-6, one row per application | not run | Two tenants at once, together above the cap: one was refused and saved nothing |

**Not verified:** E1-1, E1-5 and E1-7 are reasoned, not run. Their tests come with the code.

## Tests

| # | Test | Task |
|---|---|---|
| 1 | The table of cases above, on the real tables, PostgreSQL 16 and the newest supported version. The two races must fail when the lock is removed or the trigger runs before the insert | P30-02 |
| 2 | `notify app key revoke` with another application's id changes nothing and fails. One log line for each key created or revoked | P30-04 |
| 3 | Which text is used: every combination of own and shared, exact, base and default language. A tenant never gets another tenant's text | P30-10 for mails, P30-14 for names and inbox |
| 4 | `link`: `https://a.example/x` and `/x` are accepted. `http:`, `javascript:`, `//a.example`, `/\a.example`, `https:` without a host, and a line break are 422, and nothing is stored (adds to CI-N14) | P30-08 |
| 5 | A cap below 100: `serve` doesn't start. Two handovers at the same moment, together above the cap: one is 429 and leaves no row. The same one succeeds in the next minute. A repeat of an accepted one isn't refused while the cap is reached | P30-08 |
| 6 | TLS `none`: an address that isn't loopback, a name with one loopback and one other address, or a password: `serve` and `work` don't start. A name that later points elsewhere: nothing is sent | P30-09 |

**API scenarios added or changed**

| Operation | Scenarios |
|---|---|
| `PUT /topics/{key}/template` (new) | 200 with the version; the same text again makes no new version; 401 without or with a revoked key; 403 without the scope `template`, and for a key with a tenant limit; 404 for an unknown topic and, with the same answer, for another application's; 422 for a template that does more than insert values, a gap in `name`, or, on a secret topic, a gap in the subject; 422 writes nothing |
| `PUT /tenants/{t}/topics/{key}/template` | As in ADR-030, and 422 for a gap in `name` |
| `POST /tenants/{t}/events` | Also 422 for a wrong `link`, and 429 above the cap; both write nothing |

**For tasks already written:** P30-02 adds the table `send_count`, runs the check for retired ids after the insert, and lets the two-keys trigger run on update too. P30-04 refuses a gap in `name`. P30-08, not written yet, takes E1-5 and E1-6. P30-03 and P30-09 already say the same as this file. The host's guide says: use a full `https` link if the topic sends mail, because a path means nothing in a mail program.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E1-R1 | The cap is shared by all tenants of an application. One busy tenant, or a stolen `send` key, can hold up the others' handovers, one-time codes included, until the key is revoked. A cap per tenant wouldn't stop a stolen key that works for all tenants | Security & Multi-Tenancy Reviewer | A 429 that no attack or fault explains, or a second company is served |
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
| Let the operator allow unencrypted mail on a private network | Addresses and texts could be read on the way, and the program can't tell whether a network is private |

**Dissent:** none so far.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. It corrects inner workings of a product that isn't built. I1–I9 are unchanged.

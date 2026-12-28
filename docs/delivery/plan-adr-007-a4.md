---
type: plan
id: PLAN-007-A4
title: Implementing ADR-007-A4 (a customer approves every sign-in address our staff set up)
adr: "[[ADR-007-A4-customer-approves-sign-in-addresses]] (ACCEPTED 2026-12-28, TICK-1874; PR #1547, `main` at `ccf370575e8`)"
issue: TICK-1904
status: APPROVED (Solution Architect, 2026-12-28, TICK-1904)
date: 2026-12-28
owner: Technical Lead
---

# PLAN-007-A4: customers approve sign-in addresses

## Summary

**Decided: one story, S118, after S91. One small Keycloak task goes before it, and two tasks that need S95 come after it.**

| Order | Work | Issue | What it does | Starts after |
|---|---|---|---|---|
| 0 | P7A4-02 | TICK-1907 | Stitch screens | approval of this plan |
| 1 | P7A4-01 | TICK-1906 | Sign-in methods without a redirect address are off for every Keycloak client | TICK-1898 |
| 2 | **S118** | TICK-1905 | Host applications and company sign-ins work only after the customer's administrator approved them | 01; TICK-1899; S91; a free place |
| 3 | P7A4-09 | TICK-1914 | Administrators can read their staff sign-in settings | S118 and S95 |
| 3 | P7A4-10 | TICK-1915 | The drift check compares host applications with our records | S118 and S95 |

**The one risk that matters most: the migration that retires today's host applications.** It has never been run. P7A4-04 starts with it, on the full schema.

**Until S118 is installed, AR-TICK-1835-03 stays open (Medium):** an operator can collect a user's sign-in through an address the customer never saw. No production installation exists, and **no customer can go live before S118**, because step 3 of the handover check needs it.

```mermaid
flowchart LR
  A3["TICK-1898, 1899<br/>ADR-007-A3"]:::ext --> K["01<br/>Keycloak switches"]
  S91["S91<br/>apps and tickets"]:::ext --> T3
  K --> T3
  A3 --> T3
  subgraph S118
    T3["03<br/>tables, rights"] --> T4["04<br/>host applications"]
    T3 --> T5["05<br/>company sign-ins"]
    T4 --> T6["06<br/>page"]
    T5 --> T6
    T6 --> T7["07<br/>kit, runbooks"] --> T8["08<br/>handbook"]
  end
  D["02<br/>Stitch"] --> T6
  T8 --> T9["09<br/>staff sign-in shown"]
  T8 --> T10["10<br/>drift check"]
  S95["S95"]:::ext --> T9
  S95 --> T10
  T9 --> S101["S101<br/>accepted"]:::ext
  T10 --> S101
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Reviewers |
|---|---|---|---|---|
| P7A4-01 | TICK-1906 | `core-dev` | A4-15; the Keycloak pin (R4). Straight into `main` | Security, Technical Architect |
| P7A4-02 | TICK-1907 | UX Design Lead | Screens for 06 and 09 | Technical Lead, Security |
| P7A4-03 | TICK-1908 | `postgres-dev` | Both new tables, the hash, rights, log checks, the isolation suite's seed. Only adds. Built by the Postgres specialist | Security, Principal Software Engineer (database), CTO (`policy.go`, `registry.go`), Technical Lead |
| P7A4-04 | TICK-1909 | `core-dev` | A4-1 to A4-8, A4-17, the retiring migration. **One PR** | Security, Postgres specialist, Technical Lead |
| P7A4-05 | TICK-1910 | `backend-dev` | A4-9 to A4-12 | Security, Postgres specialist, Technical Lead |
| P7A4-06 | TICK-1911 | `frontend-dev` | The page **Sign-in addresses** | UX Design Lead, Security |
| P7A4-07 | TICK-1912 | `qa` | Kit, upgrade runbook, step 3 of the handover | Technical Lead, Security |
| P7A4-08 | TICK-1913 | Technical Lead | Handbook, risk register | Security, Postgres specialist |
| P7A4-09 | TICK-1914 | `backend-dev` | A4-14, API and page | Security, UX Design Lead, Technical Lead |
| P7A4-10 | TICK-1915 | `core-dev` | A4-16 | Security, Technical Architect, Postgres specialist |

**Critical path:** S91, 03, 04, 06, 07, 08. 04 and 05 run side by side. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 12 to 22 in all, plus reviews. 04 is the widest and the least certain. No dates and no gantt, because the start depends on S91. **No step needs a CPU slot:** the two query plans are counted in pages, not timed.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-7A4-1** | **S118 starts after S91, and takes a story place only when no story in the [owner's order](decisions/2026-12-27-workflow-builder-first.md) can use it.** S20 changes the client gate, and S87, S88 and S91 the administrators' screens, so it can't be open beside them. Going before S20 would delay S20, S91 and S40. **If a customer is about to go live, S118 moves forward:** apart from shared files, nothing in it needs S91. |
| **D-7A4-2** | **Among the stories the owner paused:** S95 goes before S118 if both can start, because it closes a High risk (as D-29-3). S118 goes before S92, S100 and S101. |
| **D-7A4-3** | **01 is a PR of its own, before the story.** It is useful without approvals, and S104, S95 and S20 change the same Keycloak files later. It waits for TICK-1898, which changes the same package. |
| **D-7A4-4** | **A4-14 and A4-16 are two tasks outside the story,** so S118 doesn't wait for S95. Two, because one is a page and the other a command of `nava-directory`. Both are merged before S101 is accepted. |
| **D-7A4-5** | **The checks that would break today's code come with the code.** 03 only adds. The two checks and the retirement are in 04. So every merge into the story branch leaves it working. |
| **D-7A4-6** | **Host applications and company sign-ins are two tasks, by two engineers.** They share the tables of 03, the error code K4 and the list of marks, and otherwise change different packages. |
| **D-7A4-7** | **`open` leaves CI-N6 with whichever of 04 and 05 merges second.** |
| **D-7A4-8** | **No grooming meeting** (as D-7A3-7): three reviewers checked the design twice. Fresh readers checked the story and tasks 01, 04 and 05 on 2026-12-28: one blocker, the seed (now D-7A4-11), and the gaps they found are closed in the texts. 03, 06 and 07 get that check just before the story starts, 09 and 10 before they do |
| **D-7A4-9** | **On the tenant's own sign-in, an administrator may approve the server and keep new people out** while the operator lets them in (Solution Architect). It only narrows, and A4-12 needs both settings anyway. Such an approval counts as `current: true`. Approving `true` while the operator has it off is 409. The page can change the choice later without withdrawing |
| **D-7A4-10** | **Every request with `state: enabled` needs the full lists and is a new approval** by whoever sends it (Solution Architect), also when only the share changes. When a website that is approved now is edited, the page may show the origins typed before. Without a current approval, also after disabling, the field is empty |
| **D-7A4-11** | **The isolation suite's seed changes in 03, and two probes in 04** (CTO, C1). 03 fills the address lists of `host-shared` and `host-b-only`, adds offers (`host-shared` to A and B, `host-b-only` to B only) and approves the two enabled rows. Everything else in those rows stays; in a merge conflict S118 wins on the new columns only. In 04, two probes also set valid `confirmed_*` values; otherwise the new `CHECK` would refuse them even if the isolation rule were broken. The PR proves that both can fail |

## Contracts between the tasks

K1 to K4 are repeated word for word in the tasks that build or use them. A change is made here and there.

**K1 · `GET /api/v1/embedding-clients`** answers `{"items": [...]}`, not paged, ordered by `display_name`, then `client_id`. Only applications offered to the caller's tenant whose registry row is active. It writes no log entry.

| Field | Value |
|---|---|
| `client_id`, `display_name`, `offered_at` | from the registry and the offer |
| `redirect_uris`, `web_origins` | the offer's lists, in full |
| `state` | `enabled`, `disabled`, or `null` when the tenant never enabled it |
| `allowed_origins`, `rate_limit_share`, `version` | the tenant's row; `null` without one. `version` gives the `If-Match` value `W/"<version>"` |
| `approval` | `null` unless the approved hash is the current one; otherwise `{"approved_by": {"id", "display_name", "email"}, "approved_at"}`. Name and email may be `null`; a removed administrator is still named |

**K2 · `PUT /api/v1/embedding-clients/{client_id}`** takes one new member, `confirm: {"redirect_uris": [...], "web_origins": [...]}`.
- **Every request with `state: enabled` needs it,** also one that only changes the origins or the share. Each is a new approval: it sets the hash, the approver and the time.
- **Rule 1:** both lists equal the offer's. The order doesn't matter; a duplicate, a missing or an extra entry does. Otherwise 422 `embedding_client_invalid`, pointer `/confirm/redirect_uris` or `/confirm/web_origins`, rule `mismatch`; without `confirm`, pointer `/confirm`, rule `required`. Both lists wrong: both are named. Rule 2 is checked only when rule 1 has passed.
- **Rule 2:** the origin of every redirect address, and every web origin, is in `allowed_origins`. Otherwise 422, pointer `/confirm/redirect_uris/<index>` or `/confirm/web_origins/<index>` in the list as sent, rule `origin_not_listed`. All such entries are named at once.
- **`state: disabled`** needs no `confirm`, and a well-formed one is ignored. It sets the three `confirmed_*` columns to NULL.
- A `confirm` that isn't an object of exactly two lists of texts is 400 `validation_failed`, whatever the state. The error text of `embedding_client_invalid` in `api/errors.yaml` is widened to fit.
- **The answer's body is the one of today,** as is `GET /{client_id}`'s. A page that needs the addresses or the approval loads the list again.
- The log entry has the full lists next to the fields it has today.

**K3 · company connections.** Each item of `GET /api/v1/external-connections` also has `issuer`, `client_id` and `approval`: `null` when nobody ever decided, otherwise

| Field | Value |
|---|---|
| `state` | `approved` or `withdrawn` |
| `current` | true only if approved for the connection's present issuer and client id |
| `issuer`, `client_id`, `admits_new_people` | what was approved |
| `decided_by`, `decided_at` | `{"id", "display_name", "email"}` as in K1, and the time |

`PUT /api/v1/external-connections/{id}/approval`, administrators only, `Idempotency-Key` required, answers 200 with the same item. Order of the checks: administrator (403), token of a host application (403 `client_not_allowed`), shape of the body (400), connection (404), whether `admits_new_people` fits the kind of connection (400), values (409). A 400 is `validation_failed` with the member's pointer, and `unknown_field` for a member that doesn't belong there.
- **Approve:** `{"state": "approved", "issuer", "client_id", "admits_new_people"}`. Issuer and client id must be the connection's present ones, character by character: otherwise 409 `connection_changed` (new code). `admits_new_people` is required on the tenant's own sign-in and refused with 400 on a customer company's. `true` while the connection has it off is 409 `connection_changed` too; `false` while it has it on is allowed and keeps new people out. A disabled connection can be approved.
- **Withdraw:** `{"state": "withdrawn"}`; any other member is 400 `unknown_field`. It keeps the stored values and records who withdrew and when.
- **A repeat that changes nothing** writes nothing: approving with the values that are currently approved (another administrator's name doesn't replace the first), withdrawing what is withdrawn or was never approved (`approval` stays `null`). Another `admits_new_people` is a change and is written.

**K4 · `client_not_allowed`:** 403, "Approve this in our own console, not through a website that shows our pages." One helper, `(h *handlers) requireOwnConsole(p identity.Principal) error` in `internal/server/own_console.go`: a caller whose `ClientID` isn't in the first-party list (`WithFirstPartyClients`) gets it. It guards the two approving `PUT`s whole, withdrawing and disabling included, and no `GET`. S100 needs the same code; whichever is second uses the first's.

**K5 · tables and rights** (03 builds; 04, 05 and 10 use): the ADR's table "Database and API".

**K6 · marks** (04 and 05): `registerEmbeddingClient`, `createExternalConnection` and `putExternalConnection` are `confirmed`, `onboardTenant` is `handover`, the offer route is `none`. A `confirmed` route names its "refused before approval" test.

## Handover check, step 3

**It extends `docs/operator/customer-handover.md` (TICK-1899); there is no second runbook.** Steps 1, 2 and 4 are in [PLAN-007-A3](plan-adr-007-a3.md), "Handover check". Step 3 comes after the staff sign-in server has passed and before the app keys. If that comparison found a difference, step 3 waits until it is fixed and repeated.

1. **The operator who does the check** (never the one who did the setup) asks one of the customer's own administrators, through the same contact as before, to open **Sign-in addresses**.
2. **That administrator disables every website and withdraws every company sign-in,** those they recognise too. Otherwise an approval that an operator gave during setup would live on.
3. **They approve again only what they want,** comparing each address with their own systems, and each company's server with what that company sent them. They type the allowed origins themselves; we never send them a list to copy.
4. **They confirm in writing:** the date and time of the first withdrawal, and that every approved entry on the page shows the name of one of their own administrators and a later time.
5. **The operator records it** in the form: who did it, when, how many websites and company sign-ins are approved, and that point 4 was confirmed. An entry the customer doesn't recognise stays disabled, and Security hears the same day.

**When:** before a new customer's first real ticket. A customer that is already live when S118 is installed does steps 1 and 2 of the handover check before the upgrade. The upgrade itself removes every earlier approval, so its first approvals afterwards count as step 3, and points 4 and 5 are recorded then.

**No customer goes live with real data before the whole check has passed.**

## Upgrade

**Who tells the customers, and who registers their websites again: the operator who runs the upgrade.**

| When | What |
|---|---|
| **At least 30 days before** | The operator lists every active host application with the tenants that enabled it, and every enabled company connection. They write to the administrators of each tenant: the date, that these stop, what to approve, and that **a website gets a new application id, which its developers must put in on that day.** The notice asks for each website's redirect addresses and origins, from the customer's own system. We don't send ours first, because the customer might only repeat them |
| **If a real customer uses a host application** | Tell the CTO before sending the notice. RFC-061 (D8) names a one-time command that would keep the old ids; it isn't planned, because no such customer exists |
| **10 working days before** | The addresses have arrived. Whoever hasn't answered is asked again; their website stops on the day |
| **5 working days before** | Reminder. **A company with `sso_only` on is named separately:** nobody there can sign in from the upgrade until the approval, so an administrator must be available at that hour |
| **On the day** | 1. Stop the old `nava-onboard`. 2. Migrate. 3. Start the new `nava-onboard`, `nava-core` and `nava-portal`. 4. The same operator registers each website with the addresses the customer sent, and offers it to each of its tenants. 5. The administrators approve, and the website switches to the new id. 6. Delete the old clients in Keycloak by hand. **Never delete a retired registry row** |
| **The day after** | The operator asks every tenant that has something unapproved |

**The query for the list,** as database superuser, because no service role can read all of it:

```sql
SELECT r.client_id, r.display_name, c.tenant_id, c.state
FROM embedding_client_registry r LEFT JOIN embedding_client c USING (client_id)
WHERE r.kind = 'browser' AND r.state = 'active';
SELECT tenant_id, id, label, customer_id, sso_only FROM external_connection WHERE enabled;
```

> **Roll back the programs only, never the database.** With the database's check in place, the old version can't enable a website that was never approved. Taking the migrations down would remove that check.
>
> **Rolling back makes unapproved company sign-ins work again.** The older `nava-core` and `nava-portal` don't know approvals. So before going back, an operator disables every connection without a current approval. For a company with `sso_only` on, that lets emailed codes work again; to keep its people out altogether, the tenant's administrator switches the customer company off instead. The host applications retired by the upgrade stay retired. Go back only with a date for going forward again.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/identity/keycloak/hostclient.go`, `internal/identitystack`, both realm files | 01 | TICK-1898 (before); S104, S95, S20 |
| `internal/platform/clientgate` | 04 | S20 (before), S101 |
| `internal/embeddingclients`, `internal/server/{embeddingclients,operator_embedding}.go` | 04 | TICK-1898 (before), S95 |
| `internal/externalaccess`, `internal/portal`, `internal/platform/portalsession`, `internal/server/{externalaccess,operator_external_connections}.go` | 05 | S72, S73, ADR-017-A1 |
| `console/src/admin`, `console/src/routes/router.tsx`, i18n catalogue | 06, 09 | S74, S87, S88, S91, S92, S93, S99, S100, S101 |
| `internal/tenancy/isolation`: `seed.sql` | 03 | S91 (before); D-7A4-11 |
| `internal/tenancy/isolation`: CI-E5, CI-E16, the host application tests, two probes in `embedding_paths.go` | 04 | S91 (before); D-7A4-11 |
| `api/approved-breaking-changes.txt` | 04 | Never shared: only one open story may change it |
| Migrations, permission and isolation lists, API definitions | 03 to 05, 09, 10 | nearly every story; shared only as `branching-strategy.md` allows |
| `nava-directory check-drift` | 10 | S95 (before) |

**So S118 is never open together with S20, S72 to S74, S87, S88, S91 to S93, S95, S99 to S101, or the story that builds ADR-017-A1.** S40 and S118 share no hand-written code that we know of. The Technical Lead compares the lists again before the story branch is created.

**ADR-017-A1 (company sharing):** not built at the same time, and not switched on for anyone before S118 is installed. Its plan must say so.

## Changes to issues that existed already

| Issue | Change |
|---|---|
| TICK-1774 (S101) | Accepted only after S118, TICK-1914 and TICK-1915 are in `main` |
| TICK-1788 (S101's kit) | CI-N11 joins the kit |
| TICK-1814 (go-live gate) | S118 is installed, and the handover check includes step 3 |
| [Owner's order](decisions/2026-12-27-workflow-builder-first.md) | New last row for S118. No other row moves |

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Taking back an offer (R3) | First application offered to the wrong tenant | Solution Architect |
| The one-time command that reads old addresses from Keycloak | A real customer uses a host application before S118 is built | CTO |
| Administrators entering addresses themselves (RFC-061, section 12) | Registrations become frequent | Solution Architect |

**Said out loud:** S118 waits for about eight stories. Until then the gap is open on every test and demo installation. **No isolation work is cut:** offers, hash, rights and the approval's own audit subject are in 03, the check on every request in 04 and 05.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-N11, N12, N13, N15 | 04; N11 again in S101's kit (TICK-1788) |
| CI-N14, N18, N19 | 04 (host applications), 05 (connections); N14 and N19 again in 07 |
| CI-N16, N24 | 05 |
| CI-N17, N22 | 03 |
| CI-N20, N21 | 01 |
| CI-N23 | 03 (database), 04 and 05 (API) |
| CI-N25 | 10 |
| CI-N6, changed | 04 and 05 |
| API scenarios of the ADR | 01 (409 for a switch that is on), 04, 05, 09 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 03: forced row-level security, CI-N22; 04: CI-N15; 09: the same for staff sign-in settings |
| I2 tenant from a verified source | 04, 05: the approving tenant comes from the token |
| I3 least privilege | 03: `nava_onboard` can't write an approval, `nava_app` can't read the registry's lists |
| I4 a write commits with its log entry | 03: CI-N23 at commit; 04, 05: one entry each |
| I5 one authorization layer | 04, 05: only the client gate and the session check decide |
| I7 nothing twice | 04, 05: a repeated offer, approval or withdrawal writes nothing |
| I8 contracts | 04: one break, in `api/CHANGELOG.md` |
| I6, I9 | Not touched |

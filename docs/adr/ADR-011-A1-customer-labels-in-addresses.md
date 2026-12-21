---
type: adr-amendment
id: ADR-011-A1
title: "Amendment A1 to ADR-011: webhook and mailbox addresses carry a permanent random label per tenant"
status: ACCEPTED
date: 2026-12-17
accepted: 2026-12-17 (Solution Architect verdict, TICK-1591)
issue: TICK-1591
rfc: "none of its own; the address form was settled in docs/adr/ADR-021/rfc/RFC-044-tenant-pods.md §3.2"
supersedes: none
amends: "[[ADR-011-inbound-caller-identity]] D1, D2, D3, D4, D6, D11, D12, IR9, IR11; [[ADR-011-E1-mtls-request-client-cert]] (the listener no longer offers HTTP/2); [[ADR-012-ai-in-workflows]] D6 (the host of the tool calls)"
evidence: "docs/adr/ADR-011/A1/spikes/address-label-spike.md (PostgreSQL 16.10, go1.27.5); docs/adr/ADR-011/A1/critique/ (security-round1.md, technical-architect-round1.md, technical-architect-tls-test.md, technical-architect-recheck.md)"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1 APPROVE on condition of finding S1, which is included); Technical Architect (round 1 CHANGES, finding T1; re-check APPROVE); CTO (no tie-break needed)"
---

# ADR-011 amendment A1: a permanent name for each customer in its addresses

**Status: ACCEPTED, 2026-12-17** by the Solution Architect, after both reviewers approved and the comprehension check.

> **Corrected by [[ADR-011-E2-suspended-tenant-state]] (ACCEPTED 2026-12-17).** A1-3, check 7 and CI-D3: `nava_inbound` may read the `state` of its own tenant.

**What changes:** every address that a customer gives to another system to send us messages or email will contain a permanent, random name for that customer.
**Why:** today's design puts all customers on one shared address. If we later spread customers over several copies of the platform, we could not tell from the address which copy a message is for. Each customer's IT team would then have to change the addresses it has stored.
**What you'll see when it's done:** nothing yet, because the receiving service isn't built. When it is, a customer's admin who creates a receiving address gets one like `https://t3f9a0c1d2b4e5f607182.in.example.com/in/v1/…`, and a mailbox like `support@t3f9a0c1d2b4e5f607182.in.example.com`. They never have to change, and nobody else ever gets them.

**Codes used below:**
- **Tenant** = one customer. **Label** = its random name. **Endpoint** = one receiving address that a tenant admin creates. **Binding** = the database row (table `inbound_binding`) that says which tenant an address belongs to. Its `kind` is `endpoint` or `mailbox`, and its `route_key` is the endpoint id or the mailbox name. A deleted address keeps its binding, marked **retired**, so nobody else can take it. **Principal** = the non-human account that an endpoint acts as. **Pod** = one copy of the platform. **Router** = the later server in front of the pods, and **directory** = its list of which pod holds which tenant (ADR-021, not built). **"Moves"** = the later ADR-021 work that moves a tenant to another pod. In its last minutes the tenant is **paused**: nothing is read or written for it. `move_phase` = the column that records this. **Fence** = ADR-021's check that refuses all database work for a tenant that is paused or has moved.
- **`nava-inbound`** = the service that receives webhooks and mail. **`nava-core`** = the API service. **`nava_inbound`**, **`nava_app`**, **`nava_onboard`** = the database roles of the receiving, API and onboarding services (ADR-011's text calls the role `nava_app` "`nava_core`"). **Mail gateway** = our mail-receiving component. **tx1**, **tx2** = the two transactions of one webhook: read the credential, then store the message.
- **[ADR-011](ADR-011-inbound-caller-identity.md)** = how outside systems reach us. Its decisions used here: **D1** the service, **D2** where the tenant comes from, **D3** endpoints, **D4** bindings, **D6** the two transactions, **D9** copies of a message are discarded, **D11** email, **D12** one identical `401` and the limits. **IR9** = a `409` tells a tenant that someone else has a name or credential. **IR11** = a new tenant could take a deleted tenant's mailbox name. **CI-D***n* = its tests, **E1** = its correction. **ADR-021 D6** = the rule that no stored address names a pod. **ADR-012** = AI steps; a **run token** is the one-time pass that an outside AI agent gets for one run, to call our tools. **ADR-016** = suspending a tenant. **TICK-38** = deleting a tenant. **I2** = the rule that the tenant comes only from a verified source. **S34**, **S35**, **S41**, **S43** = the stories for webhooks, email, and AI agents that answer at once or later. **Finding S***n* and **T***n* = points from the reviews by Security and by the Technical Architect.
- **SNI** = the host name a caller sends, unencrypted, when it opens a TLS connection. `in.<domain>` = the installation's receiving domain.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9: A1 touches I1 (tenant wall) and I2, and changes neither.

## Decision

| # | Decision |
|---|---|
| **A1-1 · where the label lives** | A new column: `tenants.address_label text NOT NULL DEFAULT ('t' \|\| left(gen_random_uuid()::text, 8) \|\| right(gen_random_uuid()::text, 12))`. It has `CHECK (address_label ~ '^t[0-9a-f]{20}$')`, `UNIQUE (address_label)` and `UNIQUE (id, address_label)`. **The database creates it when onboarding inserts the tenant**, and fills in existing tenants when the column is added. That is 80 random bits in 21 characters.<br/>`nava_app` may `SELECT` it. **No runtime role may `INSERT` or `UPDATE` it**, so nobody can choose, change or take over a label. A1-2 names the one later exception. |
| **A1-2 · never given to another tenant** | Labels are drawn at random and never picked, so a deleted tenant's label does not come back. Also, the `tenants` row can't be deleted while a binding points to it, and no role can delete a binding (D4). So TICK-38 deletes a tenant's data but keeps its `tenants` row, with the label, once it has had an address. When the directory exists, onboarding also reserves the label there, and those rows are never deleted. A move keeps the label; so when moves are built, `nava_onboard` gets `INSERT` on the column. **It may write a label explicitly only for a move, and the label must equal the directory's row for that same tenant id.** `UNIQUE` can't see other pods, so the "Moves" work tests this, and CI-D3 changes then. A tenant that moves back to a pod reuses the `tenants` row, label and bindings that were kept there. ADR-021 would insert the row again and fail, so "Moves" must update the kept row instead. |
| **A1-3 · bindings** (D4) | `inbound_binding` gains `label text NOT NULL`. The primary key becomes **`(kind, label, route_key)`**. A new foreign key `(tenant_id, label) → tenants (id, address_label)` makes the database refuse a binding under another tenant's label. A partial unique index on `(route_key) WHERE kind = 'endpoint'` keeps every endpoint id unique across tenants, as the old key did. `nava-core` reads the label from its own `tenants` row inside the tenant transaction, **never from the request**. `nava_inbound` gains `SELECT` on this one column, and can't read `tenants` until the fence exists (A1-5). All other rules of D4 stay. |
| **A1-4 · how the label is used** (D2, D3, D6) | The route is `POST https://{label}.in.<domain>/in/v1/{endpoint_id}`. `nava-inbound` finds the binding by **`(kind, label, route_key)` in one lookup**. If the label and the endpoint belong to different tenants, there is no row, so the caller gets the same `401` as for an unknown endpoint. **There is no lookup by label alone.** For a webhook, the endpoint id alone already names one tenant (the index in A1-3), so the label can only cause a refusal. The endpoint's own credential still proves the caller.<br/>**For mail, the label and the mailbox name together** find the binding. Both come from the envelope recipient that the verified mail gateway reports, so D2 and I2 hold as before: the key is now (label, name) instead of the name. Order for mail, as in D11: mail host, gateway's credential, then per recipient `NormalizeMailbox`, the binding lookup and its own transaction. |
| **A1-5 · paused or moved tenant** | **`503`** with a fixed body, `Retry-After`, and the connection closed. The binding lookup runs before any tenant is known, so the fence doesn't apply to it, and the old pod keeps the bindings of a moved tenant. `503` is sent only when a binding that isn't retired was found and the fence then refuses tx1 or tx2. So **for a webhook** it needs the **complete address**, including the 122-bit endpoint id. A mailbox name can be guessed, so A1-10 has its own rule. An unknown label, a known label with a wrong endpoint id, and a retired endpoint all get `401`, also during a move, because the lookup skips retired bindings. `Retry-After` is 60 seconds (proposed).<br/>S34 builds nothing for this, because the fence doesn't exist. **It belongs to ADR-021's "Moves" work,** which isn't planned yet, together with CI-D17. That work also lets `nava_inbound` read `id` and `move_phase` of its own tenant, because the fence runs as the calling role; CI-D3 changes then. |
| **A1-6 · mailboxes** (D4, D11) | The address is `{mailbox}@{label}.in.<domain>`. A name is unique **within one tenant**. Two tenants can both have `support`. `409 route_taken` now only means "your own organization already has this name", and says nothing about others. It is also the answer when the name is retired; the tenant gets a retired name back with `PUT`, as ADR-011 says.<br/>**Names get shorter: `^[a-z0-9][a-z0-9-]{0,28}$`**, 29 characters instead of 63. A reply address adds `+r-` and a token of 32 characters, which attaches the answer to its ticket, and email allows 64 before the `@` (RFC 5321 §4.5.3.1.1). Longer names would have made reply addresses that other mail servers may refuse. |
| **A1-7 · shared functions** | In `internal/inbound/verify`:<br/>`ValidLabel(s string) bool`<br/>`LabelFromHost(host, inboundDomain string) (label string, ok bool)`<br/>`NormalizeMailbox(addr, inboundDomain string) (label, key string, replyToken []byte, ok bool)`<br/>The domain must be exactly one valid label in front of `inboundDomain` (which is `in.<domain>`), compared without regard to ASCII case. A trailing dot or a second level is refused. **`LabelFromHost` first removes a port and ignores its value.** `MailDeliveryKey`, which recognizes copies of a mail, takes `key@label` instead of `key`. |
| **A1-8 · certificate and DNS** | One wildcard certificate for `*.in.<domain>`. **Only `nava-inbound` holds its key**: not the ingress (it passes connections through unopened), the router, the mail gateway or any other service. The installation's certificate tool renews it through a DNS check, outside `nava-inbound`, which holds no DNS credentials and rereads the files every minute. A CAA record limits who may issue it. DNS has one wildcard address record and one wildcard mail (MX) record, so a made-up label resolves like a real one. The MX record points to the name where the mail gateway receives internet mail. That name is outside `in.<domain>`, for example `mx.<domain>`, and has its own certificate. |
| **A1-9 · listener** (D1, E1) | **HTTP/2 is off:** `NextProtos` is `http/1.1` only, `http.Server.Protocols` allows HTTP/1 only, and the server runs with `Serve` on a `tls.NewListener`. With `ServeTLS` alone, Go adds HTTP/2 back. The TLS handshake is refused unless the SNI is a well-formed label host or the mail host. This checks the form only, never whether the label exists. A sender that sends no SNI can't connect; some relays, such as nginx by default, send none. Refused handshakes are counted by reason (`no_sni`, `bad_form`). |
| **A1-10 · mail route** | `POST /in/v1/mail` carries recipients of many tenants, so it has no label. It is served only on the **mail host**, where the gateway hands mail over to `nava-inbound`: `mail.in.<domain>` by default. That name can't have the form of a label. Label hosts serve only `/in/v1/{endpoint_id}`. A path on the wrong host gets the `401`. No customer stores this host, so it may later name a pod. If one recipient's tenant is paused, the others are stored and the answer is `503`. The gateway sends again, and D9 discards the copies.<br/>**What the gateway must do, or it isn't eligible:**<br/>• It accepts and stores a message before it hands it over. Nothing `nava-inbound` answers for a recipient may reach the sender, as an SMTP reply or as a bounce, also when retries run out. Unknown labels and names are accepted and dropped. Otherwise an outsider could find out during a move which mailbox names a customer has.<br/>• It retries from its own queue, with the same delivery id and recipients. If it can't, it must send one request per recipient.<br/>• It retries for at least 24 hours and at most 6 days (proposed), and always less than D9's `dedup_horizon`. A pause should last 5 minutes, but can take hours if a move breaks off (ADR-021 R9). After D9's 7 days a late retry would be stored twice. |
| **A1-11 · AI agents** (ADR-012) | **The callback ("doorbell") gets the label without extra work,** because it is an ordinary ADR-011 endpoint. A running task keeps that address for up to 30 days, so it must survive a move.<br/>**Tool calls with a run token go to `nava-core`, not to `nava-inbound`.** An agent's owner may store that address too, and a router can't read a tenant from an opaque token. So they use the same label on their own host: `{label}.agents.<domain>`. `nava-core` finds the tenant from the token, as ADR-012 D6 says, and refuses with the same `401` as for a bad token when the label isn't that tenant's. The host serves only the tool API. It has its own wildcard DNS record and certificate, held where `nava-core`'s TLS ends (the ingress today, the router later). S41 builds it, with its setting. |

### Order of checks for a webhook

| # | Check | If it fails | What the caller learns |
|---|---|---|---|
| 1 | SNI has the form of a label host or the mail host | TLS handshake refused | Nothing: form only |
| 2 | The `Host` header, without its port, names the same host as the SNI | `421`, connection closed | Nothing: both values are the caller's own |
| 3 | Size and rate limits (D12) | `413`, `429`, as in ADR-011 | Nothing new |
| 4 | The path is `/in/v1/` and a uuid, and a binding that isn't retired exists for (label, endpoint id) | **`401`** | Nothing: one answer for unknown label, unknown endpoint and mismatch |
| 5 | The fence lets tx1 and tx2 run (later) | `503`, connection closed | That this complete address is paused or has moved |
| 6 | Everything else in D6: endpoint active, principal alive, credential right | **`401`**, the same bytes | Nothing |
| 7 | The tenant isn't suspended (ADR-016) | `403`, after verification | Only a verified sender learns it |

Check 2 matters once there are pods: the router sees only the SNI. A sender that uses one connection for two hosts would reach the wrong pod, and a `401` might make it give up. `421` tells it to open a new connection.

**Settings:** `NAVA_INBOUND_DOMAIN` (`nava-core` and `nava-inbound`), and `NAVA_INBOUND_MAIL_HOST` and the certificate files (`nava-inbound`). `nava-inbound` refuses to start if the mail host isn't one level below the domain or has the form of a label. **`in.<domain>` must not change once a customer has stored an address.**

## Why these choices hold

Tested on PostgreSQL 16.10 and go1.27.5 ([spike](ADR-011/A1/spikes/address-label-spike.md)):

| Claim | Result |
|---|---|
| Adding the column gives existing rows their own labels, although the migration role can't see those rows | 2,002 rows, 2,002 different labels |
| Onboarding can't choose a label; the API role can't change one | `42501` both times |
| A tenant can't bind a mailbox under another tenant's label | `23503` |
| Two tenants hold `support`; one tenant can't hold it twice | Both accepted; `23505` |
| Endpoint of A with the label of B, or an unknown label | 0 rows both times |
| A tenant with a binding can't be deleted, even by a superuser | `23503` |
| A missing, foreign or malformed SNI, or a caller that speaks only HTTP/2 | Handshake refused |
| One endpoint id under two tenants (Technical Architect) | Refused by the partial unique index; both tenants can still have `support` |
| Adding the column locks `tenants` exclusively (Technical Architect, one run) | About 0.08 s for 2,000 tenants and 1.3 s for 100,000 |
| A session ticket from host A, used on host B | Go reports B as the server name, so check 2 can't be tricked by it |

## API test scenarios

These add to ADR-011's scenarios, or replace them where they differ.

| Operation | Scenarios |
|---|---|
| `POST /api/v1/inbound-endpoints` | 201 returns the full address with the caller's own label. Mailbox `support` is accepted for A and for B. The same name twice in one tenant: 409 `route_taken`, writes nothing. A name of 30 characters: 422, writes nothing. A label in the request body: refused as an unknown field. An idempotent replay writes once and returns the same address |
| `GET /api/v1/inbound-endpoints` and `/{id}` | 200 with the address. Another tenant's id: the same 404 as an unknown one |
| `DELETE /api/v1/inbound-endpoints/{id}` | Retires `support` for A only. Mail to B's `support` still arrives |
| `POST /in/v1/{endpoint_id}` | 202 on the right label, also when `Host` has a port; replay gives 200 `duplicate`; 401, 413, 429 as in ADR-011; 421 on SNI and `Host` mismatch |
| `POST /in/v1/mail` | One message to `support` at A's and at B's label: one event in each. An unknown label is dropped like an unknown mailbox. 401 on a label host |

| Test | Must show | Story |
|---|---|---|
| **CI-D1**, extended | A's endpoint id with B's label, and with an unknown label: the same 401 bytes, zero rows, **also with A's valid signature**. (A malformed label never gets this far; see CI-D15) | S34 |
| **CI-D3**, extended | `nava_inbound` reads `label` but not `tenants`. No runtime role can insert or update `address_label` | S34 |
| **CI-D12**, replaced | B can't write a binding under A's label: refused with `23503`, or `23505` if A has that name, and A's row is unchanged. One endpoint id can't be bound by two tenants. A name that A retired stays A's, and B using the same name never receives A's mail | S34, S35 |
| **CI-D15**, new | The TLS and `421` cases of checks 1 and 2. `Host` with `:443` or another port doesn't get `421`. A client that offers **only** HTTP/2 is refused (one that offers both would hide the fault) | S34 |
| **CI-D16**, new | The regex in the database and in Go accept the same labels and mailbox names | S34 |
| **CI-D17**, new | In a pause, the complete address gets 503. The same label with another endpoint id, an unknown label and a retired endpoint get 401. All write nothing. **For mail, an existing name, an unknown name and an unknown label look the same to the SMTP sender.** A label given for a move must match the directory | ADR-021 "Moves" |
| **CI-D18**, new | A run token of A on B's label host gets the 401 of a bad token | S41 |

## What each open task has to change

| Task | Change |
|---|---|
| **`internal/inbound/verify`** (TICK-1316, merged) | A1-7, and the name length in A1-6. Nothing calls the package yet. TICK-1319 changes it, with CI-D16 |
| **TICK-1317** schema | A1-1 and A1-3: the column on `tenants` with its constraints and grants; `label`, the new key, the foreign key and the partial unique index on `inbound_binding`; the 29-character check. CI-D3 and the database half of CI-D12 |
| **TICK-1318** endpoint API | Returns the full address. Reads the label from its own `tenants` row and writes it into the binding. `409 route_taken` only within a tenant. `NAVA_INBOUND_DOMAIN`. The new scenarios |
| **TICK-1319** `nava-inbound` | Checks 1, 2 and 4; HTTP/1 only, as A1-9 says; the counter for refused handshakes; certificate reload; the mail host is reserved, and its route answers 401 until S35. The HTTP/2 tests of [spike S1](ADR-011/E1/technical-architect-spike/report.md) become "HTTP/2 is refused". CI-D15 |
| **TICK-1320** events and re-drive | None |
| **TICK-1321** isolation suite | CI-D1 and CI-D12 as above. The test "A takes B's mailbox name: 409" becomes "both hold it, and neither sees the other's mail" |
| **TICK-1322** stack and kit | A wildcard test certificate and names for `*.in.<domain>`; the sender script uses the returned address; the key is mounted only into `nava-inbound` |
| **TICK-1323** handbook | The address form, the settings, the certificate and who holds its key. Senders must send SNI |
| **TICK-1313** (S34 story) | Acceptance step 3 says B gets `409 route_taken` for A's mailbox name. Now B gets 201 and its own mailbox |
| **TICK-1314** (S35 story) | The address examples; A and B can both use `support`; A1-10; CI-D12's mail half |
| **TICK-1324** spike S3 (what the mail gateway can do), and the open choice of mail gateway | New question: can the gateway accept mail for **every** name under `in.<domain>` without registering each one? Also: does it meet the three rules in A1-10? After a `503`, it must retry from its own queue with the same delivery id and recipients. A gateway that fails isn't eligible. Optional: can it keep a message that still isn't delivered after its last retry, and alert an operator? The sender can't be told |
| **TICK-1334** (S41) | `{label}.agents.<domain>` with its own wildcard certificate, and CI-D18 |
| **TICK-1336** (S43) | None: the doorbell inherits the label |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A1-R1** | During a move, someone who has a complete webhook address but not its secret can see that this customer is being moved. The secret can't be checked first, because the fence also refuses the read. Low | Security & Multi-Tenancy Reviewer | A customer objects, or the fence allows reads |
| **A1-R2** | The label is visible in DNS queries, SNI and email addresses. Someone who can watch a sender's network can tell which messages go to the same customer, and an email address shows whose label it is. With the label alone they get only `401`. Low | Security & Multi-Tenancy Reviewer | A contract requires hiding who our customers are |
| **A1-R3** | `in.<domain>` can't change later without every customer editing its settings. Low | Technical Lead | The installation's domain has to change |
| **ADR-021 R7** | One leaked wildcard key can pretend to be any customer's webhook address, if the attacker can also redirect the traffic. It could then read messages and take bearer tokens, but not sign new ones. **While there is one copy, this is no worse than ADR-011's single shared host.** With pods, each pod holds the key | Security & Multi-Tenancy Reviewer | Pods are built |

**Smaller than before:** IR9 no longer covers mailbox names, only credentials. IR11 can no longer send one customer's mail to another, because a name is only valid under its own label. TICK-38 must still keep the bindings and the `tenants` row.

## Rejected options

| Option | Why |
|---|---|
| Create the label with the first endpoint | The API role, which serves tenants, would need the right to write labels. Later it would also need access to the directory, which only onboarding has |
| A separate table for labels | One row per tenant that never changes. It would need its own policies, grants and a backfill |
| The tenant's id, or a readable name such as `acme`, as the label | The first publishes an internal id. The second can be claimed by someone else, changes when a company is renamed, and shows our customer list |
| Look up the tenant by label, then compare it with the endpoint's | Needs a second lookup across all tenants, and a separate failure path that could differ from the others |
| `503` for every request to a paused tenant's label | Anyone could test which labels exist |
| `401` during a move | A sender may treat it as final and stop sending (ADR-021) |
| One certificate per label | Public certificate logs would list every label, and onboarding would wait for a certificate |
| Keep 63-character mailbox names | Reply addresses could be 98 characters before the `@`; the limit is 64 |

**Dissent:** none. Every finding of both reviews is included: findings S1 to S3 and T1 to T6. Both reviewers approved.

**Changes after round 1:** ports in `Host` (T1); a stricter way to switch HTTP/2 off (T2); endpoint ids stay unique across tenants (T3); moving back and the fence's rights (T4, T5); rules for the mail gateway (finding S1, T6); where the label is read from (S2); labels given for a move (S3).

## Competitive Gate (ADR-008)

**Result:** N/A. It changes the form of addresses that don't exist yet, and moves no product axis. I1–I9 are unchanged.

---
type: adr-amendment
id: ADR-011-A2
title: "Amendment A2 to ADR-011: doorbell-only callers. Their content is never stored, and they may use a fixed secret (a2a-bearer)"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-1341, PR #1442)
issue: TICK-1341
rfc: "none (found by spike SP-6)"
supersedes: none
amends: "[[ADR-011-inbound-caller-identity]] D7, D8, D9 and D10"
evidence: "SP-6 report (TICK-1341, docs/quality/a2a-spike.md), items 3, 9 and 10; docs/adr/ADR-012/E2/critique/ (both reviews cover A2)"
deciders: "Security & Multi-Tenancy Reviewer (round 1 APPROVE, accepts A2-3 to A2-5, on condition of edits 1 to 3, included); Technical Architect (SP-6; round 1: no technical objection); Solution Architect (author; verdict); CTO (no tie-break needed)"
---

# ADR-011 amendment A2: callers that only ring

**Status: ACCEPTED, 2026-12-25** by the Solution Architect, after the comprehension check. Security accepts the fixed secret (A2-3 to A2-5), only for callers whose content is never used. The Technical Architect has no objection.

> **Amended by [ADR-023](ADR-023-adapters-and-secrets.md)** (ACCEPTED, 2026-12-25). A2-3: `nava-inbound` holds and compares only the SHA-256 of the fixed secret. The secret itself is stored once, and only `nava-worker` can open it. `previous` is a hash with an end time.

**What changes:** a customer's AI agent can tell us "I'm done" with a fixed secret, like a password that is the same for every call. The usual agent software can send no other proof. We don't keep the content of such a call. We only note which job it is about, and fetch the result ourselves.
**Why:** without this, agents built with the standard software can't call us at all, and their answers arrive up to 15 minutes late. Their calls also contain the full result, which must not end up in our store of incoming messages.
**What you'll see when it's done:** nothing yet, because the receiving service isn't built. Once it is, an agent's answer shows on the ticket shortly after the agent finishes, instead of at the next check.

**Codes used below:**
- **[ADR-011](ADR-011-inbound-caller-identity.md)** = how outside systems that can't sign in reach us. Its **D7** lists the allowed proofs (*schemes*): **`hmac-sha256`** (a signature over the message), **`mtls-pinned`** (a client certificate) and **`provider-jwt`** (a signed token). **D8** = no two endpoints share a credential. **D9** = copies are recognized. **D10** = what is stored. **D13** = secrets and logs. **IR8** = its accepted risk that a `provider-jwt` token doesn't protect the body.
- **`nava-inbound`** = the receiving service, and **`nava-core`** = our main service. **Endpoint** = one receiving address of one customer. **Binding** = the database row we write that says which tenant an endpoint belongs to. **Secrets port** = our interface to the store for secrets. **Uniform `401`** = the one refusal, always the same bytes. **Adapter** = our code for one kind of caller, with its function **`Parse`**. **`inbound_event`** = the table of incoming messages. **`unparsed`** = stored but not understood. **Re-drive** = an operator runs `Parse` again.
- **A2A** = the open standard for talking to agents. **a2a-go** = its Go software. **Doorbell** = an agent's call that something changed. **`run_ref`** = the random reference to the AI step it is about, in the header `A2A-Notification-Token`. **`GetTask`** = our own call that fetches the result. **Regular poll** = the same call on a timer, every 1 to 15 minutes, for every waiting agent. **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows, and **[ADR-012-E2](ADR-012-E2-a2a-retries-and-doorbell-reference.md)** = its companion change.
- **SP-6** = the test of A2A. **CI-D*n*** = ADR-011's tests. **Pepper** = a secret value only `nava-core` holds. **S34** = the story that builds the receiving service, **S43** = the one for agents that answer later. **I1–I9** = the platform's nine rules in [ADR-001](ADR-001-platform-blueprint.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001: I2 (the tenant comes only from a verified source) holds, because the tenant still comes from the binding whose endpoint-unique credential was verified. I5 (hidden fields stay hidden) is protected by A2-1, because a result can hold field values that the reader of the event table may not see. The other seven are not touched.

## What SP-6 found

- a2a-go sends `Authorization: Bearer` or `Basic` with a fixed value, plus `A2A-Notification-Token`. It can use **none** of D7's three schemes.
- One task caused 4 calls, and one of them held the **full result**. D10 stores the raw body when `Parse` fails, so result text would land in `inbound_event`, outside the retention rules for AI text.
- The first call also held our own **run token**, the pass that lets the agent use our tools (measured by Security). Anyone who could read a stored body would get a working pass.

## Decision

| # | Decision |
|---|---|
| **A2-1 · doorbell-only adapters** (D10) | An adapter can declare `DoorbellOnly`. For it, **no part of the body is stored or logged**, whatever happens. A normal event holds only the `run_ref` and the state, which `Parse` reads from the body and accepts only if it is one of A2A's named states. If `Parse` fails, the `unparsed` event holds the body's SHA-256 and size, with no body, and a `CHECK` in the database refuses a doorbell-only event that has one. It can't be re-driven, and the regular poll makes up for it. Only the states listed in ADR-012-E2-6 make an event. Progress and partial results give `202` and no event. |
| **A2-2 · the reference** (D10) | For the A2A adapter, `Parse` takes the correlation reference from the header `A2A-Notification-Token`. Only the exact format of a `run_ref` is accepted: 128 bits, as 32 lower-case hex characters. A repeated header or any other text counts as a failed `Parse`, and **no reference is stored**. No scheme signs this header, so it is untrusted. It is looked up under the verified tenant and filtered by endpoint, as D10 already requires. If nothing matches, nothing happens, and the caller isn't told. |
| **A2-3 · new scheme `a2a-bearer`** (D7) | `Authorization: Bearer <secret>`. The secret is **always generated by us**, 256 bits, one per endpoint, never typed in by a tenant. **The API never shows it, to anyone**: we send it to the agent ourselves when a task starts, over TLS, in A2A's `PushConfig`. It is read from the secrets port only for that, and is not logged on the way out either. It is compared in constant time with at most two values (current and previous). **Only a `DoorbellOnly` adapter may declare this scheme**: the adapter registry refuses any other at start-up, and `nava-inbound` checks again. All failures give the uniform `401`. |
| **A2-4 · uniqueness and rotation** (D8, D13) | Fingerprint = HMAC-SHA256(pepper, secret), as for `hmac-sha256`. Rotation uses the two slots, with `previous` for at most 7 days. After a leak, or when the agent's address changes, the admin rotates **without** a `previous` slot. An agent keeps the secret it got at the start of a task, so a task that started before the secret stopped working falls back to the regular poll. |
| **A2-5 · copies** (D9) | There is no signed time, so no time window. `delivery_key` = the length-prefixed SHA-256 of `run_ref` and the body (the function `internal/inbound/verify` already has), kept for the default 7 days. A copy replayed after that causes one poll. |

**Why a fixed secret is enough here, and only here.** Whoever steals it can make us call `GetTask` with our own credential, for a run of that one tenant whose `run_ref` they also know. They can't choose the answer, reach another tenant or write a record. For a webhook, whose content *is* the message, the same secret would let a thief post any content. That is why A2-3 is tied to A2-1.

## Tests

| Test | Must show |
|---|---|
| CI-D8 | A marker text in the body appears in no table, log or export: after a normal call, after a failed `Parse` and after a refused call. The secret and `run_ref` appear in no log, incoming or outgoing. A marker text in `A2A-Notification-Token` is stored nowhere |
| CI-D1 | Missing, wrong, retired and another endpoint's secret: the uniform `401`, zero rows |
| CI-D2 | The same call twice: `202`, then `200 duplicate`, and one event |
| CI-D7 | Tenant A's secret with B's `run_ref`: nothing changes for B |
| CI-D9 | An adapter that declares `a2a-bearer` without `DoorbellOnly` is refused |
| CI-D11 | No API answer ever holds the secret. A secret supplied by the tenant gets `422` |

## Consequences

- A2-1 and A2-2 come with the A2A adapter in S43. `DoorbellOnly` is one field in the adapter description, so S34 can include it at little cost.
- No new table, role, grant or service. One `CHECK` on `inbound_event`, built with the table in S34.
- **Handbook:** the Technical Lead updates the ADR-011 page and the doorbell flow.

## Residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A2-R1** | The secret is fixed and the agent's system stores it. A leak allows extra polls, and extra `inbound_event` and outbox rows, for one tenant. ADR-012-E2-5 merges the polls. Only the endpoint's rate limit bounds the rows. **Low** | Security & Multi-Tenancy Reviewer | Any proposal to use a doorbell's content, or a leaked secret |
| **A2-R2** | Only a2a-go's sender was checked. Other agent software may send something else and is then poll-only. If its calls hold no timestamp, the calls for an agent's first and second question can look the same, and the second doorbell is dropped as a copy. The poll finds it up to 15 min later | Solution Architect | The first agent on another SDK |

In [accepted-risks.md](../security/accepted-risks.md): AR-TICK-1341-03 and AR-TICK-1341-04.

## Rejected options

| Option | Why |
|---|---|
| Poll-only for all such agents | It is safe and is the fallback, but the doorbell would then serve no agent on the stock Go SDK |
| Poll every minute instead | Up to 43,200 calls and workflow wake-ups for one 30-day task |
| Use `run_ref` alone as the proof | It isn't unique to an endpoint, so it can't prove the tenant (I2) |
| Accept `Basic` too | A second form of the same secret, with no gain |
| Allow a fixed secret for all webhooks | A stolen secret could then choose the content |
| Ask agents to add a signature | They still can (`hmac-sha256` stays allowed), but the stock software can't |

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). An agent on stock A2A software gets doorbells by configuration, with no code on the customer's side.
2. **Pain points:** avoids CP-SF-06 (permissions broadened across tenants): the secret belongs to one endpoint and can't carry content. Risks repeating none.
3. **Measured by:** the tests above (planned).
4. **Parity:** I1–I9 unchanged.

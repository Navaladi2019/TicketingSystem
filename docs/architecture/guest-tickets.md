# Guest codes and guest tickets

A guest raises one ticket without giving an email address, and gets a secret code that opens it
(ADR-017 D12). Two packages hold the rules (TICK-1723); `nava-portal` and `nava-core` use them
(TICK-1725).

| Package | Holds |
|---|---|
| `internal/guestcode` | Making a code, reading a typed one, and what the database stores of it. No database access. |
| `internal/guestticket` | `Find`: the ticket a guest's code opens, if the code still works. One read, in the caller's tenant transaction. |

## From start to coming back

```mermaid
sequenceDiagram
    participant G as Guest
    participant P as nava-portal
    participant C as nava-core
    G->>P: POST /portal/guest (solved puzzle, consent)
    P-->>G: the code, once, and a session of 1 hour (identity unused)
    G->>C: POST /api/v1/records/{type}
    C-->>G: 201 and the ticket (identity active, same transaction)
    G->>C: a second create
    C-->>G: 409 guest_ticket_exists
    Note over G: later, on any device
    G->>P: POST /portal/guest/lookup (code, solved puzzle)
    P-->>G: a session of 1 hour
    G->>C: any request
    C-->>G: the answer while the ticket is live, else 401 and the session is gone
```

- **One ticket.** `createRecord` moves the identity from `unused` to `active` in the ticket's own
  transaction (`useGuest`, `internal/server/guest.go`). A create that fails gives the ticket back. Of
  two at once, the second waits for the first, at most 2 seconds (then 503 `retry_later`), and gets
  409. The 409 comes before the body is checked. The same `Idempotency-Key` still gets the first answer.
- **A code opens nothing before the ticket exists.** Every code that opens nothing gets the same 401
  `code_refused`, and its puzzle stays spent.
- **`nava-portal` cannot read tickets,** so a lookup gives a session even when the ticket is no longer
  live. `nava-core` looks at the ticket on every request, and deletes that session at its first use.
  When the check itself fails the answer is 503 and the session stays.
- **Lookups are limited** to 10 an hour from one network and 1,000 an hour at one tenant, right or
  wrong. Each process of `nava-portal` counts its own.
- **`GET /api/v1/me`** has `guest_ticket` for guests only: `null` before the ticket, then its type, id
  and number, taken from the session check.

## Replace, cancel and claim

| Operation | Who | What happens, in one transaction |
| --- | --- | --- |
| `POST /api/v1/records/{entity}/{id}/guest-code` | staff who may write the ticket | A new code. Every session of the guest ends. The new code is in this answer only. |
| `POST /api/v1/records/{entity}/{id}/guest-code/revoke` | the same | The code of nobody: a random one that is thrown away. The guest stays `active`, so staff can still replace it. |
| `POST /api/v1/guest-tickets:claim` | an outside user with an account | The caller becomes the ticket's requester, nothing else on it changes, and the guest is `retired`. |

- **Which ticket.** Staff can change a code only through the ticket the guest raised and still is the
  requester of (409 `not_a_guest_ticket`). A ticket that is not live gets no new code (409
  `guest_ticket_closed`), but its code can be cancelled. Replace and cancel work
  while guests are switched off; a claim is the 404 below.
- **The new code is never stored.** The idempotency key keeps 409 `code_already_issued` instead of the
  answer, so a retry does not show the code again. If the answer is lost, replace the code again.
- **A claim that moves nothing is one 404,** whatever the reason. `nava-core` logs
  `guest ticket not claimed: the write was refused` when the ticket type's own rules were the reason.
- **Claims are limited** as lookups are: 10 an hour from one network and 1,000 at one tenant, right or
  wrong. A retry with the same key is not counted. Each process of `nava-core` counts its own.
- **Audit.** Each operation writes one `external_user` entry about the guest, with the caller as the
  actor: `guest_code` `replaced` or `revoked`, or `state` `retired`. A claim also writes the ticket's own
  entry. No entry holds a code or its hash.
- **At the same time.** All three lock the guest's identity, so one of two takes effect. When staff
  change the ticket during a claim, the claim reads it again once, then answers 503 `retry_later`.

A lookup and a change of the code can also meet. `nava-portal` adds the session, then reads the identity
again by the old code. Adding the session waits for a change that is under way, and a change waits for a
session that is being added and then deletes it. So no session outlives its code:

```mermaid
sequenceDiagram
    participant P as nava-portal (lookup)
    participant D as PostgreSQL
    participant C as nava-core (replace, cancel)
    C->>D: change the code (locks the identity)
    P->>D: find the guest by the old code: still there
    P->>D: add a session (waits for the lock)
    C->>D: delete the guest's sessions, COMMIT
    P->>D: read the guest again: gone
    P->>D: drop the session, keep the puzzle spent, COMMIT
```

A claim deletes no session. `nava-core` refuses a retired guest at the next request.

## The code and the stored value

- A code is 12 characters (60 random bits) from `0123456789ABCDEFGHJKMNPQRSTVWXYZ`. `Read` ignores
  case, spaces and dashes, and reads O as 0, and I and L as 1.
- `external_identity.subject` holds the code's HMAC, never the code:
  `hex(HMAC-SHA256(key, "guest\0" + tenant id, 16 bytes + code))`.
- The key is `NAVA_PORTAL_CODE_KEY`. The prefix keeps this hash apart from the emailed codes and
  bot puzzles that use the same key. The tenant id makes one code hash differently in each tenant.
- Changing the key makes every guest code stop working: the codes themselves are not stored.

## Which ticket, and when it is live

```mermaid
flowchart TD
    S[Guest, exposed ticket types] --> E{Any type exposed?}
    E -- no --> N[Not live, no query]
    E -- yes --> Q[(One query: tickets of those types that the guest<br/>raised and is still the requester of)]
    Q -- "query fails, or two tickets" --> X[Error: refuse the guest]
    Q -- none --> N2[Not live]
    Q -- one --> L{Changed in the last 30 days,<br/>or can move to a different state?}
    L -- yes --> T[Live: type, id, number, version]
    L -- no --> N2
```

- **The guest's ticket** has the guest as both `created_by` and `requester_id` (ADR-017-E4). Tickets
  that staff raise in the guest's name never count.
- **Live** (ADR-017-E2 E2-4) looks at the transitions of the type's *current* version, not the version
  the ticket was written under. A transition from a state to itself is no way out. 30 days are 720
  hours after `records.updated_at`, on the database's clock.
- "No such ticket", "type not exposed" and "not live" give the same answer, so a caller cannot leak
  which one it was.
- The tenant comes from the transaction. Every table in the query also has its own `tenant_id`
  filter, beside row-level security.
- The query reads `records` once per exposed type through `records_list_requester`, with tenant, type
  and requester fixed.

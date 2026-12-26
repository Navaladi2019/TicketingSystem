# Guest codes and guest tickets

A guest raises one ticket without giving an email address, and gets a secret code that opens it
(ADR-017 D12). Two packages hold the rules (TICK-1723). Nothing calls them yet; the guest routes
of S72 will.

| Package | Holds |
|---|---|
| `internal/guestcode` | Making a code, reading a typed one, and what the database stores of it. No database access. |
| `internal/guestticket` | `Find`: the ticket a guest's code opens, if the code still works. One read, in the caller's tenant transaction. |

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

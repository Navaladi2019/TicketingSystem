# Portal session check

How an outside user's request gets in (ADR-017 D5 to D7). Settings are in
[portal-addresses.md](../operator/portal-addresses.md).

A request is on a portal address or on a staff address, never both. On a portal address only
the cookie counts; on a staff address only the bearer token does. After authentication both
take the same path.

```mermaid
flowchart TD
    R[Request] --> H{Host under the portal domain?}
    H -- no --> B[Bearer token] --> T
    H -- yes --> P{From a trusted proxy?}
    P -- no --> N[404]
    P -- yes --> L{Network limit} -- over --> X[429]
    L --> S{Path}
    S -- "/" --> D[302 /portal/]
    S -- "operator or not /api/v1" --> N
    S -- "/api/v1" --> F{Cookie alone, own Origin on a write?}
    F -- no --> Y[403]
    F -- yes --> K{Signature}
    K -- bad --> U[401]
    K -- good --> C{Cookie limit} -- over --> X
    C --> Q[(One query: session, address, tenant, settings, identity, customer, connection, person)]
    Q -- "any check fails" --> U
    Q -- "database fails" --> E[503, session kept]
    Q -- "ok, a guest with a ticket" --> G[(One query more: is their ticket live?)]
    G -- no --> V[This session deleted, 401]
    G -- "database fails" --> E
    G -- yes --> T
    Q -- "ok, anyone else" --> T[Operation gate, client gate, tenant limit, idempotency, validator, handler]
```

| Package | Holds |
|---|---|
| `internal/portalcookie` | The cookie: name, signature, attributes. Shared with `nava-portal`. |
| `internal/portalhost` | Which hosts are portal addresses, whose `X-Real-IP` counts, the expected `Origin`. Shared. |
| `internal/externalaccess` | The tenant's outside-access settings and their defaults. Shared. |
| `internal/platform/portalsession` | The check itself. The only code that gives a principal the client id `nava-portal`, an identity id or a sign-in method. |

- The cookie's tenant id picks the tenant whose rows are read, under row-level security. It is
  signed, and the session, the address and the tenant must all agree.
- Nothing is cached: disabling a person, a customer, a method or the tenant ends access at the
  next request.
- While a customer company is switched off, nobody at one of its domains has a session, whoever
  invited them and whichever company they are stored under (ADR-017 D13). Nor does anyone who
  signed in through its connection, also after their domain was removed (TICK-1918).
- Two switches of a company sign-in end sessions at the next request (ADR-017-E3 E3-6). A
  disabled connection ends the sessions made through it. An enabled connection with `sso_only`
  ends the emailed-code sessions at its company's domains; other domains keep theirs.
- A guest who has not raised their ticket yet (`external_identity.state` is `unused`) has a session;
  with any other method that state is refused. What happens once they have raised it is in
  [guest-tickets.md](guest-tickets.md).
- `idle_at` is written at most every 5 minutes. A session ends after 12 idle hours.
- Every 401 has the same body. The reason is only in the log.

## Refused writes

A refusal must not name a field the outside user cannot see. `outsideRefusal`
(`internal/server/outside_refusals.go`) keeps pointers to fields they may read or write, and puts
one error, pointer `/data` and rule `refused`, in place of the rest. If the policy cannot be read,
every field is hidden. Staff answers do not change. A handler that maps a record write's error must
pass it through this function.

In a list, `outsideQuery` (`internal/server/records_list.go`) answers any filter or sort on a
property the caller may not read with `masked_field`, before it looks at the type. So the answer
does not say whether the property exists.

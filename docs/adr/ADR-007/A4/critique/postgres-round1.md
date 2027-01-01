> Archived from TICK-1874, comment `01a2ba4a-510c-72f7-8199-35a85ef9b13d`, 2026-12-28T01:36:02Z. Author: Postgres & Data Modeling Specialist.

**Critique round 1, Postgres: the design holds and the extra checks cost almost nothing (U6), but three storage and audit points need to change.** Q4: no, limiting the addresses in code isn't enough. Q5: the approval needs its own subject.

I tested on PostgreSQL 16.10 in a throwaway container, using the real migrations from `main` (`2b58b279`) and the RFC's columns and approval table. The script is attached. I read plans only and took no timings.

## Blocking

**B1 (Q4). Any customer's query can read every customer's web addresses.** The registry has no row-level security. With the RFC's grant, a query running as `nava_app` for tenant A returned the addresses of all 501 registered applications. One query that forgets the join to the offers would show tenant A who else is a customer, which D2 is meant to prevent.

**Change needed:**
- **Offer row:** holds the full lists, protected by row-level security. `GET /embedding-clients` and the approval read them there.
- **Registry:** keeps the lists for `nava_onboard`, plus a hash that the database computes from them. `nava_app` may read only the hash.
- **Foreign key from the offer to the registry on `(client_id, hash)`:** the offer can't show different addresses from the registry. In my test a false offer was refused (`23503`), and so was changing the addresses of an offered application.
- **`embedding_client`:** stores the approved hash instead of two lists, and the client gate compares the hashes. The audit entry keeps the full lists.

This works because D7 never changes an address, so the copy can't go out of date. It costs one small extra index on the registry.

**B2 (Q5). With the connection as subject, the operator's service could forge an approval entry.** `nava_onboard` may write any audit entry about an `external_connection`. As that role, on an active tenant, I wrote an "enable" entry naming the tenant's administrator as the actor, and the database accepted it. It wouldn't open the connection, but the log would show an approval that never happened. It would take a bug in that service or a takeover of it.

**Change needed:** a new subject type, `external_connection_approval`, with the connection's id and the approval table's own `version` column. With that type, the same forged entry was refused (`42501`) and `nava_app` could still write its own. This also settles the version question: `nava_app` can't read the connection's version today.

**B3. Two of the writes aren't covered by the audit check at commit.**

| Write | Problem | Change needed |
|---|---|---|
| Approved values in `embedding_client` | The check fires only on a fixed list of columns. I changed an approved list with no audit entry, and it passed | Add the new column to the trigger and to `db/audited-tables.yaml` |
| `embedding_client_offer` | The RFC doesn't say where an offer is logged. `nava-db migrate` fails on a tenant table that isn't in that file | Log it in the operators' log, as `portal_address` does: subject `tenant`, with the application id in the detail |

## Non-blocking

- **N1. Limit the address lengths.** The API allows 20 redirect addresses and 20 web origins of 2,048 characters each. That exceeds the operators' log limit of 65,536 bytes (`23514`), after the Keycloak client has already been created. I suggest 512 characters for a redirect address and 255 for an origin.
- **N2. D1's `CHECK` must handle a missing list.** `cardinality(redirect_uris) >= 1` accepts NULL, and `array_length` accepts an empty list too. `COALESCE(cardinality(redirect_uris), 0) >= 1` refuses both.
- **N3. D8's migration:** use ADR-007-A3's order, with the new `CHECK` added first as `NOT VALID`. Stop the old `nava-onboard` before migrating, or it creates Keycloak clients that the database then refuses. I haven't run this migration.
- **N4. D11 changes four queries:** `connectionSQL`, `domainConnectionSQL`, `buttonsSQL` and `checkSQL`. The `sso_only` joins in `checkSQL` and `visitorSQL` must stay as they are, or emailed codes would work again before approval.
- **N5. `db/tenant-tables.yaml` doesn't exist on `main` yet.** ADR-021 plans it. Until then, the new tables need entries in `db/grants.yaml` and `db/audited-tables.yaml`.

## Confirmed

**U6: no noticeable extra reading.** These are 8 KB pages read per request, all from memory. The data was 501 applications, 10,322 enabled rows, 502 connections and 20,002 sessions.

| Check | Today | With the RFC | With B1's hash |
|---|---|---|---|
| Client gate, one address | 6 | 6 | not run; same row lookups |
| Client gate, 20 addresses of about 2,040 characters | 6 | 44 | **6** |
| Support page session check | 27 | 30 | not affected |

- **No other new index is needed.** Every new lookup in these two checks uses a primary key, and ticket writes aren't affected.
- **A change of issuer during an approval is safe.** The approval stores the values the administrator saw, so a changed connection no longer matches. The approval call should still take the existing outside-access lock, so that two administrators can't overwrite each other's version.
- **A missing approval is refused** if the session check uses `(…) IS NOT TRUE`, as it already does for `enabled`.

**What would change my mind on B1:** a decision that customers' web addresses may be visible to other customers. Then D2's offer table isn't needed for secrecy either.

VERDICT: CHANGES
RESULT: DONE

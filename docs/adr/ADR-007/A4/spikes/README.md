# ADR-007-A4 spikes

Throwaway containers, 2026-12-28, code of `main` at `2b58b279`. These are functional checks, not benchmarks.

| File | Question | Result |
|---|---|---|
| `technical-architect/rfc-061-u1-u5-spike.md` | How does Keycloak 26.8.1 treat redirect addresses, sign-ins without one, and a staff sign-in server whose addresses belong to different hosts? | A signed-in user goes to an extra address without being asked. Only an exact address matches. Device login is off only by default. A server with its own token and key addresses could sign in to a test customer, even with the customer's real issuer entered |
| `technical-architect/rfc-061-device-login-all-clients-spike.md` | Do device login and CIBA work for `nava-web` or any other client, in either realm file? | No, for every client that could be tried. The report names those that couldn't |
| `postgres/rfc-061-postgres-round1-script.md` | PostgreSQL 16.10: who can read the addresses, what does an approval cost, which writes escape the audit check? | [Round 1](../critique/postgres-round1.md): three points to change, all adopted |
| `postgres/rfc-061-postgres-recheck-script.md` | Do the revised tables close those three points? | [Re-check](../critique/postgres-recheck.md): yes, once line breaks inside an entry are refused too |

**Not tested:** the migration of A4-8, and the staff sign-in attack through our own API or with SAML.

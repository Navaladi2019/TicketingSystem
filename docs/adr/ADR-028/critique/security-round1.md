<!-- Archived from TICK-39, comment 01a2b171-770d-7e36-be68-bb80a207158f, 2026-12-26T08:22:13Z -->

## Critique, round 1: security review of RFC-053

| Record | Verdict | Blocking |
|---|---|---|
| **ADR-027** (encryption, alert) | **CHANGES** | S1, S2 |
| **ADR-028** (environments) | **CHANGES** | S3 |

None of these is exploitable with only a customer's token. S1 and S2 need a position on the internal network, S3 needs a copy of a backup, and there is no production yet. All three must be closed before the first customer.

## Your three questions

- **Must Keycloak's traffic join ADR-027? Yes**, for the calls our services make to Keycloak (S1). Telemetry and metrics can be a separate decision.
- **Are the certificate design and offline keys sound? Yes:** our own offline CA, one per pod, separate from Temporal's. S4 to S6 are gaps to fill in.
- **Is the non-prod data rule right? Yes**, including no masked copies. Its enforcement is weaker than the RFC says (S3).
- **RFC question on R3 (someone with a production login copies tables out):** access rules alone are enough only while there are no customers. Make TICK-40 a condition for the first customer, not a "look again".

## Blocking

**S1 · ADR-027 · High · Keycloak's keys are fetched over plain HTTP**
- **Attack:** someone on the path between `nava-core` and Keycloak answers the signing-key request with their own key. They then sign a token for any synced user of any tenant whose ids they know. Row-level security doesn't help, because the token counts as valid.
- **Proven:** in the attached test, the current code accepts the forged token as tenant A, even with the issuer set to an `https` address. The genuine token works and, before the tampering, the forged one is refused.
- **Also exposed on this path:** the `nava-onboarding` secret, whose account holds `manage-realm`.
- **Why it can't wait:** D1 stops a fake database, but this gives the same attacker every tenant without touching the database.
- **Fix:**
  - Keycloak serves HTTPS inside the network, with a certificate from `nava-certs`. Services check it against that CA's file.
  - Services refuse to start if an address they fetch from is `http`: `NAVA_OIDC_FETCH_BASE_URL` (or the issuer, when that is unset), `NAVA_KEYCLOAK_URL` and `NAVA_KEYCLOAK_TOKEN_URL`. Use D4's exemption and no other.
  - The health address on port 9000 may stay HTTP.

**S2 · ADR-027 · High · backups can still travel unencrypted**
- **Attack:** someone on the network reads a base backup, which holds every tenant's data plus Keycloak's and Temporal's.
- **Cause:** in `pg_hba.conf`, `all` doesn't match physical replication, so `hostnossl all all … reject` doesn't cover it. The settings table has no row for backups or standbys, and the backup client's default, `prefer`, doesn't check the server.
- **Proven on PostgreSQL 16.10:** with the RFC's reject line and the backup line left as `host`, an unencrypted `nava_backup` replication login is accepted. Adding the line below, and making the backup line `hostssl`, refuses it.
- **Fix:** add `hostnossl replication all … reject` for IPv4 and IPv6, make the backup and standby lines `hostssl`, and add a `verify-full` row for both clients. CI-2 must include a replication login.

**S3 · ADR-028 · High · the environment check misses the most sensitive copies**
- **Attack:** someone restores a production backup outside production.
- **D11 stops only our own services:**
  - **Keycloak and Temporal never read `installation`.** Keycloak's database normally holds the realm's private signing keys (known Keycloak behaviour, not tested here). A copy would then let its holder sign tokens for every tenant.
  - **Anyone with `psql`** can read a restored copy.
  - **A database without the row** gets whatever label `nava-db` is set to, so an older production backup could become `staging`.
- **What really protects a copy is the backup key, and no document designs backups yet.**
- **Fix:**
  - Decide here that backups are encrypted before they leave the database host, and that the key exists only inside production and offline.
  - `temporal-server` and Keycloak's start script check the row too.
  - `nava-db` never changes an existing row, and refuses to label a database that already holds tenants unless an operator confirms it.
  - D11 and encrypted backups are required before the first customer. The RFC gives D11 no deadline.
  - If a production Keycloak copy ever leaves, replace the realm keys. Put this in the runbook.

## Non-blocking, to write into the ADRs

| # | Record | Gap | Change |
|---|---|---|---|
| **S4** · Medium | 027 | Temporal's client certificates get no lifetime, leak procedure or expiry alert; the probe covers only databases. A stolen `nava-worker` certificate reaches every tenant (AR-001), and I found no way to block one certificate | State the lifetime. After a leak, replace the client CA. Each service reports its own certificate's expiry |
| **S5** · Medium | 027 | The RFC doesn't say where server keys are created or how offline CA keys are protected. Either key holder can issue a certificate alone, unseen | Create keys on the server and send only a signing request. Encrypt the CA key with a passphrase. Log every serial number issued |
| **S6** · Low | 027 | A database CA could sign any name | Limit each CA to its pod's names (a critical name constraint). Database certificates are for servers only |
| **S7** · Medium | 027 | PgBouncer and Keycloak don't refuse a weak setting. PgBouncer's default, `prefer`, encrypts without checking the server | CI checks these settings in every environment's deployed files, not only compose |
| **S8** · Low | 027 | A base backup copies the data directory, including a server key stored there | Keep keys outside it |
| **S9** · Medium | 028 | A practice restore keeps the label `production`, `pod1`, so live services would accept it. It also brings back deleted tenants | Give it its own label. Keep `nava-onboard` and `nava-groupsync` off too. Re-run deletions, as ADR-022 requires |
| **S10** · Medium | 028 | "No route from staging to production" has no test | From staging, try production's database, Keycloak and Temporal; each must fail |
| **S11** · Low | 028 | D10 doesn't name tickets, pull requests or agent prompts, where log lines and query plans get pasted | Name them |
| **S12** · Medium | New | R5 omits the hop from the public entry point to `nava-core`, which carries every user's token | Add it to R5; decide before the first customer |

## Confirmed

- `verify-full` rather than `require`, and compose not exempt.
- Separate database and Temporal CAs. Temporal takes identity from the certificate name alone.
- Temporal's configuration has no database TLS today.
- The alerts carry no tenant label, and D8 sends no customer data to staging.
- D14 keeps a customer's trial tenant inside production, behind the same tenant wall.

**What would change my mind:** for S1, proof that services can't be configured to fetch keys over HTTP in production. For S3, an accepted backup design with the same key rule.

**Not checked:** TLS name checks in the pinned PgBouncer, Temporal and Keycloak versions (U3, CI-3). `multica repo checkout` failed for me too, so I used a separate clone at `2c37d069`.

**Test:** `jwks_onpath_adversarial_test.go` (attached) belongs in `internal/identity/keycloak/`. It fails today by design, so I haven't opened a PR; the S1 task should start from it. It passes once the adapter refuses a plain `http` fetch address. Tests that use a loopback `http` address will need the D4 exemption.

VERDICT: CHANGES (ADR-027: S1, S2; ADR-028: S3)
RESULT: DONE

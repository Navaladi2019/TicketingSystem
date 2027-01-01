---
title: "Upgrade: outside users"
section: operations
status: in-progress
sources: [db/README.md, docs/adr/ADR-017-outside-users.md, docs/delivery/plan-adr-017.md, docs/data/identity.md, db/migrations/20261221170000_external_principals.sql, db/migrations/20261221170100_external_principals_validate.sql, internal/platform/config/config.go, db/migrations/20261224100000_portal_tables.sql, docs/operator/support-portal.md, db/migrations/20261225100000_external_connection.sql, db/migrations/20261227100000_external_address_update.sql, db/migrations/20261228141500_external_identity_removed_domain.sql, deploy/compose/pgbouncer/pgbouncer.ini, docs/operator/company-connections.md, db/migrations/20270101214922_external_identity_worker_select.sql]
adrs: [ADR-017, ADR-017-E3, ADR-017-E4, ADR-017-E5]
stories: [S68, S69, S70, S71, S72]
tables: [principals, external_access_settings, external_connection]
tests: [TestTICK1512UpgradeAndDown, TestFirstPartyClientsRefusesThePortalClientID, TestRunRefusesThePortalClientIDAsFirstParty, TestTICK1534UpgradeAndDown, TestTICK1639Down, TestRunRefusesABadPortalCodeKey]
---

For an installation that already runs. [ADR-017](../adr/adr-017.md) lets a tenant's customers sign in, over several releases. **Deploy them in order, each one everywhere before the next.**

```mermaid
flowchart LR
    A["S68<br/>group sync ignores<br/>outside users"] --> B["S69<br/>every server and worker<br/>knows the new kind"] --> C["S70<br/>first outside user<br/>can sign in"] --> D["S71<br/>sign-in through<br/>a company"] --> E["S72<br/>guests, after the<br/>code key is set"]
```

## Steps

1. **Deploy [S68](../stories/s68.md)** to every installation. Without it, one outside user stops a tenant's group sync, and staff who leave keep their access.
2. **Check `NAVA_FIRST_PARTY_CLIENTS`.** `nava-core` and `nava-onboard` now refuse to start if it contains `nava-portal`, an id reserved for the support page.
3. **Run S69's `nava-db migrate`, then deploy [S69](../stories/s69.md) to every server and every worker.** The new programs need the new table and grant. The two migrations only change the catalogue and check existing rows, so nothing is rewritten.
4. **Confirm that no older `nava-core` or `nava-worker` is still running.**
5. **Set up what [S70](../stories/s70.md) needs:** a mail relay, a wildcard address with its certificate, a reverse proxy and two keys ([Run the support page](support-portal.md)). Check the database limit: `nava_portal` adds 5 connections, 247 of 247 in total.
6. **Run S70's `nava-db roles` with `DBROLES_PASSWORD_NAVA_PORTAL` set** (it creates the role `nava_portal`), **then S70's `nava-db migrate`** (three migrations; without the role they fail). **Add `nava_portal = pool_size=5` to PgBouncer's `[users]` section** and reload it. Then deploy S70 to every server and worker, **`nava-onboard` and `nava-purge` included**: the first serves the support addresses, the second deletes expired sign-in rows. Start `nava-portal` last. Without `NAVA_PORTAL_DOMAIN` nothing is open yet.
7. **Open one tenant.** The first outside user can exist only once the operator gives the tenant an address **and** its administrator switches outside access on. That is the point of no return.
8. **For [S71](../stories/s71.md), run its `nava-db migrate` first** (two migrations, no new role). Run it at a quiet time: audited writes wait while the first migration runs. It waits at most 5 seconds for each lock. If it times out, that migration changed nothing; run `nava-db migrate` again. Then deploy `nava-core`, `nava-onboard`, `nava-purge` and `nava-portal` everywhere **before the operator connects the first company**. An older `nava-core` does not know connections, so disabling one would not end its sessions there.
9. **For [E5](../adr/adr-017-e5.md) (a changed address), run `nava-db migrate` first, then deploy `nava-portal`.** One short migration, which waits at most 5 seconds for each lock. The other way round, a sign-in whose address changed fails with 500 until the migration has run. The older `nava-portal` runs unchanged on the new schema. Addresses are saved as people sign in; nothing is filled in beforehand.
10. **For TICK-1918 (removed domains), run `nava-db migrate` first, then deploy `nava-core` everywhere.** The other way round, removing a domain fails with 500 until the migration has run. The migration waits at most 200 ms for each lock and is tried again up to ten times. If it still fails, it changed nothing; run it again at a quieter time. **Don't remove a company's domain until every `nava-core` is replaced:** an older one leaves its people linked to the company. While the migration updates, every request that reads principals waits; the 200 ms doesn't limit that. We expect it to be short with few outside users, but haven't measured it. With many, time the migration on a copy of the database first.
11. **For [S72](../stories/s72.md) (guests), set `NAVA_PORTAL_CODE_KEY` on `nava-core` first,** to the value `nava-portal` already has. With a portal domain and no such key, the new `nava-core` doesn't start (`TestRunRefusesABadPortalCodeKey`). Then run `nava-db migrate` (one short migration, which waits at most 5 seconds for its lock), and deploy `nava-core`, `nava-worker` and `nava-portal` everywhere. **Only then may an administrator set `methods.guest` to true.** An older `nava-core` or `nava-worker` doesn't know a guest's stricter limit, and would show them every ticket in their name.

## Why every server and worker

An older program does not know the kind `external`. It would not limit an outside user to their own tickets. Nothing goes wrong while no outside user exists, and none can before step 7.

## Going back

| When | Can you go back? |
|---|---|
| Before the first outside user | Yes. Redeploy the programs of the release you came from and leave the schema as it is; S69 and S70 only add to it, and tighten who can join a group. |
| After the first outside user | **No.** An older program does not limit outside users to their own tickets. Switch outside access off for the tenant and fix forward. S70's Down migration refuses too, once there is an outside user, a support address, or an audit entry about a customer company, a person or an invitation (`TestTICK1534UpgradeAndDown`). S71's refuses once a connection was ever made (`TestTICK1639Down`). |
| From S72 to S71 | Switch guests off at every tenant first. Guests can't come back to their tickets meanwhile; the tickets stay. |

---
title: "Upgrade: outside users"
section: operations
status: in-progress
sources: [db/README.md, docs/adr/ADR-017-outside-users.md, docs/delivery/plan-adr-017.md, docs/data/identity.md, db/migrations/20261221170000_external_principals.sql, db/migrations/20261221170100_external_principals_validate.sql, internal/platform/config/config.go, db/migrations/20261224100000_portal_tables.sql, docs/operator/support-portal.md]
adrs: [ADR-017]
stories: [S68, S69, S70]
tables: [principals, external_access_settings]
tests: [TestTICK1512UpgradeAndDown, TestFirstPartyClientsRefusesThePortalClientID, TestRunRefusesThePortalClientIDAsFirstParty, TestTICK1534UpgradeAndDown]
---

For an installation that already runs. [ADR-017](../adr/adr-017.md) lets a tenant's customers sign in, over several releases. **Deploy them in order, each one everywhere before the next.**

```mermaid
flowchart LR
    A["S68<br/>group sync ignores<br/>outside users"] --> B["S69<br/>every server and worker<br/>knows the new kind"] --> C["S70<br/>first outside user<br/>can sign in"]
```

## Steps

1. **Deploy [S68](../stories/s68.md)** to every installation. Without it, one outside user stops a tenant's group sync, and staff who leave keep their access.
2. **Check `NAVA_FIRST_PARTY_CLIENTS`.** `nava-core` and `nava-onboard` now refuse to start if it contains `nava-portal`, an id reserved for the support page.
3. **Run S69's `nava-db migrate`, then deploy [S69](../stories/s69.md) to every server and every worker.** The new programs need the new table and grant. The two migrations only change the catalogue and check existing rows, so nothing is rewritten.
4. **Confirm that no older `nava-core` or `nava-worker` is still running.**
5. **Set up what [S70](../stories/s70.md) needs:** a mail relay, a wildcard address with its certificate, a reverse proxy and two keys ([Run the support page](support-portal.md)). Check the database limit: `nava_portal` adds 5 connections, 245 of 247 in total.
6. **Run S70's `nava-db roles` with `DBROLES_PASSWORD_NAVA_PORTAL` set** (it creates the role `nava_portal`), **then S70's `nava-db migrate`** (three migrations; without the role they fail). Then deploy S70 to every server and worker, and start `nava-portal`. Without `NAVA_PORTAL_DOMAIN` nothing is open yet.
7. **Open one tenant.** The first outside user can exist only once the operator gives the tenant an address **and** its administrator switches outside access on. That is the point of no return.

## Why every server and worker

An older program does not know the kind `external`. It would not limit an outside user to their own tickets. Nothing goes wrong while no outside user exists, and none can before step 7.

## Going back

| When | Can you go back? |
|---|---|
| Before the first outside user | Yes. Redeploy the programs of the release you came from and leave the schema as it is; S69 and S70 only add to it, and tighten who can join a group. |
| After the first outside user | **No.** An older program does not limit outside users to their own tickets. Switch outside access off for the tenant and fix forward. S70's Down migration refuses too, once there is an outside user, a support address, or an audit entry about a customer company, a person or an invitation (`TestTICK1534UpgradeAndDown`). |

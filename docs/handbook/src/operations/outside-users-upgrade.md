---
title: "Upgrade: outside users"
section: operations
status: in-progress
sources: [db/README.md, docs/adr/ADR-017-outside-users.md, docs/delivery/plan-adr-017.md, docs/data/identity.md, db/migrations/20261221170000_external_principals.sql, db/migrations/20261221170100_external_principals_validate.sql, internal/platform/config/config.go]
adrs: [ADR-017]
stories: [S68, S69]
tables: [principals, external_access_settings]
tests: [TestTICK1512UpgradeAndDown, TestFirstPartyClientsRefusesThePortalClientID, TestRunRefusesThePortalClientIDAsFirstParty]
---

For an installation that already runs. [ADR-017](../adr/adr-017.md) lets a tenant's customers sign in, over several releases. **Deploy them in order, each one everywhere before the next.**

```mermaid
flowchart LR
    A["S68<br/>group sync ignores<br/>outside users"] --> B["S69<br/>every server and worker<br/>knows the new kind"] --> C["S70<br/>first outside user<br/>can sign in"]
```

## Steps

1. **Deploy [S68](../stories/s68.md)** to every installation. Without it, one outside user stops a tenant's group sync, and staff who leave keep their access.
2. **Check `NAVA_FIRST_PARTY_CLIENTS`.** `nava-core` and `nava-onboard` now refuse to start if it contains `nava-portal`, an id reserved for the coming portal.
3. **Run S69's `nava-db migrate`, then deploy [S69](../stories/s69.md) to every server and every worker.** The new programs need the new table and grant. The two migrations only change the catalogue and check existing rows, so nothing is rewritten.
4. **Confirm that no older `nava-core` or `nava-worker` is still running.**
5. Only then deploy S70, which is not built yet.

## Why every server and worker

An older program does not know the kind `external`. It would not limit an outside user to their own tickets. Nothing goes wrong while no outside user exists, and none can before S70.

## Going back

| When | Can you go back? |
|---|---|
| Before the first outside user | Yes. Redeploy the programs of the release you came from and leave the schema as it is; S69 only adds to it. |
| After the first outside user | **No.** An older program does not limit outside users to their own tickets. Switch outside access off for the tenant and fix forward. |

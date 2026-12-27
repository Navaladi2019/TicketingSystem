# Upgrade steps, drift check and takeover runbook

Part of [ADR-016-A1](../../ADR-016-A1-operator-service-least-access.md) (**ACCEPTED**, 2026-12-27). The Technical Lead plans TICK-1731 from this file. Nothing here is built yet.

> **Corrected by [erratum E1](../../ADR-016-E1-a1-delete-the-retired-account.md)** (ACCEPTED, 2026-12-27). Step 6, part 1 now deletes `nava-platform`; without that, steps 7 and 8 could never pass. The expected-items file also lists our own clients' addresses, and the check's limits are stated.

- **Tenant** = one customer. **IdP** = a tenant's own company login. **Realm** = a separate set of accounts in Keycloak, our sign-in system: `nava` for customers, `nava-operators` for our staff. **Adapter** = our code that talks to Keycloak. **Realm file** = the realm settings we ship.
- **`nava-onboard`** = the service our staff use; **`nava-directory`** = the new program that holds the one remaining Keycloak secret. Names with an underscore (`nava_app`, `nava_drift`) are database roles. **`nava-onboarding`**, **`nava-platform`** = the two Keycloak accounts of today.
- **R6** = a residual risk, listed in the ADR.

## Upgrade

Existing realms don't change on import, so `tools/realm-upgrade` gains the options named below. The options of steps 2 and 5 are safe to repeat. Repeating those of step 6 is safe too, but everyone has to sign in again.

| Step | What | If you stop here |
|---|---|---|
| 0 | Check that no access-token lifetime is above 15 minutes, in either realm or on a single client | Nothing changed |
| 1 | Set `max_connections` to 300 and restart PostgreSQL. Create the roles `nava_directory` and `nava_drift` and the PgBouncer entry, **then** run the migrations, because a policy can't name a missing role. This only adds rights | The old release works |
| 2 | `realm-upgrade --directory-account`: **add** `manage-organizations`, and the `nava-directory` audience in the operators' realm. Refuses if the role is missing | The old release works |
| 3 | Start `nava-directory` | Nothing calls it yet |
| 4 | Deploy the new release. **Stop** the old `nava-onboard`, then start the new one without the three old settings: two at once could fill the 8 database connections and leave every setup waiting. Restart `nava-core` on the new release. **From here the 15-minute token limit is live** in all three services that check tokens (`nava-directory` has it from step 3). It must be live before the realm keys are replaced in step 6 | Interrupted setups resume with their original key |
| 5 | `realm-upgrade --retire-manage-realm`: remove `manage-realm`, disable `nava-platform`. Both work at once. It isn't deleted yet, so that going back stays possible. Refuses unless step 2 is done | Rolling back to the old release now needs both restored first |
| 6 | Replace everything the old service held or could have made, in the order of "Step 6 in detail" below | **Until step 8 has passed, the installation counts as not upgraded.** **From part 1 on there is no way back to the old release** ([E1](../../ADR-016-E1-a1-delete-the-retired-account.md)); fix a problem and go on |
| 7 | **Run the drift check until it passes.** Tenants whose IdP isn't recorded yet are listed as "not recorded"; at this step alone they don't count as findings | An earlier takeover may still have a way in |
| 8 | Record the IdP of each tenant that existed before the upgrade, then **run the check once more, with no exception.** This pass ends the upgrade. With no such tenant, step 7 is already that pass | A rewritten IdP may still be in place |
| 9 | Next release: migration `record_index_fields_slot_revoke` takes `UPDATE (slot)` from `nava_app` | `nava_app` keeps a right it no longer uses |

An earlier run of the check, after step 5, is useful for finding problems but doesn't count.

### Step 6 in detail

The order matters. An access token made with the old secret works for up to 5 more minutes. In that time its holder could register a client with a long token lifetime, get a token signed with a **new** key, and delete the client again. The check would find nothing. So the wait comes first, and the keys after it.

1. **Secret and passwords.** Replace the `nava-onboarding` secret and the passwords of `nava_app`, `nava_onboard` and `nava_tenant_list`, because the old service held all four. Restart `nava-directory`, `nava-onboard` and `nava-core` with the new values.
   **Then delete the retired client: `realm-upgrade --delete-platform-client`** ([E1](../../ADR-016-E1-a1-delete-the-retired-account.md)). Its service account and rights go with it. It refuses while the client is enabled, because step 5 hasn't run then. If the client is already gone, it changes nothing. If it is left in place, steps 7 and 8 report it every time, even though it is disabled.
2. **Wait 5 minutes,** until every token made with the old secret has expired.
3. **Registration tokens.** Replace the registration access token of every client: `POST /clients/{id}/registration-access-token` as Keycloak's administrator, then discard the answer. A token from an earlier registration otherwise keeps changing its client after every secret is replaced.
4. **Realm keys.** Replace all four generated keys of the realm `nava` and delete the old ones. Then restart `nava-core` and every other service that checks `nava` tokens, because they cache the old key. Everyone signs in again. A token signed before this step stops working, whatever its lifetime.
5. **End all sessions:** `POST /admin/realms/nava/logout-all`. A test showed that this ends them. That replacing the other three keys does so too is not tested.

Today two services check `nava` tokens: `nava-core` and `nava-onboard`. `realm-upgrade` does the deletion in part 1 as `--delete-platform-client`, and parts 3 to 5 as `--replace-registration-tokens`, `--replace-realm-keys` and `--end-sessions`.

**If the check finds a changed lifetime, or a planted client, account, password or IdP:** clean up, repeat parts 3 to 5, then rerun the check. Whoever used it may have made tokens or sessions with the new keys.

### What it interrupts

- The PostgreSQL restart in step 1 interrupts all customers for its duration. Do it in a maintenance window.
- Setup is unavailable only while `nava-onboard` restarts (steps 4 and 6) and while `nava-directory` restarts in step 6. Operators see 503 and repeat the request.
- **Steps 4 and 6 also touch customers:** `nava-core` restarts, and in step 6 everyone signs in again. No production installation exists yet, so today this affects development only.
- The realm files in `deploy/keycloak` and `deploy/compose/keycloak/import` get the final state, for new installations.

## The drift check (steps 7 and 8)

`nava-directory check-drift` is a one-shot command in its own container. It **only reads** Keycloak and never repairs. It prints each finding and exits 1. If the only thing missing is IdP records, it lists those tenants and exits 3. If any read fails it says "not complete" and exits 2, never a pass.

**Credentials: Keycloak's administrator, typed in by the person who runs it.** That is the same password `tools/realm-upgrade` already uses.

- It lives in Keycloak's `master` realm, where neither service account can reach it. A checking account inside `nava` could itself have been changed by the takeover.
- No running service gets a new right, and no new standing secret exists.
- The administrator's token lasts 60 s and the check can take much longer. The command renews it with the refresh token of its sign-in.
- For the database it uses `nava_drift` and `nava_tenant_list` ([ADR-016-A1](../../ADR-016-A1-operator-service-least-access.md) A1-2). Both passwords stay on the operator host, not in the `nava-directory` service.

| Compared in Keycloak | With | A finding is |
|---|---|---|
| Holders of every admin role, **directly, through a group, or through another role** | The realm file | Any other holder, a disabled account included |
| Signing-key providers | Keycloak's four generated defaults (`rsa-generated`, `rsa-enc-generated`, `hmac-generated`, `aes-generated`), one of each | Any other type or number. An installation with its own keys lists them in the expected-items file below |
| Sign-in flows, realm settings, registration policies, required actions, client scopes, user profile | The realm file | Any difference |
| **Token and session lifetimes of the realm:** every `*Lifespan` and `*Timeout` setting for tokens, sessions, offline sessions and codes | The realm file; those it doesn't name, with a fresh import's values | Any difference |
| **Lifetimes set on a single client:** `access.token.lifespan` and the four `client.*session*` attributes | Not set, unless the realm file sets them | Any |
| Clients | The realm file and `embedding_client_registry` | One in neither, **even if it is disabled**; one whose settings differ from what the adapter creates, the password grant included; **a redirect address or web origin, of a host client or of our own clients, that is in neither the realm file nor the expected-items file**; one with claim mappers of its own; any initial access token. `nava_onboard` can write the registry, so a listed client still has to pass the settings and admin-role checks |
| Each tenant's IdP: settings, on/off, first sign-in flow, its one mapper, its organization | The newest row in `tenant_idp_settings`, and the adapter's fixed values | Any difference, or a live tenant with no row. Ignored: `internalId`, `types` and `clientSecret` |
| IdPs and organizations | `tenants` | One that belongs to no tenant, or to an abandoned one |
| Stored passwords and one-time codes of users in `nava` | None expected. Setup creates none; people sign in through their company | Any, unless listed |

**Expected-items file:** a reviewed file in the installation's configuration for deliberate exceptions, such as local test users, and for the redirect addresses of each host application. **It also lists the redirect addresses and web origins of our own clients,** because the production realm file ships `nava-web` with none and each installation adds its own ([E1](../../ADR-016-E1-a1-delete-the-retired-account.md)). The shipped file is empty. So whoever sets up an installation adds the addresses of `nava-web`, and an operator who registers a host application adds that one's.

**What each tenant's IdP is compared with:**

- **New tenants:** setup writes the settings (A1-10). `nava_onboard` can write that row only while the tenant is `provisioning`, and nobody can change it. A later takeover therefore can't adjust the record to match a rewritten IdP. The platform log was not usable for this: `nava_onboard` can add false entries to it for live tenants.
- **Tenants that exist before the upgrade:** nothing trustworthy exists to compare with, so a person confirms the settings once. The command prints the settings with a fingerprint. `--record-idp` requires that fingerprint, reads the IdP again, and refuses if it differs. The first record is made only after step 7 has passed. The customer reads the client ID, issuer, addresses and certificates **from their own login system**, through a contact we already had, not one taken from the platform. The operator compares them with ours. The same applies when a customer changes its IdP later.
- **The command:** `check-drift --record-idp <tenant> --fingerprint <value> --reference <ticket>`. It never stores anything without being asked. No production installation exists, so today this affects development only.
- **The client secret isn't compared.** Keycloak hides it. Changing only that breaks the tenant's sign-in; it can't forge one.

**It covers only the realm `nava`.** The old service's accounts have no right in `nava-operators`, so a takeover of that service can't have changed it ([E1](../../ADR-016-E1-a1-delete-the-retired-account.md)).

**A new installation** runs this check once after it is set up. Until that run has passed, its risk ratings stay as they are today ([E1](../../ADR-016-E1-a1-delete-the-retired-account.md)).

**What it can't see:** a real user moved into another group, or linked to another person's account at the same company IdP; rows changed in our own database with the old passwords; and any change in `nava-operators` (R6).

## Takeover runbook

For a suspected takeover of `nava-onboard` or `nava-directory`:

1. Stop both. Setup, cancel and registration stop; customers are not affected.
2. End all operator sessions in `nava-operators`. A copied session otherwise renews for up to 10 hours.
3. Replace the secrets and database passwords the process held. **Wait 5 minutes.** Then do parts 3 to 5 of the upgrade's step 6: replace the registration access token of every client, replace the realm keys, end all sessions.
4. Run the drift check, remove each finding by hand, and repeat until it passes. If a finding was a changed lifetime, or a planted client, account, password or IdP, repeat parts 3 to 5 first.
5. End all customer sessions in `nava` once more, because one started with a planted password or a rewritten IdP can also last 10 hours. `POST /admin/realms/nava/logout-all` does it; access tokens already issued work for up to 5 more minutes.
6. Ask each tenant's administrator to confirm the members of its administrators group, its integration accounts and any support session in its log. For every tenant set up, or whose IdP was recorded, during the suspected period, confirm the IdP settings with the customer again. That record may be the attacker's own.
7. Start both again.

A normal upgrade doesn't need this runbook, unless its drift check finds something.

# Moving operators to their own realm

ADR-016 D12 (S67). Operators sign in at a Keycloak realm of their own, `nava-operators`, with a password **and** a one-time code. Customers stay in `nava`. Do this once per installation. The ADR wins over this page.

**Why the order matters.** A tenant's id comes from the operator's Keycloak id and the request key. After the move, operators have new ids, so a setup still stuck on `provisioning` cannot be finished: a retry would start a second tenant. `nava-onboard` of this release also **refuses to start** while `NAVA_OPERATORS` names the customers' issuer, so stuck setups are finished on the **previous** release, before step 4.

## Steps, in this order

1. **Import the realm.** Import `deploy/keycloak/realm-nava-operators.production.json` (production; it holds no user and no credential) into the same Keycloak. The development stack imports `deploy/compose/keycloak/import/realm-nava-operators.json` by itself. Check in the admin console: no identity providers, no organizations, brute-force lock on, one-time codes **not** reusable.
2. **Create each operator.** In `nava-operators`: create the user with a **first and last name** (without them sign-in is refused with "Account is not fully set up"), give them the realm role `nava-operator`, set a password, and have them register their one-time code (authenticator app). **Set the code up before the operator's id goes into `NAVA_OPERATORS` (step 4).** Note each user's Keycloak id.
3. **Finish stuck setups, on the previous release.**
   - Start no new onboarding from here until this release is deployed.
   - List the tenants in `provisioning` (`nava-operator tenant list --state provisioning`). For each, replay `POST /api/v1/operator/tenants` with its original key and body until it is `active`. One that cannot finish stays stuck and its domains stay claimed until it is cancelled, once every `nava-onboard` runs a release that has it: [Cancel a failed setup](onboarding.md#cancel-a-failed-setup).
   - List `provisioning` tenants **again, just before deploying** step 4. A setup that got stuck in between cannot be finished after the move.
4. **Deploy this release, with:**
   - `NAVA_OIDC_ISSUERS` on `nava-onboard` listing both issuers (`…/realms/nava` and `…/realms/nava-operators`);
   - `NAVA_ONBOARD_ISSUER` still the customers' issuer (tenant bindings keep it);
   - `NAVA_OPERATORS` = `<operators issuer>|<user id>`, one entry per operator from step 2. An entry naming the customers' issuer stops `nava-onboard` from starting.
   - `nava-core` and every other service keep trusting the `nava` issuer only.
5. **Check.** Sign in: `NAVA_OPERATOR_ISSUER_URL=<keycloak>/realms/nava-operators nava-operator tenant list`. It asks for the one-time code with no echo, or reads `NAVA_OPERATOR_TOTP`. A wrong code or a locked account prints "sign-in refused" and exits 1.
6. **Set brute-force lock and a password policy on the live `nava` realm.** Importing never changes a realm that exists, so a running `nava` does not get what the shipped production file now sets (TICK-1477). In the admin console (Realm settings > Security defenses > Brute force detection, and Authentication > Policies > Password policy) set what `deploy/keycloak/realm-nava.production.json` holds: `bruteForceProtected`, `failureFactor`, `maxFailureWaitSeconds`, `waitIncrementSeconds`, `maxDeltaTimeSeconds`, and `passwordPolicy`. A new password policy is not checked against existing passwords: weak ones stay until their owners change them.
7. **Remove the old operators from `nava`:**
   ```sh
   read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD   # never inline: it would land in shell history
   KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs --remove-operators
   ```
   Use `https://` for any remote `KEYCLOAK_URL`. It removes the operator role, user, clients, audience scope and sign-in flow from `nava`. It refuses, changing nothing, unless the realm `nava-operators` exists (`OPERATORS_REALM` names another). A second run prints `no changes`.
   **It deletes only the development user `operator@nava.test`.** The real operators' accounts in `nava` stay enabled, without the role. Before it deletes the role it prints every account that still holds it. **Save that list first**: it is printed once, because the role is deleted straight after. The old `NAVA_OPERATORS` value also holds the operators' ids. Then delete each of those accounts in the admin console (Users), and check that no `nava` user is left that was an operator.

## Adding an operator later

Create the user in `nava-operators` (with a first and last name), give the role, set the password, register the code, **then** add `<issuer>|<id>` to `NAVA_OPERATORS` and restart `nava-onboard`. Never the other way round. A user who has the role but no code set up gets an HTTP 500 from Keycloak, not a clear refusal; no token is issued, so do not take it for an outage: set up the code.

## Development

`operator@nava.test` (password `dev-only-operator`) has the fixed id `00000000-0000-4000-8000-00000000f101` and a fixed dev-only code secret (`NavaDevOperatorTotp1`). Development lets a code be reused so tests need not wait; production does not (a test pins it). The kits and Bruno read the code from `scripts/acceptance/operator-totp.mjs`.

## Upgraded development stacks

Keycloak imports a realm only when it does not exist. An older development stack keeps its old `nava` realm; import `realm-nava-operators.json` by hand (or recreate the volumes) and run step 7. The development `nava` realm sets neither brute-force lock nor a password policy, so step 6 is for production only.

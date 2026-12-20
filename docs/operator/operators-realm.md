# Moving operators to their own realm

ADR-016 D12 (S67). Operators sign in at a Keycloak realm of their own, `nava-operators`, with a password **and** a one-time code. Customers stay in `nava`. Do this once per installation. The ADR wins over this page.

**Why the order matters.** A tenant's id comes from the operator's Keycloak id and the request key. After the move, operators have new ids, so a setup still stuck on `provisioning` cannot be finished: a retry would start a second tenant. `nava-onboard` of this release also **refuses to start** while `NAVA_OPERATORS` names the customers' issuer, so stuck setups are finished on the **previous** release, before step 4.

## Steps, in this order

1. **Import the realm.** Import `deploy/keycloak/realm-nava-operators.production.json` (production; it holds no user and no credential) into the same Keycloak. The development stack imports `deploy/compose/keycloak/import/realm-nava-operators.json` by itself. Check in the admin console: no identity providers, no organizations, brute-force lock on, one-time codes **not** reusable.
2. **Create each operator.** In `nava-operators`: create the user, give them the realm role `nava-operator`, set a password, and have them register their one-time code (authenticator app). **Set the code up before the operator's id goes into `NAVA_OPERATORS` (step 4).** Note each user's Keycloak id.
3. **Finish stuck setups, on the previous release.**
   - Start no new onboarding from here until this release is deployed.
   - List the tenants in `provisioning` (`nava-operator tenant list --state provisioning`). For each, replay `POST /api/v1/operator/tenants` with its original key and body until it is `active`. One that cannot finish stays stuck and its domains stay claimed (AR-036).
   - List `provisioning` tenants **again, just before deploying** step 4. A setup that got stuck in between cannot be finished after the move.
4. **Deploy this release, with:**
   - `NAVA_OIDC_ISSUERS` on `nava-onboard` listing both issuers (`…/realms/nava` and `…/realms/nava-operators`);
   - `NAVA_ONBOARD_ISSUER` still the customers' issuer (tenant bindings keep it);
   - `NAVA_OPERATORS` = `<operators issuer>|<user id>`, one entry per operator from step 2. An entry naming the customers' issuer stops `nava-onboard` from starting.
   - `nava-core` and every other service keep trusting the `nava` issuer only.
5. **Check.** Sign in: `NAVA_OPERATOR_ISSUER_URL=<keycloak>/realms/nava-operators nava-operator tenant list`. It asks for the one-time code with no echo, or reads `NAVA_OPERATOR_TOTP`. A wrong code or a locked account prints "sign-in refused" and exits 1.
6. **Remove the old operators from `nava`:**
   ```sh
   KEYCLOAK_ADMIN_PASSWORD=... node tools/realm-upgrade/realm-upgrade.mjs --remove-operators
   ```
   It removes the operator role, user, clients, audience scope and sign-in flow from `nava`. It refuses, changing nothing, unless the realm `nava-operators` exists (`OPERATORS_REALM` names another). A second run prints `no changes`.

## Adding an operator later

Create the user in `nava-operators`, give the role, set the password, register the code, **then** add `<issuer>|<id>` to `NAVA_OPERATORS` and restart `nava-onboard`. Never the other way round.

## Development

`operator@nava.test` (password `dev-only-operator`) has the fixed id `00000000-0000-4000-8000-00000000f101` and a fixed dev-only code secret (`NavaDevOperatorTotp1`). Development lets a code be reused so tests need not wait; production does not (a test pins it). The kits and Bruno read the code from `scripts/acceptance/operator-totp.mjs`.

## Upgraded development stacks

Keycloak imports a realm only when it does not exist. An older development stack keeps its old `nava` realm; import `realm-nava-operators.json` by hand (or recreate the volumes) and run step 6.

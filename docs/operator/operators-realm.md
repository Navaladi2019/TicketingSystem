# Moving operators to their own realm

ADR-016 D12 (S67). Operators sign in at a Keycloak realm of their own, `nava-operators`, with a password **and** a one-time code. Customers stay in `nava`. Do this once per installation. The ADR wins over this page.

**Why the order matters.** A tenant's id comes from the operator's Keycloak id and the request key. After the move, operators have new ids, so a setup still stuck on `provisioning` cannot be finished: a retry would start a second tenant. `nava-onboard` of this release also **refuses to start** while `NAVA_OPERATORS` names the customers' issuer, so stuck setups are finished on the **previous** release, before step 4.

## Steps, in this order

1. **Import the realm.** Import `deploy/keycloak/realm-nava-operators.production.json` (production; it holds no user and no credential) into the same Keycloak. The development stack imports `deploy/compose/keycloak/import/realm-nava-operators.json` by itself. Check in the admin console: no identity providers, no organizations, brute-force lock on, one-time codes **not** reusable.
2. **Create each operator.** In `nava-operators`: create the user with a **first and last name** (without them sign-in is refused with "Account is not fully set up") and their work email, give them the realm role `nava-operator`, set a password, and have them register their one-time code (authenticator app). **Set the code up before the operator's id goes into `NAVA_OPERATORS` (step 4).** Note each user's Keycloak id.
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

## The operator web app in production

ADR-016 D11. `nava-onboard` serves the web app at `/` on the same listener as the operator API (`NAVA_ONBOARD_ADDR`). It signs in at the one issuer `NAVA_OPERATORS` names; `nava-onboard` refuses to start if the entries name more than one.

- **Expose it only to the operators' network, over TLS.** Put a TLS proxy in front of it, never the customers' ingress. Never join `nava-onboard` to the network of the Temporal screen, which asks for no login.
- **Restrict its outbound traffic** to PostgreSQL (through PgBouncer), Keycloak and the telemetry collector. Publishing a port puts the container on a network with a route out; nothing in the platform limits it (accepted risk R7).
- **Set the client's address.** The production realm file ships `nava-operator-web` with no redirect URI, so nobody can sign in through it until you add one: in `nava-operators`, set the client's valid redirect URI to exactly `https://<operator host>/` and its web origin to `https://<operator host>`. No wildcard.
- Sign-in asks for the password and a one-time code every time, a page reload included. A code works once, so wait for the next one (up to 30 s).

### A realm imported before this release

Importing never changes a realm that exists, so it has no `nava-operator-web`. Add the client, its browser flow and its role scope with the upgrade step, not by hand:

```sh
read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD
KEYCLOAK_URL=<keycloak admin URL> OPERATORS_REALM_FILE=deploy/keycloak/realm-nava-operators.production.json \
  node tools/realm-upgrade/realm-upgrade.mjs --add-operator-web
```

It changes only the operators' realm (`OPERATORS_REALM`, default the file's). A second run prints `no changes`. It never edits an existing client: it compares the client's flags, PKCE, scopes and browser flow with the file, and if they differ, or a redirect URI holds a wildcard, it names the differences, exits 1 and writes nothing. Correct the client, or delete it and run the step again. Your exact redirect URI is accepted. It also refuses to write an `http://` address into a realm that requires TLS, which is what happens when `OPERATORS_REALM_FILE` is left out in production. Then set the client's address, above. For a development stack, omit `OPERATORS_REALM_FILE`.

In the development stack the app is at `http://localhost:18082`, published on `127.0.0.1` only. `NAVA_OPERATOR_PORT` moves the port. The development realm accepts sign-in on that one port: Keycloak fills it into the redirect URIs when it imports the realm, so a stack whose realm already exists keeps the port it was imported with.

## An operator's name and email

ADR-029 D3a. An operator's access token carries their name and email, and the operator can change neither: a customer who is asked for access must be able to trust the name on the request.

- **Only an administrator sets them**, in `nava-operators` (Users > Details). Check them when you create the user: the operator can't correct a mistake.
- An operator without an email can sign in, and stays without one. They can't ask for support access until an administrator adds it.
- The account console is closed to operators. New passwords and codes are set up during sign-in.

### A realm imported before this release

Importing never changes a realm that exists. **Upgrade the realm first, then deploy `nava-onboard`**: until the realm is upgraded, tokens carry no name or email.

1. Run the upgrade step. If the realm has no `nava-operator-web` yet, [add it](#the-operator-web-app-in-production) first; otherwise the step skips it and must be run again later.
   ```sh
   read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD
   KEYCLOAK_URL=<keycloak admin URL> OPERATORS_REALM_FILE=deploy/keycloak/realm-nava-operators.production.json \
     node tools/realm-upgrade/realm-upgrade.mjs --lock-operator-profile
   ```
2. **Type every operator's first name, last name and email again** in the admin console, from your own records; don't only read them. Until now operators could change their own, and a look-alike or invisible character can't be seen. The step locks what is there and corrects nothing.
3. Deploy `nava-onboard`.

The step changes only the operators' realm (`OPERATORS_REALM`, default the file's), prints each change, and prints `no changes` on a second run. It makes email, first name and last name editable by administrators only and keeps the rest of your user profile settings. It takes `manage-account` and `view-profile` from the default role and from users who hold them directly, disables `account-console`, and adds the client scope `nava-operator-profile` to `nava-operator-cli` and `nava-operator-web`. It refuses, changing nothing, if the realm or `nava-operator-cli` doesn't exist. After an error, run it again: it finishes what is left. It runs alone, not together with another option.

It does not look at groups, or at other roles that contain `manage-account` of the client `account`: if you gave it to either, remove it by hand.

**After every Keycloak upgrade, run the step again.** It must print `realm-upgrade: no changes`. Any other output means the upgrade loosened the operators' realm. The run has just fixed it; report it to the platform team.

## Token lifetimes: check before you roll out the 15-minute limit

ADR-016-A1 A1-11. From the release that brings the limit, every service refuses a sign-in token made to last longer than **15 minutes**, for customers and operators alike. The limit is fixed in the code. Both shipped realms issue 5-minute tokens, but a realm or client you changed may issue longer ones, and then **nobody could sign in through it**. So run this check **before** you roll that release out:

```sh
read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD
KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs --check-token-lifetimes
```

It only reads, and runs alone, not together with another option. It checks `nava` and `nava-operators` (`REALM` and `OPERATORS_REALM` name others). If your services accept tokens from a further realm, run it again with `REALM=<that realm>`. A mistyped option is refused with `unknown option`, and nothing runs.

- **Exit 0** and `no access-token lifetime above 900 s in nava and nava-operators`: roll the release out.
- **Exit 1:** it names each problem with its realm and client. In the admin console, set the value to 900 seconds or less, then run the check again until it passes:
  - `accessTokenLifespan`: Realm settings > Tokens > Access Token Lifespan.
  - `accessTokenLifespanForImplicitFlow`: the same page. It counts only if a client has the implicit flow on.
  - `client "…": access.token.lifespan`: the client > Advanced > Access Token Lifespan. Without a value of its own, a client uses the realm's. Disabled clients count too, because they can be switched on.
  - `could not be checked`: the realm doesn't exist, or the account may not read it. That is never a pass.

## Adding an operator later

Create the user in `nava-operators` (with a first and last name and their work email), give the role, set the password, register the code, **then** add `<issuer>|<id>` to `NAVA_OPERATORS` and restart `nava-onboard`. Never the other way round. A user who has the role but no code set up is treated differently by the two clients. The CLI gets an HTTP 500 from Keycloak, not a clear refusal; no token is issued, so do not take it for an outage: set up the code. **The web sign-in instead offers to set up a new code**, so anyone who has only the password can set up their own and get a token. Never leave a listed operator without a code.

## A lost phone or code

1. Remove the operator's entry from `NAVA_OPERATORS` and restart `nava-onboard`. It does not start with an empty list: if this is the only operator, stop it instead, until step 4.
2. In `nava-operators`, open the user: sign out their sessions (Sessions), set a new password, and delete the old one-time code (Credentials).
3. Give the operator the new password and have them set up the new code: the web sign-in offers it. Check in Credentials that the user holds exactly one code, set up when they did it.
4. Put the entry back in `NAVA_OPERATORS` and restart (or start) `nava-onboard`.

## Development

`operator@nava.test` (password `dev-only-operator`) has the fixed id `00000000-0000-4000-8000-00000000f101` and a fixed dev-only code secret (`NavaDevOperatorTotp1`). Development lets a code be reused so tests need not wait; production does not (a test pins it). The kits and Bruno read the code from `scripts/acceptance/operator-totp.mjs`.

## Upgraded development stacks

Keycloak imports a realm only when it does not exist. An older development stack keeps its old `nava` realm; import `realm-nava-operators.json` by hand (or recreate the volumes) and run step 7. The development `nava` realm sets neither brute-force lock nor a password policy, so step 6 is for production only.

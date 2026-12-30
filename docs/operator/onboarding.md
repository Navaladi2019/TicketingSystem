# Operator tenant onboarding

`POST /api/v1/operator/tenants` creates a tenant. It is served by its own process,
`nava-onboard`, with its own listener (`NAVA_ONBOARD_ADDR`, default `:8081`) and its
own admin listener. `nava-core`, which parses every tenant's input, never reads the
onboarding service account's secret or the `nava_onboard` database URL, and answers
the operator routes `501 not_implemented`.

**Upgrading from before S23:** Keycloak imports `realm-nava.json` only into a new realm, so run `read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD` (or read it from your secret store; never put the password inline, where it lands in shell history), then `KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs` once after upgrading; without it `POST /api/v1/operator/embedding-clients` answers 500. Use `https://` for any remote `KEYCLOAK_URL`; plain HTTP only for the local default `127.0.0.1`. It is safe to run again, and on a fresh stack it prints `no changes`. It also resets: a client-registration policy changed locally goes back to the shipped value, so check its output and apply your local changes again.

**Three more pages for operators:**

- [customer-handover.md](customer-handover.md): the check with the customer that must pass **before its first real ticket**.
- [retire-integration-accounts.md](retire-integration-accounts.md): the upgrade step that switches off the sign-ins our staff once registered for customers' programs. We register no new ones: a customer installs an app.
- [support-app-keys.md](support-app-keys.md): never ask a customer for an app key, and what to do if one arrives.

The route takes an operator token only (realm role `nava-operator`, audience
`nava-operator-api`, and the `(iss, sub)` on `NAVA_OPERATORS`). A tenant token gets
403, a missing or invalid token 401.

## Onboard with `nava-operator` (the main way)

`nava-operator tenant create` signs you in, asks for the tenant's details and calls the route below. Build it with `go build -o bin/nava-operator ./cmd/nava-operator` (it is not part of `cmd/nava`, which is offline, and it is not published). It calls only `POST /api/v1/operator/tenants`: it never opens the database or the Keycloak admin API.

```sh
export NAVA_OPERATOR_API_URL=https://onboard.example.internal     # the nava-onboard address
export NAVA_OPERATOR_ISSUER_URL=https://keycloak.example/realms/nava-operators
nava-operator tenant create
```

- **Sign-in.** Keycloak client `nava-operator-cli` in the realm `nava-operators` (password grant; it needs the password, the `nava-operator` role and a one-time code). It asks for the user name, the password and the code (typed with no echo), or reads `NAVA_OPERATOR_USERNAME`, `NAVA_OPERATOR_PASSWORD` and `NAVA_OPERATOR_TOTP`. A wrong code or a locked account is "sign-in refused", exit 1. Moving to this realm: [operators-realm.md](operators-realm.md). `NAVA_OPERATOR_TOKEN` skips sign-in. Tokens are never written to disk.
- **Input.** Flags `--admin-email`, `--domain` (repeatable), `--display-name`, `--provider oidc|saml`, `--setting KEY=VALUE` (provider settings such as `clientId`, `tokenUrl`), or `--file request.json` (`-` is standard input): the file is exactly the request body below, never a password or token, and cannot be combined with the detail flags (usage error). Anything required and missing is asked for on a terminal; with no terminal it is a usage error (exit 2).
- **Secrets are never flags.** The identity provider's `clientSecret` is typed with no echo, or read from `NAVA_IDP_CLIENT_SECRET` or the `--file` body. A secret passed as `--setting` is refused. Nothing secret is printed or logged, not even with `--verbose`.
- **Idempotency.** `--idempotency-key`; without one the command generates a key and prints it **before** the call. If the run fails, run it again with the same key and the same input to resume. `201` prints `created`; `200` prints `already done, nothing new created`.
- **Afterwards, write the key and your operator id on the setup's issue.** See [Record who did the setup](#record-who-did-the-setup).
- **URLs.** `--api-url`, `--issuer-url` (or the variables above). Plain `http` is refused unless the host is loopback. Redirects are not followed, so the token never goes to another address.
- **Errors.** The title, the code and the field pointer, in words, for `domain_claimed`, `onboarding_conflict`, `idempotency_key_reuse`, `invalid_idp_config`, 401, 403 and 429. `--output json` prints one JSON object on standard output for scripts.
- **Exit codes.** `0` success; `1` refused by the server or the sign-in, any other 4xx, or any redirect (never followed); `2` usage; `3` network error, 5xx or 429 (shows `Retry-After`), safe to retry with the same key; the command never retries by itself. `nava-operator --help` lists them.

On the compose stack `nava-onboard` publishes its listener on `127.0.0.1:18082` (`NAVA_OPERATOR_PORT`), for the operator web app (ADR-016 D11): use `--api-url http://127.0.0.1:18082`. It is bound to loopback only, so `http` is allowed. Elsewhere, reach `nava-onboard` through your own tunnel or private network over TLS; never expose it to the customers' network ([operators-realm.md](operators-realm.md)).

Acceptance kit: [`docs/acceptance/S62/`](../acceptance/S62/README.md).

### Record who did the setup

Write two things on the issue the setup was ordered on:

- **the `Idempotency-Key` of the setup that succeeded.** In the operator web app, copy it from the form **before you send it**: the page that follows doesn't show it. It changes whenever you change a field.
- **your operator id:** the id of your account in the realm `nava-operators`, the part after `|` in your entry of `NAVA_OPERATORS`.

Nothing else we store names you, and the [handover check](customer-handover.md#who-set-the-customer-up) needs it: without both, someone who had no operator access at the time must do that check. The key is no secret: another operator who uses it gets another tenant.

## Request

Headers: `Authorization: Bearer <operator token>`, `Idempotency-Key: <1..255 chars>`.

```json
{
  "admin_email": "admin@acme.example",
  "email_domains": ["acme.example"],
  "identity_provider": {
    "provider_id": "oidc",
    "display_name": "Acme SSO",
    "config": {
      "clientId": "...", "clientSecret": "...", "useJwksUrl": "true",
      "authorizationUrl": "https://sso.acme.example/auth",
      "tokenUrl": "https://sso.acme.example/token",
      "jwksUrl": "https://sso.acme.example/jwks",
      "issuer": "https://sso.acme.example",
      "userInfoUrl": "https://sso.acme.example/userinfo",
      "logoutUrl": "https://sso.acme.example/logout",
      "metadataDescriptorUrl": "https://sso.acme.example/.well-known/openid-configuration"
    }
  }
}
```

**Always enter `issuer`, and every other setting of the [handover check](customer-handover.md#4-compare-each-setting-character-by-character) that the
customer's system has a value for.** The server accepts a request without them (see "Validation"), but the
customer then fails the check, and a person has to add them in Keycloak. For SAML, the server refuses a
request without `idpEntityId`: see [The two names of a SAML setup](#the-two-names-of-a-saml-setup).

- `201` with `{"tenant_id", "state":"active"}` when the tenant was created, `200`
  for a replay of a completed request.
- The tenant id is `UUIDv5(onboarding namespace, operator principal + Idempotency-Key)`.
  A tenant id in the body, the query or `X-Tenant-Id` is ignored. Two operators
  using the same key get different tenants.
- Same key and same body resumes; same key and a different body is
  `409 idempotency_key_reuse` and creates nothing. The fingerprint is
  `idempotency.RequestHash` over the method, the path (not the query) and the body,
  stored in `tenants.onboarding_request_hash`. The `tenants` row in `provisioning`
  is the idempotency record; there is no `idempotency_keys` row.
- `409 domain_claimed`: another tenant owns one of the email domains.
- `409 onboarding_conflict`: the organization or IdP for this tenant, or the
  organization's binding, exists and is not this tenant's.
- `409 onboarding_tenant_suspended`: this request already onboarded its tenant,
  which is now suspended (ADR-016). Keycloak is not called and nothing changes.
  Reactivate the tenant instead; onboarding never does.
- `409 onboarding_abandoned`: the operator cancelled this request's setup
  (ADR-018 D5). The old key never resumes it, with the same body or a corrected
  one; Keycloak is not called and nothing changes. Send the corrected request
  with a new `Idempotency-Key`: it becomes a new tenant.
- `422 invalid_idp_config`: the IdP settings are not accepted (see below).

## Validation

- `email_domains`: 1 to 20, valid DNS names; **public email-provider domains are
  refused** (a short best-effort list, see AR-035). `admin_email` must be in one of
  them. Domain ownership is first-claim-wins: the operator calling the API attests
  the tenant owns the domains (AR-035).
- IdP `config` is an **allow-list of keys per provider** (the same list
  `CreateTenantOrg` enforces). An unknown key (`alias`, `kc.org.*`, SAML
  `artifactResolutionServiceUrl`, ...) is `422`.
- Every URL-valued key: https only; a host that is, or resolves to, a private,
  loopback, link-local, carrier-grade NAT, benchmark, reserved or multicast address,
  or a NAT64 address embedding one, is refused. The check happens once, at
  onboarding; Keycloak resolves the name again later, so DNS rebinding is an
  accepted residual (AR-035).
- Required settings (missing or blank is `422 invalid_idp_config`, nothing saved): OIDC `clientId`,
  `authorizationUrl`, `tokenUrl`, `jwksUrl`; SAML `entityId`, `idpEntityId`, `singleSignOnServiceUrl`,
  `signingCertificate`. Keycloak itself refusing
  the settings is also `422`, but then the tenant row and the email domains are already saved: a
  corrected retry gets `409 idempotency_key_reuse` (same key) or `domain_claimed` (new key) until
  the failed setup is cancelled (see "Cancel a failed setup"). Then send the corrected request with a new key.
- `validateSignature=true`, `syncMode=IMPORT` and, for OIDC, `useJwksUrl=true` are set by the platform whatever
  the request says. The IdP alias is derived from the tenant id.
- Optional SAML settings the operator web form offers, in a section that is closed by default (a note under its
  heading stays visible: the platform enforces `validateSignature=true` and `syncMode=IMPORT`, and a SAML IdP must emit
  `email_verified=true`). All are keys the server allows (`samlConfigKeys`). A 422 on one of them opens the section.
  `singleLogoutServiceUrl` (https URL); `nameIDPolicyFormat` (the form sends no key for "IdP default"; otherwise the
  `urn:oasis:names:tc:SAML:...:nameid-format:` value for email address, persistent, transient or unspecified);
  `principalType` (no key for "Subject NameID"; otherwise `ATTRIBUTE` or `FRIENDLY_ATTRIBUTE`); `principalAttribute`
  (required, and sent, only for those two); `wantAssertionsSigned`, `postBindingAuthnRequest`, `postBindingResponse`
  (check boxes: checked sends `"true"`, unchecked sends no key).

### The two names of a SAML setup

| Setting | Whose name | Where to find it |
|---|---|---|
| `entityId` | **Ours,** in the customer's system. For example `https://auth.nava.example/realms/nava` | The customer tells us which identifier (entity ID or audience) it entered for our ticket system |
| `idpEntityId` | **The customer's login provider's** | In the metadata file the customer sent: the `entityID` of the `EntityDescriptor` element |

- **Copy `idpEntityId` exactly.** Keycloak compares it character by character with the issuer of every sign-in answer, and
  refuses the sign-in when they differ. It can be a web address or start with `urn:`, so the server doesn't check it as a URL.
  The API stores it as sent; the web form removes spaces at both ends.
- **Why it is required:** some providers sign for all their customers with one key. Without this name Keycloak doesn't check
  who issued an answer, so someone at another company that uses the same provider could sign in as one of the customer's people.
- **OpenID Connect has no such setting:** a request with it is `422`.

**SAML setups from before this setting was required** (TICK-1936):

- Repeating the old request without `idpEntityId` now answers `422 invalid_idp_config`, also when the customer is already
  active. It changes nothing.
- **A setup that didn't finish** can't be resumed: [cancel it](#cancel-a-failed-setup) and set the customer up again, with the setting
  and a new `Idempotency-Key`.
- **An active customer** can still sign in, but its `idpEntityId` is empty unless someone entered it by hand. **Do the whole
  [handover check](customer-handover.md) at once.** If the value is empty or wrong, suspend the customer until it is corrected and the
  check has passed: [Correcting a wrong sign-in server](customer-handover.md#correcting-a-wrong-sign-in-server).

## Steps and recovery

1. Per-tenant lock: a PostgreSQL advisory lock held in an open transaction for the
   whole call, so two calls for one tenant run one after the other. At most half the
   `nava_onboard` pool's connections run onboardings at once (each takes a lock
   connection and one for its statements). The setup checks the lock is still
   held (a query on its own transaction) before step 3 finds the organization
   and again right before it creates one: a setup whose lock connection was
   lost stops there with a `500`, and the same key resumes (ADR-018 D6). Do not
   set an idle-transaction timeout for `nava_onboard`: the lock's transaction
   sits idle, and the timeout would end it.
2. `tenants` row in `provisioning` with the request hash, and one
   `tenant_email_domain` row per domain, in one transaction as `nava_onboard`
   (inside `InTenantTx(newTenantID)`). The domain claim is the ownership check:
   the primary key is on `domain` alone, so a domain another tenant owns is a
   unique violation on `tenant_email_domain_pkey`, mapped to `domain_claimed`
   (`409`). The transaction rolls back, so no `provisioning` row is left and
   Keycloak is never called. Two requests for one domain serialise on the key:
   one wins. A retry that finds its own `tenants` row inserts nothing (it
   already owns its domains). A row the operator cancelled (`abandoned`) is
   `409 onboarding_abandoned`, checked before the request hash. An `active` tenant ends here: a replay returns
   `200` and changes nothing. A request that fails after this step keeps its
   domains held by the `provisioning` tenant until the same key completes it or
   the operator cancels it.
3. Keycloak organization and IdP (`DirectoryAdmin.CreateTenantOrg`). A retry first
   asks `Directory.FindTenantOrg`: a complete org and IdP are reused, a lone
   organization is deleted and recreated, anything else is `onboarding_conflict`.
   Right after creating the organization, before the IdP, it reads the
   organization back: one without every requested domain is rolled back and
   answered `domain_claimed` (ADR-018 D6; see "domain_claimed from Keycloak").
4. Binding, in one transaction as `nava_onboard`, while the tenant is still
   `provisioning`. Of this table `nava_onboard` may read only `tenant_id`, for its
   own tenant (ADR-018 D9), never the issuer or the organization, so the retry
   decision is made without `ON CONFLICT`, which needs SELECT on those columns
   and fails with 42501 under these grants. Under the
   per-tenant lock the service first reads, as `nava_app` with `WHERE tenant_id`
   (the clause scopes the read; no RLS policy does), the `(issuer, org id)` the
   tenant's binding row names. If it exists, an earlier call committed it. The
   same pair inserts nothing; a different pair (the organization was deleted
   outside the platform and this attempt resolved another) is
   `onboarding_conflict` and the tenant stays `provisioning`. If not, a plain
   INSERT runs; a unique violation on the `(issuer, org id)` key is
   `onboarding_conflict`. The insert transaction first locks the tenant row
   `FOR SHARE` while it is `provisioning`, so a cancel waits for the binding and
   then deletes it. A tenant the operator cancelled first is
   `409 onboarding_abandoned`; if this call created the organization, it deletes
   it and its IdP (a failed clean-up is logged with the tenant and organization
   ids; the answer is still `409`). An `active` tenant here deletes nothing. The
   service then reads ownership of every domain with
   `WHERE tenant_id` as a second check. Keycloak's refusal of a domain that is
   already linked to another organization (a `400` on organization create, step
   3) is also `domain_claimed`, as defence in depth.
5. Check 4 (ADR-018 D6): Keycloak's search by each requested domain must return
   this tenant's organization and no other, else `domain_claimed`.
   `DirectoryAdmin.InviteUser` for the admin (see "Admin invite lifecycle"
   below). A refused invite (`ErrInviteRefused`)
   is answered exactly like a sent one. Any other invite error is `5xx`, on the
   first call and on every replay.
6. Activation (`tenants_activate`) is the last step.

A failure before step 6, including a failed invite, leaves the tenant `provisioning`;
the same key completes it, or `nava-operator tenant abandon` cancels it (see "Cancel a
failed setup"). The tenant is never `active` without its binding, its
domains and an invited admin.

## No default routing (ADR-013-A2, S76)

Onboarding sets up no ticket routing. It publishes no routing workflow and sets no default group, so a new ticket, such as one a requester raises in the portal, has no assignment group until someone gives it one.

- **No `service-desk` group either.** Onboarding creates only `/t/<tenant>/admins` and `/t/<tenant>/auditors`. The default incident policy is published at onboarding, when there is no service-desk group, so it has no service-desk rule, and onboarding never republishes it. To give a service desk access, the tenant creates the group in Keycloak (group sync copies it within five minutes), then a tenant admin publishes an incident policy that names it with `PUT /api/v1/entity-types/incident/access`.
- **Routing is the tenant's choice.** A tenant that wants new tickets given to a group publishes a workflow that sets `assignment_group`, as before. If that group is later removed, the run fails at once and the ticket stays as it was.
- **Tenant admins must watch No group.** Tickets with no group are listed under **No group** in the workspace queue. Nobody is notified of a new ticket (`AR-TICK-1529-01`): a ticket waits there until an admin opens the queue and hands it to a group. Tell the tenant's admins this when you hand the tenant over.
- **Tenants whose incident policy predates 2026-12-01.** That policy may not give the admins the `internal` right. Without it they see no incidents in the workspace and no **No group** tab, until a tenant admin publishes a policy that grants admins `internal` (for example `read`, `write` and `internal` for the admins group, as the current default does).

## Admin invite lifecycle (TICK-252)

`InviteUser` creates no Keycloak user for an email that has none. It writes a
`pending_invite` row (`tenant_id`, normalized `email`, `expires_at`,
`consumed_at`) as `nava_onboard`, only when the tenant owns the email's domain.
Re-onboarding moves the expiry of a pending invite and never revives a consumed
one. An email that already has a user takes the unchanged existing-user path
(`checkInvitable`).

1. The admin signs in through the tenant's IdP. `nava-first-broker-login`
   creates the user and adds them to the tenant's organization. Nothing is ever
   linked to an existing user, and `trustEmail` stays false. A user that already
   exists with that email makes this login fail closed.
2. The next group sync cycle (`nava-groupsync`, at most 5 minutes) places the
   user in `/t/<tenant_id>/` and consumes the invite, in one transaction with
   `app.tenant_id` set (`UPDATE ... WHERE consumed_at IS NULL AND expires_at > now()`).
   It does so only if the user is enabled, has an email equal to the invite's,
   the tenant's IdP asserted `email_verified=true` (see below),
   has at least one federated link and every link is an IdP bound to the tenant,
   is a member of the tenant's organization and of no other, and is in no
   tenant's group yet. Otherwise the invite stays as it was.
3. An invite not used within `NAVA_INVITE_TTL` expires. Run onboarding again with
   the same key and body to issue a new one, or invite again.

**The tenant's IdP must emit `email_verified`.** `CreateTenantOrg` gives every
tenant IdP one mapper that copies the upstream `email_verified` claim to the user
attribute `nava_idp_email_verified` (admin-only in realm `nava`'s user profile, so a
user cannot set it). Group sync places the invitee only when it is exactly `true`.
An IdP that sends no `email_verified`, or anything else, leaves the invited admin
unplaced and the invite pending: it fails closed. A SAML IdP has no standard
`email_verified` attribute, so it must send an attribute named `email_verified`
with the value `true`; the SAML mapper reads that attribute name. A tenant user's
email is admin-only in realm `nava`'s user profile, so it comes from the IdP and
nowhere else. Microsoft Entra does not emit a
usable `email_verified` by default; map the verified-email claim (`xms_edov`) or a
verified-domain claim to `email_verified` before onboarding a tenant on Entra. An
IdP bound to a multi-tenant issuer (such as Entra `common`) or with open
self-registration and no email verification must not be used for a tenant.

The pending admin cannot sign in before step 1: there is no local user and no
password. The accepted squatting risk is AR-037.

## Configuration (nava-onboard)

The service's own settings follow. To call the route without `nava-operator` (for example from a script of your own), on the compose stack `nava-onboard` is its own service, published on the host's loopback only:
the tenant ingress (nava-core's port) answers the operator
route 501. From the host, call it inside its container, as `make stack-test-onboard`
does, with the operator token in the environment, not on the command line:

```sh
NAVA_OPERATOR_TOKEN=$(<command that prints the operator access token>) \
docker compose exec -T -e NAVA_OPERATOR_TOKEN nava-onboard sh -c \
  'exec wget -S -O - --header "Authorization: Bearer $NAVA_OPERATOR_TOKEN" \
     --header "Idempotency-Key: $1" --header "Content-Type: application/json" \
     --post-data "$2" http://127.0.0.1:8081/api/v1/operator/tenants' \
  sh '<idempotency key>' '<body>'
```

`-e NAVA_OPERATOR_TOKEN` with no value copies the variable from your shell into
the container, and the single quotes keep your shell from expanding it, so the
token never appears in an argument list.

Get the operator token from Keycloak's published port (`http://localhost:18081`,
or your `KEYCLOAK_PUBLIC_URL`). Its issuer is the pinned one (`KC_HOSTNAME`), whatever
Host the request used, and `NAVA_OIDC_ISSUERS`, `NAVA_ONBOARD_ISSUER` and the issuer
in `NAVA_OPERATORS` must all be exactly that value, the one `nava-core` trusts: the
binding issuer is what `GET /api/v1/me` resolves the new admin's tenant by. On the
compose stack they are set to `${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}/realms/nava`,
and `NAVA_OIDC_FETCH_BASE_URL` (`http://keycloak:8080`) is where keys are fetched.

The operator token is a short-lived access token. Never paste it inline into a
command: argv is visible in the process list on the host and in the container,
and lands in shell history. Not `nc`: it half-closes the connection
when its input ends, and the server cancels the request on that EOF. The admin's first sign-in resolves in
`GET /api/v1/me` only after a `nava-groupsync` cycle has synced them.


`NAVA_ONBOARD_ADDR`, `NAVA_ADMIN_ADDR`, `NAVA_DATABASE_URL` (as `nava_app`),
`NAVA_ONBOARD_DATABASE_URL` (as `nava_onboard`), `NAVA_TENANT_LIST_DATABASE_URL`
(as `nava_tenant_list`, read-only, the tenant list only; 2 connections), `NAVA_OIDC_ISSUERS`,
`NAVA_ONBOARD_ISSUER` (one of them), `NAVA_OPERATORS` (`issuer|subject,...`),
`NAVA_OIDC_FETCH_BASE_URL` (optional back channel for discovery and JWKS),
`NAVA_KEYCLOAK_URL`, `NAVA_KEYCLOAK_REALM`, `NAVA_DIRECTORY_CLIENT_ID/SECRET` (runtime
account, for the invite) and `NAVA_ONBOARD_CLIENT_ID/SECRET` (onboarding account).
`NAVA_INVITE_TTL` (default `168h`, at most `720h`) is how long a pending admin invite
stays valid. Every one but the realm, the TTL and the fetch base URL is required; the process refuses to start without them.

## List and look up tenants (S63)

`nava-operator tenant list` prints every tenant, newest first: id, name, state, email domains and creation date. A tenant whose onboarding did not finish says `provisioning` and its age; finish it by repeating `tenant create` with the same key and body, or cancel it (see "Cancel a failed setup"). A cancelled one says `abandoned`, and `(clean-up pending)` while it still holds its email domains: cancel it again to finish. `nava-operator tenant show <id>` prints one tenant.

```sh
nava-operator tenant list                          # first 50
nava-operator tenant list --state provisioning     # also active, suspended, abandoned
nava-operator tenant list --domain acme.example    # the tenant that owns the domain
nava-operator tenant list --limit 200              # page size, 1 to 200
nava-operator tenant list --all --output json      # every page, one JSON object
nava-operator tenant show <tenant-id>
```

Sign-in, `--api-url`, `--issuer-url`, `--output json`, `--verbose` and the exit codes are those of `tenant create`; both commands only read, so a failed call can simply be run again (exit `3`). An unknown id is HTTP 404 (exit `1`). The table strips control characters from names, which a tenant's admin sets; `--output json` prints them as the server sent them. The routes are `GET /api/v1/operator/tenants` and `GET /api/v1/operator/tenants/{tenant}`; they are served by `nava-onboard` through the database role `nava_tenant_list`, which reads only the columns ADR-016 D1 lists. `nava-core` answers them 501.

## Suspend, reactivate and read a tenant's history (S67)

Suspending a tenant refuses its users on their next request (403 `tenant_suspended`), holds its workflows at their next step, and signs nobody out. Reactivating lets them back in with no data lost. Timers and deadlines keep running while a tenant is suspended: overdue steps all fire at reactivation.

```sh
nava-operator tenant suspend <tenant-id> --reason nonpayment --reference TICK-123   # asks for one of the tenant's domains
nava-operator tenant reactivate <tenant-id> --reason payment_received              # warns about timers, asks yes or no
nava-operator tenant history <tenant-id>                                           # who, when, why; --all, --limit N, --output json
```

- `suspend` reads the tenant, shows its name, state and domains, and asks you to type one of its email domains (its id, if it has none). With no terminal, `--confirm-domain` is required. Reasons: `nonpayment`, `security`, `customer_request`, `other`.
- `reactivate` prints "Timers and deadlines kept running. Overdue steps will all fire now." and asks yes or no. With no terminal, `--yes` is required. Reasons: `payment_received`, `incident_resolved`, `customer_request`, `other`.
- `--reference` is a ticket id: 1 to 64 of `A-Z a-z 0-9 . _ /  -`.
- Both send the `ETag` they read, so a change made by someone else in between is refused ("Someone else changed this tenant", exit `1`). A tenant already in the target state is reported and nothing is sent. A network or server error (exit `3`) may have applied the change: read `tenant history` before repeating it.
- Every change writes one `state_change` entry to the platform audit log, in the same transaction, with the operator as actor, and adds 1 to the counter `operator_tenant_state_changes_total{to}`. A suspension raises the Prometheus alert `OperatorTenantSuspended` (warning, 15 minutes) and one WARN log line, "tenant state changed", from `nava-onboard` with `tenant_id`, `to`, `operator` and `reason_code`.

The alert can miss a suspension made just before `nava-onboard` stops or just after it starts: the rule counts the counter's increase, and Prometheus reads the counter only every 15 s (locally). Suspensions less than about 15 minutes apart show as one alert. Only the audit entry is always there, because it is in the change's transaction. The log line and the counter come after the commit, so they are missing when the commit's reply is lost (exit `3`) or the process dies right then.

A cancelled tenant can be neither suspended nor reactivated: 409 `tenant_abandoned`. Its history stays readable.

The routes are `PUT /api/v1/operator/tenants/{tenant}/state` (`If-Match` required) and `GET /api/v1/operator/tenants/{tenant}/audit`; `nava-onboard` serves them as `nava_onboard`, in the tenant's own transaction. `nava-core` answers them 501.

## Retry fails with admin group missing

This section covers both of onboarding's group steps: the `admins` group, whose
pointer is `tenant_admin_group`, and the `auditors` group (D-5-4), whose pointer is
`tenant_auditor_group` (ADR-004-E5 N3, TICK-530). The steps are the same; the
psql variables `group_name` and `pointer_table` select the group.

| Log message | `group_name` | `pointer_table` |
| --- | --- | --- |
| `onboard: admins group has no groups row` | `admins` | `tenant_admin_group` |
| `onboard: auditors group has no groups row` | `auditors` | `tenant_auditor_group` |

**Detect.** Onboarding stops at the admins-group or the auditors-group step, the
tenant stays `provisioning`, and every retry with the same key fails.
`nava-onboard` logs one ERROR line each time, for example:

```json
{"level":"ERROR","msg":"onboard: admins group has no groups row","tenant_id":"<tenant uuid>","keycloak_group_id":"<current Keycloak group id>"}
```

The error is `ErrAdminGroupMissing` (TICK-369) for either group. Cause: the group
under `/t/<tenant_id>/` was deleted and re-created in Keycloak, so `groups` still
holds a stale row for it under the old Keycloak id. If group sync saw the old group
go, the stale row is tombstoned (`deleted_at` set, ADR-004-E5 D1). Group sync does
not repair this on its own (it would re-point which Keycloak group grants tenant
admin or audit access; D-P10). The fix is this operator step.

**Confirm.** Run the queries as the bootstrap superuser, `pgadmin`, over the
Unix socket: it is the only role that can. `groups`, `tenant_admin_group`,
`tenant_auditor_group` and `tenants` are under `FORCE ROW LEVEL SECURITY`; the migration owner
(`nava_migrator`) and every runtime role are `NOBYPASSRLS`, so without
`app.tenant_id` they see no rows and the repair would change nothing (`UPDATE 0`).
`pg_hba.conf` lets `pgadmin` in over the socket only, which only the `postgres`
container mounts. On the compose stack, from the repository directory, with the
two ids from the log line and the group's row of the table above:

```sh
docker compose exec -it postgres sh -c \
  'export PGPASSWORD="$(cat /run/pg_superuser_password)"; \
   exec psql -h /var/run/postgresql -U pgadmin -d nava "$@"' \
  sh -v ON_ERROR_STOP=1 \
     -v tenant_id=<tenant uuid> -v kc_group_id=<keycloak group id> \
     -v group_name=<admins or auditors> -v pointer_table=<tenant_admin_group or tenant_auditor_group>
```

The password is read inside the container and never appears in an argument list.
Set `ON_ERROR_STOP=1` first, so psql stops at a failed statement, and run the
blocks below one at a time.
`:'tenant_id'`, `:'kc_group_id'`, `:'group_name'` and `:"pointer_table"` below are
those psql variables (`:"pointer_table"` is the table name, as an identifier).

```sql
-- The stale row: the tenant's group, under an id Keycloak no longer has.
SELECT id, keycloak_group_id, path, deleted_at
  FROM groups
 WHERE tenant_id = :'tenant_id'::uuid
   AND path = '/t/' || :'tenant_id' || '/' || :'group_name';

-- The tenant must have no pointer row yet (0 rows), and the current Keycloak id
-- must have no groups row (0 rows), or this is a different problem.
SELECT * FROM :"pointer_table" WHERE tenant_id = :'tenant_id'::uuid;
SELECT * FROM groups WHERE tenant_id = :'tenant_id'::uuid AND keycloak_group_id = :'kc_group_id';
```

Expect one stale row whose `keycloak_group_id` differs from the logged one. If the
first query returned more than one row, or the other two returned any, stop: the
cause is not this one. Three empty results mean you are not connected as
`pgadmin`.

**Check Keycloak.** Before any repair, check that the logged `keycloak_group_id`
is the tenant's admins group in Keycloak; the repair trusts it. From the repository
directory, with the id from the log line. It must print `"path" : "/t/<tenant
uuid>/<group_name>"` and exit 0; a non-zero exit (an unknown id, a failed login) or any
other path means stop. The admin password reaches `kcadm.sh` through
`KC_CLI_PASSWORD`, not `--password`, so it is in no process argument list, and the
temporary config file, which holds a master-realm refresh token, is removed on exit.

```sh
docker compose exec keycloak sh -c \
  'cd /opt/keycloak/bin && KCADM_CONFIG=$(mktemp) || exit 1
   trap "rm -f \"\$KCADM_CONFIG\"" EXIT; trap "exit 1" HUP INT TERM
   KC_CLI_PASSWORD="$KC_BOOTSTRAP_ADMIN_PASSWORD" ./kcadm.sh config credentials --config "$KCADM_CONFIG" \
     --server http://localhost:8080 --realm master --user "$KC_BOOTSTRAP_ADMIN_USERNAME" >/dev/null &&
   ./kcadm.sh get groups/"$1" --config "$KCADM_CONFIG" -r nava --fields id,path' \
  sh <keycloak group id>
```

**Repair.** Run one option's block, which opens a transaction and runs one
statement. Read its tag before you commit: it must be exactly `UPDATE 1` or
`DELETE 1`. Then run the `COMMIT` block; for any other tag, run the `ROLLBACK`
block and stop.

Option A (preferred): point the stale row at the current Keycloak id, and clear
its tombstone if group sync set one. The group exists in Keycloak again (you
checked), so this is the revival group sync itself does on the same platform id
(ADR-004-E5 D1). Its platform id and any memberships stay; the next group sync
cycle (at most 5 minutes) refreshes the memberships.

```sql
BEGIN;
UPDATE groups
   SET keycloak_group_id = :'kc_group_id', deleted_at = NULL
 WHERE tenant_id = :'tenant_id'::uuid
   AND path = '/t/' || :'tenant_id' || '/' || :'group_name';
```

Option B: remove the stale row. Its `group_members` and any pointer row go with it
(ON DELETE CASCADE); retry inserts a fresh row, and group sync re-adds the members.
`path` is not unique, so check that the tag is `DELETE 1`. If a record names the
group as its assignment group, the delete fails (`records_assignment_group_fkey` is
ON DELETE RESTRICT, ADR-004-E5 D2): psql stops, and you use option A instead.

```sql
BEGIN;
DELETE FROM groups
 WHERE tenant_id = :'tenant_id'::uuid
   AND path = '/t/' || :'tenant_id' || '/' || :'group_name';
```

The tag was exactly 1:

```sql
COMMIT;
```

Any other tag:

```sql
ROLLBACK;
```

**Retry.** Run the original onboarding request again with the same
`Idempotency-Key` and body (see "Steps and recovery"). The group step now finds a
row for the current id, writes the pointer row, and onboarding continues to the
invite and activation. Check:

```sql
SELECT t.state, a.group_id, g.keycloak_group_id
  FROM tenants t
  JOIN :"pointer_table" a ON a.tenant_id = t.id
  JOIN groups g ON (g.tenant_id, g.id) = (a.tenant_id, a.group_id)
 WHERE t.id = :'tenant_id'::uuid;   -- state active, the current Keycloak id
```

A second occurrence, or any automation that re-creates Keycloak groups, goes to the
Architecture squad as an RFC for automated repair (TICK-372).

## domain_claimed from Keycloak (ADR-018 D6)

A `domain_claimed` that Keycloak caused (a refused create, the read-back, or
check 4) logs a WARN line `onboard: email domain held by another organization`
with the new `tenant_id` and `holder_alias`, the alias `t-<tenant id>` of the
organization holding a domain: one line per domain another organization holds,
or one line without `holder_alias` when the search failed or found none. The
domain itself is never logged.

| `domain_claimed`, and | Then |
|---|---|
| `holder_alias` names a cancelled tenant (the usual case) | Cancel that tenant again (`nava-operator tenant abandon`, below), then repeat the setup with the **same** key |
| It comes back after that: the new setup crashed before the read-back, and each repeat reuses its organization, which has no domain | Cancel the new tenant too, then set it up with a **new** key |

## Cancel a failed setup

A setup that failed halfway stays `provisioning` and keeps its email domains, so the customer cannot be set up again with corrected settings. Cancelling it (ADR-018, S75) removes what it made and frees the domains. If the settings were right, do not cancel: repeat `tenant create` with the same key and body instead.

**Before the first cancel, upgrade every `nava-onboard`.** An older one does not know the state `abandoned` and would resume a cancelled setup.

```sh
nava-operator tenant list --state provisioning                               # find it
nava-operator tenant abandon <tenant-id> --reason wrong_details --reference TICK-123
nava-operator tenant create                                                  # set the customer up again: a new key, a new tenant id
```

- The command shows the tenant's name, state and domains, warns that a cancel cannot be undone, and asks you to type one of its email domains. With no terminal, `--confirm-domain` is required. Reasons: `wrong_details`, `customer_withdrew`, `duplicate`, `other`. `--reference` is a ticket id, as for `suspend`.
- It deletes the tenant's organization, identity provider and group in Keycloak, and the accounts of people who signed in through it. An account that could belong to someone else is never deleted. Then it frees the domains. The `tenants` row stays, as `abandoned`, so the old `Idempotency-Key` never works again (409 `onboarding_abandoned`).
- **Repeating is safe.** It asks nothing, changes nothing on a finished cancel, and finishes one that stopped.
- **An empty group can stay behind.** If a setup lost its lock just before the cancel finished, an empty `/t/<tenant id>` group can stay in Keycloak. It has no members and blocks nothing; repeating the cancel removes it. (Found by reading the code, not reproduced.)
- Each step that changes something writes one entry to the platform audit log, with the operator as actor: `nava-operator tenant history <tenant-id>`. `nava-onboard` logs one WARN line, "tenant setup cancelled", with `tenant_id`, `finished`, `operator`, `reason_code`, `accounts_deleted`, `accounts_left` and `domains_freed`. `accounts_left` counts accounts with an address in one of the domains that could belong to someone else; they are left alone.

| Answer | What it means | Do |
|---|---|---|
| 422 `invalid_abandon_request` | The typed domain is not this tenant's, or the reason or reference is not valid. Nothing changed | Check the tenant id and the domain |
| 409 `tenant_not_abandonable` | The tenant is `active` or `suspended`: the customer is live | Nothing. To stop access, suspend it |
| 409 `tenant_busy` | A setup or a cancel of this tenant is running. Nothing changed | Wait for it, then repeat |
| 503 `retry_later` | Keycloak could not be checked, or no connection was free. Nothing changed | Repeat |
| 503 `abandon_incomplete` | The setup is cancelled but the clean-up stopped. The domains are still reserved | Repeat until it succeeds. The list says `(clean-up pending)` until then |
| 409 `abandon_conflict` | Something outside the tenant is tied to it in Keycloak | See the next section |
| 404 `not_found` | No tenant has this id | Check the id |

The route is `POST /api/v1/operator/tenants/{tenant}/abandon`; `nava-onboard` serves it, `nava-core` answers it 501.

**Do not set PostgreSQL's `idle_in_transaction_session_timeout` for `nava_onboard`** (on the role, the database or the server). A setup and a cancel hold the tenant's lock in a transaction that sits idle while Keycloak is called; the timeout would end it, and the lock with it, halfway.

**Do not change `default_transaction_isolation` for `nava_onboard`** (on the role, the database or the server) from PostgreSQL's default, `read committed`. A cancel deletes the sign-in binding of a setup that was still running only because each statement sees what was committed just before it; at a stricter level the binding would be left behind. Repeating the cancel removes it.

### Clearing an abandon_conflict

The cancel refuses to delete an account, or an identity provider, that is tied to something outside the tenant. It may belong to someone else, so a person decides. If the conflict was found before anything changed, the tenant is still `provisioning`; otherwise it is `abandoned` with its clean-up pending. Its domains stay reserved either way.

1. Find the WARN lines in the `nava-onboard` log with this `tenant_id`. There is one per tie:

   | Log message | Names | `reason` |
   |---|---|---|
   | `tenant removal stopped: an account is tied to something outside the tenant` | `keycloak_user_id` | one of those in the next table |
   | `tenant removal stopped: the idp is linked to another organization` | `organization_id` | none |

2. In Keycloak's admin console, realm `nava`, open the account by its id (Users) and find out whose it is. **If it is a real person's or a service's account, keep it** and only remove its tie to this tenant: under Identity provider links remove the link to `idp-<tenant id>`, and in the organization `t-<tenant id>` remove it from Members.
3. If the account came only from this setup, remove what ties it elsewhere, so the cancel can delete it:

   | `reason` | Remove |
   |---|---|
   | `in a group outside the tenant` | The account from the group (Groups) |
   | `in another organization` | The account from that organization (Organizations, Members) |
   | `linked to another identity provider` | That other link (Identity provider links) |
   | `has a role` | The role (Role mapping), except `default-roles-nava` |
   | `has a credential` | The credential (Credentials) |
   | `no link, and ...` | It is a member with no link: take it out of the organization `t-<tenant id>` |
   | `service account` | Never remove the account: take it out of the organization `t-<tenant id>` |

   For an identity provider linked to another organization, open that organization and unlink `idp-<tenant id>` under Identity providers.
4. Repeat the cancel. The log names every account it finds in one go, so one round is usually enough.

Do not delete the tenant's organization or its database rows by hand: the cancel needs neither, and a row deleted by hand has no audit entry.

## Rolling out group sync (ADR-004-E5, I4)

Group sync no longer deletes a group that Keycloak drops: it tombstones the group
(`deleted_at`) and revives it on the same id if it returns. Roll out as **stop the old
`nava-groupsync`, then start the new one**; never run both. An old instance that meets
a revived group fails closed on D11 and rolls back its transaction.

## Pointer missing after a group came back (R-E5-4)

ADR-004-E5 risk R-E5-4, recovery path N3 (TICK-530). It covers both pointers, with
the same `group_name` and `pointer_table` values as the section "Retry fails with
admin group missing".

**Detect.** An active tenant reports that no one can act as its admin (or its
auditors are refused), typically after a Keycloak restore. Earlier, group sync logged
one WARN line when the group went:

```json
{"level":"WARN","msg":"group sync: the tenant's admins group was deleted in the directory; the tenant has no admin until one is recorded","tenant_id":"<tenant uuid>"}
```

Cause: when Keycloak dropped the `admins` or `auditors` group, group sync tombstoned
it and deleted its pointer row (ADR-004-E5 D1, D5). When the same Keycloak group came
back, sync revived it on the same platform id, but it never re-creates a pointer:
that would silently re-grant admin or audit access to whoever is in the revived
group. This fails closed. Onboarding cannot re-record it either, because its insert
policy admits only `provisioning` tenants. This operator step re-records it.

**Confirm.** Connect as `pgadmin` exactly as in "Retry fails with admin group
missing", with `kc_group_id` set to the group's current Keycloak id. Run the
"Check Keycloak" step from that section first: the id must be the tenant's
`/t/<tenant uuid>/<group_name>` group, and its members must be the people who should
hold the role. Then:

```sql
-- The live group: one row, deleted_at empty, under the current Keycloak id.
SELECT id, keycloak_group_id, path, deleted_at
  FROM groups
 WHERE tenant_id = :'tenant_id'::uuid
   AND keycloak_group_id = :'kc_group_id'
   AND path = '/t/' || :'tenant_id' || '/' || :'group_name'
   AND deleted_at IS NULL;

-- The tenant has no pointer row (0 rows), or this is a different problem.
SELECT * FROM :"pointer_table" WHERE tenant_id = :'tenant_id'::uuid;
```

Expect one row, then none. If the first query returns no row, the group is not back
(or sync has not run yet; wait one cycle, at most 5 minutes); stop. If the second
returns a row, the pointer is there; stop.

**Re-record.** Two statements in one transaction: the pointer, then its platform
audit entry (ADR-004-A3 A3-11). A COMMIT that inserts the pointer without the entry
fails with `platform_audit_missing` (23514). Run the first block; its tag must be
exactly `INSERT 0 1`. Only then run the second block, which writes the entry as
`nava_onboard` (the one role that may), with your own operator id in place of
`<your operator id>`, and then the `COMMIT` block. For any other tag, run the
`ROLLBACK` block and stop.

```sql
BEGIN;
INSERT INTO :"pointer_table" (tenant_id, group_id)
SELECT tenant_id, id
  FROM groups
 WHERE tenant_id = :'tenant_id'::uuid
   AND keycloak_group_id = :'kc_group_id'
   AND path = '/t/' || :'tenant_id' || '/' || :'group_name'
   AND deleted_at IS NULL;
```

The tag was exactly `INSERT 0 1`; now the entry:

```sql
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
VALUES (gen_random_uuid(), 'update', 'tenant', :'tenant_id', 'operator:<your operator id>', 'onboarding');
RESET ROLE;
```

The tag was exactly `INSERT 0 1` again:

```sql
COMMIT;
```

Any other tag:

```sql
ROLLBACK;
```

**Check.** The pointer names the live group under the current Keycloak id:

```sql
SELECT t.state, a.group_id, g.keycloak_group_id, g.deleted_at
  FROM tenants t
  JOIN :"pointer_table" a ON a.tenant_id = t.id
  JOIN groups g ON (g.tenant_id, g.id) = (a.tenant_id, a.group_id)
 WHERE t.id = :'tenant_id'::uuid;   -- state active, the current Keycloak id, deleted_at empty
```

## Auditors group for tenants that existed before S14 (TICK-567)

Onboarding creates `/t/<tenant>/auditors` and its `tenant_auditor_group` row
for new tenants only. A tenant activated before S14 has neither, so only its
admins hold `audit.read`. Run the reconcile once per upgrade, from the
`nava-onboard` container, with the ids of the active tenants (list them as the
superuser: `SELECT id FROM tenants WHERE state = 'active'`):

```sh
docker compose exec -T nava-onboard nava-onboard reconcile-auditors <tenant-id> [<tenant-id>...]
```

Each tenant is handled alone, under its own tenant context. A tenant that has
the row is left as it is, with no call to Keycloak, so the command is safe to
repeat. A tenant that is unknown or not active is refused. The group starts
empty: add auditors in Keycloak as for a new tenant. A failure for one tenant
is logged with its id, the others still run, and the command exits non-zero.

## Default incident ACL for tenants that existed before S10 (TICK-620)

Record authorization fails closed: a type with no published ACL version can be
neither read nor written. Onboarding now publishes the default incident ACL for
a new tenant. A tenant onboarded earlier has none; give it one with the ids of
the tenants, from the `nava-onboard` container:

```sh
docker compose exec -T nava-onboard nava-onboard reconcile-default-acl <tenant-id> [<tenant-id>...]
```

Each tenant is handled alone, in its own tenant transaction, and the command is
safe to repeat. A tenant whose `incident` type already has an ACL version keeps
it, with one exception (ADR-010-A7): when onboarding itself published the
current version and no admin replaced it, the command publishes the next
version with the requester's write rule limited to `short_description` and
`description`. It changes nothing else in the document. A tenant whose admin
published their own version is never changed, and one whose incident schema has
neither field is left as it is with a warning. Upgrade every `nava-core` first:
an older one cannot read the new version and refuses every incident request. The default names the tenant's admins group and,
when the tenant has one, its `service-desk` group; it writes the audit entry
with the version. A tenant with no admins group row is a failure: it gets nothing and stays
fail-closed (a default is never published without the admins rule). A failure
for one tenant is logged with its id and reason, the others still run, the
summary counts `published`, `upgraded`, `unchanged` and `failed` tenants, and the command
exits non-zero. `request` and `change` get no ACL:
an admin publishes one with `PUT /api/v1/entity-types/{key}/access`.

## Ready-made actions for tenants that existed before S80 (TICK-1647)

Onboarding writes two actions, "Assign to team" (`assign_to_team`) and "Assign
to person" (`assign_to_person`), as version 1 of the action document of
`incident`, `request` and `change`. A tenant onboarded before S80 has none.
**Run this command once, after the release that ships S80,** from the
`nava-onboard` container, with the ids of the tenants (list them as the
superuser: `SELECT id FROM tenants WHERE state IN ('active', 'suspended')`):

```sh
docker compose exec -T nava-onboard nava-onboard reconcile-default-actions <tenant-id> [<tenant-id>...]
```

- **A type that has a document is never changed,** also when its administrator
  removed every action from it. So the command is safe to repeat, and a tenant
  that doesn't want the actions can remove them.
- **The actions name the type's own fields:** those mapped to the team
  (`assignment_group_id`) and to the person (`assignee_id`), whatever they are
  called. A type that lacks one of the two, and a type the tenant lacks, is
  skipped with a warning in the log.
- **A suspended tenant** gets the actions like an active one.
- **The last log line counts types, not tenants:** `published`, `unchanged`,
  `skipped` and `failed`. A failure is logged with the tenant and the type, the
  rest still run, and the command exits non-zero. A tenant id that doesn't
  exist counts as three failed types.
- **The audit log tells who wrote a document:** `onboarding` for a new tenant,
  `reconcile-default-actions` for this command.

If onboarding itself can't write the actions, the setup fails before the tenant
is active. Send the same request again after the cause is fixed.

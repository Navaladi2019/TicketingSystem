---
title: "1. Onboard a tenant"
section: tour
status: delivered
sources: [docs/operator/onboarding.md, docs/acceptance/S65/README.md, operator-console/src/screens/Onboard.tsx, docs/acceptance/operator-onboards-tenant.md, docs/acceptance/guide/bruno/S4/S4-8.bru, internal/onboard/store.go, internal/operatorcli/run.go]
adrs: [ADR-001, ADR-010-A7, ADR-018, ADR-019-A3]
operations: [onboardTenant, abandonTenant]
tables: [tenants, tenant_email_domain, tenant_identity_binding, pending_invite, tenant_admin_group, audit_chain_head]
stories: [S62, S63, S67, S65, S75, S80]
packages: [internal/onboard, internal/operatorcli]
---

## In plain words

A new customer organisation is called a **tenant**. A platform operator (someone who runs the product, not the customer) creates it with one command or one form in the operators' web app, giving the customer's email domain, the customer's own company login system and the address of its first administrator. The customer gets a private space that no other customer can see, starter record types, and an invitation waiting for its administrator, who signs in with the company login. Repeating the request with the same key is safe: nothing is created twice. Each step that created or changed something also leaves a permanent record in a platform audit log that only the operator can read, never the customer ([S33](../stories/s33.md)).

## What you do

Open the operators' web app and fill in **Onboard tenant** ([S65](../stories/s65.md)), or run `nava-operator tenant create` once per customer and answer its questions ([S62](../stories/s62.md)). Both sign you in and call the operator API, a separate service from the tenant API that accepts only a platform operator's token. You can also call that API yourself.

## Try it

Do one of these, not more: each claims the domain `acme-tour.test`. Both use the setup from [the tour overview](index.md#before-you-start).

**With the web app** (S65). Open `http://localhost:18082` and sign in as `operator@nava.test` with the password `dev-only-operator` and the one-time code (`node scripts/acceptance/operator-totp.mjs` prints it). Press **Onboard tenant** and fill in the admin email `admin@acme-tour.test`, the domain `acme-tour.test`, the provider `oidc` and the four settings used below. The form shows its request key with a copy button; a retry after a server error sends the same key, and changing any field makes a new one. The client secret is a password field, never stored.

**With the command.** It asks for the customer's sign-in secret (any text will do here), your password (`dev-only-operator`) and your one-time code (`node scripts/acceptance/operator-totp.mjs` prints it); none is shown as you type:

```sh
go build -o bin/nava-operator ./cmd/nava-operator
bin/nava-operator tenant create --idempotency-key tour-acme-1 \
  --api-url $ONBOARD --issuer-url $KC/realms/nava-operators --username operator@nava.test \
  --admin-email admin@acme-tour.test --domain acme-tour.test \
  --provider oidc --idp-name "Acme SSO" --setting clientId=acme-client \
  --setting authorizationUrl=https://93.184.216.34/auth \
  --setting tokenUrl=https://93.184.216.34/token \
  --setting jwksUrl=https://93.184.216.34/jwks \
  --setting defaultScope="openid email profile"
```

Leave out any of the customer's details and it asks for them.

**With the API.** Bruno: `S4.8 Onboard a new tenant`, or:

```sh
curl -i -X POST $ONBOARD/api/v1/operator/tenants \
  -H "Authorization: Bearer $OPERATOR" -H "Idempotency-Key: tour-acme-1" \
  -H 'Content-Type: application/json' -d '{
    "admin_email": "admin@acme-tour.test",
    "email_domains": ["acme-tour.test"],
    "identity_provider": {"provider_id": "oidc", "display_name": "Acme SSO", "config": {
      "clientId": "acme-client", "clientSecret": "dev-only-not-a-secret",
      "authorizationUrl": "https://93.184.216.34/auth",
      "tokenUrl": "https://93.184.216.34/token",
      "jwksUrl": "https://93.184.216.34/jwks",
      "defaultScope": "openid email profile"}}}'
```

The address `93.184.216.34` stands for the customer's login system. The platform refuses private and local addresses, so a public one is needed even on a laptop.

Each kind of login system has settings you must give:

| Provider | Required settings |
|---|---|
| `oidc` | `clientId`, `authorizationUrl`, `tokenUrl`, `jwksUrl` |
| `saml` | `entityId`, `idpEntityId`, `singleSignOnServiceUrl`, `signingCertificate` |

If one is missing or blank, the answer is `422 invalid_idp_config` and nothing is saved: correct it and send it again.

## What you see

The web app shows "Customer onboarded" with the tenant id; the same domain again shows `domain_claimed` at the **Email domains** field. The command prints `Tenant created`, the tenant id and `state: active`; run again with the same key and details, it prints `already done, nothing new created` and the same id. The API answers:

```
HTTP/1.1 201 Created
{"state":"active","tenant_id":"c2296155-ca43-5af6-ad81-c8b156c9b4fa"}
```

The same call again, with the same key and body, answers `200` and the same body. The tenant id is derived from the operator and the key, so a retry finds the same tenant.

Four refusals, each with a problem body:

| Call | Answer |
|---|---|
| Same body, a new `Idempotency-Key` (the domain is taken) | `409 domain_claimed` |
| A new key and domain, with `jwksUrl` left out (nothing is saved) | `422 invalid_idp_config` |
| A tenant administrator's token instead of the operator's | `403 forbidden` |
| The same call on the tenant API (`$CORE`) instead of `$ONBOARD` | `501 not_implemented` |

What the call created, read from the database after the 201:

```
tenant          c2296155-…  active
email domain    acme-tour.test
admin invite    admin@acme-tour.test   pending
entity types    change (CHG), incident (INC), request (REQ), each at version 1
admins group    1 pointer row
```

The `incident` type also has a default access rule; `request` and `change` have none, so nobody can read their records until an administrator publishes one (step 7).

Each of the three types also has two ready-made [actions](../workflows/named-actions.md#the-two-ready-made-actions), "Assign to team" and "Assign to person" (S80).

In that default the admins and the service desk write every incident field. A requester reads their own incidents and, while one is `new`, may change only its `short_description` and `description` (`default-requester-new` with `fields`, ADR-010-A7); they cannot set the assignee, team or priority. A tenant onboarded before this change gets the same limit from `nava-onboard reconcile-default-acl <tenant-id>`, which upgrades only a default onboarding itself published and reports it as `upgraded` ([nava-onboard](../system/nava-onboard.md#default-access-rules-and-reconcile-default-acl)).

## What happens behind it

```mermaid
sequenceDiagram
  participant O as Operator
  participant B as nava-onboard
  participant P as Postgres
  participant K as Keycloak
  O->>B: POST /operator/tenants (key, body)
  B->>P: tenant (provisioning) + email domain claim
  B->>K: organisation + company login (IdP)
  B->>P: binding, starter types, audit chain
  B->>P: pending invite for the admin
  B->>P: tenant becomes active
  B-->>O: 201 tenant_id
```

The tenant stays `provisioning` until the last step, so a failure halfway is finished by repeating the call with the same key. The exception is when Keycloak itself refuses the settings (also `422 invalid_idp_config`): the email domain stays reserved, and a corrected request is refused until you cancel the failed setup ([below](#if-a-setup-fails)). The first administrator has no local account and no password: they sign in through the tenant's company login, and the next group sync (step 4) places them in the tenant and uses up the invite. No email is sent. Details: [`nava-onboard`](../system/nava-onboard.md), [tenants](../database/tenancy.md), and the operator reference `docs/operator/onboarding.md`.

## If a setup fails

| Why it stopped | Do this |
|---|---|
| A network or server error, and the details were right | Send the same request again with the same key. It carries on where it stopped |
| Keycloak refused the sign-in settings, or other details were wrong | Cancel the setup, then onboard the customer again with a new key |

```sh
bin/nava-operator tenant list --state provisioning --api-url $ONBOARD --issuer-url $KC/realms/nava-operators
bin/nava-operator tenant abandon <id> --reason wrong_details --api-url $ONBOARD --issuer-url $KC/realms/nava-operators
```

The second command asks for one of the customer's email domains. Cancelling is final, frees the email domain and works only on a setup that never finished ([S75](../stories/s75.md)). The steps and every refusal: [Cancel a failed setup](../operations/cancel-setup.md).

## Not built yet

- A refused invite is answered like a sent one, so an operator is not told when the admin cannot sign in.

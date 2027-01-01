---
title: "Run the support page"
section: operations
status: in-progress
sources: [docs/operator/support-portal.md, docs/operator/portal-addresses.md, deploy/compose/compose.portal.yaml, .env.example, internal/platform/config/portal.go, internal/platform/config/portal_service.go, api/paths/operator.yaml, docs/operator/company-connections.md, internal/platform/portalsession/store.go, docs/architecture/guest-tickets.md, api/paths/records.yaml]
adrs: [ADR-017, ADR-017-E2, ADR-017-E3, ADR-017-E4, ADR-017-E5]
stories: [S70, S71, S72]
operations: [createPortalAddress, listPortalAddresses, retirePortalAddress, putExternalAccessSettings, createExternalInvitation, createExternalConnection, putExternalConnection, listOperatorExternalConnections, putExternalCustomer, reissueGuestCode, revokeGuestCode]
tests: [TestLoadPortalRefusals, TestPortalOverlayGivesBothServicesOneSetting, TestPortalPoolSizing, TestCustomerOffCutsOffEveryoneAtItsDomains, TestCompanyOffEndsItsSignInSessionsAfterADomainRemoval, TestSecretOfAnotherTenant, TestCurrentDomainDecides, TestExternalConnectionIssuerListedLater, TestRunRefusesABadSecretsDirectory, TestRunRefusesABadPortalCodeKey, TestStaffReplaceAndCancelAGuestCode, TestGuestCodesWhileGuestsAreOff]
---

What an operator sets up so that a tenant's customers can [sign in](../stories/s70.md). Full steps, an nginx example and every setting: [`docs/operator/support-portal.md`](../../../operator/support-portal.md) for `nava-portal` and [`docs/operator/portal-addresses.md`](../../../operator/portal-addresses.md) for `nava-core`. Upgrading an installation? Read [the release order](outside-users-upgrade.md) first.

## Once per installation

1. **A domain used for nothing else,** for example `portal.example.com`, with DNS and a certificate for `*.portal.example.com`.
2. **A reverse proxy.** On that domain, `/portal` and `/portal/…` go to `nava-portal:8082` and everything else to `nava-core:8080`. It must pass `Host` unchanged and **overwrite** `X-Real-IP`; otherwise a visitor can avoid the limits. Nothing else may reach `nava-portal`.
3. **An SMTP relay,** with SPF and DKIM for the sender's domain. The relay sees every address and code.
4. **Two keys** of 32 random bytes (`openssl rand -base64 32`), which must differ.

| Setting | `nava-core` | `nava-portal` | `nava-onboard` |
|---|---|---|---|
| `NAVA_PORTAL_DOMAIN` | yes | yes | yes |
| `NAVA_PORTAL_SESSION_KEY`, `NAVA_TRUSTED_PROXIES` | yes, same values | yes, same values | |
| `NAVA_PORTAL_ORIGIN_SCHEME`, `NAVA_PORTAL_ORIGIN_PORT` (development only) | yes | yes | |
| `NAVA_PORTAL_NEW_CODES_PER_DAY` | yes, same value | yes, same value | |
| `NAVA_PORTAL_CLIENT_SECRETS_DIR` (only if a connected company gives you a client secret) | | yes | |
| `NAVA_PORTAL_CODE_KEY` (on `nava-core` since S72) | yes, same value | yes, same value | |
| `NAVA_PORTAL_SMTP_*`, `NAVA_PORTAL_MAIL_FROM`, `NAVA_PORTAL_DATABASE_URL` | | yes | |

Without `NAVA_PORTAL_DOMAIN`, `nava-core` has outside access off for everyone. With it, a missing or bad value stops the service at start-up, and the error names the variable, never its value. `NAVA_TRUSTED_PROXIES` takes networks (`10.0.3.4/32`), never a bare address or `/0`.

## Once per tenant

1. **The operator** gives the tenant an address: `POST /api/v1/operator/portal-addresses`. A tenant has one live address, and a retired address is never given out again.
2. **The tenant's administrator** switches outside access on and lists the open ticket types and fields: `PUT /api/v1/tenant/settings/external-access`. `warnings` in the answer name what probably was not meant, such as a required field nobody outside can fill in.
3. **The administrator** invites people, or adds a customer company with its email domains. No mail tells them, so the tenant sends the link itself.

`nava-operator` has no command for the address yet; call the API.

## Connect a company's sign-in system (S71)

With a connection, people at one company sign in with their work account instead of a code. Full steps, and what each refusal means: [`docs/operator/company-connections.md`](../../../operator/company-connections.md).

1. **Get** the issuer address and a client id from the company, and a client secret if its system uses one. The issuer must be public `https` on port 443 or 8443.
2. **Put the secret in a file first,** at `<NAVA_PORTAL_CLIENT_SECRETS_DIR>/<tenant id>/<name>`, on every copy of `nava-portal`, readable only by its user. The database holds only the name.
3. **Create the connection:** `POST /api/v1/operator/external-connections`.
4. **Give the company the `callback_url`** from the answer. It changes if the tenant gets another support address.
5. **The tenant's administrator** sets `methods.oidc` to true in the outside-access settings.
6. **Try one sign-in.** Nothing before it checks the client id, the secret, or that a file exists.

**Secrets:**

- To change one, add a file with a new name, then `PUT` that name on the connection. Delete the old file once every copy uses the new one.
- Never link one tenant's folder or files to another's. When a tenant is removed, delete its folder.
- Back the files up separately: a database restore doesn't bring them back.

**What each switch ends,** from the next request:

| Switch | Who is signed out |
|---|---|
| Connection `enabled` false | Everyone who signed in through it. If it was `sso_only`, that company's people can use emailed codes again |
| Connection `sso_only` true | Everyone at the company's domains who used an emailed code. Company sign-ins stay |
| Customer company switched off | Everyone at its domains, everyone who signed in through its connection, and everyone stored under it (below) |

## Guests (S72)

A guest raises one ticket without an email address and comes back with a 12-character code ([S72](../stories/s72.md)). **Switch it on** per tenant: the administrator sets `methods.guest` to true in the outside-access settings. Guests see the same open ticket types and fields as customers.

### A guest's code (S72)

Any member of staff who may edit the ticket can do both. Each ends the guest's open sessions at once, and the audit log says who did it, never the code.

| To | Do |
|---|---|
| **Replace** a lost code | On the ticket in the console, **Replace ticket code**. Check first that you are speaking to the guest: whoever has the code can read the ticket and reply. The new code is shown once. By API: `POST /api/v1/records/{entity}/{id}/guest-code` |
| **Cancel** a leaked code without giving a new one | By API only: `POST /api/v1/records/{entity}/{id}/guest-code/revoke`. Staff can still replace it later |

Both need an `Idempotency-Key`, and both work while guests are switched off.

- **A replaced, cancelled or claimed code never works again.** After a claim the ticket has no code at all, even if staff make the guest the requester again.
- **A code stops by itself** 30 days after the last change to a finished ticket, or when its ticket type is no longer open to outside users. Such a ticket gets no new code.
- **Giving the ticket to another requester stops the code.** Giving it back starts the same code again.
- **A guest sees only the ticket they raised** (RR16, accepted). If staff name them on another ticket, they can't see it, and nothing warns staff. If the person has an account on the support page, make that account the requester.
- **Staff who replaced a code still have it** (RR17, accepted), also after they lose access to the ticket. When a sensitive guest ticket moves to another team, have that team replace the code.

## Switching a customer company off

**While a customer company is switched off, nobody whose email domain belongs to it can sign in or keep a session,** whoever invited them. People stored under that company are refused too, whatever their address. So is everyone who signs in through its connection.

- **Removing a domain to let one person through lets others in as well:** everyone at that domain whose personal invitation names another company, or none, and, **if registration is open, any new person there**. Change registration to approval or invite-only first. The company's people there who have no personal invitation go back to waiting for approval and no longer count as the company's. **Still refused:** anyone with a personal invitation that names the company, and anyone who signs in through its connection. Adding the domain again gives nobody the company back, and nothing else can do that yet.
- **Public mail domains:** if one such as `gmail.com` is accepted for a company, switching that company off cuts off everyone with such an address.

## Changing a key

| Key | Effect |
|---|---|
| Session key | Every outside user is signed out. Change it on both services together, and at once if it may have leaked |
| Code key | Codes and puzzles already given out stop working. People ask again. **Every guest's code at every tenant stops too;** staff must replace each one. Change it on `nava-core` and `nava-portal` together |

## What to watch

| Sign | Meaning |
|---|---|
| `nava_mail_messages_total{result="failed"}` rises | The relay refuses or can't be reached. Nobody new can sign in, and visitors are not told |
| `nava_mail_messages_total{result="dropped"}` rises | The queue is full. It is shared by all tenants, so others lose codes too: find the tenant in the log line `mail dropped: the queue is full` |
| log `more mails today than the alert level` | Unusual volume. It stops nothing |
| log `portal address named by a peer outside NAVA_TRUSTED_PROXIES` | The proxy's address is missing from the setting, or someone goes around the proxy |
| log `the client secret of a company connection cannot be read` | The file is missing, empty or outside the tenant's folder. Nobody at that company can sign in |
| log `company sign-in refused` | One company sign-in failed; `reason` says why ([list](../../../operator/support-portal.md#why-a-company-sign-in-was-refused)). The page never does |
| `nava.portal.requests` with result `error` rises | `nava-core` can't check sessions. Users see 503 and stay signed in |

No alert rule covers these yet.

**"I got no code."** The page says the same to everyone, so it can't say why. Check the relay's log, then the tenant's settings: a blocked domain, a disabled person or company, invitation only, or a limit ([list](../system/nava-portal.md#limits)).

## On a developer's machine

```sh
docker compose -f compose.yaml -f deploy/compose/compose.portal.yaml up -d --build
```

The overlay adds a proxy and a mail catcher, and lets `nava-portal` reach the stand-in company. A tenant's page is `http://<slug>.portal.localhost:18083/portal/`; the mails are at `http://localhost:18084`.

## Turning it off

- **One tenant:** the administrator sets `enabled` to false. Every session is refused from the next request, and the page says it isn't available. Sessions are not deleted: if access goes back on within 12 hours of a session's last use, that session works again. The same holds for a customer company, a sign-in method, and a connection's `enabled` and `sso_only`.
- **After a suspected break-in, disable the affected people first.** Switches only pause sessions, so an attacker's session would work again when the switch goes back on. Disabling a person or blocking a domain deletes their sessions. To keep one person out, disable the person: someone whose address changes can leave a blocked domain ([E5](../adr/adr-017-e5.md)). To sign everyone out for good, change the session key; this affects all tenants.
- **Everyone:** unset `NAVA_PORTAL_DOMAIN` on `nava-core` and stop `nava-portal`.

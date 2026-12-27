---
title: "Run the support page"
section: operations
status: in-progress
sources: [docs/operator/support-portal.md, docs/operator/portal-addresses.md, deploy/compose/compose.portal.yaml, .env.example, internal/platform/config/portal.go, internal/platform/config/portal_service.go, api/paths/operator.yaml]
adrs: [ADR-017, ADR-017-E2]
stories: [S70]
operations: [createPortalAddress, listPortalAddresses, retirePortalAddress, putExternalAccessSettings, createExternalInvitation]
tests: [TestLoadPortalRefusals, TestPortalOverlayGivesBothServicesOneSetting, TestPortalPoolSizing]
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
| `NAVA_PORTAL_CODE_KEY`, `NAVA_PORTAL_SMTP_*`, `NAVA_PORTAL_MAIL_FROM`, `NAVA_PORTAL_DATABASE_URL` | | yes | |

Without `NAVA_PORTAL_DOMAIN`, `nava-core` has outside access off for everyone. With it, a missing or bad value stops the service at start-up, and the error names the variable, never its value. `NAVA_TRUSTED_PROXIES` takes networks (`10.0.3.4/32`), never a bare address or `/0`.

## Once per tenant

1. **The operator** gives the tenant an address: `POST /api/v1/operator/portal-addresses`. A tenant has one live address, and a retired address is never given out again.
2. **The tenant's administrator** switches outside access on and lists the open ticket types and fields: `PUT /api/v1/tenant/settings/external-access`. `warnings` in the answer name what probably was not meant, such as a required field nobody outside can fill in.
3. **The administrator** invites people, or adds a customer company with its email domains. No mail tells them, so the tenant sends the link itself.

`nava-operator` has no command for the address yet; call the API.

## Changing a key

| Key | Effect |
|---|---|
| Session key | Every outside user is signed out. Change it on both services together, and at once if it may have leaked |
| Code key | Codes and puzzles already given out stop working. People ask again |

## What to watch

| Sign | Meaning |
|---|---|
| `nava_mail_messages_total{result="failed"}` rises | The relay refuses or can't be reached. Nobody new can sign in, and visitors are not told |
| `nava_mail_messages_total{result="dropped"}` rises | The queue is full. It is shared by all tenants, so others lose codes too: find the tenant in the log line `mail dropped: the queue is full` |
| log `more mails today than the alert level` | Unusual volume. It stops nothing |
| log `portal address named by a peer outside NAVA_TRUSTED_PROXIES` | The proxy's address is missing from the setting, or someone goes around the proxy |
| `nava.portal.requests` with result `error` rises | `nava-core` can't check sessions. Users see 503 and stay signed in |

No alert rule covers these yet.

**"I got no code."** The page says the same to everyone, so it can't say why. Check the relay's log, then the tenant's settings: a blocked domain, a disabled person or company, invitation only, or a limit ([list](../system/nava-portal.md#limits)).

## On a developer's machine

```sh
docker compose -f compose.yaml -f deploy/compose/compose.portal.yaml up -d --build
```

The overlay adds a proxy and a mail catcher. A tenant's page is `http://<slug>.portal.localhost:18083/portal/`; the mails are at `http://localhost:18084`.

## Turning it off

- **One tenant:** the administrator sets `enabled` to false. Every session is refused from the next request, and the page says it isn't available. Sessions are not deleted: if access goes back on within 12 hours of a session's last use, that session works again. The same holds for switching a customer company or a sign-in method off and on.
- **After a leak:** disabling a person or blocking a domain deletes their sessions. To keep one person out, disable the person: someone whose address changes can leave a blocked domain ([E5](../adr/adr-017-e5.md), once built). To sign everyone out for good, change the session key; this affects all tenants.
- **Everyone:** unset `NAVA_PORTAL_DOMAIN` on `nava-core` and stop `nava-portal`.

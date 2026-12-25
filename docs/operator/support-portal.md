# Run the support portal (`nava-portal`)

`nava-portal` lets a tenant's customers sign in with a code we email them (ADR-017 D4, D10, D15, D18). An installation needs four things from you: a mail relay, a wildcard address with its certificate, a reverse proxy, and two keys.

Each tenant's support page is at `https://<slug>.<portal domain>/portal/`. It is built into the `nava-portal` image and loads nothing from any other address (its `Content-Security-Policy` allows only its own). Nobody can use it before the tenant turns outside access on.

## 1. Wildcard address and certificate

Take a domain used for nothing else, for example `portal.example.com`.

- DNS: `*.portal.example.com` points at the reverse proxy.
- Certificate: one for `*.portal.example.com`, on the proxy. A wildcard covers one label, which is all a support address has. Most certificate authorities issue wildcards only through a DNS check.
- `NAVA_PORTAL_DOMAIN=portal.example.com`.

The session cookie is `Secure`, so sign-in does not work over plain `http` outside a developer's machine.

## 2. Reverse proxy

`nava-portal` must be reachable **only** through the proxy. For a host under the portal domain:

| Path | Goes to |
|---|---|
| `/portal`, `/portal/…` | `nava-portal`, `:8082` |
| everything else | `nava-core`, `:8080` |

The proxy must:

- pass the `Host` header on unchanged. It chooses the tenant; `X-Forwarded-Host` is ignored;
- **overwrite** `X-Real-IP` with the address of the peer that connected to it. If it adds to or passes on what a visitor sent, a visitor can avoid the limit of 20 requests a second per network;
- pass `Origin` and `Cookie` on unchanged, and not cache `/portal`.

nginx, inside the `server` block of `*.portal.example.com`:

```nginx
proxy_set_header Host $host;
proxy_set_header X-Real-IP $remote_addr;
location = /portal  { proxy_pass http://nava-portal:8082; }
location ^~ /portal/ { proxy_pass http://nava-portal:8082; }
location / { proxy_pass http://nava-core:8080; }
```

Set `NAVA_TRUSTED_PROXIES` to the proxy's own addresses, as networks: `10.0.3.4/32,10.0.3.5/32`. A bare address is refused. A request for a support address from any other peer gets 404 and the log line `portal address named by a peer outside NAVA_TRUSTED_PROXIES`. If another load balancer stands in front of the proxy, the proxy must first take the visitor's address from it, or all visitors share one limit.

## 3. The two keys

| Setting | Set on | Signs | When you change it |
|---|---|---|---|
| `NAVA_PORTAL_SESSION_KEY` | `nava-portal` and `nava-core`, same value | the session cookie | every outside user is signed out |
| `NAVA_PORTAL_CODE_KEY` | `nava-portal` only | puzzles and codes | codes and puzzles already given out stop working; people ask again |

`nava-core` reads the same `NAVA_PORTAL_DOMAIN`, `NAVA_TRUSTED_PROXIES` and session key; its side is in [portal-addresses.md](portal-addresses.md).

Make each with `openssl rand -base64 32`. They must differ; the service refuses to start otherwise. Keep them in your secret store. There is no overlap period: change the session key on both services together. If it leaks, change it at once.

## 4. Mail relay (SMTP)

| Setting | Default | Meaning |
|---|---|---|
| `NAVA_PORTAL_SMTP_ADDR` | required | `host:port` of the relay |
| `NAVA_PORTAL_SMTP_TLS` | `starttls` | `starttls` refuses a relay that does not offer it; `tls` is TLS from the first byte (usually port 465); `none` is for development |
| `NAVA_PORTAL_SMTP_USERNAME`, `NAVA_PORTAL_SMTP_PASSWORD` | empty | both or neither |
| `NAVA_PORTAL_MAIL_FROM` | required | the sender, for example `Support <no-reply@example.com>` |

Publish SPF and DKIM for the sender's domain, or codes land in spam. The relay sees every address and code, so choose one you trust with both.

A mail is sent after the visitor has the answer. A failed mail is not retried, and mails still queued when the service stops are lost: the visitor asks for a new code after a minute.

## Other settings

| Setting | Default | Meaning |
|---|---|---|
| `NAVA_PORTAL_DATABASE_URL` | required | through PgBouncer, as `nava_portal`. With any other role `/readyz` fails and nobody is served |
| `NAVA_PORTAL_ADDR`, `NAVA_ADMIN_ADDR` | `:8082`, `:9090` | the proxy's listener; `/metrics`, `/healthz` and `/readyz`. Never publish the second |
| `NAVA_PORTAL_PUZZLE_BITS` | 18 | work a browser does before each code. One more doubles it |
| `NAVA_PORTAL_NEW_CODES_PER_DAY` | 2000 | codes one tenant sends in a UTC day to addresses it does not know yet. A tenant can only lower it |
| `NAVA_PORTAL_MAIL_ALERT_PER_DAY` | 20000 | warn past this many mails in a UTC day. It stops nothing |
| `NAVA_PORTAL_ORIGIN_SCHEME`, `NAVA_PORTAL_ORIGIN_PORT` | `https`, empty | development only |

The limit of 20 requests a second and the mail alert are counted in each process. With two copies of `nava-portal`, each has its own.

## What to watch

| Sign | Meaning |
|---|---|
| `nava_mail_messages_total{result="failed"}` rises; log `mail not sent` | the relay refuses or cannot be reached. Nobody new can sign in, and visitors are not told |
| `nava_mail_messages_total{result="dropped"}` rises | the queue of 1,000 is full: the relay is too slow |
| log `more mails today than the alert level` | unusual volume. `external_code_day` holds each tenant's count for the day |
| `/readyz` is 503 | the database cannot be reached, or the role is wrong. Until the right role has been confirmed once, every visitor gets a 500 and the log names the role |

Every sign-in and registration logs `tenant_id`, `principal_id`, `method` and `result`. No log line holds an address, a code or a cookie.

"I got no code": the page gives everyone the same answer on purpose, so it cannot say why. Check the relay's log first. Then check the tenant's settings: a blocked domain, a disabled person or company, registration by invitation only, or the day's limit. One address gets at most one code a minute and ten in 24 hours.

To let people at one company sign in with their work account: [company-connections.md](company-connections.md).

## On a developer's machine

```sh
docker compose -f compose.yaml -f deploy/compose/compose.portal.yaml up -d --build
```

- a tenant's page: `http://<slug>.portal.localhost:18083/portal/`
- the mails: `http://localhost:18084`

The overlay adds a small proxy and a mail catcher (`tools/dev/portalproxy`, `tools/dev/mailcatcher`). The page says it is not available until the tenant has a support address and has turned outside access on.

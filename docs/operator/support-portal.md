# Run the support portal (`nava-portal`)

`nava-portal` lets a tenant's customers sign in with a code we email them, or raise one ticket as a guest and come back to it with a code the page shows them (ADR-017 D4, D10, D12, D15, D18). An installation needs four things from you: a mail relay, a wildcard address with its certificate, a reverse proxy, and two keys.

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
| `NAVA_PORTAL_CODE_KEY` | `nava-portal` and `nava-core`, same value | puzzles and codes | codes and puzzles already given out stop working; people ask again |

`nava-core` reads the same `NAVA_PORTAL_DOMAIN`, `NAVA_TRUSTED_PROXIES` and both keys. **Once `NAVA_PORTAL_DOMAIN` is set, `nava-core` does not start without `NAVA_PORTAL_CODE_KEY`.** When you upgrade an installation that has a portal domain, set the key on `nava-core` before you deploy the new version. Its side is in [portal-addresses.md](portal-addresses.md).

Make each with `openssl rand -base64 32`. They must differ; both services refuse to start otherwise. Keep them in your secret store. There is no overlap period: change a key on both services together. If one leaks, change it at once.

## 4. Mail relay (SMTP)

| Setting | Default | Meaning |
|---|---|---|
| `NAVA_PORTAL_SMTP_ADDR` | required | `host:port` of the relay |
| `NAVA_PORTAL_SMTP_TLS` | `starttls` | `starttls` refuses a relay that does not offer it; `tls` is TLS from the first byte (usually port 465); `none` is for development |
| `NAVA_PORTAL_SMTP_USERNAME`, `NAVA_PORTAL_SMTP_PASSWORD` | empty | both or neither |
| `NAVA_PORTAL_MAIL_FROM` | required | the sender, for example `Support <no-reply@example.com>` |

Publish SPF and DKIM for the sender's domain, or codes land in spam. The relay sees every address and code, so choose one you trust with both.

A mail is sent after the visitor has the answer. A failed mail is not retried, and mails still queued when the service stops are lost: the visitor asks for a new code after a minute.

## 5. Secrets of connected companies

Needed only when a company you connect gives you a client secret ([company-connections.md](company-connections.md)). Set `NAVA_PORTAL_CLIENT_SECRETS_DIR` to a directory with one folder per tenant and one file per secret:

```
<directory>/<tenant id>/<client_secret_ref>
```

The file holds the secret and nothing else; one line break at its end is ignored. The tenant id is in lower case.

- **Add the file first,** to every copy of `nava-portal`, readable only by the user it runs as. Then connect the company. The API accepts a name that has no file, so **try one sign-in after you connect a company.**
- **To change a secret,** add a file with a new name, then `PUT` that name on the connection. Delete the old file once every copy uses the new one. Overwriting the file works too, but leaves no audit entry, and copies may switch at different times.
- **Never link one tenant's folder or files to another's.** The service refuses it: the tenant's folder must be a real folder, and a link inside it may lead only to a file in the same folder. A Kubernetes secret mounted as the tenant's folder is laid out that way, and works.
- **When you remove a tenant,** delete its folder.
- **Back the files up separately.** Restoring the database does not bring them back.

Files are read at each sign-in, so a new one needs no restart. If the directory itself is missing, the service does not start.

## Other settings

| Setting | Default | Meaning |
|---|---|---|
| `NAVA_PORTAL_DATABASE_URL` | required | through PgBouncer, as `nava_portal`. With any other role `/readyz` fails and nobody is served |
| `NAVA_PORTAL_ADDR`, `NAVA_ADMIN_ADDR` | `:8082`, `:9090` | the proxy's listener; `/metrics`, `/healthz` and `/readyz`. Never publish the second |
| `NAVA_PORTAL_PUZZLE_BITS` | 18 | work a browser does before each code. One more doubles it |
| `NAVA_PORTAL_NEW_CODES_PER_DAY` | 2000 | codes one tenant sends in a UTC day to addresses it does not know yet. A tenant can only lower it |
| `NAVA_PORTAL_MAIL_ALERT_PER_DAY` | 20000 | warn past this many mails in a UTC day. It stops nothing |
| `NAVA_PORTAL_ORIGIN_SCHEME`, `NAVA_PORTAL_ORIGIN_PORT` | `https`, empty | development only |
| `NAVA_PORTAL_DEV_IDP_HOSTS` | empty | development only: `host[:port]=host:port` of a stand-in company. The service refuses to start with it unless the pages are `http` |

A guest's code can be tried 10 times an hour from one network and 1,000 times an hour at one tenant, right or wrong; after that the answer is 429. People behind one office address share the 10.

A customer who signed in can move a guest's ticket into their account with its code. `nava-core` counts those tries with the same two limits.

### When a guest's code has leaked

The code opens the ticket for anyone who has it. A member of staff who may edit the ticket can stop it; both calls end every open session of the guest at once.

- **Cancel it:** `POST /api/v1/records/<type>/<ticket id>/guest-code/revoke` with an `Idempotency-Key`. The answer is 204, and nobody can open the ticket with a code.
- **Give the guest a new one:** `POST /api/v1/records/<type>/<ticket id>/guest-code` with an `Idempotency-Key`. The answer shows the new code once. Send it to the guest over a channel you trust. If you lose the answer, ask again with a new key.

A ticket that is final and has not changed for 30 days gets no new code, but its code can still be cancelled. Both work while guests are switched off. The audit log says who did it, never the code.

To stop every guest code at every tenant, change `NAVA_PORTAL_CODE_KEY` in both services.

The limit of 20 requests a second, the limits on guest codes and the mail alert are counted in each process. With two copies of `nava-portal`, each has its own.

## What to watch

| Sign | Meaning |
|---|---|
| `nava_mail_messages_total{result="failed"}` rises; log `mail not sent` | the relay refuses or cannot be reached. Nobody new can sign in, and visitors are not told |
| `nava_mail_messages_total{result="dropped"}` rises | the queue of 1,000 is full: the relay is too slow |
| log `more mails today than the alert level` | unusual volume. `external_code_day` holds each tenant's count for the day |
| log `the client secret of a company connection cannot be read` | the file is missing or empty, leads out of the tenant's folder, or cannot be read by the service's user. Nobody at that company can sign in |
| log `company sign-in refused` | one company sign-in did not go through; `reason` says why (below) |
| log `api error` with `lock timeout` on `/portal/code/verify`, `/portal/guest` or `/portal/guest/lookup` | an administrator's change held a tenant's rules for more than 2 seconds. The visitor was asked to try again |
| `/readyz` is 503 | the database cannot be reached, or the role is wrong. Until the right role has been confirmed once, every visitor gets a 500 and the log names the role |

Every sign-in and registration logs `tenant_id`, `principal_id`, `method` and `result`. No log line holds an address, a code or a cookie.

"I got no code": the page gives everyone the same answer on purpose, so it cannot say why. Check the relay's log first. Then check the tenant's settings: a blocked domain, a disabled person or company, registration by invitation only, or the day's limit. One address gets at most one code a minute and ten in 24 hours.

To let people at one company sign in with their work account: [company-connections.md](company-connections.md).

### Why a company sign-in was refused

The page never says why. The log line `company sign-in refused` has `tenant_id`, `connection_id`, `reason` and sometimes `cause`; it never holds an address, a token or anything the company sent.

| `reason` | Meaning |
|---|---|
| `state` | the attempt is unknown, already used, older than ten minutes, from another browser, or came back for another connection |
| `company_error` | the company's page sent the person back with an error, for example because they pressed Cancel |
| `token` | the company's answer failed a check; `cause` names it. Also when the connection's issuer or client id was changed while the person was at the company (`company_error` if the company names its old issuer in its answer) |
| `connection_off` | the connection, its customer company or company sign-in is off, or the connection's issuer or client id was changed during the callback itself |
| `domain` | the person's mail domain is not accepted there, or is blocked |
| `person` | the person is disabled, or nobody we know and new people are not let in |
| `consent` | the tenant's consent text changed meanwhile |
| `unreachable` | the company's system did not answer or gave settings we can't use, or the tenant's rules were being changed for more than 2 seconds |

After a failure we ask that company's system again 30 seconds later at the earliest. Its settings and keys are kept for up to an hour.

## On a developer's machine

```sh
docker compose -f compose.yaml -f deploy/compose/compose.portal.yaml up -d --build
```

- a tenant's page: `http://<slug>.portal.localhost:18083/portal/`
- the mails: `http://localhost:18084`

The overlay adds a small proxy and a mail catcher (`tools/dev/portalproxy`, `tools/dev/mailcatcher`). The page says it is not available until the tenant has a support address and has turned outside access on.

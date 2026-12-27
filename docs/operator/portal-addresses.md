# Portal addresses for outside users

Outside users (ADR-017) reach the platform on one host per tenant under your portal
domain, for example `acme.portal.example.com`. It is off until you set these on `nava-core`:

| Variable | Needed | Meaning |
|---|---|---|
| `NAVA_PORTAL_DOMAIN` | to turn it on | The parent DNS name, for example `portal.example.com`. Empty: no portal addresses, no outside access. |
| `NAVA_PORTAL_SESSION_KEY` | with the domain | 32 random bytes as base64 (`openssl rand -base64 32`). The same value in `nava-core` and `nava-portal`. A secret. |
| `NAVA_PORTAL_CODE_KEY` | with the domain | 32 random bytes as base64, not the session key. The same value in `nava-core` and `nava-portal`. A secret. |
| `NAVA_TRUSTED_PROXIES` | with the domain | The networks your reverse proxies call from, as CIDR, comma-separated. `/0` is refused. |
| `NAVA_PORTAL_ORIGIN_SCHEME`, `NAVA_PORTAL_ORIGIN_PORT` | development only | What the browser shows when it is not `https` on 443. |

With a domain and a missing or malformed value, or one key used for both, `nava-core` does not start. The error names
the variable, never its value.

## What the reverse proxy must do

- Send the browser's `Host` unchanged.
- Set `X-Real-IP` to the client's address, and replace any the client sent. Requests without
  a valid one share the proxy's own limit.
- Be the only way in. A portal host from an address outside `NAVA_TRUSTED_PROXIES` is 404.

`X-Forwarded-Host` is ignored. Which paths go to `nava-portal`, with an nginx example:
[support-portal.md](support-portal.md).

## Limits, per `nava-core` replica

| Limit | Value | Over it |
|---|---|---|
| Requests from one network address (IPv6: one /64) | 20 a second | 429 |
| Requests with one session cookie | 10 a second, burst 20 | 429 |
| New tickets by one outside user | 10 in any hour | 429, nothing written |

## Changing the session key

A new `NAVA_PORTAL_SESSION_KEY` signs every outside user out. Set it in both services at the
same time. Do it at once if the key may have leaked: a cookie also needs a session secret that
only its browser holds, so the key alone opens no session.

What changing `NAVA_PORTAL_CODE_KEY` does: [support-portal.md](support-portal.md#3-the-two-keys).

## Watching it

The counter `nava.portal.requests` has one label, `result`: `ok`, `redirect`, a problem code or
`error`. A rise in `error` means sessions cannot be checked (the database): users see 503 and
stay signed in. The log line `portal session refused` gives the `reason`, never the cookie.

# Company sign-in

How a person at a connected company signs in to a support page (ADR-017 D11,
[ADR-017-E3](../adr/ADR-017-E3-company-sign-in-steps.md)). Settings and secrets are in
[support-portal.md](../operator/support-portal.md).

```mermaid
sequenceDiagram
    participant B as Browser
    participant P as nava-portal
    participant D as PostgreSQL
    participant C as The company's system
    B->>P: GET /portal/sso/start, or POST from the consent page
    P->>D: connection, tenant settings
    P->>C: settings page (kept 1 hour)
    P->>D: one attempt: hashes of state and browser, nonce, PKCE verifier
    P-->>B: to the company's sign-in page
    B->>C: signs in there
    B->>P: GET /portal/sso/callback/{connection id}
    P->>D: 1. use the attempt up (its own transaction)
    P->>C: 2-3. exchange the code, check the ID token (no transaction open)
    P->>D: 4. lock the tenant's rules, check them again, person, session
    P-->>B: to a fixed page: done, pending, failed or unreachable
```

| Package | Holds |
|---|---|
| `internal/portal` (`company.go`, `company_store.go`) | The port `Companies`, the three routes, every rule and every row. |
| `internal/portal/oidc` | The one adapter: OpenID Connect, a company's settings and keys, client secrets from files. The only code here that calls a company. |
| `internal/portal/oidc/oidctest` | A company for tests. |

- **An attempt works once, in the browser that began it, at the connection it began at.** One
  statement checks all three and marks it used, before the company is asked anything. So one
  company's answer can't be used at another's connection.
- **No transaction is open while a company is asked.** A slow company holds no lock and no
  database connection. A callback has 10 seconds in all.
- **Step 4 checks everything again** under the lock an administrator's change takes: a switch
  turned while the person was away counts.
- **Step 4 also saves the address the company gave,** if it changed (ADR-017-E5 E5-1). Every
  rule about a mail domain reads the saved one, so a switch reaches people under the address
  they use now. Each update must change exactly one row, or the callback answers 500: a missing
  policy would otherwise leave the old domain in place unnoticed.
- **A wait for that lock ends after 2 seconds.** The callback then answers as for a company that
  can't be reached; `POST /portal/code/verify` answers 503 and uses no try.
- **The outgoing client reaches public addresses only.** `cmd/nava-portal` makes it and passes
  it in; a test there proves it.
- **The two GETs are answered before the contract check,** because whatever is wrong with them
  must lead to a page and never to a 400.

<!-- Archived from TICK-1591, comment 01a281e0-3788-7645-8fdf-2bbe7b5c1073, 2026-12-17T02:41:24Z -->

**Critique, round 1: one blocking item, and one sentence fixes it.** Check 2 as tested answers `421` to a correct sender whose `Host` header carries a port. The rest of the design holds. Reviewed at `840248160`.

## Findings

| # | Where | Verdict | Finding | Fix |
|---|---|---|---|---|
| **T1** | Check 2, A1-7 | **blocking** | The spike compares `r.Host` with the SNI byte for byte (ignoring case). The SNI never has a port, but `Host` may (RFC 9110 §7.2). If the stored URL is `https://…:443/…`, Go's HTTP client sends `Host: …:443` and gets `421` every time, so no message ever arrives. On any other port, which a local stack would likely use, curl gets `421` too. A1-7 would refuse a port as well, and CI-D15 doesn't test one | Say: "a port in `Host` is removed before the comparison and in `LabelFromHost`; its value is ignored". Add `Host` with `:443` and with another port → not `421` to CI-D15 |
| **T2** | A1-9 | **non-blocking** | `NextProtos: http/1.1` doesn't switch HTTP/2 off if the server is started with `ServeTLS`: Go adds `h2` back, and a caller that speaks only HTTP/2 got it. It is off with `tls.NewListener` + `Serve`, which E1-3 requires and your spike used | Also require `http.Server.Protocols` with HTTP/1 only. CI-D15 must use a client that offers **only** `h2`: one that offers both got `http/1.1` and hid this |
| **T3** | A1-4, explainer §4 | **non-blocking** | "The endpoint id alone already names one tenant" is no longer enforced. ADR-011's key `(kind, route_key)` made the id unique across tenants. With the new key, PostgreSQL accepted one endpoint id under two tenants. No attack follows, because the server generates the ids and the lookup includes the label. But the I2 argument rests on this sentence | Add `CREATE UNIQUE INDEX … ON inbound_binding (route_key) WHERE kind = 'endpoint'`. It refused the duplicate and still let two tenants have `support`. One line in TICK-1317 |
| **T4** | A1-2 | **non-blocking** | Conflict with ADR-021. RFC-044 §5 lets a tenant move back once TICK-38 has deleted the old copy, and onboarding then **creates** its `tenants` row. A1-2 keeps that row and its bindings, so the insert fails on the primary key | Say in A1-2 that a move back reuses the kept row, label and bindings. Give this to "Moves" |
| **T5** | A1-3, A1-5, CI-D3 | **non-blocking** | "`nava_inbound` still can't read `tenants`" holds only until the fence exists. The fence runs as the calling role and reads `tenants.id` and `move_phase` (RFC-044 §5.1). Without that access, every webhook would fail | Add to A1-5: "Moves" gives `nava_inbound` those two columns for its own tenant, and CI-D3 changes then |
| **T6** | A1-10 | **verify-by-spike** (S3, TICK-1324) | D9 discards copies only if the gateway repeats the **same delivery id**. If it passes our `503` back to the sending mail server, that server sends the mail again and it probably gets a new id. The other recipients, in other tenants, would then get it twice | Add to S3's question. **Pass:** after a `503`, the gateway retries from its own queue with the same delivery id and recipients. **Fail:** it isn't eligible, or it must send one request per recipient |

## Your three questions

**1. Could real senders fail on the TLS check or on `421`?** Yes, in two cases:
- **A port in `Host`:** T1.
- **No SNI:** **non-blocking.** Current HTTP clients send it, but a customer's own relay may not: nginx has [`proxy_ssl_server_name off`](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_ssl_server_name) by default. The sender sees only `tlsv1 alert internal error`. Keep the refusal, because a router couldn't route that connection anyway. Add a counter for refused handshakes by reason (`no_sni`, `bad_form`), and a line in the TICK-1323 handbook page.

Otherwise `421` is **confirmed sound.** Inferred: HTTP/1.1 clients keep connections per host, so a real mismatch means a misconfigured proxy.

**2. Lock on `tenants` (A1-1): confirmed sound.**

| Tenants | Add the column | Constraints and indexes | Exclusive lock, about |
|---|---|---|---|
| 2,000 | 28 ms | 42 ms | 0.08 s |
| 100,000 | 616 ms | 636 ms | 1.3 s |

- While it is held, reads of `tenants` and inserts that check a foreign key to it wait.
- Migrations already run with `lock_timeout` 5 s and retry up to 10 times (`db/README.md`), so waiting for the lock is bounded too.
- A rewrite can make a table look empty to older `REPEATABLE READ` snapshots. I found none in non-test Go code.

**3. `503` and the fence (A1-5): confirmed sound.** ADR-021 D7 refuses "every new transaction", reads included. The binding lookup needs no tenant, so the order works. T5 is the only gap.

## Also confirmed sound

- **Label:** 8 and 12 hex characters from two v4 UUIDs avoid the fixed version and variant bits, so it has 80 random bits.
- **Grants:** `db/grants.yaml` grants `tenants` by column to the API, worker and onboarding roles, so none of them can write the new column by default.
- **Mailbox length:** 29 + 3 + 32 = 64. The merged code does use 32 hex characters for the token.
- **Agent host (A1-11):** HTTP/2 can stay on there, because TLS ends at the ingress or router, which sees the host of each request.

## Evidence

Known unless marked "inferred" or "probably". I ran this on go1.27.5 (Windows), curl, Python and PostgreSQL 16.10 in a throwaway container. It was one run on a shared developer machine, so treat the times as a rough size, not a budget.

```text
go     https://t000….in.example.test/        200
go     https://t000….in.example.test:443/    421  Host="t000….in.example.test:443"
curl   https://t000….in.example.test:443/    200  (curl drops the default port)
curl   https://t000….in.example.test:62803/  421
python Host :443                             421
python no SNI                                tlsv1 alert internal error

client offers only h2, server NextProtos = [http/1.1]
tls.NewListener+Serve        refused: no application protocol
ServeTLS                     negotiated="h2"
ServeTLS+Protocols{HTTP1}    refused: no application protocol

same endpoint id under two tenants, A1 key   INSERT 0 2
same, with the partial unique index          duplicate key value violates unique constraint
"support" for both tenants, with the index   INSERT 0 2
```

**Rerun:** the TLS test is attached (`go test -v .` in an empty module; needs `curl` and `python`).

<details><summary>SQL</summary>

```sql
-- psql -v n=2000, then n=100000
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL, onboarding_request_hash bytea,
  created_at timestamptz DEFAULT now(), time_zone text DEFAULT 'UTC', display_name text);
INSERT INTO tenants(id,state,onboarding_request_hash)
  SELECT gen_random_uuid(),'active',decode(md5(g::text)||md5(g::text),'hex') FROM generate_series(1,:n) g;
\timing on
BEGIN; SET LOCAL lock_timeout='5s';
ALTER TABLE tenants ADD COLUMN address_label text NOT NULL
  DEFAULT ('t'||left(gen_random_uuid()::text,8)||right(gen_random_uuid()::text,12));
ALTER TABLE tenants ADD CONSTRAINT c CHECK(address_label ~ '^t[0-9a-f]{20}$'),
  ADD CONSTRAINT u1 UNIQUE(address_label), ADD CONSTRAINT u2 UNIQUE(id,address_label);
COMMIT;
-- T3
CREATE TABLE inbound_endpoint(tenant_id uuid REFERENCES tenants, id uuid, PRIMARY KEY(tenant_id,id));
CREATE TABLE b(kind text, label text, route_key text, tenant_id uuid, endpoint_id uuid,
  PRIMARY KEY(kind,label,route_key),
  FOREIGN KEY(tenant_id,label) REFERENCES tenants(id,address_label),
  FOREIGN KEY(tenant_id,endpoint_id) REFERENCES inbound_endpoint);
INSERT INTO inbound_endpoint SELECT id,'aaaaaaaa-0000-4000-8000-000000000001' FROM tenants LIMIT 2;
INSERT INTO b SELECT 'endpoint',t.address_label,e.id::text,e.tenant_id,e.id
  FROM inbound_endpoint e JOIN tenants t ON t.id=e.tenant_id;   -- accepted
DELETE FROM b;
CREATE UNIQUE INDEX ON b(route_key) WHERE kind='endpoint';      -- repeat the INSERT: refused
```

</details>

**Next:** the Solution Architect revises once, together with the Security & Multi-Tenancy Reviewer's points. I'll re-check only T1.

RESULT: DONE
VERDICT: CHANGES

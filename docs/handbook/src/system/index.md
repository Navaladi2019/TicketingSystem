---
title: "System map"
section: system
status: delivered
sources: [compose.yaml, db/grants.yaml, deploy/compose/pgbouncer/pgbouncer.ini, deploy/compose/prometheus/prometheus.yml, deploy/compose/otel-collector/config.yaml, docs/acceptance/guide/tools/tunnels.sh]
adrs: [ADR-001, ADR-012]
stories: [S103]
---

Every container that `docker compose up` starts from `compose.yaml` on `main`, the network each one sits on, and who talks to whom. Each component has its own page (listed below) with its listeners, database role and the work that introduced it. How the code inside a service is organised is not covered here.

## The map

![System map: every compose service, its networks and its connections](../diagrams/system-map.excalidraw.svg)

The SVG embeds its Excalidraw scene. To change it, open the file in Excalidraw, edit it, and export again with **Embed scene**. If the SVG and `compose.yaml` disagree, the Mermaid version below was updated with the code and is the one to trust.

```mermaid
flowchart LR
  subgraph host["Host, 127.0.0.1 only"]
    client["API client / browser"]
    op["Operator shell (tunnels.sh)"]
  end
  subgraph internal["internal (no egress)"]
    core["nava-core<br/>:8080 public, :9090 admin"]
    kc["keycloak<br/>:8080, :9000 mgmt"]
    gs["nava-groupsync<br/>:9090"]
    relay["nava-relay<br/>:9090"]
    worker["nava-worker<br/>:9090"]
    purge["nava-purge<br/>:9090"]
    portal["nava-portal<br/>:8082, :9090"]
    pgb["pgbouncer<br/>:5432"]
    migrate["migrate (one-shot)"]
    otel["otel-collector<br/>:4318, :4317"]
    oo["openobserve<br/>:5080 (operator)"]
    prom["prometheus<br/>:9091 (operator)"]
    am["alertmanager<br/>:9093 (operator)"]
    tproxy["temporal (gateway)<br/>:7233"]
    pg[("postgres<br/>:5432")]
  end
  subgraph edge["operator-edge"]
    onboard["nava-onboard<br/>:8081 web app + API, :9090"]
  end
  subgraph backplane["temporal-backplane"]
    tserver["temporal-server<br/>:7233 mTLS"]
    tschema["temporal-schema (one-shot)"]
  end
  subgraph operator["operator (profile operator)"]
    ui["temporal-ui<br/>:8080"]
  end
  dbroles["db-roles (one-shot)<br/>network none"]

  client -->|"127.0.0.1:18080"| core
  client -->|"OIDC login 127.0.0.1:18081"| kc
  op -->|"operator web app 127.0.0.1:18082"| onboard
  op -. "tunnel 18233" .-> ui
  core -->|"discovery, JWKS, health"| kc
  onboard -->|"org + admin API"| kc
  gs -->|"admin API read"| kc
  core --> pgb
  onboard --> pgb
  gs --> pgb
  relay --> pgb
  worker --> pgb
  purge --> pgb
  portal --> pgb
  pgb -->|"server pools"| pg
  migrate -->|"direct, nava_migrator"| pg
  kc -->|"direct, db keycloak"| pg
  dbroles -. "pgsocket Unix socket" .-> pg
  relay -->|"start / signal"| tproxy
  worker -->|"poll nava-tq"| tproxy
  core -. "readiness probe" .-> tproxy
  ui --> tproxy
  tproxy -->|"tcp 7233"| tserver
  tserver -->|"persistence, direct"| pg
  tschema -->|"schema, direct"| pg
  otel -->|"OTLP/HTTP"| oo
  prom -. "scrape :9090" .-> core
  prom -->|"firing alerts"| am
```

Not drawn, to keep the map readable: every `nava-*` service exports OTLP to `otel-collector:4318`, and Prometheus scrapes the `:9090` admin listener of all seven `nava-*` services (`deploy/compose/prometheus/prometheus.yml`). `nava-portal` (S70) and `alertmanager` (S103) are not in the SVG yet. `nava-secrets` (S85) is in neither map: it runs only while an operator changes a master key, on `internal`, through `pgbouncer`. Alertmanager emails through the mail catcher of the same overlay that serves `nava-portal`. Nothing in `compose.yaml` reaches `nava-portal`: it needs a reverse proxy and a mail relay, which the development overlay `deploy/compose/compose.portal.yaml` adds ([how](../operations/support-portal.md#on-a-developers-machine)).

## Networks

| Network | Kind | Who is on it |
|---|---|---|
| `default` | publishes ports to the host (loopback only) | nava-core, keycloak |
| `internal` | `internal: true`, no egress | every backing service and every `nava-*` service |
| `operator-edge` | not internal, so it can publish on 127.0.0.1 (S65) | nava-onboard only |
| `operator` | not internal, so the UIs can publish on 127.0.0.1 | temporal-ui, temporal (gateway), openobserve, prometheus, alertmanager |
| `portal-edge` | only in the development overlay (S70) | portal-proxy, mail-catcher |
| `temporal-backplane` | `internal: true` | postgres, temporal-schema, temporal-server, temporal (gateway) |

No platform process joins `temporal-backplane`, so the server's internode and membership ports have no route from `internal`. `db-roles` has no network (`network_mode: none`); it reaches PostgreSQL only over the Unix socket on the `pgsocket` volume, which only `postgres` and `db-roles` mount. `nava-onboard` is on both `internal` and `operator-edge`, and never on `operator`, whose Temporal UI asks for no login. `deploy/compose/compose.internal.yaml` makes `default`, `operator` and `operator-edge` internal as well.

## Rules every edge follows

- Every `nava-*` service reaches PostgreSQL only through PgBouncer. The direct connections are `migrate` (as `nava_migrator`, which PgBouncer refuses), `db-roles` (the superuser, over the socket), Temporal's persistence (`temporal-schema`, `temporal-server`) and Keycloak's own database.
- Clients reach Temporal only through the `temporal` gateway at `temporal:7233`, which forwards to `temporal-server`. The workflow edges are `nava-relay` (start and signal) and `nava-worker` (poll `nava-tq`). `nava-core` dials the gateway only for its readiness probe. `nava-onboard`, `nava-groupsync`, `nava-purge` and `nava-portal` have no Temporal edge.
- Among the `nava-*` services, only `nava-core` (`127.0.0.1:18080`, the tenant ingress) and `nava-onboard` (`127.0.0.1:18082`, the operators' web app and API, S65) publish a port. No `:9090` admin listener is published. The other published ports are Keycloak (`127.0.0.1:18081`) and, with the `operator` profile, OpenObserve (`127.0.0.1:5080`), Prometheus (`127.0.0.1:9091`) and Alertmanager (`127.0.0.1:9093`), all on loopback.
- Everything else is reached from the host through `docs/acceptance/guide/tools/tunnels.sh` (local forwards on 127.0.0.1) or `docker compose exec`.

## Components

| Component | Kind | Listeners (container) | Host port | DB role(s) | Introduced by |
|---|---|---|---|---|---|
| [postgres](postgres.md) | backing | `:5432`, Unix socket | none | (server) | PLAN-001 T02 (TICK-51) |
| [pgbouncer](pgbouncer.md) | backing | `:5432` | none | `pgbouncer_auth` (lookup) | PLAN-001 T02 (TICK-51) |
| [nava-db: db-roles, migrate](nava-db.md) | one-shot | none | none | superuser; `nava_migrator` | PLAN-001 T03 |
| [keycloak](keycloak.md) | backing | `:8080`, `:9000` management | `127.0.0.1:18081` | `keycloak` | PLAN-001 T02 (TICK-51) |
| temporal-schema | one-shot | none | none | `temporal` | PLAN-001 T28 |
| [temporal-server](temporal-server.md) | backing | `:7233` frontend (+ internode) | none | `temporal` | PLAN-001 T28 |
| [temporal (gateway)](temporal.md) | backing | `:7233` | none | none | PLAN-001 T02, gateway since T28 |
| [temporal-ui](temporal-ui.md) | operator profile | `:8080` | none (tunnel 18233) | none | PLAN-001 T28 |
| [otel-collector](otel-collector.md) | backing | `:4318`, `:4317`, `:13133` health | none | none | PLAN-001 T02 (TICK-51) |
| [openobserve](openobserve.md) | operator profile | `:5080` | `127.0.0.1:5080` | none | TICK-634 |
| [prometheus](prometheus.md) | operator profile | `:9091` | `127.0.0.1:9091` | none | commit `4a9f3788` (names no ticket) |
| [alertmanager](alertmanager.md) | operator profile | `:9093` | `127.0.0.1:9093` | none | S103 (TICK-1804) |
| [nava-core](nava-core.md) | platform | `:8080` public, `:9090` admin | `127.0.0.1:18080` | `nava_app`, `nava_audit_reader` | PLAN-001 T02 (TICK-51) |
| [nava-worker](nava-worker.md) | platform | `:9090` admin | none | `nava_worker` | PLAN-001 T31b (TICK-159) |
| [nava-relay](nava-relay.md) | platform | `:9090` admin | none | `nava_relay` | PLAN-001 T30b (TICK-85) |
| [nava-purge](nava-purge.md) | platform | `:9090` admin | none | `nava_purge` | PLAN-001 T13 (TICK-143) |
| [nava-portal](nava-portal.md) | platform | `:8082` behind a proxy, `:9090` admin | none (overlay: proxy on `127.0.0.1:18083`) | `nava_portal` | S70 (TICK-1536) |
| [nava-onboard](nava-onboard.md) | platform | `:8081` operator web app and API, `:9090` admin | `127.0.0.1:18082` | `nava_app`, `nava_onboard`, `nava_tenant_list` | PLAN-001 T21b (TICK-234) |
| [nava-groupsync](nava-groupsync.md) | platform | `:9090` admin | none | `nava_groupsync` | PLAN-001 T21b (TICK-234) |
| `fake-model` | stand-in for AI models, local stack only | `:8089`, no sign-in | none | none | S37 (TICK-1351, PR #1648) |
| [nava-secrets](nava-secrets.md) | operators' command, profile `secrets` | none | none | `nava_rekey` | S85 (TICK-1668) |

"Introduced by" names the work that first added the service to the compose file. The story manifest does not list these yet, so they are named in prose here, not linked.

### temporal-schema (one-shot)

Runs `setup-schema.sh` from the `nava/temporal-server` image once per `up`. It connects straight to PostgreSQL as `temporal` (not through PgBouncer) and creates or upgrades the schema in the `temporal` and `temporal_visibility` databases, then exits. It is on `temporal-backplane` only; `temporal-server` waits for it to complete.

## Served by nava-core, not a service

The browser console has no container of its own: [nava-core](nava-core.md)
serves it from its binary when `NAVA_CONSOLE_ISSUER` is set. See [The
console](console.md) and its [design system](design-system.md) (S46).

The support page for outside users is the same kind of app, served by
[nava-portal](nava-portal.md#the-page) (S70).

## Connectors

Links to outside systems are compiled into the services and switched on per
tenant: [Connectors](connectors.md) (S85).

## AI models

Models are outside systems too, chosen per tenant and job: [AI models and
settings](ai-models.md) (S37). Nothing calls one yet. On the local stack,
`fake-model` stands in for them; it is on `internal` only and not drawn above.

## Binaries that are not services

| Binary | What it is | Covered on |
|---|---|---|
| `cmd/nava-db` | the `db-roles` and `migrate` one-shots | [nava-db](nava-db.md) |
| `cmd/nava` | offline operator CLI, `nava audit verify <file>`; no database, no network | the audit-chain page in Security and the Operations section |
| `cmd/openapi-compat` | CI tooling: fails when `api/openapi.yaml` removes or narrows anything | not a runtime component |
| `cmd/demo-outbox`, `cmd/demo-interpreter` | demos run by scripts under `scripts/dev/` | excluded: not part of the running platform |

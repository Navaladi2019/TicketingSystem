# deploy/compose/

Support files for the local stack defined in `/compose.yaml`.

```
make dev-ca                         # once: dev CA and certificates in deploy/compose/certs/, and the secret store's keys
docker compose up -d --build        # or: task stack:up
docker compose -f compose.yaml -f deploy/compose/compose.internal.yaml up -d   # no-egress overlay
```

| Service | Image (pinned) | Notes |
| --- | --- | --- |
| postgres | `postgres:16.10` | Superuser password is a file, used only by `postgres` and `db-roles` |
| db-roles | built from the repo (`nava-db roles`) | One-shot, idempotent, bootstrap superuser: converges the roles, memberships, databases and PgBouncer lookup in `db/grants.yaml` |
| migrate | built from the repo (`nava-db migrate`) | One-shot, as `nava_migrator`, direct to Postgres: goose migrations, then the grant manifest |
| pgbouncer | `edoburu/pgbouncer:v1.24.1-p1` | Transaction mode, `max_prepared_statements=100`, fronts `nava`; logs in only roles with `pgbouncer_login` |
| keycloak | `nava/keycloak` (built on `quay.io/keycloak/keycloak:26.8.1`) | `start --optimized`, own database |
| temporal-schema | `nava/temporal-server:dev` | One-shot, idempotent: Temporal schema in `temporal` and `temporal_visibility` |
| temporal-server | `nava/temporal-server:dev` (T27a) | Frontend and internode mTLS, namespace `nava`, `NavaTenantId`; holds the `temporal-system` certificate; `temporal-backplane` network only |
| temporal | `nava/temporal-server:dev` | Gateway: forwards TCP 7233 only, no certificate. The only route from the platform network to the server |
| temporal-ui | `temporalio/ui:2.40.1` | Profile `operator` only, on the `operator` network with the `nava-operator` certificate; `http://127.0.0.1:18233` |
| openobserve | `public.ecr.aws/zinclabs/openobserve:v1.1.2-debug` | Profile `operator` only, `internal` + `operator` networks; data on volume `openobserve-data`; UI `http://127.0.0.1:5080`; OTLP shares that port and is unpublished |
| prometheus | `prom/prometheus:v3.7.3` | Profile `operator` only, `internal` + `operator` networks; exemplar storage on; UI `http://127.0.0.1:9091`; config `prometheus/prometheus.yml`, alert rules `prometheus/rules/`; sends firing alerts to alertmanager |
| alertmanager | `prom/alertmanager:v0.35.1` | Profile `operator` only, `internal` + `operator` networks; emails alerts to `alerts-1@nava.test` and `alerts-2@nava.test` through the mail catcher of `compose.portal.yaml` (without that overlay the emails fail); UI `http://127.0.0.1:9093` (`ALERTMANAGER_PORT`); config `alertmanager/alertmanager.yml`; what to do on an alert: `docs/operator/temporal-outage.md` |
| otel-collector | built from `contrib:0.139.0` | Internal network only; tail sampling; debug exporter and OTLP/HTTP to OpenObserve for traces and logs |
| nava-core | built from the repo | Exports OTLP traces to the Collector |
| nava-onboard | built from the repo (`cmd/nava-onboard`) | Operator onboarding API on `:8081`, `internal` network only, never published; the only holder of the onboarding secret and the `nava_onboard` URL. Reach it with `docker compose exec` (`docs/operator/onboarding.md`) |
| nava-portal | built from the repo (`cmd/nava-portal`) | Outside users' sign-in, `/portal` on `:8082`, `internal` network only, never published; the only service that logs in as `nava_portal`. Reach it through the overlay `compose.portal.yaml`: proxy on `127.0.0.1:18083`, mail catcher on `127.0.0.1:18084` (`docs/operator/support-portal.md`) |
| fake-model | built from the repo (`cmd/fake-model`) | The scripted model server behind both installation models of `ai/ai.yaml`, which `nava-core` and `nava-worker` mount (`docs/operator/ai-models.md`). No authentication, `:8089` on `internal` only, never published; not for production |
| nava-groupsync | built from the repo (`cmd/nava-groupsync`) | Syncs `/t/<tenant_id>/` users and groups into the identity tables every `NAVA_GROUPSYNC_INTERVAL` (default 5m); one cycle on demand: `docker compose run --rm --no-deps nava-groupsync --once` |
| nava-secrets | built from the repo (`cmd/nava-secrets`) | Profile `secrets`, never a running service: an operator runs it with `docker compose run` to rotate a master key (`docs/operator/secret-keys.md`). Mounts no key file by itself |

**Secret store keys (ADR-023 D3).** `make dev-secret-keys`, which `make dev-ca`
runs too, writes to `deploy/compose/secret-keys/` (git-ignored) the inbound and
the outbound key pair and the fingerprint pepper, and keeps what is there.
`nava-core` mounts the two public files and the pepper, one by one. No running
service has a private file; `TestPrivateKeyMounts` in this folder fails when one
gets a file, or a folder with files, that it may not have. Secrets are lost with
their keys: delete the folder only together with the volumes.

**Temporal mTLS (T28).** `make dev-ca` writes, to `deploy/compose/certs/`
(git-ignored): the installation CA (`ca.pem`, path length 0, signs the frontend
certificate and the client certificates), a separate internode CA and
certificate, and `nava-relay`, `nava-core`, `nava-worker`, `nava-operator`,
`nava-offboard` and `temporal-system`. Each is mounted only into its own service.
`nava-offboard` (ADR-022 D10) has no service: it is for the one-shot
`nava-offboard` command, which takes it as `NAVA_TEMPORAL_TLS_CERT_FILE` and
`NAVA_TEMPORAL_TLS_KEY_FILE` with the same address, CA and server name as
`nava-relay`. Certificates made before it existed lack it: reissue them. Internode and
membership ports (7234, 7235, 7239, 6933-6939) are on `temporal-backplane`, which
no platform process joins; the gateway forwards 7233 only. `FORCE=1 make dev-ca`
reissues. Cron on a started workflow cannot be seen by the Authorizer (T27b).

**Keycloak and a PostgreSQL restart (TICK-328, R4).** Keycloak once kept its dead
database connections after PostgreSQL restarted and refused every token
(`400 unauthorized_client`) while `/health/ready` stayed 200. The pool is set in
two places: `KC_DB_POOL_INITIAL_SIZE=2`, `KC_DB_POOL_MIN_SIZE=2` and
`KC_DB_POOL_MAX_SIZE=20` in `compose.yaml`, and `keycloak/quarkus.properties`
(copied into the image, so `kc.sh build` sees it): validation query `SELECT 1`
on every borrow (`foreground-validation-interval=0S`) and in the background every
10 s, idle removal every 30 s, `max-lifetime=5M`, and the datasource health
check in `/health/ready`. nava-core's `/healthz` keycloak check (`NAVA_KEYCLOAK_TOKEN_URL`)
also asks the token endpoint, so it is `fail` while Keycloak cannot read its
database. `stack-test.sh keycloak_restart` restarts PostgreSQL and requires token
issuance back within 90 s and `/healthz` never `ok` while issuance fails.

Host ports (bound to 127.0.0.1): nava-core `18080`, Keycloak `18081` (`NAVA_CORE_PORT`, `KEYCLOAK_PORT`). A second stack on the same host: `make ci-isolated ID=...` (`docs/quality/ci-pipeline.md`, "Parallel runs").

**Traces, logs and metrics in a browser (local dev only).** `task stack:up` starts the
`operator` profile, which includes OpenObserve, Prometheus and Alertmanager:

```
OTEL_TAIL_SAMPLE_PERCENT=100 task stack:up   # keep every trace, not 10%
```

- OpenObserve: `http://127.0.0.1:5080`, log in with `OPENOBSERVE_USER` /
  `OPENOBSERVE_PASSWORD` (dev defaults in `.env.example`). Traces: Traces view,
  service `nava-core`, after a request to `http://127.0.0.1:18080`. Errors and
  requests slower than 500 ms are always kept.
- Prometheus: `http://127.0.0.1:9091`, Status > Targets; each nava service's
  admin `/metrics` is scraped over `internal` (the admin ports stay unpublished).
- If OpenObserve is stopped or absent (any stack without the `operator` profile),
  the Collector logs a failed export for each trace and log batch, drops it after
  5 s of retries and stays healthy. The CI stack does run the `operator` profile.

**View and filter logs.** Logs view in OpenObserve, stream `default`, pick the
time range at the top right. In the SQL query box:

```
severity = 'ERROR'                   -- by level
trace_id = '<32-hex trace id>'       -- only one request's lines
request_id = '<request id>'          -- by request id
```

Free text: type a word in the search box, or `match_all('timeout')`. To open the
matching trace, expand the log line and click **View Trace**. In the Traces view
the request id field is `nava_request_id`; use the exact field names shown in
the detail view.

**Adding a role or database.** List it in `db/grants.yaml` (see `db/README.md`);
db-roles creates it on the next `up`. A LOGIN role also needs a
`DBROLES_PASSWORD_<ROLE>` variable on the db-roles service.

**S7 demo: `make demo-outbox`** (`task demo:outbox`). With the stack up
(`make stack-up`), it creates a record of the seeded tenant `tenant-a`
(`00000000-0000-4000-8000-0000000000a1`) and updates it twice through the
record write pipeline, each write enqueuing one row (a start, then two
signals), in `InTenantTx`, as `nava_app`, so `outbox_payload_check` and
row-level security apply as in the product (`cmd/demo-outbox`, run from a
throwaway container on the `internal` network by `scripts/dev/demo-outbox.sh`;
the database port is never published). The script first seeds, as the
superuser and idempotently, tenant-a's `tenants` row and the `demo_note`
entity type the record is written under (`go run ./cmd/demo-outbox seed-sql`);
no Keycloak. It needs only what `.env.example` and `make dev-ca` provide. The relay starts one workflow `t:<tenant-a id>:nava.interpreter:<start row id>`
and signals it twice with `demo.note`, in commit order. The command prints the
workflow id. To see it: `make operator-tunnel`, open `http://127.0.0.1:18233`,
namespace `nava`, and open that workflow; its history holds the two signals. No
worker runs this workflow type in the stack, so it stays Running.
`DEDUPE_KEY=<key>` names the rows (default `demo-outbox`) and picks the record: run
it twice with the same key and the second run writes nothing and prints the same
ids, still one workflow; a new key makes a new workflow. `make stack-test-demo_outbox`
runs exactly that and checks the history (CI: the `stack` job).

**Git Bash on Windows.** MSYS rewrites a leading-slash container path in a
`docker` argument (`--entrypoint /demo-outbox` becomes `C:/Program Files/Git/demo-outbox`).
`make demo-outbox`, `make operator-tunnel`, `make temporal-server-run` and
`deploy/compose/test/stack-test.sh` set
`MSYS_NO_PATHCONV=1` themselves, so no `export` is needed. A `docker run`, `create`
or `exec` you add with a container path must do the same.

**Tests.** One script per case in `deploy/compose/test/cases/<name>.sh`; `sh deploy/compose/test/stack-test.sh <name>` runs one, with no name all of them. A new case is a new file with a `# stack-case: job=... order=... mode=...` header (`run-cases.sh registry` prints the registry); CI picks it up without a `ci.yml` edit
(`task stack:test`). Start the stack with `OTEL_TAIL_SAMPLE_PERCENT=100` for the
`trace` test: an ordinary 404 is otherwise sampled out. CI runs them in
the `stack` job in `.github/workflows/ci.yml`.

The SDK test (every identity dials, a worker runs a workflow) needs the stack
with the test overlay, which publishes the gateway on `127.0.0.1:17233`:
`docker compose -f compose.yaml -f deploy/compose/compose.test.yaml up -d`, then
`go test -tags temporalstack -count=1 ./internal/temporalstack`.

**Keycloak realm (T14).** `keycloak/import/` holds the realm `nava` (Organizations,
ADR-001 A.1 mappers and broker flow, operator role, seeded tenants `tenant-a` and
`tenant-b`, group subtree `/t/<tenant_id>/ou/...`). Keycloak imports it on first
start (`--import-realm`; existing realms are never overwritten, so a change needs a
fresh `keycloak` database). The two test-only IdP realms the tenant IdPs broker to,
`idp-tenant-a` and `idp-tenant-b`, are in `keycloak/test-realms/` and are not
imported at first boot (it keeps `docker compose up` fast, TICK-166): the identity
test creates them through the admin API when it starts, deleting and creating
them fresh each run. On a plain `docker compose up`, `make stack-idp-realms`
(set `KEYCLOAK_PORT` if it is not 18081) creates them with the same code, for a
manual step that needs the tenant IdPs. The IdP URLs assume the published port
18081 (`KEYCLOAK_PORT` default). All secrets are dev-only. Test:
`make stack-test-identity` (`go test -tags identitystack ./internal/identitystack`).
`TestRealmFile` in the same package checks the file without a container.

Realm decisions to know when you build on it:

- **Client scopes.** The realm file replaces Keycloak's built-in client scopes with
  `basic`, `roles`, `profile`, `email`, `organization`, `nava-idp` and
  `nava-operator-audience` (Keycloak adds back only `offline_access`). Dropped
  built-ins: `acr`, `web-origins`, `service_account`, `address`, `phone`,
  `microprofile-jwt`, `role_list`, `saml_organization`. `defaultDefaultClientScopes`
  is `basic`, `roles`, `profile`, `email`, so a client created later through the
  admin API (T15 onboarding) still gets `sub`.
- **Organization ids are fixed.** `tenant-a` and `tenant-b` carry the same UUID as
  their group tree, `00000000-0000-4000-8000-0000000000a1` and `...b1`; the import
  honours the `id` (checked on 26.8.1). T15 seeds can use that id for
  `tenant_identity_binding(issuer, org_id)` without a lookup.
- **Operator audience.** `nava-operator-cli` lives in the realm `nava-operators`
  (ADR-016 D12), not in `nava`, and uses the direct-grant flow
  `nava-operator-direct-grant`: password, the `nava-operator` role, then a
  one-time code. Development allows a code to be reused, production does not.
  See `docs/operator/operators-realm.md`.
  The audience mapper alone adds `nava-operator-api` to any token, so the operator
  resolver (T15) must also require the realm role, not only the audience.
- **Platform service account** holds `manage-realm`, so its secret is the key to
  every tenant: outside compose supply it from the environment or a secret store,
  never the `dev-only-platform-secret` literal.
- **Onboarding service account** (`nava-onboarding`) holds `manage-realm`,
  `manage-identity-providers`, `create-client`, `view-clients` and, since TICK-822,
  `manage-users`. It came in to bind an integration service account to its tenant,
  which nobody does any more (ADR-007-A3); it stays because removing a cancelled
  tenant's users needs it (ADR-018 D7). Never `manage-clients`. Its secret is read only by `nava-onboard`;
  outside compose supply it from a secret store. A production realm must grant
  exactly these five roles (floor test `TestOnboardingAccountFloor`).
- **Group sync service account** (`nava-groupsync`) holds the four runtime roles
  plus `view-organizations` (TICK-252), which reads every organization realm-wide
  and is used only by `PlaceInvitee`. Outside compose supply
  `NAVA_GROUPSYNC_CLIENT_SECRET` from the environment or a secret store, never the
  `dev-only-groupsync-secret` literal.

Later tasks mount here: T08 `db/pg_hba.conf`.

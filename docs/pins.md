# Pinned versions

Every container image, Go module and CI tool the platform depends on, with the
exact version, why it is pinned there, and the ruling or task that set it.
`make check-pins` (`tools/ci/checkpins`) enforces this file:

- every direct `require` in every `go.mod` has a row in **Go modules**, and the
  row's version names the version in that `go.mod` (or is a `≥` floor it meets);
- no `*.go` or `*.sh` file (outside `docs/` and the checker's own
  `tools/ci/checkpins/`) spells an image
  from **Images** with a tag, such as `postgres:16.10`: code and scripts read
  the tag from this file (`scripts/ci/test-integration.sh` exports it as
  `NAVA_TEST_PG_IMAGE`);
- every `image:` in the compose files and every `FROM` in a Dockerfile has a
  row in **Images** whose version names that exact tag;
- nothing listed under **Forbidden** appears in any `go.mod` or `go.sum`,
  indirect dependencies included.

The first column holds the module path or image name in backticks. When
modules or images differ, the version column scopes each version to a
directory with `@dir`: `v1.84.0 @., v1.79.3 @temporal-server`. A scoped
version matches only the `go.mod` in exactly that directory (`.` is the
repository root), or only Dockerfiles under that directory. Text in
parentheses is a note and never matches.
Image tags in code and tests come from this file, never from memory (TICK-94
item 16, condition 3).

## Toolchain and CI tools

| Component | Version | Why | Source |
| --- | --- | --- | --- |
| Go (platform module) | `go 1.27.0`, toolchain go1.27.5 | Floor Go ≥ 1.27 for platform code. go1.27.5 is the toolchain the images build with (`golang:1.27.5-alpine`). Raised from go1.26.9 for GO-2026-6809 (crypto/x509, fixed in go1.26.10), then to go1.26.11 for GO-2026-6859 (net/http), then to go1.27.4 (TICK-961), then to go1.27.5 for the standard-library advisories among GO-2026-7037, 7038, 7039, 7049, 7051 and 7052 (TICK-1518). | D-P3, TICK-124, TICK-699, TICK-962, TICK-1518 |
| Go (`temporal-server`) | `go 1.27.0`, toolchain go1.27.5 | Pinned separately with the custom server build (R7); the module is not platform code. Raised from go1.25.8, whose standard library had reachable govulncheck advisories (net/http, crypto/tls, crypto/x509, html/template, net/url, encoding/xml, encoding/asn1, net, net/textproto, mime/multipart). Same floor and toolchain as the platform module (go1.26.10 for GO-2026-6809, go1.26.11 for GO-2026-6859, then go1.27.4 for TICK-961, then go1.27.5 for TICK-1518; image `golang:1.27.5-bookworm`). Each module's `toolchain` must equal every `FROM golang:` of that module, and no `go.work` is tracked: `make check-pins`, `TestScannedToolchainIsTheShippedToolchain` (ADR-001-E4 rule 8, V-5). | D-P3, T27a, TICK-111, TICK-124, TICK-699, TICK-962, TICK-1151 |
| `golangci-lint` | v2.14.0 | Lint stage. Uses its bundled depguard (`OpenPeeDeeP/depguard/v2 v2.2.1`), so depguard has no row. Module plugins (`golangci-lint custom`) are forbidden (review rule, TICK-94 item 15). | TICK-93 audit, T05 |
| `actions/checkout`, `actions/setup-go`, `actions/cache`, `docker/setup-buildx-action`, `crazy-max/ghaction-github-runtime`, `actions/upload-artifact`, `actions/download-artifact`, `actions/setup-node` | v4.4.0, v6.5.0, v4.3.0, v3.12.0, v3.1.0, v4.6.2, v4.3.0, v4.4.0, each pinned by full commit SHA with the tag in a trailing comment (`uses: actions/setup-go@924ae3a1… # v6.5.0`) | GitHub Actions only check out, install Go, restore caches (Go build cache per job, CI tools by version), give `make image-ci` a buildx builder with the Actions cache (`type=gha`) and pass reports and coverage profiles between jobs; every gate runs through `make`, except the two scan jobs of `govulncheck.yml`, which call govulncheck directly with their Go settings in the step `env:` (ADR-001-A7). On the self-hosted runner `actions/cache`, `docker/setup-buildx-action` and `crazy-max/ghaction-github-runtime` are skipped: the host's disk keeps the Go caches and the persistent `nava-ci` builder keeps the image layers (`make ci-builder`, TICK-641). `setup-go` v6 installs the `toolchain` version of `go.mod` (v5 installed the `go` line); older versions broke the Go cache restore (TICK-1142), and `make check-ci-steps` refuses them in a job that restores `~/go/pkg/mod` (for a SHA pin it reads the version from the comment). A tag can be moved by the action's owner; a SHA cannot, so `make check-ci-steps` (its `-pins` run, `tools/ci/cisteps/pins.go`) fails any `uses:` of a workflow or copy that is not a full SHA with a `# vX.Y.Z` comment. Bump: resolve the new tag to its commit (`gh api repos/<owner>/<repo>/commits/<tag> --jq .sha`), replace SHA and comment together. | T05, T28, TICK-518, TICK-641, TICK-1142, TICK-1194 |
| `govulncheck` (`golang.org/x/vuln`) | v1.9.0 | `make vulncheck` and `make vulncheck-temporal-server` run locally the command the scan jobs of the `govulncheck` workflow run directly (ADR-001-A7), `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...`: no reachable vulnerability in either module. Local targets need the installed Go to be at least the module's `go` line (go1.27); `go run` otherwise picks govulncheck's own toolchain and fails to load our packages. | TICK-94 item 16, T05 |
| `mermaid` (`docs/handbook/assets/mermaid.min.js`) | 12.3.0, sha256 `336df803d87a38b70a01e736e666c8f7601d2ce42f5e47c8fafe5d721074b9a3` | Diagram renderer of the product handbook, committed (not fetched) so the pages open from `file://` offline. Taken from `https://cdn.jsdelivr.net/npm/mermaid@12.3.0/dist/mermaid.min.js`. `task handbook:check` fails when the file's sha256 differs from this row; a bump changes the file and this row together. The viewer initialises it with `securityLevel: 'strict'`. The file contains `http(s)` strings (XML namespaces, upstream doc links) that are never fetched; the offline test skips it. | TICK-718, TICK-719 |

## Frontend (npm workspaces)

Exact versions, locked in the root `package-lock.json`. `scripts/ci/check-ui-pins.mjs` (CI-C15, run by `make lint`) enforces the rows marked CI-C15.

| Component | Version | Why | Source |
| --- | --- | --- | --- |
| `@ui-sdk/react`, `@ui-sdk/core` | 0.1.0-beta.24 | Component primitives; always the same beta, exact. `@ui-sdk/web` is not used (CI-C15). | ADR-013 D1 |
| `shadcn` CLI | 4.24.1 | Run with `npx` only, never a dependency. After each `add`, reset `@ui-sdk/*` to the row above. | ADR-013 D1, PLAN-014 D-14-1 |
| `tailwindcss`, `@tailwindcss/vite`, `tw-animate-css` | 4.3.5, 4.3.5, 1.4.0 | Build-time CSS only (CI-C15). | ADR-013 D1 |
| `cn`, `class-variance-authority`, `lucide-react` | 0.5.2, 0.7.1, 1.89.0 | Imported by the vendored components (CI-C15). | ADR-013 D1 |
| `react`, `react-dom` | 19.3.1 | UI framework. | ADR-013 D1 |
| `vite`, `@vitejs/plugin-react`, `typescript` | 8.4.2, 6.3.1, 5.9.3 | Build and type-check. | ADR-013 D1 |
| `@tanstack/react-router`, `@tanstack/react-query`, `@tanstack/react-table` | 1.171.0, 5.108.7, 8.21.3 | Routing, data, tables. Table stays on v8, the API the data-table recipe uses. | ADR-013 D1 |
| `@playwright/test`, `@axe-core/playwright` | 1.65.2, 4.14.1 | Browser tests and accessibility checks. | ADR-013 D7 |
| `vitest` | ≥ 4 | Unit and component tests; added with the first one (P14-05). | ADR-013 D7 |
| `eslint`, `typescript-eslint`, `stylelint` | 9.39.5, 8.75.0, 16.26.1 | CI-C2 and the colour-literal ban. ESLint 10 and stylelint 18 need a newer Node than 22.12.0. | ADR-013 D1 |

## Images

| Component | Version | Why | Source |
| --- | --- | --- | --- |
| `postgres` | 16.10 | An exact `postgres:16.x` patch tag, floor 15. Role semantics and `pg_auth_members` columns differ between 15 and 16, which CI-3 depends on. Also the integration-test database (`make test-integration`, `internal/platform/health` integration test). | D-P3, ADR-001 §3 |
| `edoburu/pgbouncer` | v1.24.1-p1 | PgBouncer ≥ 1.21 (transaction mode with `max_prepared_statements`). Also the two poolers of the PgBouncer load test (`internal/db/pooltest`): `scripts/ci/test-integration.sh` reads this row. A bump must keep that test green. Known-broken with pgx named statements (TICK-550): when a Parse fails inside a transaction, PgBouncer keeps the client's statement name, and the next Parse of the same SQL gets the client closed with `08P01 prepared statement name is already in use`. Reproduced on 1.24.1, 1.25.2 and 1.26.1 (the latest tag, 2026-11-05), so not fixed upstream. Worked around by `db.ParseFailureCloser` (installed by `db.NewPool`). `TestParseErrorInTxWithoutCloser` (`internal/db/pooltest`) fails once a bump fixes it; then record "verified fixed at X" here and remove the workaround. | D-P3, T02, T06, TICK-550 |
| `quay.io/keycloak/keycloak` | 26.8.1 (negative fixture: 26.1.2) | Floor 26.1.3; known-broken 26.0.0–26.1.2 (the `kc.org` picker tamper). The negative fixture is the last broken version, run only by `make identity-attacks-fixture` (T19), where the tamper must succeed so CI-5.06 is shown to detect it. Supersedes Epic 01's "26.0" row. The client registration provider `default` is deprecated (`KC-SERVICES0112`, logged on every registration, seen 2026-12-28). ADR-007 D13 and ADR-007-A4 A4-7 rely on it: `nava-onboard` creates clients without the right to edit them. Don't upgrade past its removal before deciding how it does that instead (AR-TICK-1874-04). | D-P3, D26, TICK-1906 |
| `temporalio/auto-setup` | 1.29.7 | Temporal server 1.29.7 with PostgreSQL persistence and SQL visibility, no Elasticsearch, the same version as the custom build (ADR-001 A1 Decision 1; the last `auto-setup` tag). T28 replaced it in compose with the T27a build (`nava/temporal-server`); no compose file uses it now. `make agent-temporal-test` needs a server of this version (TICK-1354). | D-P3, T02, T28, ADR-001 A1, TICK-121 |
| `temporalio/ui` | 2.40.1 | Temporal Web UI for the `operator` profile only. It publishes no port; operators reach it through `make operator-tunnel`. Wields the `nava-operator` certificate (TODO-006). | T28 |
| `otel/opentelemetry-collector-contrib` | 0.139.0 | The Collector (tail sampling, redaction layer two). | T01, T02 |
| `public.ecr.aws/zinclabs/openobserve` | v1.1.2-debug | Traces and searchable logs UI for the local stack, `operator` profile only (UI on `127.0.0.1:5080`; OTLP/HTTP shares that port and is not published). The `-debug` variant is used because the plain image has no shell or curl for a health check. **Local dev only, not a production backend choice.** `compose.yaml` also pins the index digest; a full CI run pulls that digest from ECR Public or, when that fails, from `docker.io/openobserve/openobserve`, which publishes the same index (`scripts/ci/pull-openobserve.sh`). Bump the tag and the digest together. | TICK-634, TICK-1128 |
| `prom/prometheus` | v3.7.3 | Metrics UI for the local stack, `operator` profile only (`127.0.0.1:9091`); scrapes the nava admin `/metrics`. Not a production backend choice. | TICK-330 |
| `prom/alertmanager` | v0.35.1 | Emails Prometheus's alerts to two addresses (ADR-027 D7), `operator` profile only (`127.0.0.1:9093`); locally through the mail catcher of `compose.portal.yaml`. The newest release on 2026-12-27. Its `amtool` checks the configuration in `lineage.TestAlertmanagerConfig`. | TICK-1804 |
| `moby/buildkit` | v0.35.2 | The BuildKit of CI's buildx builder (`make buildkit-pull`, `make ci-builder`), the version the floating `buildx-stable-1` tag named on 2026-12-17. Bump it with its row in Image sources. | TICK-1472 |
| `golang` | 1.27.5-alpine @deploy/compose, 1.27.5-bookworm @temporal-server | Build stages: 1.27.5 for nava-core, nava-db and the custom Temporal server (raised from 1.25.8-bookworm in TICK-111, then from 1.26.9 for GO-2026-6809 in TICK-124, then from 1.26.10 for GO-2026-6859 in TICK-699, then to 1.27.4 in TICK-962, then to 1.27.5 in TICK-1518). Matches each module's toolchain. | D-P3, T27a, TICK-111, TICK-124, TICK-699, TICK-962 |
| `node` | 22.12.0-alpine | Build stage of the widget bundle that nava-core embeds (`deploy/compose/nava-core/Dockerfile`, TICK-837): it builds `sdk/ts` and `widget/` and ships nothing. Same Node as `widget/.nvmrc` and `sdk/ts/.nvmrc` (22.12.0); a bump changes the three together. ADR-001-E4 rule 8 allows it as a pinned non-Go builder stage only while the stage runs no Go (`builderImages` in `tools/ci/checkpins/samego.go`): Go is still built only in the pinned `golang:` stage. | TICK-837 |
| `alpine` | 3.22.1 | Runtime base of nava-core, nava-worker, nava-relay, nava-db and the Collector wrapper. | T02 |
| `debian` | bookworm-20261005-slim (digest `sha256:7c7b2c966bc9ee8cedfeef67e0e279108992c77681fa595db4a9d65c06ccc587`) | Runtime base of the custom Temporal server. A dated Debian tag, digest-pinned in `temporal-server/Dockerfile`; replaces the floating `bookworm-slim`. Bump tag and digest together. | T27a, TICK-111 |
| `nava/fake-model`, `nava/nava-core`, `nava/nava-db`, `nava/nava-groupsync`, `nava/nava-onboard`, `nava/nava-relay`, `nava/nava-worker`, `nava/nava-worker-interptest`, `nava/nava-worker-agentkit`, `nava/nava-purge`, `nava/nava-secrets`, `nava/nava-portal`, `nava/nava-portal-dev`, `nava/otel-collector`, `nava/temporal-server`, `nava/keycloak` | dev | Built locally from this repo by `docker compose build`; never pulled. `nava/temporal-server` is the T27a custom server (`temporal-server/Dockerfile`), used by the `temporal-schema`, `temporal-server` and `temporal` services. `nava/nava-worker-interptest` is the `nava-worker` Dockerfile built with `NAVA_BUILD_TAGS=interptest` (the S11a fakes), for the interpreter stack cases only (`compose.test.yaml`, TICK-367). `nava/keycloak` is `quay.io/keycloak/keycloak` (row above) with `kc.sh build` run at image time, so compose starts it with `start --optimized` (`deploy/compose/keycloak/Dockerfile`). The compose files spell the tag `${NAVA_IMAGE_TAG:-dev}`; `make check-pins` resolves it (the value in `.env.example`, else the default) and fails when the result is not this row's version, or when a `nava/*` image has no name here. `nava/temporal-server` compiles in the D9 workload allow-list (`temporal-server/authz/policy.go`), so a change to it is a policy PR with Security review plus a rebuild of this image (`docker compose build temporal-server`; ADR-001-A1 RS5). Last change: worker child starts with a `CronSchedule` or a workflow `RetryPolicy` denied (E1, TICK-576), after relay starts with either (D9a, TICK-573). | T02, T28, TICK-143, TICK-156, TICK-193, TICK-367, TICK-438, TICK-573, TICK-576, TICK-1668 |

## Image sources

Where CI gets each Docker Hub image, so that a Docker Hub refusal need not stop a
run (TICK-1472). The digest is the index digest Docker Hub served for the tag on
2026-12-17; every source serves those same bytes.

- Images a script or compose starts: `scripts/ci/pull-images.sh` pulls
  `<source>@<digest>` from the first source that answers and tags it with the
  name in the first column. Docker Hub is the last source.
- Alertmanager has Quay as its only source. Docker Hub has the same image for
  each platform, but signs its builds separately, so its index digest differs
  (`sha256:4e3d029e...`) and one row can't cover both.
- Images a Dockerfile builds `FROM`: the `FROM` line names the first source, the
  tag and the digest, and `make check-pins` holds the three to this table. When
  that source refuses, `make image-ci` builds the same digest from the next one
  (TICK-1854).
- An image from `public.ecr.aws` needs a second source; `make check-pins` fails
  without one. The one digest of a row holds for all its sources. Before a bump,
  check that Docker Hub serves it:
  `docker buildx imagetools inspect docker.io/library/<image>@<digest>`.
- PgBouncer and the Temporal UI are published on Docker Hub only, so a refusal
  there can still stop a run. Accepted on TICK-1472: we keep no copies of
  third-party images.

To bump an image, change its **Images** row and its row here together.

| Image | Digest | Sources, in order |
| --- | --- | --- |
| `postgres:16.10` | `sha256:21f6013073bc6b92830a2129570e2f5ec42a6c734b5a985a41e83aa58f54c3c1` | `public.ecr.aws/docker/library/postgres`, `docker.io/library/postgres` |
| `edoburu/pgbouncer:v1.24.1-p1` | `sha256:3db3d7223e93af52b4116f642951a1a5fa44702a88c2a59cf7562cac19320c9e` | `docker.io/edoburu/pgbouncer` |
| `temporalio/ui:2.40.1` | `sha256:afc274fbc21e217ff4585394b604aa2f97fac71059bf301d9e70269bd164bd3a` | `docker.io/temporalio/ui` |
| `prom/prometheus:v3.7.3` | `sha256:49214755b6153f90a597adcbff0252cc61069f8ab69ce8411285cd4a560e8038` | `quay.io/prometheus/prometheus`, `docker.io/prom/prometheus` |
| `prom/alertmanager:v0.35.1` | `sha256:03d4e362b9948eee910802ddac55f9175b320862a2de1fdef5206c3213875a09` | `quay.io/prometheus/alertmanager` |
| `moby/buildkit:v0.35.2` | `sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c` | `public.ecr.aws/vend/moby/buildkit`, `docker.io/moby/buildkit` |
| `otel/opentelemetry-collector-contrib:0.139.0` | `sha256:faf125d656fa47cea568b2f3b4494efd2525083bc75c1e96038bc23f05cd68fd` | `ghcr.io/open-telemetry/opentelemetry-collector-releases/opentelemetry-collector-contrib` |
| `alpine:3.22.1` | `sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1` | `public.ecr.aws/docker/library/alpine`, `docker.io/library/alpine` |
| `golang:1.27.5-alpine` | `sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d` | `public.ecr.aws/docker/library/golang`, `docker.io/library/golang` |
| `golang:1.27.5-bookworm` | `sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f` | `public.ecr.aws/docker/library/golang`, `docker.io/library/golang` |
| `node:22.12.0-alpine` | `sha256:51eff88af6dff26f59316b6e356188ffa2c422bd3c3b76f2556a2e7e89d080bd` | `public.ecr.aws/docker/library/node`, `docker.io/library/node` |
| `debian:bookworm-20261005-slim` | `sha256:7c7b2c966bc9ee8cedfeef67e0e279108992c77681fa595db4a9d65c06ccc587` | `public.ecr.aws/docker/library/debian`, `docker.io/library/debian` |

## Go modules

| Component | Version | Why | Source |
| --- | --- | --- | --- |
| `go.temporal.io/sdk` | v1.49.0 | Temporal client and workers. `go.temporal.io/sdk` v1.49.0: the quiet end of a stopped agent (ADR-024-E1 E1-6) relies on `internal/internal_task_handlers.go:1286` skipping the replay match once the workflow is completed. Before any bump, run test 3 of ADR-024-E1 (TICK-1353/1354). The replay gate leaves out `nava.agent` histories with `agent_run.status = 'cancelled'`. Also run `TestHistoryMismatchKeepsItsCause` (`internal/ai/claimcheck`): the guard knows the SDK's mismatch panic by the name of a private type (`sdkIllegalState`, TICK-1354). | D-P3 |
| `go.temporal.io/server` | v1.29.7 @temporal-server | Custom server module (`temporal-server` only), matches the server image. Moved from v1.28.4 so that `make vulncheck-temporal-server` reports zero findings (GO-2026-5766 is flagged on the 1.28.4 module version); not v1.29.5, which reopens GO-2026-5578. Main schema 1.18, visibility 1.9. | D-P3, R7, ADR-001 A1, TICK-121 |
| `go.temporal.io/googleadk` | v1.0.0 | Temporal's add-on that runs an ADK agent as a workflow (`internal/ai/agent/adkhost` only). Its version is in the agent's task queue and in `agent_run.loop_pin`, so an upgrade is a new queue, and the old one drains first ([agent-versions.md](operator/agent-versions.md)). Released against `adk/v2` v2.6.0 and SDK v1.48.0. We run it with v2.8.0 and v1.49.0, a combination that only our `TestA3CI3`, `TestA3CI4` and their replays check. The add-on's own test suite doesn't. **At each upgrade run again:** ADR-012-A3 CI-3 (`TestA3CI3`) and test 3 of ADR-024-E1, and `make agent-temporal-test`. | ADR-012-E4, ADR-012-A3, TICK-1354 |
| `google.golang.org/adk/v2` | v2.8.0 | Google's agent loop, used through `go.temporal.io/googleadk`. v2.8.0 is the ceiling: go no higher without a new check of the add-on (ADR-012-E4). Its version is in the queue's name, as above. **At each upgrade run again:** `TestA3CI3` and `TestA3CI4`, and `make agent-temporal-test`. | ADR-012-E4, ADR-012-A3, TICK-1354 |
| `google.golang.org/genai` | v1.77.0 | ADK's types for messages and tool calls. We make no client of it, and no request goes through it: the model is asked through `internal/ai/model`. | TICK-1354 |
| `go.temporal.io/api` | v1.63.5 @., v1.53.0 @temporal-server | Temporal API types. Platform: required by SDK v1.49.0. `temporal-server`: what server v1.29.7 requires (`go mod tidy` resolves v1.53.0, no higher). The two modules are built separately, so the versions may differ. | D-P3, R7, ADR-001 A1, TICK-121 |
| `google.golang.org/grpc` | v1.85.0 @., v1.83.2 @temporal-server | gRPC for the Temporal SDK client. Platform: not chosen directly; `google.golang.org/adk/v2` v2.8.0 brings v1.85.0 in, so MVS raises it (goose v3.29.0 needs v1.84.0). `temporal-server`: raised from v1.79.3 (what server v1.28.4 builds with), which had reachable govulncheck advisories, then from v1.83.1 to v1.83.2 for GO-2026-6443 (imported, not called; hygiene). Server v1.29.7 and API v1.53.0 unchanged by the bump. | T04 (v1.83.2), raised by goose in T03; T27a, TICK-111, TICK-128 |
| `google.golang.org/protobuf` | v1.36.12 @., v1.36.11 @temporal-server | Protobuf runtime for the custom server. Direct in the platform module since Go 1.27's `go mod tidy` (imported by tests); version unchanged. | T27a, TICK-962 |
| `github.com/prometheus/client_golang` | v1.25.0 | Prometheus `/metrics` per the observability standard. | T01, TICK-89 |
| `github.com/prometheus/client_model` | v0.6.3 | Metric DTOs read by tests. Direct since Go 1.27's `go mod tidy`; version unchanged (it was already required indirectly). | TICK-962 |
| `go.opentelemetry.io/otel` | v1.47.0 | OpenTelemetry API. | T01, TICK-89 (human decision 2026-10-16) |
| `go.opentelemetry.io/otel/metric` | v1.47.0 | OpenTelemetry metric API. | T01, TICK-89 |
| `go.opentelemetry.io/otel/trace` | v1.47.0 | OpenTelemetry trace API. | T01, TICK-89 |
| `go.opentelemetry.io/otel/sdk` | v1.47.0 | Trace SDK. | T01, TICK-89 |
| `go.opentelemetry.io/otel/sdk/metric` | v1.47.0 | Metric SDK. | T01, TICK-89 |
| `go.opentelemetry.io/otel/exporters/prometheus` | v0.69.0 | Bridges OTel metrics to `/metrics`. | T01, TICK-89 |
| `go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp` | v1.47.0 | OTLP trace exporter to the Collector. | T01, TICK-89 |
| `go.opentelemetry.io/contrib/bridges/otelslog` | v0.21.0 | slog bridge: exports log records over OTLP with the request's trace id (OTLP log export, deferred in the 2026-10-16 decision until the Collector existed). | TICK-101 |
| `go.opentelemetry.io/otel/sdk/log` | v1.47.0 | Log SDK behind the bridge. | TICK-101 |
| `go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp` | v0.23.0 | OTLP log exporter to the Collector. | TICK-101 |
| `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` | v0.72.0 | HTTP server and outbound-client spans. | T01, TICK-89 |
| `go.opentelemetry.io/contrib/instrumentation/runtime` | v0.72.0 | Go runtime metrics. | T01, TICK-89 |
| `github.com/go-logr/logr` | v1.4.4 | Routes the OTel SDK's internal logger into slog (`internal/platform/telemetry`). | T01 |
| `github.com/felixge/httpsnoop` | v1.1.0 | Captures the status and size of a response without hiding its optional interfaces (`internal/platform/httpobs`). Already in the graph through otelhttp. | T01 |
| `github.com/pressly/goose/v3` | v3.29.0 | Migration runner. Session advisory lock (`lock.NewPostgresSessionLocker`) set explicitly. `golang-migrate` (dirty flag) and `jackc/tern` (`text/template` over SQL) are forbidden; no hand-rolled runner. Its go.mod raises, by MVS: `google.golang.org/grpc` v1.83.2 to v1.84.0 (own row), `golang.org/x/net` v0.59.0 to v0.61.0, `golang.org/x/sys` v0.48.0 to v0.49.0, `golang.org/x/sync` v0.23.0 to v0.24.0, `golang.org/x/text` v0.42.0 to v0.43.0, `golang.org/x/tools` v0.49.0 to v0.51.0, `github.com/jackc/puddle/v2` v2.2.2 to v2.2.3 and `google.golang.org/genproto/googleapis/{api,rpc}` to `v0.0.0-20261005182115-fad411399dd8` (rows below). | TICK-94 item 8, T03 |
| `go.yaml.in/yaml/v3` | v3.0.5 | The one strict YAML loader (`internal/platform/strictyaml`, `KnownFields`) for `db/grants.yaml` and `api/errors.yaml`. Not the archived `gopkg.in/yaml.v3`. | TICK-94 item 9, T03 |
| `github.com/jackc/pgx/v5` | v5.11.0 | PostgreSQL driver for the jobs and the core. The version goose v3.29.0 is built against. Not at fault in TICK-550: after a failed Parse it neither caches the statement nor sends a Close (correct against PostgreSQL), and v5.12.0 does not change that. The PgBouncer side is in the `edoburu/pgbouncer` row. | T03, T04, TICK-550 |
| `github.com/getkin/kin-openapi` | v0.151.0 | OpenAPI 3.1 validation. Register formats via options; never echo `Reason`. | TICK-94 item 13, T20 |
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | JSON Schema 2020-12 validation (D-3-18). Promoted from indirect (kin-openapi) to direct, not a new dependency. Draft 2020-12 only; every caller installs a loader that refuses all URLs (`UseLoader`), since v6 installs a `FileLoader` by default, and compiles with a new `Compiler` per call. First direct importer: `internal/workflow/def` (P3-20). | PLAN-003 D-3-18, TICK-347 |
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | JSON Schema 2020-12 for entity definitions (`internal/metadata`). Already in the graph through kin-openapi; promoted to a direct require, not a new dependency. Used only with a fresh compiler per `Compile`, `UseLoader` set to a deny-all loader (the default is `FileLoader{}`) and `AssertFormat` on. | D-3-18, TICK-341, TICK-363 |
| `github.com/oapi-codegen/oapi-codegen/v2` | v2.8.0 | 3.1 codegen with ServeMux patterns; a `tool` directive, so `// indirect` in `go.mod`. `ogen` rejected (no `r.Pattern`, global otel). | TICK-94 item 13, T20 |
| `github.com/oapi-codegen/runtime` | v1.7.0 | Runtime helpers the generated `api/api.gen.go` imports. Comes with oapi-codegen v2.8.0. | T20 |
| `github.com/oapi-codegen/nethttp-middleware` | v1.2.0 | Request validation. The default error handler echoes values: always set our own. | TICK-94 item 13, T20 |
| `golang.org/x/sync` | v0.24.0 | Transitive. Raised from v0.23.0 by goose in T03. | T03 (Security Reviewer, TICK-54) |
| `golang.org/x/net` | v0.64.0 | Direct since S70: `nava-portal` writes the domain of an email address in its ASCII form (`idna`), as the accepted-domain list stores it. It was already in the graph; no new module, same version. | TICK-1536 |
| `golang.org/x/sys` | v0.50.0 | Direct since S62: `nava-operator` turns terminal echo off for hidden input (`unix` termios, `windows` console mode). It was already in the graph; no new module. v0.50.0 is the version `golang.org/x/net` v0.64.0 needs (TICK-1518). | TICK-1477, TICK-1518 |
| `golang.org/x/text` | v0.43.0 | Transitive. Raised from v0.42.0 by goose in T03. | T03 (Security Reviewer, TICK-54) |
| `golang.org/x/sync` | v0.25.0 | Transitive. Raised from v0.24.0 by x/net v0.64.0 (TICK-1518); goose raised it earlier in T03. | T03 (Security Reviewer, TICK-54) |
| `golang.org/x/text` | v0.44.0 | Transitive. Raised from v0.43.0 by x/net v0.64.0 (TICK-1518); goose raised it earlier in T03. | T03 (Security Reviewer, TICK-54) |
| `github.com/jackc/puddle/v2` | v2.2.3 | Transitive (pgxpool). Raised from v2.2.2 by goose in T03. | T03 (Security Reviewer, TICK-54) |
| `google.golang.org/genproto/googleapis/api`, `google.golang.org/genproto/googleapis/rpc` | v0.0.0-20261012220534-4341edf3f941, v0.0.0-20261019180522-ce908d29299b | Transitive (gRPC). Raised by goose in T03, then by ADK in TICK-1354. | T03 (Security Reviewer, TICK-54) |
| `github.com/exaring/otelpgx` | v0.13.0 | pgx tracing (`internal/platform/db.NewPool`); query parameters off by default. Must pass providers; `WithIncludeQueryParameters` banned by forbidigo. | TICK-94 item 4, T07 |
| `go.temporal.io/sdk/contrib/opentelemetry` | v0.8.1 | Temporal tracing and metrics. Imports SDK internals: rebuild on any SDK bump; `OnError` defaults to panic, so `telemetry.NewTemporal` sets it to log. Used by the worker (T31) and the relay. | TICK-94, T31 (TICK-65) |
| `github.com/google/uuid` | v1.6.0 | UUIDs, including v5 (`internal/tenancy`). `gofrs/uuid` is forbidden. | TICK-94 item 10, T07 |
| `github.com/lestrrat-go/jwx/v3` | v3.3.0 | JWT and JWKS, imported only by `internal/identity/keycloak` and, for company sign-ins, `internal/portal/oidc` (depguard `identity-port`). jwx v2 before 2.0.21 has CVE-2024-28122 and others; `go-oidc` rejected (kid-miss amplification). Raises `github.com/goccy/go-json` v0.10.2 to v0.10.6 by MVS. | TICK-94 item 11, T15 |
| `github.com/lestrrat-go/httprc/v3` | v3.0.6 | jwx's JWKS cache client, the version jwx v3.3.0 requires. A direct require because `jwk.NewCache` takes an `*httprc.Client`, which the adapter builds with the shared outbound client and a URL allow-list (never `http.DefaultClient`). Imported only by `internal/identity/keycloak`. | TICK-94 item 11, T15 |
| `golang.org/x/crypto` | ≥ v0.56.0 | Transitive (jwx v3.3.0 asks for v0.55.0, which has GO-2026-6354 and GO-2026-6355). The graph already holds v0.60.0 by MVS, so `go.mod` records v0.60.0 indirect; do not pin it lower. | TICK-94 item 11, T15 |
| `golang.org/x/time` | v0.16.0 | `rate` token bucket. Today the graph holds v0.14.0 indirectly (through the Temporal SDK); the first direct use takes v0.16.0. | TICK-94 |
| `golang.org/x/tools` | v0.53.0 @tools/navalint | `navalint` analyzers (`tools/navalint`, its own module). Not a direct require of the production `go.mod`; v0.52.0 is there indirectly (x/net v0.64.0 needs x/text v0.44.0, which needs it); `tools/navalint` tests that the two versions differ, so navalint was raised from v0.52.0 (TICK-1518). | TICK-94 item 15, T07, TICK-1518 |
| `go.temporal.io/sdk/contrib/tools/workflowcheck` | v0.6.0 @tools/workflowcheck | Temporal's determinism checker, run by `make lint` on `internal/workflow/...` (`scripts/ci/workflowcheck.sh`, overrides in `tools/workflowcheck/workflowcheck.config.yaml`). Its own module (a `tool` directive), so its `golang.org/x/tools` v0.39.0 stays out of the production `go.mod`. | D-3-23, P3-22a (TICK-349) |
| `github.com/testcontainers/testcontainers-go` | v0.44.0 (+ `modules/postgres`) | Approved, not adopted (T05 ruling, 2026-10-18). The integration tests use the docker CLI with the `postgres` image from this file (`make test-integration`). If testcontainers is adopted later, it is for Postgres-level tests only, and it brings the `moby/go-archive` ≥ v0.3.0 pin with it: with `moby/go-archive` < v0.3.0 it has GO-2026-6253. | TICK-94 item 16; decision log 2026-10-19 |
| `github.com/moby/go-archive` | ≥ v0.3.0 | Approved, not adopted (T05 ruling, 2026-10-18). Transitive through testcontainers, so it comes in only if testcontainers is adopted. v0.2.0 has GO-2026-6253. | TICK-94 item 16; decision log 2026-10-19 |
| `github.com/a2aproject/a2a-go/v2` | v2.9.0 | A2A 1.0 client for ADR-012 D8 (Apache-2.0), imported only by `internal/ai/a2a`. Production code imports `a2a` and `a2aclient`; `a2asrv` is the fake agent in tests. Always `WithDefaultsDisabled` and our own `Transport`: the SDK's default transports bring an HTTP client past the egress guard, and their errors quote the remote body. That `Transport` embeds a nil SDK interface: when this version moves, check whether the SDK's client calls any method we do not implement, because that call would panic. It raises no other module. v1.0.0-alpha.* and v0.3.x speak A2A 0.3: do not use them. | SP-6 (TICK-1341), TICK-1344 |
| Keycloak admin client | none | Hand-written in `internal/identity`. `gocloak` rejected (no organization API in v13; a second JWT path). | TICK-94 item 12 |

## `temporal-server` transitive raises

Indirect requires of `temporal-server/go.mod` that TICK-111 raised to clear
reachable govulncheck advisories, or that MVS raised with them, measured
against what server v1.28.4 builds with. TICK-121's move to server v1.29.7
left every row below unchanged; it raised only what v1.29.7 itself requires
(`go.temporal.io/sdk` v1.35.0, `github.com/apache/thrift` v0.23.0,
`github.com/klauspost/compress` v1.18.0, `go.uber.org/dig` v1.19.0,
`golang.org/x/exp` v0.0.0-20250620022241-b7579e27df2b) and dropped
`go.temporal.io/version`. `make check-pins` checks only direct requires, so
this table is documentation.

| Module (`temporal-server`) | Version | Why | Source |
| --- | --- | --- | --- |
| `golang.org/x/net` | v0.64.0 (from v0.51.0) | Reachable advisories in v0.51.0; raised to v0.64.0 for the x/net advisories among GO-2026-7037, 7038, 7039, 7049, 7051 and 7052. | TICK-111, TICK-1518 |
| `golang.org/x/text` | v0.44.0 (from v0.34.0) | Reachable advisories in v0.34.0; raised by MVS with x/net v0.64.0. | TICK-111, TICK-1518 |
| `github.com/jackc/pgx/v5` | v5.9.2 (from v5.7.2) | Reachable advisories in v5.7.2 (persistence driver). | TICK-111 |
| `github.com/stretchr/testify`, `github.com/stretchr/objx` | v1.12.1, v0.5.3 (from v1.11.1, v0.5.2) | Required by otel v1.47.0: otel, otel/log, metric, sdk, sdk/metric and trace v1.47.0 each require testify v1.12.1 (`go mod graph`); testify v1.12.1 requires objx v0.5.3. | TICK-1138 |
| `go.yaml.in/yaml/v3` | v3.0.5 (new in `go.mod`) | Required by otel v1.47.0 (otel, log, metric, sdk, sdk/metric, trace) and testify v1.12.1 (`go mod graph`). | TICK-1138 |
| `github.com/davecgh/go-spew`, `github.com/pmezard/go-difflib` | no longer listed in `go.mod` (pseudo-versions `v1.1.2-0.20180830191138-d8f796af33cc`, `v1.0.1-0.20181226105442-5d4384ee4fb2`) | Dropped by `go mod tidy` once testify is v1.12.1 (`go mod tidy -diff` is empty). Not removed from the module graph: operations-go `exporter/metric` v0.53.0 and others still require them. | TICK-1138 |
| `github.com/go-jose/go-jose/v4` | v4.1.4 (from v4.1.3) | Reachable advisory in v4.1.3. | TICK-111 |
| `go.opentelemetry.io/otel`, `/metric`, `/trace`, `/sdk`, `/sdk/metric` | v1.47.0 (from v1.40.0; v1.45.0 in TICK-111) | Reachable advisories in otel / otel/sdk v1.40.0, then GO-2026-6974 in otel/sdk v1.45.0 (fixed in v1.47.0); the API and SDK modules move together. `go.opentelemetry.io/otel/log` v1.47.0 is new (required by otel/sdk v1.47.0). | TICK-111, TICK-1138 |
| `go.opentelemetry.io/otel/exporters/otlp/otlptrace`, `/otlptrace/otlptracegrpc` | v1.45.0 (from v1.34.0) | Reachable advisories in v1.34.0. Stays at v1.45.0 while the SDK is at v1.47.0 (TICK-1138): `go mod tidy` does not require a move and no known advisory affects v1.45.0. | TICK-111, TICK-1138 |
| `go.opentelemetry.io/proto/otlp` | v1.11.0 (from v1.7.1) | Required by the otlptrace v1.45.0 exporters (MVS). | TICK-111 |
| `go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc`, `/net/http/otelhttp` | v0.61.0 (from v0.59.0) | Raised by MVS with otel v1.45.0. | TICK-111 |
| `go.opentelemetry.io/contrib/detectors/gcp` | v1.44.0 (from v1.39.0) | Raised by MVS with otel v1.45.0. | TICK-111 |
| `golang.org/x/crypto` | v0.60.0 (from v0.48.0) | Raised by MVS with x/net v0.64.0. | TICK-111 |
| `golang.org/x/sys`, `golang.org/x/sync`, `golang.org/x/oauth2`, `golang.org/x/time` | v0.50.0, v0.25.0, v0.36.0, v0.14.0 (from v0.41.0, v0.19.0, v0.35.0, v0.10.0) | Raised by MVS with x/net, grpc and otel. | TICK-111 |
| `google.golang.org/genproto`, `/googleapis/api`, `/googleapis/rpc` | v0.0.0-20260128011058-8636f8732409, v0.0.0-20260803160001-6ac0973c030d, v0.0.0-20260803160001-6ac0973c030d | Raised by MVS with grpc v1.83.1. | TICK-111 |
| `google.golang.org/api`, `cloud.google.com/go` (+ `auth`, `auth/oauth2adapt`, `iam`, `monitoring`, `storage`), `github.com/googleapis/gax-go/v2`, `github.com/googleapis/enterprise-certificate-proxy` | v0.264.0; v0.121.6 (v0.18.2, v0.2.8, v1.5.3, v1.24.3, v1.56.0); v2.17.0; v0.3.11 | Raised by MVS with grpc and otel (server's GCS archival and Stackdriver deps; not used by our config). | TICK-111 |
| `github.com/GoogleCloudPlatform/opentelemetry-operations-go/*` | detectors/gcp v1.33.0, exporter/metric and internal/resourcemapping v0.53.0 | Raised by MVS with otel v1.45.0. | TICK-111 |
| `github.com/grpc-ecosystem/grpc-gateway/v2`, `github.com/envoyproxy/go-control-plane/envoy`, `github.com/envoyproxy/protoc-gen-validate`, `github.com/cncf/xds/go`, `github.com/spiffe/go-spiffe/v2`, `cel.dev/expr`, `github.com/go-logr/logr` | v2.29.0, v1.37.0, v1.3.3, v0.0.0-20260202195803-dba9d589def2, v2.7.0, v0.25.2, v1.4.4 | Raised by MVS with grpc v1.83.1. `github.com/cenkalti/backoff/v5` v5.0.3 is new (otlptrace v1.45.0). | TICK-111 |

`make vulncheck-temporal-server` reports zero findings on server v1.29.7. The
same command, run directly and not through `make` (the scan jobs run no make,
ADR-001-A7), scans that module in the separate `govulncheck` workflow, every second day, by hand, and on every pull request as ADR-001-E4 says (a scan when the pull request changes that module's `go.mod` or `go.sum`, or the gate). The pull request's result is the check `vulncheck`, a required check of `main` (TICK-641, TICK-1150, TICK-1154).
There is no exception and no allowlist: a new finding fails that workflow and is a new
decision, not a pin bump.

## Forbidden

`make check-pins` fails when any of these appears anywhere in a `go.mod` or
`go.sum` (indirect included). The first column is a module path prefix, so
`github.com/coreos/go-oidc` also matches `github.com/coreos/go-oidc/v3`.

| Module | Replacement | Ruling |
| --- | --- | --- |
| `github.com/golang-migrate/migrate` | `pressly/goose/v3` | TICK-94 item 8 |
| `github.com/jackc/tern` | `pressly/goose/v3` | TICK-94 item 8 |
| `github.com/coreos/go-oidc` | `lestrrat-go/jwx/v3` | TICK-94 item 11 |
| `github.com/Nerzal/gocloak` | hand-written client in `internal/identity` | TICK-94 item 12 |
| `github.com/ogen-go/ogen` | `oapi-codegen/v2` + `kin-openapi` | TICK-94 item 13 |
| `github.com/gofrs/uuid` | `google/uuid` | TICK-94 item 10 |

Golangci-lint module plugins (`golangci-lint custom`) are also forbidden
(TICK-94 item 15). They are a build mode, not a module, so this one is a
review rule.

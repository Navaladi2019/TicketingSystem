---
title: "Operations"
section: operations
status: delivered
sources: [Taskfile.yml, compose.yaml, deploy/compose/README.md, docs/operator/onboarding.md, cmd/nava/main.go]
adrs: [ADR-012]
---

How to run the platform on one machine and see what it is doing. Everything here is the local Docker Compose stack in `compose.yaml`, except [Temporal server in production](temporal-production.md). There is no production deployment on `main` yet.

| Page | What it covers |
|---|---|
| [Local stack](local-stack.md) | Start, stop, reset and seed the stack; what each service is and which ports reach the host |
| [Go toolchain and setup](go-toolchain.md) | The Go version every module builds with (1.27.5), what to install to build, test and lint without the stack |
| [Unpublished listeners](listeners.md) | Admin endpoints, the onboarding API and the Temporal UI publish no port. How to reach them through a tunnel or `docker compose exec` |
| [Traces, logs and metrics](observability.md) | OpenObserve, Prometheus and Alertmanager: finding a slow or failed request, alert rules and emails, health endpoints |
| [Temporal outage runbook](../../../operator/temporal-outage.md) | What to do when an outage email arrives: each alert, the time left before work is lost, and what can be restarted (S103) |
| [Go-live checklist](../../../operator/go-live.md) | What must be true before an installation holds real customers' data (S85) |
| [Master keys runbook](../../../operator/secret-keys.md) | Change the keys that lock customers' stored secrets, once a year or after a leak; restore deleted or swapped wraps; what to do when a key is lost (S85) |
| [AI models, regions and currency](../../../operator/ai-models.md) | `NAVA_AI_CONFIG_FILE`: the AI models your customers can choose, where they run and what they cost; what happens when you change or remove one (S37) |
| [Access document size limit](acl-document-limit.md) | `NAVA_ACL_MAX_DOCUMENT_BYTES`: the platform-wide byte limit on access rules and masks, its range, and how to change it safely |
| [Turn on categories](categories.md) | `NAVA_CATEGORIES_ENABLED`: when and how to switch category fields on, and why going back to an older build is unsafe |
| [Temporal server in production](temporal-production.md) | `--env production`: its variables, the permanent 512 history shards, choosing the connection limits, and what each refusal to start means |
| [Upgrade: finish stuck setups](finish-stuck-setups.md) | What to do between the S63 release and the next one, and why the order matters (S63) |
| [Upgrade: move operators to their own accounts](move-operators.md) | The second half, for the S67 release: a separate realm and one-time codes for operators |
| [Upgrade: outside users](outside-users-upgrade.md) | The release order before a tenant's customers can sign in, and why there is no way back afterwards (S68 to S71) |
| [Run the support page](support-portal.md) | What a tenant's customers need to sign in: mail relay, wildcard address, proxy and keys; giving a tenant its address; connecting a company's sign-in; what to watch (S70, S71) |
| [Suspend a tenant](suspend-tenant.md) | Switch one customer off and on again, and what keeps running meanwhile (S67) |
| [Cancel a failed setup](cancel-setup.md) | Remove a customer setup that stopped halfway and free its email domains, what each refusal means, and the upgrade rule before the first cancel (S75) |
| [An AI step can't read its texts](agent-missing-text.md) | The `claim_check` alert: which AI step is stuck, how to end it, and what happens to the ticket's workflow (S38 story branch) |
| [Troubleshooting](troubleshooting.md) | Where to look first when something breaks |
| [Using the TypeScript SDK](sdk.md) | Install `@nava/sdk`, token provider, records calls, typed errors, versioning, regeneration and the `sdk` CI job (story branch until S25 merges) |
| [Registering a host app](host-apps.md) | Register a host app as the operator, switch it on for a tenant, the sign-in pair, and what each refusal means |
| [Retiring host backends](host-backends.md) | Switch off the sign-ins our staff once registered for customers' programs, and the three runbooks: retiring them, the handover check, app keys (ADR-007-A3) |
| [Embedding the requester screens](requester-widget.md) | Widget v2: `<nava-my-requests>`, `<nava-raise>` and `<nava-request>` on a company's own page: events, `getToken`, styling, security, frameworks (S51 story branch) |
| [Embedding records in your app](embedding.md) | The `<nava-records>` snippet, `getToken`, signing in with the pair, the CSP the host needs, SRI, theming, field kinds, and the `widget` CI job (S26 story branch) |

## Operator tools

- **Tenant onboarding** is `nava-operator tenant create` ([S62](../stories/s62.md)). It calls `nava-onboard`, an internal API that is never published, so open the [tunnel](listeners.md#tunnels) first. Its flags and exit codes, the request, its validation and how to recover a half-provisioned tenant are in [docs/operator/onboarding.md](../../../operator/onboarding.md). The cursor keyring is in [docs/operator/cursor-keyring.md](../../../operator/cursor-keyring.md).
- **Looking tenants up** is `nava-operator tenant list` and `tenant show <id>` ([S63](../stories/s63.md)), through the same tunnel. They only read.
- **Suspending and reactivating a tenant** is `nava-operator tenant suspend` and `tenant reactivate`; `tenant history` shows who did it ([S67](../stories/s67.md), [steps](suspend-tenant.md)). Every operator command needs a one-time code.
- **Cancelling a setup that failed halfway** is `nava-operator tenant abandon <id>` ([S75](../stories/s75.md), [steps](cancel-setup.md)).
- **Giving existing tenants the ready-made actions** is `nava-onboard reconcile-default-actions <tenant-id>...`, once after the release that ships [S80](../stories/s80.md) ([what it does](../system/nava-onboard.md#ready-made-actions-and-reconcile-default-actions-s80), [operator guide](../../../operator/onboarding.md)).
- **`nava audit verify <file>`** checks an audit export (`nava.audit.export/v1`, JSONL or CSV) with no database and no network. `task build` writes it to `bin/nava`. Its exit codes are a contract: 0 every line verified, 1 tampered (the first failing line is reported), 2 usage error, 3 an erasure entry is not sealed yet, 4 unverifiable, 5 nothing sealed in the window. The audit chain itself is on the [ADR-004 page](../adr/adr-004.md).

- **Changing a master key** of the secret store is [`nava-secrets`](../system/nava-secrets.md), run as `docker compose run` with the [runbook](../../../operator/secret-keys.md)'s commands ([S85](../stories/s85.md)). Run its `status` once a week: it finds deleted wraps.

## Commands at a glance

| Command | What it does |
|---|---|
| `task stack:up` | `make dev-ca`, then `docker compose --profile operator up -d --build` |
| `task stack:down` | `docker compose --profile operator down -v`: stops the stack **and deletes its volumes** |
| `task stack:test` | Runs every stack case in `deploy/compose/test/cases` against a running stack |
| `make dev-secret-keys` | Makes the development key files of the secret store; `make dev-ca` runs it (S85) |
| `task demo:outbox` | The S7 demo: one record written through the pipeline, one workflow started and signalled twice |
| `make operator-tunnel` | Forwards `127.0.0.1:18233` to the Temporal UI until interrupted |
| `sh docs/acceptance/guide/tools/tunnels.sh up` | Forwards for every unpublished listener (see [Unpublished listeners](listeners.md)) |
| `sh docs/acceptance/guide/tools/seed.sh` | Seeds the two demo tenants and runs one group sync. Idempotent |

# Keycloak, OpenObserve and Prometheus on InstaBox (developer laptops)

Local developer tooling only (TICK-1256). CI, `make stack-*` and the story acceptance stacks do not use any of it; the default `compose.yaml` stack is unchanged.

Keycloak (a JVM plus the realm import), OpenObserve and Prometheus are the heavy parts of the local stack. `scripts/dev/up` runs them on [InstaBox](https://instabox.sh) boxes and starts the rest of the stack (PostgreSQL, PgBouncer, Temporal, Collector, the nava services) in local Docker, wired to them.

## Use

```sh
export INSTABOX_API_KEY=ibk_...          # account 1, the main box (and _2, _3 for extra Keycloaks)
npm i -g instabox                         # once; without it the scripts fall back to npx, which can fail on a fresh release
scripts/dev/up.sh TICK-1256              # PowerShell: scripts/dev/up.ps1 TICK-1256
scripts/dev/down.sh TICK-1256            # add -purge (down.ps1 -Purge) to delete the task's local volumes too
go run ./tools/dev/kcpool status         # the leases
```

`up` needs `make dev-ca` once (it runs it when `deploy/compose/certs/ca.pem` is missing). The keys are read from the environment only: every set `INSTABOX_API_KEY` and `INSTABOX_API_KEY_<n>` is an account, in numeric order, and none is written to a file, a log or a message. Only the account index is printed.

After `up`, the task has its own stack (`nava-<task>`, nava-core on the printed port), its own Keycloak and PostgreSQL (`kc-<task>`), and the shared OpenObserve (`http://localhost:5080`) and Prometheus (`http://localhost:9091`). Every placement is reached at `localhost:<port>`, so the issuer is `http://localhost:<port>/realms/nava` wherever Keycloak runs, `KC_HOSTNAME` and `NAVA_OIDC_ISSUERS` both carry it, and no issuer setting changes.

## Where things run

| What | Where |
|---|---|
| OpenObserve, Prometheus (one shared instance each, project `nava-obs`, named volumes on the box) | account 1; local Docker if account 1 is unusable. Never on accounts 2 or 3. |
| A task's Keycloak and its own PostgreSQL | first account with a free slot, in order 1, 2, 3, ...; local Docker when none has one |
| The task's other services | always local Docker (`compose.yaml` plus `compose.remote-infra.yaml`) |

A slot is free when the account's box is running, or paused or stopped and out of cooldown (or the account has no box), and holds fewer Keycloaks than the cap: `KCPOOL_KC_CAP` (default 3) on accounts 2 and 3, `KCPOOL_KC_CAP_MAIN` (default 2, never above the cap) on account 1, which also holds OpenObserve and Prometheus. `KCPOOL_KC_CAP=0` sends every Keycloak to local Docker. `KCPOOL_LEASE_TTL` (default 12h) is when a lease counts as stale; a lease with no containers left is reclaimed after 15 minutes. Leases are in `~/.nava/kc-leases.json` under a lock file, so two `up` calls at once get different slots and ports.

One task running means account 1 only; accounts 2 and 3 are not contacted. A box is created on an account only when the account has none (one machine per free account). A box that already exists is reused, and `down` never stops or deletes a box this tool did not create. `down` removes only the task's own containers, forwards and lease; the last Keycloak lease also removes the shared OpenObserve and Prometheus, and a created box with no lease left is stopped.

## Free-plan limits that matter

| Limit | What you see |
|---|---|
| Idle pause after 30 minutes | the box is `suspended`; its processes keep their state |
| 120-minute run, extended up to 480 while in use, then a cooldown (5-20 min, then 60-75, then 120-135) | `up` says so and the box cannot resume until `cooldownUntil`; run `up` again after it |
| One machine per account, 4 vCPU / 8 GiB, 20 GiB disk | why the pool exists, and why the per-box Keycloak cap is 3 (2 on account 1) |
| 3 box starts per minute, 100 per day | do not loop `up` |

**When the main box pauses** (account 1), sign-in and telemetry stop together: the token endpoint and the JWKS fetch through the forward fail, so a new sign-in fails and tokens signed by a key nava-core has not cached are refused; the local stack stays healthy (nava-core reports Keycloak degraded in `/healthz`, never in `/readyz`). The Collector's OTLP and remote-write queues are bounded and drop after 5 s, so traces, logs and metrics from the pause are lost, and nothing blocks. Run `scripts/dev/up` again: it resumes the box, sets its clock, restarts the forwards, and telemetry resumes. The same holds for an extra box on account 2 or 3, for that task's sign-in only.

## How it is wired

- `deploy/compose/dev-remote/kc.override.yaml`: the repo's `keycloak` service (same build, same realm import, same pinned issuer) plus a `kc-postgres` for the `keycloak` database. Run with `-p kc-<task>` on the box or locally. Nothing points a remote Keycloak at the laptop's database.
- `deploy/compose/dev-remote/obs.override.yaml`: the repo's `openobserve` and `prometheus` services, so the pins in `docs/pins.md` stay the only place the images are written. Prometheus gets `--web.enable-remote-write-receiver` and an empty scrape config (`prometheus.remote.yml`); the alert rules are mounted as before.
- `compose.remote-infra.yaml` (the override on the laptop): does not start the local `keycloak`, `openobserve` or `prometheus`; points `NAVA_OIDC_FETCH_BASE_URL`, `NAVA_KEYCLOAK_TOKEN_URL`, `NAVA_KEYCLOAK_URL` and `NAVA_KEYCLOAK_MANAGEMENT_URL` at the forwarded ports through `host.docker.internal`; drops `depends_on: keycloak` from `nava-onboard` and `nava-groupsync`; sets `NAVA_ONBOARD_DEV_IDP_HOSTS` to the task's port; adds `OTEL_RESOURCE_ATTRIBUTES` (`service.namespace` and `deployment.environment` = the task id) so tasks are told apart in the shared OpenObserve.
- **Prometheus is a push.** A box cannot reach the laptop's containers, so the local Collector (already running) scrapes the six admin ports with a `prometheus` receiver and writes to the remote Prometheus through a `prometheusremotewrite` exporter (`deploy/compose/dev-remote/otel-collector.remote.yaml`, a second `--config` merged over the unchanged `deploy/compose/otel-collector/config.yaml`; the series carry a `task` label). The contrib Collector image already has both components, so there is no new local container. A local `prometheus --agent` would have worked too but adds a container and a second scraper for no gain. Both exporters keep a small bounded queue and give up after 5 s.
- Port-forwards are detached `instabox port-forward` processes (log: `~/.nava/<project>-forward.log`); `down` stops them.

### host.docker.internal on Docker Desktop for Windows

Verified: containers reach the forwarded loopback ports through `host.docker.internal`. A container on the `internal` network only (`internal: true`) has no route to the host, so `nava-onboard`, `nava-groupsync` and the Collector also join `default` in the override. Any container on a non-internal network can reach those forwards, as in AR-007; they carry only dev Keycloak, OpenObserve and Prometheus. On Linux the override adds `extra_hosts: host.docker.internal:host-gateway`.

### Box clock

A box has no NTP and drifts (2 min 45 s ahead was seen). Keycloak then signs tokens whose `iat` is in the future and nava-core refuses them (`invalid_token: iat`, 30 s of skew allowed). `up` sets the box clock from the laptop's on every run (`sudo -n date -u -s @<epoch>`). After a long pause, run `up` again.

## Out of scope

CI, `make stack-*` and acceptance runs keep their local Keycloak, OpenObserve and Prometheus (`operator` profile).

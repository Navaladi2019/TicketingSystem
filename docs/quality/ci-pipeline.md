# CI pipeline (T05)

`make ci` runs every gate locally, for a human debugging a failure. **Agents
verify in GitHub, not locally:** open a PR and read the `ci` workflow. A PR
into a `TICK-*` story branch runs every job with no label (TICK-638; except
`temporal-server` when the PR leaves that module alone, TICK-695); any
other PR needs the `ci:run` label (a push to a task branch starts no run since
TICK-563; see "In GitHub"). The GitHub workflow `.github/workflows/ci.yml`
calls only `make` targets. Install the pinned tools once with `make tools`.

## Gates, in order

| Stage | Make target | What fails it | Containers |
| --- | --- | --- | --- |
| Lint | `ci-lint` | tool versions differ from `docs/pins.md`, `gofmt`, `go vet`, `vet-tags` (`go vet` once per build-tag set the `//go:build` lines use), golangci-lint, `lint-fixture` (exactly 5 forbidigo findings), `check-taskfile`, `check-pins`, `check-generate` (`api/api.gen.go` differs from what `go generate ./api/...` writes), `check-guide` (`docs/acceptance/guide/`, among it `bruno/lib/nava.js` `REGISTERED`, differs from what `build/build.py` writes; TICK-391), `check-ci-steps` (`ci.yml` lost a step listed in `tools/ci/cisteps/required.yaml`, or `govulncheck.yml` differs from its copy `tools/ci/cisteps/govulncheck.copy.yml`), `check-openapi` (on a pull request against the merge commit's first parent, `HEAD^1`, not the `origin/main` fetched mid-run; TICK-1179), `test-check-openapi-base` (a scripted git repo: a main that added a property mid-run passes, a real removal fails), `test-handbook` (the handbook generator's Python tests, TICK-847), `test-handbook-coverage` (the `TestHandbook*` page-coverage gate from `api/handbook_coverage_test.go`, also in `make test`; here because `unit` is skipped on a docs-only change, TICK-960), `handbook-build` (`build.py` on the real `docs/handbook/src`: a broken link or reference, or a malformed `stories.yaml` / `benchmarks.yaml` row, fails; footer stamp from `GITHUB_SHA`, so no `origin/main` needed; TICK-1162), `govulncheck ./...` in both modules at once (`vulncheck-ci`, below; in GitHub the separate `govulncheck` workflow: every second day, by hand, and on every pull request, whose result is the check `vulncheck`; TICK-641, ADR-001-E4) | none |
| Unit | `ci-unit` | `go test -race ./...` under the host-wide race lock (below), temporal-server unit tests, golangci-lint on the temporal-server module (`lint-temporal-server`, TICK-584) | none |
| Integration | `ci-integration` | any `//go:build integration` test (`internal/db/dbtest`, `internal/db/pooltest`, `internal/tenancy`, `internal/platform/health`) against throwaway PostgreSQL clusters and two PgBouncers (tags from `docs/pins.md`), or the dbtest shards running fewer tests than the package lists | Docker |
| Isolation (in `ci-integration`, after `test-integration`; in CI the `isolation` job, full runs and every pull request run with `ci:run` or `ci:full`, TICK-1003, TICK-1146) | `isolation` | the tenant isolation suite (`internal/tenancy/isolation`, T11, ADR-001 CI-2): any role × tenant table, registered path or fixture failing; writes the report `isolation-report.md` at the repository root (uploaded as the `isolation-report` artifact, even when the job fails), rewritten after every row so a panic or the `go test` timeout leaves every finished row, `INCOMPLETE`, with the path under way as `RUNNING` and the rest `NOT RUN` (TICK-1180) | Docker |
| ci-isolated `--down` (in `ci-integration`, after `isolation`; its own step in the `isolation` job) | `test-ci-isolated-down` | `make ci-isolated-down ID=<ID>` leaves a `nava/*:<ID>` tag or removes one of another ID (TICK-211, throwaway tags on an empty imported image). Not part of `make test-integration`, so the local integration loop does not pay for it (TICK-224) | Docker |
| Stack | `ci-stack` | image build, every container healthy, `GET /healthz` smoke from inside the compose network, then the stack tests (`pgbouncer`, `temporal`, `dependencies`, `trace`, `redact`, `idempotent`, `dbroles`, `hba`, `internal`) | compose |

In GitHub, the `sdk` job (TICK-827, ADR-007 D10, RFC-017 CI-E10) runs the
TypeScript SDK in `sdk/ts` on the Node pinned in `sdk/ts/.nvmrc`:
`make check-sdk-generated` reruns the pinned openapi-typescript over
`api/openapi.bundled.yaml` (the same commands as `task sdk:gen`) and fails when
`sdk/ts/src/generated` differs or gains an untracked file, then `make sdk-lint`,
`make sdk-test` and `make sdk-pack`, whose tarball is the `sdk` artifact
(nothing is published, D-8-7). `make ci-sdk-changed`
(`scripts/ci/sdk-changed.sh`) runs it only when `api/`, `sdk/`, `make/sdk.mk`,
the script or `ci.yml` changed, with the same full-run, lint-only, push and
story-branch rules as `temporal-server`; `full-suite` accepts a skipped `sdk`
only when that step said `false`. Locally: `task sdk:gen`, `task sdk:test`,
`task sdk:build`.

In GitHub, the `agent-temporal` job (TICK-1354) runs `make agent-temporal-test`:
the agent host's tests on a real Temporal server of the version in
`docs/pins.md`, with containers of its own
([agent-host.md](../architecture/agent-host.md#tests-on-a-real-temporal-server)).
`make ci-agent-temporal-changed` (`scripts/ci/agent-temporal-changed.sh`) runs it
only when `internal/ai/agent/`, `internal/workflow/interp/`,
`internal/workerguard/`, `internal/outbox/`, `go.mod`, `docs/pins.md` (the
server's version, TICK-1355), its scripts, `make/workflow.mk` or `ci.yml` changed, with the rules of the `sdk` job.
`full-suite` accepts a skipped one only when that step said `false`.

In GitHub, the `temporal-server` job runs the module's tests, its PostgreSQL
tests (`make temporal-server-test-integration`: one throwaway container, the
ADR-020 history shard checks, TICK-1587), then `make lint-temporal-server`. Since TICK-641 it runs only when the module, or
how it is built, tested or linted, changed (see "Published temporal-server
image" and "Published CI images" below). govulncheck for both modules is the separate `govulncheck`
workflow (see "govulncheck workflow" below), and it must report zero
findings: there is no exception and no allowlist (ADR-001 A1 Decision 3,
TICK-121). `lint-temporal-server` (TICK-584) runs golangci-lint
from `temporal-server/` with the root `.golangci.yml`: `make lint` runs
`./...` from the root, and with no `go.work` that pattern stops at the
module's own `go.mod`, so before TICK-584 no job linted the D9/E1 authorizer.
It checks the pinned golangci-lint version first (`check-golangci-lint`, the
half of `check-tools` it needs). A waiver in the module still has to pass the
ADR-002-E1 nolint gate, which greps every tracked `.go` file. The job shares
the lint job's pinned-tools cache and adds the golangci-lint cache to its Go
cache. The pinned-tools cache key carries the Go version `setup-go`
installed, because a golangci-lint built with an older Go panics on a newer
`go.mod` (TICK-962).

**temporal-server lint ratchet (TICK-584).** The first full run found 45
findings already on `main`, so `lint-temporal-server` passes
`--new-from-merge-base=$(BASE)` and reports only findings in lines changed
since the merge base with the pull request's base (the job checks out full
history and sets `BASE` like the lint job). A planted errcheck violation in
`temporal-server/authz` still turns the job red (PR #484, run 42169424211).
A push to `main` lints nothing new (the merge base is `HEAD`); pull requests
are the gate. `make lint-temporal-server TSRV_LINT_NEW=` lints the whole
module. Remove the ratchet (`TSRV_LINT_NEW`) when the backlog below is fixed.

| Linter | Count | Where (`temporal-server/`) |
| --- | --- | --- |
| gochecknoglobals | 25 | `authz/authorizer.go` 66, 69, 158; `authz/commands.go` 68, 91; `authz/identity.go` 29; `authz/policy.go` 28, 129, 232, 233; `cmd/server/check.go` 61; `internal/devcerts/devcerts.go` 47, 51, 56; tests: `authz/policy_test.go` 30, 34, 214, 215, 436, 534, 644; `authz/adversarial_sticky_command_test.go` 27; `authz/workload_smoke_removed_test.go` 21; `authz/workload_t27k_test.go` 139; `cmd/server/check_test.go` 64 |
| noctx | 10 | `cmd/server/tools.go` 39, 90, 110; tests: `cmd/server/server_test.go` 355, 365, 390, 429, 482, 501; `gomod_test.go` 27 |
| revive | 4 | `authz/identity.go` 17 (exported const without comment); tests: `authz/adversarial_test.go` 70, 75 and `cmd/server/server_test.go` 257 (context not first) |
| gosec | 3 | `cmd/server/check.go` 198; `internal/devcerts/devcerts.go` 199, 212 |
| errorlint | 1 | `cmd/server/bootstrap.go` 127 |
| nolintlint | 1 | `authz/workload_a2_test.go` 60 (unused `//nolint:staticcheck`) |
| staticcheck | 1 | `authz/policy_test.go` 229 (QF1002 tagged switch) |
`lint`, `unit`, `temporal-server`, `integration`, `commit-check-budget`
`stack` and `stack-stories` run as seven parallel jobs (the ones a pull request needs, see "In
GitHub" below), each a separate check (decision log, 2026-10-20) but the last two, which
share the check `stack` ("The stack cases in two jobs" below). Inside each job, steps follow the
order above and the first failure stops the job, with one exception in
`stack`. The `stack` job builds the images once (`make image-ci`) and then runs
three phases in turn, each on a fresh compose stack that is torn down
(`down -v`) before the next: the `job=stack` cases (healthy, smoke, PgBouncer,
every Temporal case, SDK, dependencies, trace, redact), the `job=stack-db`
cases (idempotent, dbroles, hba) and the `job=stack-internal` case (the
internal overlay). The second and third phases run even when an earlier phase
failed, so one red run reports all three. Until TICK-563 the last two were the
jobs `stack-db` and `stack-internal`, which each rebuilt the same images.

**The stack cases in two jobs (TICK-1979).** On a full run the slowest story
cases (`job=stack-stories`) run in the job `stack-stories`, beside `stack`, on
a runner and a fresh stack of their own. In one job, all cases took 35 to 51
minutes by runner speed alone, and runs 52942553223 and 52987168200 were
cancelled at 60 with no test failed. Case minutes in 11 full runs of
2026-12-31, if they had been split this way:

| | Fastest run | Median | Slowest run |
|---|---|---|---|
| `stack-stories`: `console_e2e`, `s78_date_triggers`, `s22_s29_acceptance`, `s90_workflow_drafts`, `s87_workflow_builder` | 17 | 19 | 26 |
| `stack`: every other `job=stack` case | 18 | 19 | 25 |

Each job adds 3 to 12 minutes before its first case, by how the images are
built, and `stack` about 3 for its second and third phases. Three full
runs of the split took 36.0, 38.5 and 39.5 minutes (`stack`) and 33.2, 29.4 and
30.2 (`stack-stories`). So `s88_workflow_retry` (103 s), which came later, and
`s89_workflow_runs` (210 s) moved to `stack-stories` too.

- **Which job runs a case:** the `job=` of its header. A slow story kit that
  seeds its own data goes to the shorter job. When one job passes 40 minutes,
  move a case; don't raise the limit.
- **A case brings its own data:** the cases of the other job never ran on its
  stack. The first full run of the split failed for this in the cross-role
  journey of `console_e2e`: it needed another open ticket in the fulfiller's
  queue, which earlier cases used to leave there. It now creates one.
- **No case is lost:** `TestEveryCaseRunsOnceInAFullRun` fails when a case would
  run in no job or in two, and when a smoke case would leave the fast runs.
- **What blocks a merge:** `main` requires the check `stack`. The job
  `stack-verdict` reports it and is red unless both jobs did what the `changes`
  job decided (`scripts/ci/stack-verdict.sh`). The `stack` job's own check is
  named `stack-platform`.
- **A lint-only run reports no `stack`:** a pull request into `main` needs
  `ci:run` or `ci:full` before `stack` appears, unless its diff is docs-only.
  Otherwise that run's green `stack` would open the merge while a full run on
  the same commit is going. The name is computed, as for `isolation`
  (TICK-1146), and `required.yaml` pins it.
- **Failure output:** the traces are in the artifact `stack-playwright-report` or
  `stack-stories-playwright-report`, the container logs in the job's step "Logs
  on failure".

`commit-check-budget` runs `TestCommitCheckBudget` alone on a runner of its
own (`make test-commit-check-budget`, `scripts/ci/commit-check-budget.sh`),
whenever `integration` runs. The test measures ADR-004-E3's absolute µs
budget rows, which drifted 10-36 % over the ceilings when the test shared the
`integration` runner with the dbtest shards. The integration shards leave it
out, so it runs once (D-E3-4, TICK-509).
`TestP511CommitCheckPooledSession` runs in this job too, after the budget test,
and the integration shards leave it out (TICK-641): timing ratios are not
meaningful on a saturated shared host (its median t(4N)/t(N) read 8.05 against
the unchanged limit of 8 on the loaded WSL runner). The script fails when it
did not run. Under ADR-004-E4 the absolute
thresholds are report-only: the job fails only when no rows were measured, a
same-run ratio is out of range or the per-call row is not flat; a row over
its threshold gets a `::warning::` annotation, and both rows, with the host's
`cpu=` model, go to the step summary.

`make ci-stack` runs all of them locally (TICK-153): the main stack, then the
internal overlay as a project of its own (`<project>-int`, host ports 0 so
Docker picks free ones). `STACK_INTERNAL=beside` runs the two at once; on this
host that is slower (698 s against 669 s), since two Keycloaks then start
together. On the main stack, `healthy` gates
the rest; the read-only checks and the two Go suites (`mode=parallel` in the case header:
smoke, PgBouncer, every `temporal_*` case, hba, SDK, identity) then run at
once, and `worker`, `dependencies`, `trace`, `logs`, `redact`, `idempotent` and `dbroles`
run one at a time after them (`mode=serial`): `worker` polls `nava-tq`
like the SDK suite's workers, `dependencies` stops
Keycloak, `trace` fires its own requests and waits on the Collector's sampler, `idempotent` restarts
the stack and `dbroles` changes roles. `ci-stack` alone adds the CI overlay
(`deploy/compose/compose.ci.yaml`), which runs the stack's PostgreSQL with
`fsync`, `synchronous_commit` and `full_page_writes` off; that run ends in
`down -v`. Since TICK-166 `compose.yaml` sets the same three flags for the dev
stack too (Keycloak's first boot is fsync-bound), so the overlay is a duplicate
there; production files never set them.

**Time budget: under 5 minutes wall clock on a warm cache.** What keeps it there:
- Each job restores its own Go module and build cache (`actions/cache`, key per
  job, `go.sum`, `go.mod` and UTC day, falling back to the newest entry, TICK-1890), so `go vet`, `go test` and
  the temporal-server tests compile only what changed. The lint and
  temporal-server jobs also cache the golangci-lint cache and the pinned tools (`~/go/bin`, keyed on the
  Makefile, which holds the versions). The cache paths hold `~/go/pkg/mod`, so
  no `go` command may fill it before the restore: `setup-go` v5 installed the
  `go` line (1.27.0), the first `go` command then downloaded `toolchain`
  (go1.27.4) into `~/go/pkg/mod`, and the restore failed on the read-only
  files (`tar: ... Cannot open: File exists`, TICK-1142). v6 installs the
  `toolchain` version itself and sets `GOTOOLCHAIN=local`, so a `go` command
  that needs a newer Go fails instead of downloading it. `check-ci-steps`
  refuses an older `setup-go` in a job that restores `~/go/pkg/mod`.
- `make image-ci` builds the images with `docker buildx bake` and keeps the
  layers in the Actions cache (`IMAGE_CACHE=gha`), while the registry images are
  pulled alongside. The temporal-server image compiles the Temporal dependencies
  in a layer keyed on `go.mod`/`go.sum`, so a source change rebuilds one layer.
  The image no longer runs `go test`; the `temporal-server` job runs the full
  suite.
A change to `go.sum` or a Dockerfile base stage is a cold run (about 8 to 10
minutes); the next run is warm again.

**Job time budgets (TICK-258, re-measured in TICK-400).** The 5-minute figure
above was the target. The stack jobs do not meet it, because `make image-ci`
takes 4 to 13 minutes of every run. `timeout-minutes` is a hang guard, not a
speed target. It must sit above the slowest run in which every step passes, or
a green run is cancelled and blocks the merge. This happened twice:

- PR #165, runs 40443438351 and 40448981983: both cancelled at 931 s under the
  old 15-minute bound (TICK-258).
- PR #344, push run 41278740124: `stack` was cancelled at the 25-minute bound
  on both attempts. On attempt 2 every case had passed; the cancel came 1 s
  over the bound, during report upload and teardown (TICK-400).
- PR #544, run 42962065688 attempt 1: `integration` was cancelled at the
  10-minute bound in `Integration script leaves nothing behind`, after its
  tests (526 s) and coverage had passed. Green runs took up to 581 s, so the
  bound went to 15 minutes, and the cleanup check's first run now overlaps
  its runs 2 and 3 instead of running alone first (TICK-701).

Measured on 2026-11-01 (TICK-400) over the last 10 green push runs of `main`
and the 7 green push runs of story branch `TICK-334/workflow-interpreter`
(all it had). Durations are job wall clock, set-up and post steps included.

| Job | `main`, min / max | Story branch, min / max | Image build, min / max | Cases, min / max | `timeout-minutes` |
|---|---|---|---|---|---|
| `stack` | 835 s / 1,399 s | 947 s / 1,474 s | 299 s / 678 s (758 s in cancelled run 41278740124) | 480 s / 719 s | 60 (was 50, TICK-1538; 40, TICK-1472; 35; 25) |
| `stack-db` | 381 s / 793 s | 409 s / 789 s | 254 s / 652 s | 43 s / 55 s | 25 |
| `stack-internal` | 432 s / 795 s | 356 s / 742 s | 256 s / 684 s | 34 s / 47 s | 25 |
| `lint` | 3 to 12 min with its cache, 12 to 20 min without ("**lint without its cache**" below) | | | | 30 (was 20, TICK-1890; 10, TICK-1379) |
| `unit` | 5 to 6 min with a warm Go build cache; 9 min 59 s in PR #1254 and cancelled at 10 on `main` (run 48773118046, attempt 1) and PR #1270 after the Go 1.27.5 upgrade left every cache stale (TICK-1527). Only a green `unit` on `main` saves a new cache | | | | 20 (was 10, TICK-1527) |
| `integration` | 254 s / 581 s over 39 green runs of every branch, 2026-11-07 to 11-11; p95 580 s (TICK-701). Full runs with the isolation suite still in this job took 9.5 to 14 min and were cancelled at 15 (TICK-1003). Over the last 100 `ci` runs (69 green integration jobs, 2026-11-19 to 11-20): 390 s / 800 s, p50 569 s, p90 716 s, and attempt 1 of run 44691312477 cancelled at 15 with no failing test; the serial shared group was the long pole, so `internal/server` got its own cluster (TICK-1021): 391 s in `ci:full` run 44771237892, so 15 is a hang guard with 130 % margin. 58 green runs on 2026-11-27: 395 s / 884 s, p50 535 s, p95 858 s; `main` alone 395 s / 682 s; run 46064898762 (PR #931) cancelled at 15 with every group `ok` (TICK-1199, see **integration budget** below) | | | | 20 (was 15, before that 10) |
| `integration-solo` (two runners, TICK-1890) | see "**Measured for TICK-1890**" below; 8 to 21 min on one runner before | | | | 28 (was 20), `go test -timeout` 20m (was 14m) |
| `isolation-not-needed` (check name `isolation`) | a pull request with a docs-only diff and no suite run (TICK-1193): one `make isolation-not-needed`, seconds | | | | 5 |
| `isolation` | full runs and every `ci:run`/`ci:full` pull request run (TICK-1003, TICK-1146): the suite 148 s and `test-integration-cleanup` 50 to 76 s in run 44604840061; measured job times in the TICK-1003 pull request | | | | 15 |
| `temporal-server` | about 4 min (run 42169424211, PR #484: tests 143 s, golangci-lint 19 s cold) | | | | 10 |
| `agent-temporal` | 2 min 22 s with 6 tests (PR #1693). The crash tests add about 3.5 min, measured on a 4-core VM (TICK-1355): most of it is waiting for the server to notice a dead worker | | | | 15 (was 10), `go test -timeout` 12m (was 8m) |
| `sdk` | about 1 min (npm ci, gen, type-check, tests, pack; TICK-827) | | | | 10 |
| `commit-check-budget` | | 120 s, cold Go cache (run 41673342312; the test itself 13 s) | | | 10 |
| `changes` | under 1 min | | | | 5 |

**integration budget (TICK-1199).** The `integration` job has a
`timeout-minutes` of 20 on GitHub-hosted runners (30 self-hosted).

| Line | Value | What happens |
|---|---|---|
| Target | p95 at most 12 min (720 s) of job wall clock | none; this is where a healthy run sits |
| Alert | 80 % of the timeout: 16 min (960 s) of job time, i.e. tests done after 900 s in `scripts/ci/test-integration.sh` (the job spends about 45 s outside the script) | the step prints a `::warning title=integration over budget::` annotation on the run, which stays green. Whoever sees it (the PR author, the reviewer, the Quality advisor) opens an issue labelled `Performance pending` with the run id and the per-group times |
| Timeout | 20 min | GitHub cancels the job, and the run is red. Do not rerun a red job without opening the issue as well |

**What the issue does.** It rebalances the groups. It does not raise the
timeout again unless it has new measurements. The order to try:

1. Move a shared-group package to `NAVA_IT_SOLO`. One that uses the pooled
   PgBouncer (`records/pipeline`) gets a PgBouncer of its own per cluster
   (TICK-1228); one that uses the noprep PgBouncer (`pooltest`) cannot move.
2. Split a solo package that is over about 460 s on a fast runner (55 % of
   the per-process Go `-timeout`, 14m) into more processes. This is
   the `<package>:<n>` shard count of its `NAVA_IT_SOLO` entry (TICK-1228;
   `NAVA_IT_SOLO_SHARDS` is the count for an entry without one).
3. Add `DBTEST_SHARDS` when a dbtest shard becomes the longest group.

**Measured for TICK-1199.** Sample: the last 100 `ci` runs, which held 58
green `integration` jobs, all from 2026-11-27. The serial `shared` group
(`-p 1`) is the critical path, not `internal/server`:

| Run (job) | Branch kind | Job | Shared, sum | `records/pipeline` | `groupsync` | `server` (each process) | dbtest shards |
|---|---|---|---|---|---|---|---|
| 46054582343 (140691904264) | PR into main | 649 s | about 580 s | 277 s | 133 s | 526 s (one) | 164 to 193 s |
| 46051156428 (140689581797) | PR into `TICK-740/search-finish` | 884 s | about 700 s | 299 s | 175 s | 479 / 503 s (two) | 224 to 266 s |
| 46044613739 (140660783028) | PR into `TICK-740/search-finish` | 871 s | about 690 s | 291 s | 172 s | 454 / 488 s (two) | 221 to 257 s |

The story branch adds `fieldindex/backfill` (about 44 s) and `schemabackfill`
(about 17 s) to the shared group. It also starts eight containers instead of
six, and on its runs the clusters became healthy after 60 to 115 s instead of
about 21 s. Moving `groupsync` (130 to 175 s) to its own cluster shortens the
chain to about 530 s on the story branch. Then `server` and `shared` are
about equal, and the job should take about 11 to 12 min. A single
`internal/server` process on `main` (526 to 556 s) is already over the 460 s
split line. The story branch's `NAVA_IT_SOLO_SHARDS=2` fixes that when it
merges.

**Measured for TICK-1228.** Run 46214209728 (PR #997 into
`TICK-740/search-finish`, job 141194603545) took 15m10s, tests done after
881 s: the `shared` chain about 750 s (`records/pipeline` 331 s,
`schemabackfill` 111 s), each of two `internal/server` shards 532 s (over the
460 s split line), dbtest shards 252 to 295 s, 8 clusters. A first try put
more lanes on the same runner (12 clusters, 4 PgBouncers; run 46298426767):
every group got 1.6 to 2.2 times slower and the three server shards hit the
11m `-timeout`. One hosted runner is CPU-bound at about eight clusters, so the
groups are now split over two jobs on two runners (`NAVA_IT_PART`):
`integration-solo` runs the `NAVA_IT_SOLO` groups (`./internal/server:3
./internal/groupsync:2 ./internal/records/pipeline:1`, 7 clusters with the
idle shared one, plus one PgBouncer for `records/pipeline`), and
`integration` runs dbtest, `shared` and `own` (5 clusters, 2 PgBouncers).
`coverage` merges both profiles, so a red or missing `integration-solo` also
fails that required check. Cost: one more hosted job of about the same
length (setup and build, about 2 min, plus its lanes). `timeout-minutes`
stayed at 20 for both until TICK-1472.

**Measured for TICK-1472.** Two jobs ran out of time in run 49932345125 (PR
#1334) with no test failing:

| Run | `integration-solo` job | `internal/server` shards 1 / 2 / 3 | `stack` job |
|---|---|---|---|
| 49869506711 (2026-12-16, green) | 8 min 2 s | not read | 32 min 35 s |
| 49925044236 | 15 min 8 s, green | slowest 815 s | failed at 1 min 31 s (a registry refusal) |
| 49932345125 | 15 min 38 s, red | 751 s / 840 s (the 14m limit, 13 of 805 tests never ran) / 761 s | cancelled at 40 min 58 s |

- **`integration-solo`:** the same groups take about twice as long on a slow
  runner. That runner is short of CPU, so more shards on it would not help
  (TICK-1228). The job now has 28 minutes and sets `NAVA_IT_GO_TIMEOUT=20m`, 43 %
  over the 840 s. The 8 minutes between the two leave room for start-up (about 1.5), the
  teardown and the goroutine dump. Its alert line is 1060 s
  (`NAVA_IT_WARN_S`): 80 % of 20m plus start-up. The `integration` job took 6 min
  42 s to 7 min 16 s in these runs and keeps its limits.
- **`stack`:** downloading 155 MB of Ubuntu packages for Firefox and WebKit took
  6 min 44 s at 383 kB/s; the 36 MB for Chromium had taken under 1 s a minute
  before. The limit is now 60 minutes on GitHub's runners (50 until TICK-1538). Before the browser
  install, `scripts/ci/playwright-deps.sh` runs `apt-get update` and downloads those
  packages, upgrades included, with at most 3 tries of 90 s each. A stopped try keeps what it has. It only downloads, so
  stopping it cannot leave a half-installed package; Playwright then installs, and
  fetches whatever is missing.

**Measured for TICK-1890.** Run 52139260517 (PR #1524, docs only) hit the 20m
`go test` limit in `solo-server-2` with no test failing. Sample: 197
`integration-solo` jobs, 2026-12-16 to 12-27. Three hit the limit, all on
12-27: 52071316208 (`main`), 52092440754 and 52139260517. Two causes multiply:

| `internal/server` shards 1 / 2 / 3 | Tests | Fast runner | Slow runner |
|---|---|---|---|
| 2026-12-16 | 802 to 805 | 336 / 367 / 359 s (49687048132) | 700 / 805 / 715 s (49818464312) |
| 2026-12-27 | 1,029 to 1,034 | 511 / 512 / 567 s (52115720159) | 1,103 / 1,200 / 1,128 s (52139260517) |

- **Growth:** the three shards together grew about 50 % in 11 days on a fast
  runner. `records/pipeline` grew too, from 338 to 449 s. The first two timeouts
  came before #1515 and #1517 merged.
- **Runner speed:** a slow runner takes about 2.1 times as long. On 2026-12-27,
  19 of 61 runs had a shard at 1,000 s or more.
- **Fix:** the job runs on two runners (`matrix.half`, `NAVA_IT_PART=solo-1` and
  `solo-2`). `internal/server` has six shards: four on the first runner, two on
  the second with `groupsync` (two) and `records/pipeline` (now two). More
  shards on one runner would not help, since it is short of CPU (TICK-1228).
- **Limits:** unchanged. The alert line is back to the default 900 s.
- **Guards:** `TestSoloHalvesRunEveryShardOnce` fails when a shard is in
  neither half or in both. Each half gives `suiteran` the tests the other half
  runs (`-skip`), so an isolation suite that no shard was dealt fails in both
  halves (`TestSoloHalvesExpectEveryTestNotInTheOtherHalf`).
- **After:** in run 52156997823 the `internal/server` groups took 322 / 383 /
  335 / 324 s on the first runner and 329 / 328 s on the second, with
  `records/pipeline` at 291 / 276 s and `groupsync` at 115 / 135 s. The jobs took
  504 and 434 s. Neither was one of the slowest runners.
- **When a half is over the alert line again:** move shards between
  `solo_half_1` and `solo_half_2` in `scripts/ci/test-integration.sh`, or add a
  third half.

**Measured for TICK-1354.** Run 53165866834 (PR #1693) was cancelled at the 20
minutes of `integration` with no test failing. The `shared` chain was still
running after 16 min 54 s.

- **Cause:** `internal/ai/agent/adkhost`, new with S38, adds 194 s to that chain.
  The job had already taken 1,193 s on PR #1672, and 847 s on `main` without S38.
- **Fix:** `adkhost` is a solo group in the first half, beside four shards of
  `internal/server`: six clusters with the idle shared one. That half took 9 min
  26 s in the same run and has 28 minutes.

**lint without its cache (TICK-1890).** Run 52142652462 (PR #1509) hit the
20-minute limit 1,207 s in, during the last step, with every check passed.
Sample: 58 green `lint` jobs of 2026-12-27.

| Go and golangci-lint cache | Green jobs | Job time |
|---|---|---|
| Restored | 38 | 170 to 603 s |
| None found | 20 | 723 to 1,176 s |

- **Where the time goes:** in the cut-off run `go vet` took 97 s, `go vet` per
  build-tag set 494 s and golangci-lint 493 s, 90 % of the job.
- **Why there was no cache:** the repository is at GitHub's 10 GB cache limit
  (10.7 GB on 2026-12-27). One set of `main`'s Go caches is about 7.4 GB, 3.6 GB of
  it `unit`, and until TICK-1890 every push to `main` wrote a new set, so GitHub evicted entries that were
  still in use. The `lint` entry saved at 16:13 was gone at 16:26.
- **Fix:** the limit is 30 minutes, about 50 % above the slowest run. The
  evictions themselves are the second fix: "Go caches are saved once a day" below.

**Acceptance.** `integration` takes at most 80 % of its timeout on five
consecutive runs on `main`. With a 20-minute timeout that is 960 s; the last
ten green runs on `main` took 395 to 682 s. To read it:
`gh run list --workflow ci --branch main`, then each run's `integration` job
times (`gh api repos/<owner>/<repo>/actions/runs/<id>/jobs`).

**Stack case `s28_first_routed_record` (TICK-884).** A full-tier case of the
`stack` job: it runs on a full run (`ci:full`, the daily run, a manual run) and
is skipped on the smoke tier. It runs the Bruno folder `S28`. Most of that time
is spent waiting:

- **Onboarding and the requests:** about 15 s.
- **Group-sync placement (`S28.7`):** up to one `NAVA_GROUPSYNC_INTERVAL`. CI
  keeps the 5-minute default, so this wait is 0 to 300 s and is bounded at 360 s.
- **The route (`S28.12`):** the workflow's one-minute timer, about 60 s,
  bounded at 300 s.

Each call inside the two poll loops is also bounded at 15 s. Measured on a local
fresh stack with a 15 s interval (2026-11-15): 76 s. Expected in CI: 1.5 to
6.5 minutes. The bound is 11 minutes (360 s placement and 300 s route, plus the
requests), which fits inside the `stack` job's `timeout-minutes`. The
`stack` row above was measured before this case existed, so re-measure it at
the next budget review.

**Fast-run budget (TICK-652).** Baseline, the last green push to `main`
before TICK-652 (run 42579995367): 18 minutes, critical path `changes` (0.5)
→ `stack` (17.5); every other job done by minute 9; `integration` 7.5
minutes, of which the isolation suite about 1 and `test-integration-cleanup`
0.8. Expected on a fast run, from that run's step times (to be replaced by
the measured `ci:run` run on the TICK-652 pull request): `stack` about 10
minutes (set-up 1, `make image-ci` 5.5, stack up and smoke cases about 3,
teardown 0.5), `integration` about 5.5, so about 11 minutes end to end. A
full run stays at about 18. `timeout-minutes` is unchanged: a full run still
needs it.

Run ids: on `main`, 41261072764, 41257268224, 41254956177, 41248729699,
41225258899, 40832394612, 40826427934, 40824849251, 40823401408 and
40821579602. On the story branch, 41277164363, 41274001507, 41269677744,
41267094153, 41262361451, 41254059522 and 41212397695. Slowest: `stack`
1,474 s in 41277164363, `stack-db` 793 s in 41254956177, `stack-internal`
795 s in 41225258899. The cases column counts only runs with a single
`Stack cases` step (TICK-296), so it excludes the older `main` runs that
listed each case as its own step.

Why the image build doubled: the Actions cache was full. GitHub keeps 10 GB
per repository and evicts least recently used first. On 2026-11-01 the
repository held 17.9 GB. Of the image-layer blobs, 6.25 GB belonged to task
branches and 2.99 GB to pull requests; only 0.19 GB belonged to `main`. A
cache entry can be read only by its own ref, by pull requests into that ref,
and by every ref when it is on the default branch. So each task-branch or
pull-request write evicted layers that other refs needed and that nothing
would read again. The per-sha Go build caches, about 0.3 GB per job per run
written from every ref, added to the churn. In the slowest run (41277164363),
even the `useradd` and `go mod download` layers rebuilt, and seven `go build`
steps ran 360 to 440 s each in parallel.

What TICK-400 changed:

- Only `main` writes the Actions cache. `CACHE_WRITE` is `true` on a push,
  manual run or schedule on `main`, and false everywhere else. `make image-ci`
  sets `cache-to` only when `CACHE_WRITE=true`, and the Go caches are split
  into `actions/cache/restore` and `actions/cache/save`, with the save step
  gated on `CACHE_WRITE` (since TICK-1890 at most once a day, see "Go caches
  are saved once a day" below). Every other ref reads `main`'s entries, which stay
  warm. A story branch whose `go.sum` differs from `main` misses only the
  dependency layers, as it would have anyway.
- **Go caches are saved once a day (TICK-1890).** The key ends in the UTC day
  the `runner` job read (`cache_day`), and a job skips the save when that day's
  entry exists. With a key per commit every push to `main` wrote a new set of
  7.4 GB (`unit` 3.6, `integration` 1.3, `lint` 1.2, `temporal-server` 0.7,
  `stack` 0.3, `commit-check-budget` 0.2, `changes` 0.01; sizes of 2026-12-28,
  13 pushes on 2026-12-27), and GitHub evicted entries still in use.
  **The total stays at the 10 GB limit:** 10.7 GB at 20:10 UTC on 2026-12-28.
  Next to the one Go set that is 2.4 GB of image layers and about 1 GB of npm,
  tool, `story-branches` and per-pull-request caches. The daily full run wrote
  2.0 GB of those layers, because it builds the real Dockerfiles; the thin
  builds after it read only about 0.1 GB of layers. So GitHub still evicts, least
  recently used first. The day's Go entries are read by most runs and stayed:
  all seven were there at 20:10, `lint`'s from 03:50. For a while after the
  day's first save the previous day's set competes too; it is the least
  recently used. A changed `go.sum` or
  `go.mod` starts a new set the same day: a new Go version can leave `go.sum` as
  it was, and the old build cache is useless to it.
  `story-branches` (12 MB) keeps a key per commit.
  The price is a cache up to a day old. Green jobs of 2026-12-27, by Go files
  changed since the cache they restored was saved (a day of pushes to `main`
  changed 105 to 258 on busy days):

  | Job | Under 10 files | 30 to 79 | 80 to 199 | No cache |
  |---|---|---|---|---|
  | `lint` | 263 s (37 jobs) | 545 s (11) | 352 and 536 s (2) | 880 s (20) |
  | `unit` | 558 s (24) | 716 s (11) | 646 s (4) | none seen |
  | `integration` | 612 s (24) | 651 s (12) | 563 s (3) | none seen |

  Medians, on mixed runner speeds. `TestGoCachesAreSavedOnceADay` keeps the rule.

  `lint` on 2026-12-28, the first day with daily saves: all 67 green jobs that
  started after the entry was saved restored it, and took 167 to 689 s (median
  385). By changed Go files: 270 s under 10 (14 jobs), 402 s at 30 to 79 (45),
  518 s at 80 to 199 (7); one job's count is unknown. The three jobs before the
  entry existed took 644 to 913 s.
- `stack` goes to 35 minutes. Its cold-cache worst case adds the worst steps
  seen: build 760 s, stack up 47 s, cases 720 s, set-up, reports, teardown
  and post steps about 70 s, total about 1,600 s (27 min). 35 minutes leaves
  about 30 % above that. A real hang still ends within 35 minutes.
- `stack-db` and `stack-internal` stay at 25. Their cold-cache worst case is
  about 900 s (15 min), so 25 leaves more than 60 % above it. (Both jobs were
  merged into `stack` by TICK-563, below.)

**TICK-563: one image build per run.** `stack-db` and `stack-internal`
spent 4 to 6 minutes building images for 1 to 2 minutes of cases (5 green
TICK-** push runs, 2026-11-04: 41874581809, 41871127841, 41865720864,
41858761212, 41837359412; image build 4.0 to 5.9 min in every stack job). Two
ways to build once were compared on billed minutes (GitHub bills each job
rounded up to the whole minute):

| Option | `stack`-family billed minutes per run |
|---|---|
| Before: three jobs, three builds | 34 (18 + 8 + 8, run 41874581809) |
| `images` job, `docker save \| zstd` artifact, three loading jobs | about 32 (images about 9: set-up, build, save and upload of every image; each stack job adds download and `docker load`) |
| Merge into `stack`, phases in turn (chosen) | about 21 (18 + 1 for a second stack up and the stack-db cases + 1 to 2 for the overlay) |

Merging also adds no artifact or cache storage, and the Actions cache was
already over its 10 GB. The cost is wall clock: `stack`, already the longest
job, grows by about 3 minutes. Its `timeout-minutes` goes from 35 to 40: the
TICK-400 cold-cache worst case (about 1,600 s) plus the two extra phases (two
stack starts at 47 s, cases at 55 s and the overlay at about 60 s, teardowns)
is about 1,850 s (31 min), and 40 keeps about 30 % above it, as TICK-400 did.
The measured run of this change is in its PR description. TICK-1472 raised it to
50 ("Measured for TICK-1472" above).

Revisit when:

- a green `stack` run exceeds 32 minutes: split the `stack` cases across two
  jobs (done, TICK-1979), or move `make image-ci` into its own job that hands
  the images to them as an artifact;
- the image build on a `main` run stays under 4 minutes: lower `stack` back
  towards 25;
- the `stack` cases alone pass 15 minutes. They grew from about 600 s to about
  720 s between the 2026-10-29 and 2026-11-01 runs.

Containers: `scripts/ci/test-integration.sh` owns, on a private network, one
shared PostgreSQL with the two PgBouncers of the load test (T06,
`docs/quality/pgbouncer-load.md`) in front of it, plus `DBTEST_SHARDS` (default
3) more clusters for dbtest, and removes them on exit, Ctrl-C or TERM. Every
container a Go test starts itself is removed in `t.Cleanup`.

Leftovers (TICK-185): the integration and isolation scripts never `exec` their
last command, since `exec` drops the EXIT trap; until TICK-185 every
`make test-integration ARGS=...` run left its cluster, PgBouncers and network
running, and 23 such networks on the shared host exhausted Docker's address
pools. They run each long `go` command in the background and wait for it, so
INT or TERM sent to the script alone reaches the trap at once and stops them.
`make test-integration-cleanup` (in `ci-integration` and its own `ci.yml`
step, as TICK-224) checks that an `ARGS` run and a TERM part way leave nothing
named for the run (`NAVA_IT_ID`, default the shell's pid plus a random suffix), that a run beside a TERM-stopped one still passes, and that a cluster removed under a run fails it at once (TICK-182). SIGKILL, or a host killing
the whole process tree, still skips the trap: `make reap-integration`
(`task reap:integration`, `tools/ci/itreap`) removes `nava-it-*` and
`nava-iso-*` containers and networks older than `REAP_OLDER` (default `6h`),
matching only the scripts' exact name forms and skipping anything with a
compose project label, so `nava`, `nava-<id>` and a run in progress are never
touched. `REAP_DRY=1` lists without removing. Image tags come
from `docs/pins.md`: the script exports the `postgres` row as
`NAVA_TEST_PG_IMAGE` and starts the `edoburu/pgbouncer` row. Every cluster runs
with `fsync`, `synchronous_commit` and `full_page_writes` off: they are thrown
away. The dev compose file sets them for its Postgres since TICK-166; the
production files never do (TICK-153 O1).

Four kinds of group run at once (TICK-153 O3, TICK-1021): dbtest's top-level
tests, dealt round-robin over the shard clusters, one `go test -run` each; each
`NAVA_IT_SOLO` entry `<package>[:<n>]` (default `./internal/server:3
./internal/groupsync:2 ./internal/records/pipeline:1
./internal/ai/agent/adkhost:1`, TICK-1199, TICK-1228, TICK-1354; in CI the job `integration-solo`, `NAVA_IT_PART=solo-1` and
`solo-2` with more shards, TICK-1890, while
`integration` runs the rest with `NAVA_IT_PART=rest`) as `<n>` (else
`NAVA_IT_SOLO_SHARDS`, default 2) `go test -run` shards, its
top-level tests dealt round-robin, each shard on a cluster of its own
(`[solo-server-1]`, `[solo-server-2]`, `[solo-groupsync-1]`,
`[solo-groupsync-2]`); the other packages that use the shared cluster
(`pooltest`, `tenancy` and the rest, `-p 1`, since they
create the same role); and the packages that use none (`health`, which starts
its own container). A solo package that reads `NAVA_TEST_PGBOUNCER_URL` gets a
pooled PgBouncer of its own in front of each of its clusters
(`nava-it-pgb-pooled-<id>-s<n>`); the noprep PgBouncer fronts the shared
cluster only, so a package that reads it cannot go solo. A solo package that
has no integration tests fails the run.

**Why `internal/server` runs alone (TICK-1021).** The shared group was the
critical path. On run 44760743332 (800 s job, the slowest green of 69) it took
696 s one package after another: `internal/server` 348 s,
`internal/records/pipeline` 130 s, the rest under 45 s each. The dbtest shards
were done after 145 s (97 to 139 s per shard), so dbtest was never the long
pole. With `internal/server` on its own cluster (`ci:full` run 44771237892,
PR #802): `[solo-server]` 293 s, the shared group 309 s, dbtest shards 87 to
126 s; tests done after 335 s, the step 339 s against 755 s, the job 6 min
31 s against 13 min 20 s. The script lists dbtest's tests first and fails unless the
shards ran every one of them. Extra arguments (`ARGS=-run ...`) run every
package one after another on the shared cluster, as before.

**Why `internal/server` is sharded (TICK-1102).** One process of the package
took 277 s on run 45024439126 attempt 1 and passed 480 s with 353 of 591 tests
done on attempt 2, same head (`8dd60760`): the runner's 2x swing was larger
than the headroom under the 8m `-timeout`, and the panic landed on whichever
test was running. No new slow test caused it. Two shards, each with its own
8m, halve the package time without raising any limit; the two slowest tests
(`TestOneGroupACLOnTheTICK1049Shape`, 31 to 57 s, the CI gate for TICK-1084,
and `TestPublishFieldIndexRefusalsWriteNothing`) fall on different shards.
After the run the script fails unless the shards ran every top-level test
exactly once, and logs each shard's package time against the timeout
(`solo-server-1: package time <seconds>s of 8m`).

**Integration timeout and the log (TICK-225).** Every `go test` in the script
runs with `-timeout 14m` (6m until TICK-1021: `internal/server` took 348 s on
run 44760743332, 12 s from the panic; 8m until TICK-1100: run 45012776252 ran
1.57x slower on westus2 runners and timed out twice with no test failing; 11m
until TICK-1451: the same solo groups took 345 to 632 s by runner speed alone,
and run 48427996186 hit 11m with no test failing), against the job's
`timeout-minutes: 20`; `integration-solo` has 20m and 28 (TICK-1472). When green runs of the slowest package on a fast runner
go over about 460 s, split the package instead of raising it again;
the numbers below are TICK-225's, when the job had 10. A green run
starts its tests about 2 minutes into the job (set-up 17 s, clusters and test
compile 85 to 100 s) and they take under a minute, so 6 minutes is several
times the need and still ends, dump printed, before GitHub cancels the step at
10. Without it, Go's default `-timeout` of 10m equalled the job limit, GitHub
cancelled first and the log was empty (PR #113, run 40276586007). A later
`-timeout` in `ARGS` overrides it. Each group's output streams to the log as
it arrives, every line prefixed with the group (`[dbtest-1]`, `[shared]`,
`[own]`, `[solo-server-1]`, by `tools/ci/testlog`), so even a cancelled step shows it; at the end
suiteran repeats, per group, the package results and the output of every
failed test, then the `dbtest: N of M` check and the failed-group summary.

Reading a timeout dump: search the job log for `panic: test timed out`. The
lines after it, under the same `[group]` prefix, list the test or tests
`running` with how long each ran; that is the stuck test. Then the goroutine
dump: find the goroutine whose stack goes through that test's function, and
the frame above it (a `pgx` query, a channel receive, `time.Sleep`) is where it
waits. The package then fails as `FAIL <package> 8m0.0s`, and the group is
named in `integration: failed groups:`.

Inside dbtest, `migratedCluster` copies each manifest database from a template
taken after the first real db-roles and migrator run in the process
(`CREATE DATABASE ... TEMPLATE`, TICK-153 O2), and gives the copy its grants
again. It copies only while every role, membership and role setting is still
byte for byte what it was when the templates were taken, and falls back to the
full rebuild otherwise; `TestMigratedClusterMatchesFreshRun` proves a copy
matches a real run. Tests of db-roles or of a migrator run from scratch
(`roles_test.go`, `d28_test.go`, and the migrate tests that read the run's own
result) still call `freshCluster`.

**govulncheck once a day per dependency set (TICK-153 D2).** `make
vulncheck-ci` (`scripts/ci/vulncheck.sh`) scans the root module and
`temporal-server/` at the same time. A module is skipped when a scan of its
current `go.mod` and `go.sum`, with the same Go and govulncheck versions,
already passed on this host today (a stamp under `$(go env GOCACHE)/nava-vulncheck`).
So a dependency change is always scanned, and the first CI run of each day
scans both modules for new advisories (ADR-001-A1's R7 trigger). The trade-off,
accepted in D2: a code-only change that starts calling an already-listed
vulnerable symbol is caught by the next day's first run, not the same run.
`VULNCHECK=all make vulncheck-ci` scans regardless; `make vulncheck` and
`make vulncheck-temporal-server` always scan, and the `govulncheck` workflow
calls those (TICK-641). The stamps apply to local `make ci-lint` only.

**One race-detector run per host (TICK-153 D3).** `make test` and `task test`
run `go test -race` through `tools/ci/racelock`, which holds a listener on
`127.0.0.1:47613` (`NAVA_RACE_LOCK_PORT`) while the command runs. A second run
on the host, from any checkout or agent, waits and says so every 30 s; the OS
releases the lock when the holder exits or is killed, so there is no stale
lock. `NAVA_RACE_LOCK=off` skips it.

## Isolation job and Bruno CLI (TICK-1003)

**Isolation job.** On a full run the isolation suite, `test-ci-isolated-down`
and `test-integration-cleanup` were the tail of the `integration` job. With
them, a full run took 9.5 to 14 minutes against its 15-minute bound and was
cancelled with every test green (runs 44604840061 attempts 1 and 2,
44634136748 attempt 2, 44641187163). They now run in an `isolation` job of
their own, in parallel with `integration`; the `integration` job always sets
`ISOLATION=0`. Option (b), a larger bound on a full run, was not taken: the
two jobs then run one after the other, and a full run would wait about 3
minutes longer for a job that has no reason to wait.

- **When:** whenever `integration` runs and `needs.changes.outputs.full` is
  true: a full run, or any pull request into a `TICK-*` story branch with no
  label (TICK-1031). The output is the `full=` line `make ci-stages` writes
  from the stages step's `CI_FULL`, which carries the story-branch rule. It
  was `env.CI_FULL` until TICK-1031, which lacks that rule, so #801 and #805
  merged into S31 with the suite skipped. `make check-ci-steps` fails if the
  output is wired to anything but `steps.stages.outputs.full`.
- **full-suite:** `make check-full-suite` accepts a skipped isolation only
  when `FULL=false` (`TestFullSuiteIsolation` in `tools/ci/cichanged`). On a
  story-branch pull request `FULL` is always true now, so a skip there is red.
- **main-red and self-hosted-cleanup:** both `need` the job.
- **Locally:** unchanged. `make ci-integration` (and so `make ci`) still runs
  the suite after `test-integration`, because `ISOLATION` defaults to 1.

**I5 budget.** `i5Budget` (`internal/tenancy/isolation`) was 60 s, and no
plan row gives that figure. The format-2 row took 48.8 s and 66.5 s on two
attempts of one commit (run 44634136748), so it failed a green change. The
budget is now 120 s, which is 80 % over the slowest run seen. It still fails
on a hang or a many-fold slowdown, and the row's detail still reports the
time.

**Bruno CLI.** `docs/acceptance/guide/tools/api-test.sh` used to run
`npx @usebruno/cli@<version>`. The CLI version was pinned, but npx resolved
its dependency tree from the registry on every run. In run 44604840061 it
fetched `flow-estree-0.341.0.tgz` 32 s after that version was published, got
a 404, and `s8_entity_types` failed. The CLI now comes from
`tools/bruno/package.json`, which holds the version (the single source of
truth), and from `tools/bruno/package-lock.json`, which locks every transitive
dependency with its integrity hash:

- **Install:** `make bruno-cli` runs `tools/bruno/install.sh`, which runs
  `npm ci --ignore-scripts` into `tools/bruno/node_modules` (git-ignored). If
  the stamp file already matches the lockfile, it does nothing.
- **CI:** the `stack` job runs `make bruno-cli` once, before any case. The npm
  cache key covers this lockfile.
- **Laptop:** `api-test.sh` calls the same script, so the first local run
  installs the CLI and later runs reuse it.
- **Not covered:** a lockfile entry that the registry stops serving fails the
  install. That is the failure we want: the lockfile gets bumped, rather than
  a silent new tree.

**Bumping the Bruno CLI (manual; the repository has no Dependabot or
Renovate).**

1. Edit the version in `tools/bruno/package.json`.
2. In `tools/bruno`, run `npm install --package-lock-only --ignore-scripts`.
3. Keep `--ignore-scripts` in `install.sh`. `protobufjs` has an install
   script (a postinstall version check), and nothing in the tree should run
   at install time (TICK-1014 finding 2). List the packages with an install
   script in the new lock (`"hasInstallScript": true`). If one besides
   `protobufjs` appears, check that the CLI works without its script.
4. Commit both files, then run `ci:full`: the Bruno folders run in the full
   tier.

## Risks and the layer that covers them

| Risk (by impact) | Layer |
| --- | --- |
| A failing integration test does not fail the PR | Canary `TestCICanary` (`NAVA_CI_CANARY=fail`). Under `CI`, the health integration test fails instead of skipping when Docker is missing |
| A forbidden or unpinned module or image gets in | `check-pins` (fixture tests in `tools/ci/checkpins`) |
| Taskfile and Makefile drift apart, so local runs differ from CI | `check-taskfile` (drift fixture in `tools/ci/checktaskfile`) |
| `api/api.gen.go` is stale against `api/openapi.yaml` (TICK-281: a 422 response in the spec since #130 was never generated) | `check-generate` in the lint job: `go generate ./api/... && git diff --exit-code -- api/`. Fix: `make generate` and commit |
| The acceptance guide is stale against its sources: `api/errors.yaml` gains a code and `bruno/lib/nava.js` `REGISTERED` is not rebuilt, so Bruno passes a body with an unregistered code (TICK-346 review, TICK-391) | `check-guide` in the lint job: `sh scripts/ci/guide-generated.sh` reruns `build.py`, then `git diff --exit-code` on `docs/acceptance/guide/` plus untracked files, and compares the kit zip by member names and bytes (`scripts/ci/zipsame.py`; `build.py` fixes entry times and modes, and deflate output can differ between zlib builds). Fix: `python -I docs/acceptance/guide/build/build.py` and commit |
| A suite or report upload drops out of `ci.yml` and CI stays green because it never ran (TICK-281: an API upload of `ci.yml` lost `make identity-attacks` and the `ci5-report` upload) | `check-ci-steps` in the lint job (`tools/ci/cisteps`): every step in `tools/ci/cisteps/required.yaml`, the one list, must be in its job, not `if: false`, not `continue-on-error`, and a report upload must keep `if-no-files-found: error`. Edit fixtures in `TestEditsFail`; `TestDroppingAnyRequiredStepFails` deletes each listed step from the real `ci.yml` and expects exactly that failure |
| A story's work never reaches `main`: its story branch gets task PRs after the story PR squash-merged (S5: #251, #252, #255), or the story is closed with no PR to `main` at all (S6, TICK-48), and CI on `main` stays green because the work is not there to test (TICK-286) | `story-branches` job, `make check-story-branches` (`tools/ci/storybranches`, TICK-322), below. Rules in `TestMilestone1Replay` and its neighbours; the tree comparison against a real squash merge in `TestLandedSquashMerge` |
| A build-tagged test file stops compiling and CI stays green, because `go vet` and `go test` build untagged files only and the tagged suites run only in the stack jobs (TICK-286 finding 4: a duplicate `onboardPostRaw` behind `identitystack && acceptance` on `main`) | `vet-tags` in the lint job (`tools/ci/buildtags`, TICK-320): finds every module (each `go.mod` outside `testdata`), reads every `//go:build` line, takes for each file every minimal set of custom tags that builds it (one for `a && b`, one per side of `a || b`; GOOS, GOARCH and `go1.N` take their linux/amd64 values), and runs `go vet -tags <set> ./...` in the module once per distinct set, so a new tag or module is covered with no edit. A file with more than 16 custom tags fails the step instead of being skipped. `TestBrokenTaggedFileFails` vets a fixture whose `stacktag && accept` test redeclares a `stacktag` helper and expects exactly that set to fail; `TestRepositoryCoversTheAcceptanceTag` keeps the `acceptance,identitystack` set discovered. Tags are never combined beyond what one file needs, so two tags no file uses together are not built together |
| A security-path change goes without the D-P10 review | `review-paths` prints the summary lines on every PR (fixture: a PR touching `db/`) |
| A registered isolation suite runs zero tests and CI stays green (a `TestMain` exiting before `m.Run`, a step dropping `-tags`) | `tools/ci/suiteran` (TICK-230) wraps `go test -json` in `test`, `temporal-server-test`, `test-integration`, `isolation`, `stack-test-identity` and `stack-test-sdk`: every `cto_signoff.isolation_tests` file whose package ran and whose build constraints hold for the step's `-tags` must have at least one of its tests pass or fail. Fixtures in `tools/ci/suiteran/testdata/fixture`; `TestEveryRegisteredSuiteHasACheckedStep` fails when a registered suite has no step whose `-tags` builds it |
| An integration test hangs and the cancelled job's log is empty, so nobody can tell which test | `go test -timeout 14m` in `test-integration.sh` (below the job's 20 minutes; 20m of 28 in `integration-solo`; 11m until TICK-1451, 8m until TICK-1100, 6m and 10 until TICK-1021) and the groups' output streamed through `tools/ci/testlog` (TICK-225). Unit tests in `tools/ci/testlog`; the hang itself was proven once on a throwaway PR (not merged) |
| A shallow clone passes `check-openapi` with nothing to compare against | `check-openapi` fails when `BASE` is missing |
| A merge to `main` during a PR's run makes `check-openapi` report a removal the PR never made (run 45917518839) | `check-openapi.sh` uses `HEAD^1` on `pull_request`, or the merge-base with `BASE` when HEAD is the PR tip; `test-check-openapi-base` |
| A change to `nava.interpreter` breaks determinism, so runs already in flight fail on their next workflow task after a deploy (Epic 09 AC2) | The replay gate in the `unit` job (`make test`), below: `TestReplayRecordedHistories` replays every history under `internal/workflow/testdata/histories/`; `TestHistoriesAppendOnly` keeps the ones on `main` unchanged; `TestHistoriesHoldReferencesOnly` keeps them references only (ADR-001 R1) |
| A branch's migration merges with a version older than one already on `main`, so fresh CI databases and deployed ones migrate in different orders | `TestNewMigrationsLaterThanBase` in `db/` (TICK-299), in the `unit` job with `BASE=origin/main` for every event, also pull requests into a story branch (TICK-309), and full history: fails naming each added migration, its version and `main`'s newest version. Skips locally unless `BASE` is set. Rule: `db/migrations/README.md` |
| A transient registry fault during an image pull fails `integration` with no code fault (run 46254684660) | `scripts/ci/pull-images.sh`: bounded retry, then exit 3 naming registry and image. Tests in `tools/ci/pullimages` (TICK-1233), "Image pulls" below |
| pgx's prepared-statement cache breaks through PgBouncer in transaction mode | `internal/db/pooltest` (T06): 50 clients, 10k statements, zero errors; a second PgBouncer with `max_prepared_statements = 0` must fail |
| nava-core goes ready without PostgreSQL | compose healthcheck on `/readyz`, plus the `dependencies` case (200 with Keycloak stopped) |

## Deliberately not covered

- **A suite dropped by editing the step itself.** suiteran trusts the step's own `-tags` and package list. Removing both `-tags`, narrowing the packages, adding a `-run` filter or removing the suiteran call passes the check, so each of those is an edit to `.github/`, the `Makefile` or `scripts/ci/`, all on the `security` list in `review-paths.yaml` (`TestCIScriptsAreSecurityPaths` in `tools/ci/reviewpaths` pins the two scripts). Extra `ARGS` to `make test-integration` or `make isolation` skip the check, since a `-run` filter leaves suites out on purpose; CI never sets `ARGS`.
- **A hang in the isolation suite.** `scripts/ci/isolation.sh` keeps Go's default `-timeout` of 10m inside the `isolation` job's 15 (TICK-1003), so Go's dump comes first only when set-up and the build take under 5 minutes. Its output does stream (suiteran prints as it reads), so the log shows how far it got. Follow-up, not in TICK-225's scope.
- **testcontainers-go.** Approved, not adopted (decision log, 2026-10-19). The integration tests start a pinned container through the docker CLI, the way T03 and T04 built them.

## Changing nava.interpreter (replay gate, P3-23)

`nava.interpreter` (`internal/workflow/interp`) is replayed against recorded
histories on every `make test` (PLAN-003 D-3-17, TICK-350). The replayer needs
no server, so the gate is an ordinary unit test in the `unit` job; `ci.yml`
has no step for it. A history-only change runs every stage (`cichanged` has no
rule for `internal/workflow/testdata/`), so the gate always runs.

| Test (`internal/workflow/interp`) | Fails when |
| --- | --- |
| `TestReplayRecordedHistories` | a recorded history no longer replays: the change alters the commands a run already produced (non-determinism) |
| `TestReplayAcceptanceHistories` | a history that an acceptance kit exported from a real stack (`docs/acceptance/*/history-*.json`, listed in `wantAcceptanceHistories`) no longer replays, is missing or is not listed (TICK-1346) |
| `TestFailedHistoriesNeedTheirGetVersion` | `failed-apply.json` or `failed-next.json` no longer replays, or replays even without the `GetVersion` around the close of a failed run (ADR-024 CI-6) |
| `TestHistorySetRequired` + the set check in every gate test | a history in `wantHistories` is missing, the directory holds fewer, or a file is not listed. An empty glob is never green |
| `TestReplayCatchesNonDeterminism` | a deliberate non-deterministic change (an extra activity before the timer) replays green, so the gate would miss one |
| `TestReplayGetVersionKeepsHistoriesGreen` | the same change behind `workflow.GetVersion` fails replay |
| `TestHistoriesAppendOnly` | a history on `main` (`BASE=origin/main`, as for migrations) was changed, or deleted without a tombstone in `retired-histories.json` that names its blob on `main`, a `DefaultVersion` arm `main` had, the call kept with `minSupported` raised, and a replay failing with that change id's TMPRL1100 (RFC-007 R-1 to R-8, rule (c) below). Skips without `BASE`. `TestAppendOnlyCheck` proves each rule on a scratch repository |
| `TestHistoriesHoldReferencesOnly` | a payload in a history is not the start payload (`outbox.Delivery` with `{definition_version_id, record_id}`, or the continue-as-new `RunInput` carrying it with UUID-only refs), a signal delivery (`{signal}`), a `workerguard.Directive`, a UUID-only object or an empty result; or a header other than a UUID `nava-tenant`. `TestR1WalkCatchesRecordData` plants a record field in each kind of payload |

The histories cover every step type (timer, condition both ways, branch on
both cases and the default, wait_signal, update_record, end), the signal path
(with a foreign signal and a redelivery dropped), the timeout path and a
continue-as-new chain that carries a pending signal into the next run.
`held.json` is a run of a suspended tenant, held at `NextStep` and twice at
`ApplyStep` (TICK-1490).

**Recording.** `make workflow-record-histories` (`make/workflow.mk`) is a
developer target, never a CI step. It starts a Temporal dev server
(`testsuite.StartDevServer`; `NAVA_TEMPORAL_CLI=<path>` uses a local `temporal`
CLI), runs the scenarios in `record_histories_test.go` (build tag
`recordhistories`) behind the worker guard and the Propagator, and writes the
missing files only. Add a scenario there, record, and add its file names to
`wantHistories` in `replay_test.go`.

**Shipping a change that the gate rejects.** Never re-record or edit a history
that is on `main`. Either:

1. **`workflow.GetVersion`**: put the new command order behind
   `v := workflow.GetVersion(ctx, "<change-id>", workflow.DefaultVersion, 1)`,
   keep the old order for `DefaultVersion`, record a new history that takes the
   new branch, and add it to `wantHistories`. Old histories replay down the old
   branch; the new one pins the new branch. The call is never deleted; retiring
   its old arm is rule (c). Or
2. **a new workflow type** (`nava.interpreter.v2`): register it beside the old
   one through a D9 policy PR (the Temporal authorizer allow-list,
   `temporal-server/authz`), start new runs on it, and keep the old type and
   its histories until its runs have drained.

Worker Versioning is not an option (D-3-17): a versioned poll is denied
(`checkUnversioned`, `temporal-server/authz/authorizer.go`), and the
versioning-rule calls are denied to every platform identity (`policy.go`);
allowing them is an ADR-001 amendment.

**Deploy rules** (Technical Architect, TICK-363):

- **(a)** For any change that needs `GetVersion`, stop the old interpreter
  workers before the new ones start. An old worker that picks up a task of a
  run the new code already advanced would replay it against the old code and
  fail it.
- **(b)** Never roll back across a recorded `GetVersion`. Runs that recorded
  the new version's marker cannot replay on code without the branch; fix
  forward instead.
- **(c)** Retire a `GetVersion` change's old arm **only by raising its `minSupported`** above `workflow.DefaultVersion` and deleting the `DefaultVersion` code. **Never delete the `GetVersion` call**: kept, it makes any old run that is still open fail on TMPRL1100 and block, where a deleted call lets it run the new arm silently. Do this only when an Operator `ListWorkflowExecutions` query (`WorkflowType = 'nava.interpreter' AND ExecutionStatus = 'Running' AND StartTime < '<T>'`, where `T` is the completion of the latest interpreter-worker deploy that introduced the change) returns nothing. Run the query after the Technical Architect approves the PR. Run it again if a `nava.interpreter` reset or an interpreter-worker deploy or rollback happens before the merge.
  **Retiring the histories this breaks.** In the same PR, delete each history that now fails replay with `TMPRL1100 … removed support of version -1 … "<change_id>"` from `histories/` and from `wantHistories`, and append one entry per file (`history`, `blob` on main, `change_id`, `issue`) to `internal/workflow/testdata/retired-histories.json`. `TestHistoriesAppendOnly` checks the tombstone, the kept call and the replay failure (RFC-007, D-3-25). The evidence goes on the `issue`. Only the human owner merges a PR that touches the manifest ("MergePr" label); agents never do.
  If an old run was missed and blocks after the deploy, fix forward: lower `minSupported` back to `DefaultVersion`, restore the arm, and redeploy.

## Run it

```sh
make tools        # once
make ci           # all four stages
make ci-lint      # or one stage
NAVA_CI_CANARY=fail make test-integration ARGS="-run TestCICanary"   # canary, must fail
make ci-isolated ID=pr-57   # all four stages at once, on a stack of its own (below)
make ci-changed ID=pr-57    # only the stages the change against origin/main needs
make reap-integration REAP_DRY=1   # integration leftovers older than 6h; drop REAP_DRY to remove
```

`make ci-changed` (`task ci:changed`, TICK-153 O7) asks `tools/ci/cichanged`
which stages the files changed since the merge base with `BASE` need,
uncommitted and untracked files included, and runs `ci-isolated` with them.
Every change runs `ci-lint`. Documentation (`.md` and `.html` outside a Go
package and outside `testdata`) runs nothing else; any other file under
`docs/` runs all four, since tests read some of them. A Go package's files add
`ci-unit`, plus `ci-integration` when an integration test depends on the
package and `ci-stack` when an image or a stack test does (`go list -deps`)
and the package is a stack trigger (TICK-652, `stackTriggers` in
`tools/ci/cichanged/main.go`): a command under `cmd/`, the migrations and
database bootstrap (`db`, `internal/db/{migrate,roles,grants}`), the
configuration (`internal/platform/config`), the Keycloak adapter
(`internal/identity/keycloak`), or a stack suite (`internal/temporalstack`,
`internal/identitystack`, `internal/workerstack`, the CI-5 and CI-6 report
tools). Any other Go package, plain logic that `unit` and `integration`
already cover, no longer starts `stack`; its stack cases run on the next full
run (AR-TICK-652-01).
Compose and `deploy/` files add `ci-unit` (unit tests read the compose and
collector files) and `ci-stack`; the integration script adds `ci-integration`.
`go.mod`, `go.sum`, `docs/pins.md`, the Makefile, and any file no rule knows
run all four. A renamed file counts at both paths (`git diff --no-renames`).
`go run ./tools/ci/cichanged -v` prints the reason for each file. Whether a
`ci-changed` run can replace the full pipeline as a PR's final gate (D5) was
settled by the human on 2026-10-25 (decision log): it can.

### In GitHub

**Triggers (TICK-563, TICK-652).** The workflow runs on a push to `main`, on
a pull request (`opened`, `synchronize`, `reopened`, `labeled`), by hand
(`workflow_dispatch`) and on two schedules: every 6 hours (`23 */6 * * *`,
`story-branches` only) and daily (`41 2 * * *`, the full run on `main`). A
push to a task or story branch starts no run: TICK-563 removed `TICK-**` from
`on.push.branches` (it was added by TICK-289), for Actions cost.

| Event | Jobs that run | Suites |
| --- | --- | --- |
| pull request into a `TICK-*` story branch (a task PR), no `ci:full` | every job and every stack-case area (`CI_FULL=1` in `make ci-stages`, TICK-638) but `temporal-server`, which runs only when the diff from the story branch touched its inputs (TICK-695), then `full-suite`, which fails unless every suite job succeeded (a `temporal-server` skipped for an unchanged module counts as success) | fast |
| any other pull request with neither `ci:run` nor `ci:full` | `changes`, `lint`, `story-branches` (`make ci-stages` with `CI_LINT_ONLY=1` sets every stage false) | none |
| pull request with `ci:run` (added, or already there on a later push) | `changes`, `lint`, `story-branches` and the jobs its change needs (table below); `stack` skips the cases of untouched areas (below) | fast |
| pull request with `ci:full` (any base) | every job and every area | full |
| `labeled` with any label but `ci:run` or `ci:full` | none: every job's `if:` skips it (`full-suite` too), and the run has a concurrency group of its own so it never cancels the real one | none |
| push to `main` | the jobs its diff since `github.event.before` needs, `main-red` on failure; a zero or unknown `before` (new ref, force push) runs every job (`CI_ALL=1`) | fast |
| daily schedule on `main` | every job and area, real images (`CI_ALL=1`), `main-red` on failure | full |
| manual run | every job and area; on `main` also real images (`CI_ALL=1`) | full |
| 6-hourly schedule | `story-branches` only | none |

**Fast and full runs (TICK-652).** Pull request CI ran the slow,
security-focused suites on every labelled push: the last green push to `main`
took 18 minutes, 17.5 of them on the `stack` critical path (image build 5.5,
stack cases 8, `stack-db` 0.7, `stack-internal` 0.7). A run is now either fast
or full. The workflow-level env `CI_FULL` is `true` on a full run: the daily
schedule, a manual run, or a pull request labelled `ci:full`. Job-level `if:`
cannot read `env`, so the daily cron string is repeated where a job needs it
(the comment `DAILY CRON` in `ci.yml` lists every copy).

| Suite | Fast run | Full run |
| --- | --- | --- |
| `lint`, `unit`, `temporal-server`, `commit-check-budget`, `coverage` | as the diff needs | every job |
| `integration`: integration tests and the coverage profile | yes | yes |
| `isolation` job: isolation suite (CI-2) and `isolation-report` | push to `main`: no (job skipped); pull request with `ci:run`: yes (TICK-1146) | yes |
| `isolation-not-needed` job: the required `isolation` check without the suite | pull request with a docs-only diff (`docs_only=true`) and no `ci:run`, `ci:full` or story-branch base (TICK-1193, AR-TICK-1193-01) | no |
| `isolation` job: `test-ci-isolated-down`, `test-integration-cleanup` | as the suite | yes |
| `stack` phase 1: `tier=smoke` cases | yes, by area | yes, every area |
| `stack` phase 1: every other case (CI-5 `identity_attacks`, CI-6 and CI-7 `sdk`, `temporal_custody`, `temporal_handshake`, `temporal_isolation`, `temporal_operator_reach`, `onboard`, `demo_outbox`, `s8_entity_types`, `s9_records`, `s14_*`, `keycloak_restart`, `trace`, `logs`, `redact`, `interpreter`, `pgbouncer`) and the `ci5-report` and `ci6-report` uploads | no (`STACK_TIER=smoke`) | yes (`STACK_TIER=all`) |
| `stack-stories`: `console_e2e`, `s22_s29_acceptance`, `s78_date_triggers`, `s87_workflow_builder`, `s88_workflow_retry`, `s89_workflow_runs`, `s90_workflow_drafts` | no (job skipped) | yes |
| `stack` phase 2 (`stack-db`: `dbroles`, `hba`, `idempotent`) | no | yes |
| `stack` phase 3 (`stack-internal`: the internal overlay) | no | yes |

The smoke tier (`tier=smoke` in the case header, `run-cases.sh`) is
`healthy`, `smoke`, `temporal`, `temporal_env`, `temporal_health`, `identity`, `worker` and
`dependencies`: the stack comes up within its budget, `nava-core` answers on
the compose network with Postgres, Keycloak and Temporal ok, the realm and
the Keycloak adapter work, and `nava-worker` runs a workflow. Measured in the
stack log of main run 42579995367 (2026-11-09): `healthy` 10 s, the parallel
group about 18 s, `worker` 77 s, `dependencies` 13 s; about 2 minutes of
cases against 8.7 for the full tier. TICK-652 proposed `onboard` for the
smoke tier too; it is left out because it took 150 s, longer than the rest of
the tier together. Add it back with `tier=smoke` in `cases/onboard.sh` (and
in `TestRealSmokeTier`) if onboarding regressions matter more than those 2.5
minutes. `temporal` (Temporal and Keycloak own their databases: three psql queries,
read-only) was not in the proposal and is in the tier as a cheap check that
the stack's databases exist. Without `STACK_TIER` (locally) every case runs.

The operator compose profile (`temporal-ui`, `openobserve`, `prometheus`)
follows the selected cases (TICK-696). A case that needs one of those services
carries `profile=operator` in its header: today `trace`, `logs`, `redact`,
`temporal_custody` and `temporal_operator_reach`, all full-tier.
`run-cases.sh profiles <jobs>` prints `operator` when a case that runs under
`STACK_TIER`, `AREAS` and `<jobs>` has it, and nothing otherwise. With
`STACK_TIER` set, `make/stack.mk` sets `COMPOSE_PROFILES` from it. The stack
job sets `STACK_TIER` and `AREAS` on the job, not on the cases step, so
`make image-ci` (its `docker compose pull`), `stack-up`, `stack-logs` and
`stack-down` all use the same profile. `stack-up` and `image-ci` print the
value they use. A fast run therefore neither pulls nor starts the three
services, and a full run starts all three. Without `STACK_TIER` (a laptop), or
with `COMPOSE_PROFILES` set by the caller, nothing changes: `operator`, or the
caller's value. The Collector stays healthy without OpenObserve: its
OpenObserve exporter logs a send error, retries for 5 s and drops the batch
(`deploy/compose/otel-collector/config.yaml`), so the `nava-*` services that
wait for a healthy Collector are not held up. The guards:
`TestOperatorServicesNeedTheProfile` fails when a case script names a service
of compose.yaml's operator profile and its header lacks `profile=operator`.
`TestRealOperatorCases` pins the list and checks that a fast selection needs
no profile. `TestStackTierRepeatsCIFull` keeps the job's `STACK_TIER`
condition equal to the workflow's `CI_FULL`, since job-level `env` cannot
read `env`.

What a fast run cannot catch: a role, `pg_hba`, tenant-isolation, egress,
identity-attack or Temporal-confinement regression. It merges and is caught
by the next daily run, about 24 hours later, which opens the `main is red` P0
(`main-red` fires on a red daily run too). A pull request that touches those
paths should carry `ci:full`; `docs/delivery/review-paths.yaml` cannot enforce
the label yet (TODO-TICK-652-01). The risk is AR-TICK-652-01 in
`docs/security/accepted-risks.md`. The daily run has a concurrency group of
its own per cron (`ci-schedule-<cron>`), so a queued 6-hourly run can never
replace it. The tests: `TestTierSmokeRunsOnlySmokeCases`, `TestBadTierFailsLoudly`
and `TestRealSmokeTier` (`tools/ci/stackcases`), the zero-sha checks in
`TestCIStages` and `testStackTriggerScope` (`tools/ci/cichanged`).

**Story-branch pull requests (TICK-638).** Since TICK-563 task PRs collected
approvals while `unit`, `integration`, `stack`, `temporal-server`,
`commit-check-budget` and `coverage` were all skipped, and a skipped job reads
as "not failed". A pull request whose base starts with `TICK-` now runs the
full suite when it opens and on every push, whatever its diff (`CI_FULL=1` in
`make ci-stages`: every stage, every stack-case area; the images still follow
the thin/real rule). The `full-suite` job (`make check-full-suite`,
`scripts/ci/full-suite.sh`) needs every suite job and fails when any result is
not `success`, so it is the one check to require on story-branch PRs. A
reviewer approves only after that run is green on the reviewed head (rule 3 of
`docs/delivery/review-standard-core.md`). Cost: a full run (about 39 billed
minutes) per push to a task PR, against the TICK-563 saving; the gate on
regressions was judged worth it. Tests: `TestFullSuite` and the `CI_FULL`
checks in `TestCIStages` (`tools/ci/cichanged`).

Add `ci:run` to any other pull request when it is ready for review; later
pushes run again without adding it again. A story → `main` pull request needs `ci:run` before it
merges (the story-acceptance flow adds it); its diff is the whole story, so it
runs every job the story touched, and the push to `main` after the merge runs
every job.

With the label, the `changes` job runs `make ci-stages`, which prints the same
stages `cichanged` picks and writes `unit`, `integration` and `stack` as
`true` or `false` for the job conditions:

| Stage needed | Jobs that run |
| --- | --- |
| always | `changes`, `lint`, `story-branches` |
| `ci-unit` | `unit`, `temporal-server` (and `coverage`, which adds `integration`) |
| `ci-integration` | `integration` |
| `ci-stack` | `stack` (phase 1; phases 2 and 3 on a full run), and `stack-stories` on a full run |

A diff of only documentation (`.md` and `.html` outside a Go package and
`testdata`) needs `ci-lint` alone; the `TestCIStages` subtest "docs-only diff runs no unit,
integration or stack" in `tools/ci/cichanged` runs `scripts/ci/ci-stages.sh` on such a diff and checks
`unit=false integration=false stack=false`. A change under `.github/workflows`
runs every job, since only a full run proves a workflow edit. A skipped job
shows as skipped, not failed, and a skipped required check counts as passed.

**`TestCIStages` speed (TICK-697).** The scenarios run `ci-stages.sh` in a
clone, and each of its `cichanged` runs used to load the package graph with
eight `go list` passes over a freshly written tree. Under `task test` on a
Windows host that took about 27 minutes, past go test's 10-minute default. The
test now loads the graph once in this checkout and hands it to every run
through `CICHANGED_GRAPH` (a JSON file). The clone's graph is the same,
because every scenario edits only comments, docs or a Dockerfile.
`TestRealRepo/cli` still covers the `go list` path, and `TestCLISavedGraph`
covers the saved-graph path. CI never sets `CICHANGED_GRAPH`.

**Stack cases by area (TICK-563).** Keycloak and PgBouncer stay in the stack
(`nava-core` needs both); only the cases that test them can be skipped. A case
header may carry `area=keycloak|pgbouncer|db`:

| Area | Cases | Turned on by (`tools/ci/cichanged/areas.go`) |
| --- | --- | --- |
| `keycloak` | `keycloak_restart`, `dependencies`, `identity` | `deploy/compose/keycloak/`, `internal/identity/`, `internal/identitystack/`, group sync (`internal/groupsync/`, `cmd/nava-groupsync/`), `make/identity.mk`, those case files |
| `pgbouncer` | `pgbouncer` | `deploy/compose/pgbouncer/`, the pool code (`internal/db`, `internal/db/pooltest`), the case file |
| `db` | `idempotent` | `db/` (migrations), `cmd/nava-db/`, `deploy/compose/nava-db/`, `internal/db/{roles,migrate,grants,hba,catalog,scram}`, the case file |

Every other case has no area and always runs: `identity_attacks` and every
tenant-isolation case among them (`TestRealCaseAreas` in `tools/ci/stackcases`
fails if any other case gains an area). A stack-relevant file that no area rule
names turns areas on by kind: a Go package in no area, `temporal-server/` and a
case of no area turn on none; anything else (`go.mod`, the Makefile, the pins,
compose files, the case runner, a file no rule knows) turns on every area.
`make ci-stages` writes the result as the `areas` output (`all`, `none` or a
list); the four `make stack-tests` steps get it as `AREAS`, and
`deploy/compose/test/run-cases.sh` prints `SKIP <case> (area <x> not touched)`
for each skipped case. Without `AREAS` (locally) every case runs. Every area
runs on a full run (`CI_FULL=1`: `ci:full`, a manual run, the daily run) and
on every pull request into `main` (`CI_AREAS_ALL=1`): a branch name cannot
tell a story → `main` PR from a task PR, so task PRs into `main` run every
area too. Every pull request into a story branch runs every area as well
(`CI_FULL=1`, TICK-638). Area skipping applies to a push to `main` (since
TICK-652) and a `ci:run` pull request into a branch that is neither `main`
nor a `TICK-*` story branch. Areas only filter within the tier: on a fast run
a skipped area's smoke cases (`identity`, `dependencies`) are skipped too.
The mapping is tested in `TestClassifyAreas`, the runner in
`TestAreasSkipUntouchedCases`.

A push to `main` no longer sets `CI_ALL=1` (TICK-652): `BASE` is
`github.event.before`, so the push runs the jobs and areas its diff since the
previous `main` commit needs, fast tier, thin images unless the image build
changed. With `origin/main` as the base it would compare `main` with itself
and run nothing. A zero `before` (a new ref) or one the clone does not have
(a force push) falls back to `CI_ALL=1`. The daily run and a manual run on
`main` set `CI_ALL=1`: every job, every area, the real Dockerfiles. Each push
has its own concurrency group (per ref and sha), so a newer merge neither
cancels nor replaces the run of an older one. When any job of a push to
`main` or of the daily run fails, the `main-red` job (`scripts/ci/main-red.sh`, the only
job with `issues: write` besides `story-branches`) opens a GitHub issue `main is red: <short sha>`
labelled `P0`, with the failing jobs and the run URL; while one such issue is
open, a later red push comments on it instead. Close it once `main` is green. Locally, `make ci-stages`
prints the stages for the current branch, `CI_ALL=1 make ci-stages` prints
all four and `CI_LINT_ONLY=1 make ci-stages` prints `ci-lint`. The issue
names the event ("a push to `main`" or "a scheduled run on `main`", `scripts/ci/main-red.sh`). The `ci` workflow's issue is titled `main is red: <short sha>` and the `govulncheck` workflow's (`WORKFLOW=govulncheck`) `govulncheck is red: <short sha>`; each comments only on an open issue with its own prefix (TICK-1152).

### Thin CI images (TICK-628)

`make image-ci` used to spend about 4.7 minutes of every `stack` run on seven
in-Docker `go build` steps. A pull request whose change does not touch the
image build now builds the seven Go service binaries once on the runner
(`make ci-binaries`: `CGO_ENABLED=0 go build -trimpath`, the `go.mod`
toolchain, into `.ci-bin/`), and `make image-ci IMAGE_THIN=1` builds their
images from `deploy/compose/Dockerfile.ci`, one target per binary, which only
copies the binary onto the real final stage.

| Run | Images |
|---|---|
| The daily run, or a manual run on `main` | Real Dockerfiles, always |
| Push to `main` | By the same rule as a PR (TICK-652). `make ci-binaries` always runs, so the Go cache `main` saves is warm for the next PR's build. |
| PR or push changing a `deploy/**/Dockerfile`, `Dockerfile.ci`, `make/stack.mk`, `scripts/ci/base-sources.sh`, `fetch-base-images.sh` or `retry-registry.sh` there, `.dockerignore`, `go.mod`, `go.sum`, the root `package.json` or `package-lock.json`, an npm workspace's `package.json` (the root `package.json`'s `workspaces`), or a `build:` block of `compose.yaml` or `deploy/compose/*.yaml` | Real Dockerfiles |
| Any other PR or push, or a manual run on another branch | Thin |
| Manual run with the `images` input `real` or `thin` | As chosen (ignored on `main`) |

The `changes` job decides (`cichanged -images`, through `make ci-stages`'s
`images` output); `TestClassifyImages`, `TestClassifyImagesWorkspaces` and the `TestCIStages` Dockerfile
scenario test the rule. `TestDockerfileCIMatchesRealFinalStages` fails when a
`Dockerfile.ci` target and the real final stage differ in base image, UID,
user, binary path, entrypoint or exposed ports;
`TestThinServicesCoverCompose` fails when a Go service of `compose.yaml` is
missing from `CI_THIN_SERVICES` (`make/stack.mk`). `nava-worker-interptest`
(the interpreter cases' worker, `compose.test.yaml`) is thin too: `make
ci-binaries` builds `.ci-bin/nava-worker-interptest` with `-tags interptest`,
`make image-ci IMAGE_THIN=1` tags it from `Dockerfile.ci`'s
`nava-worker-interptest` target (the nava-worker final stage), and with
`NAVA_INTERPTEST_PREBUILT=1` the cases start it without `--build`. With real
images `make image-ci` builds it from the real Dockerfile (TICK-1854).
A thin run therefore does no `go build` in Docker. What a thin run no longer
proves, the real build stage, is accepted risk AR-TICK-628-01.

`suiteran` lists the 10 slowest top-level tests of each step it checks, from
`go test -json`'s `Elapsed`, so a stack case's minutes can be traced to tests
from the CI log alone.

On a laptop: `make ci-binaries && make image-ci IMAGE_THIN=1` (set `GOARCH`
on an arm64 host).

### Published temporal-server image (TICK-641)

Before TICK-641, every run that changed any Go code ran the `temporal-server`
job (tests, golangci-lint, then govulncheck: about 1m45s on GitHub-hosted runners,
8m45s on WSL), and every `stack` run rebuilt `nava/temporal-server`, which
compiles the whole Temporal server. In the 30 days to 2026-11-09, 50 of 1046
commits on `main` touched `temporal-server/`. The job's Go cache was the
largest Actions cache entry (about 1 GB each, 2 GB in all), with the repository
at 11.3 GB of its 10 GB.

**When the job runs.** `make ci-temporal-server-changed`
(`scripts/ci/temporal-server-changed.sh`, in the `changes` job) writes the
`temporal_server` output:

| Run | `temporal_server` |
| --- | --- |
| a full run (`CI_FULL`: `ci:full`, a manual run, the daily run) | true |
| a pull request without `ci:run` or `ci:full` | false |
| a push to `main` | true if the push's own commits (`github.event.before`..HEAD) changed an input below; true when that commit is unknown |
| a manual run on `main` | true |
| a pull request into a `TICK-*` story branch (TICK-695) | true if the diff from the merge base with the story branch changed an input below |
| any other pull request or manual run | true if the diff from the merge base changed an input below |

**Story-branch pull requests (TICK-695).** This job is the one exception to
TICK-638's "every job runs on a pull request into a story branch". A task PR
into a story branch diffs against the story branch (`BASE` is
`origin/<base_ref>`), so a task that leaves the module alone skips the job,
even when an earlier task of the same story changed it. The `full-suite` job
accepts that skip only when the `changes` job wrote `temporal_server=false`
(`TEMPORAL_SERVER`, `scripts/ci/full-suite.sh`); a skipped `temporal-server`
with any other decision, or any other skipped job, still fails it. This is
safe because `temporal-server/` is a separate Go module with its own
`go.mod`: nothing in the root module changes what it builds or tests. The
story -> `main` PR still runs the job whenever the story touched the module,
since its diff from `main` includes the change. A skipped required check
passes in branch protection, so the PR stays mergeable.

Inputs (TICK-695):

| Input | Triggers on |
| --- | --- |
| `temporal-server/` (its `go.mod` pins the job's Go version), `make/temporal-server.mk`, `.golangci.yml`, `tools/ci/suiteran`, `scripts/ci/temporal-server-changed.sh`; for the integration tests (TICK-1587) `deploy/compose/temporal/config/`, `scripts/ci/temporal-server-integration.sh`, `scripts/ci/pull-images.sh` | any change |
| `Makefile`, `make/lint.mk` | a changed line that mentions `GOLANGCI_LINT_VERSION`: the pin (in `Makefile`), and how `make tools` installs and `check-golangci-lint` checks it (in `make/lint.mk`) |
| `docs/pins.md` | a changed `golangci-lint`, `postgres` or ``Go (`temporal-server`)`` row |

Not inputs: `.github/workflows/ci.yml` and any other `Makefile`,
`make/lint.mk` or `docs/pins.md` edit; CI-tuning PRs edit those constantly.
**Accepted trade-off:** an edit to the job's own steps in `ci.yml` is not
exercised until the module next changes, a `ci:full` run, or the next manual
or daily run on `main` (`CI_ALL`). `TestTemporalServerChanged` and
`TestTemporalServerChangedStoryPR` (`tools/ci/cichanged`) cover each row and
input; `TestFullSuite` covers the skip exception.

**govulncheck workflow.** govulncheck is no longer a step of the `ci`
workflow: `.github/workflows/govulncheck.yml` runs it as a pipeline of its own
(the owner's request on TICK-641), and since ADR-001-E4 (TICK-1150) on every
pull request. All jobs run on `ubuntu-latest`:

| Job | What it does |
| --- | --- |
| `vulncheck-detect` | `scripts/ci/vulncheck-detect.sh` (contract rule 2): on a pull request, diffs the merge base with the head and says which module needs a scan. A library list of the root module (`go.mod`, `go.sum`) scans the root, one of `temporal-server/` scans that module; a change to the gate itself (the workflow, its copy, the two scripts, `tools/ci/cisteps/`, `tools/ci/vulngate/`, a `govulncheck` line in `Makefile` or `make/lint.mk`), a `FROM ... golang` line or a `go.work` scans both; anything else neither. On `schedule` and `workflow_dispatch`, both. A short SHA or a ref name fails (TICK-1150) |
| `vulncheck-root`, `vulncheck-temporal-server` | `make vulncheck` / `make vulncheck-temporal-server` after `make tools-govulncheck`, no Actions cache (about a minute each), only when detect asks for that module |
| `vulncheck` (the gate) | `if: always()`; `scripts/ci/vulncheck-gate.sh` (contract rule 4) passes only when detect succeeded and each module either ran and succeeded, or was skipped because detect said it was not needed. It reports the check `vulncheck` on a pull request into `main` and `vulncheck-other` on any other base or event (rule 5) |
| `vulncheck-main-red` | a failed scheduled run on `main` opens or updates a P0 issue `govulncheck is red: <short sha>` (`scripts/ci/main-red.sh`, `WORKFLOW=govulncheck`, TICK-1152) |

| Event | Runs |
| --- | --- |
| pull request (opened, synchronize, reopened) | always, no `paths:` filter (contract rule 1: a filtered-out workflow leaves its check Pending), with the scans the change needs. A docs-only pull request into `main` gets a green `vulncheck` with no scan |
| push to `main` | never (TICK-694): a merge was scanned on its pull request, and anything else waits for the next scheduled run |
| schedule | every second day of the month at 03:17 UTC (`17 3 */2 * *`, TICK-694; a 31-day month runs on the 31st and the 1st), both modules: a new advisory needs no change of ours (ADR-001-A1 R7) |
| manual | both modules |

`vulncheck` is the pull request's result and a required check of `main`
(T-E4-7, TICK-1154, 2026-11-27; before/after in
`docs/adr/ADR-001/E4/fu2-applied.txt`). The required checks of `main`, all from
GitHub Actions (app id 15368), with `strict` (branch up to date) and
`enforce_admins` on: `changes`, `lint`, `unit`, `temporal-server`,
`integration`, `stack`, `coverage`, `commit-check-budget`, `isolation`,
`vulncheck`. A red or missing `vulncheck` blocks the merge.

On a pull request, detect and the gate run the scripts as they are on `main`,
not the pull request's own copies: detect runs
`git show origin/main:scripts/ci/vulncheck-detect.sh`, and the gate job checks
out `main`. A pull request that edits `vulncheck-detect.sh` so that it says
"none" therefore still gets the scans `main`'s detect asks for (both, since the
script is part of the gate). This answers the TICK-1148 security review of
PR #912. It does not stop a pull request that edits `govulncheck.yml` and its
copy together to run its own script: that is RS3, caught by review. The cost:
a change to either script takes effect on pull requests opened after it
merges, and a change to the interface between the workflow and a script (a
new input) needs the script change merged first.

The job ids start with `vulncheck-` (TICK-1145) because GitHub knows a check
by its name, not by its workflow: while the scan's job was also called
`temporal-server`, a green scan could stand in for the required `ci` job of
that name. `TestNoTwoWorkflowsReportTheSameCheck` (`tools/ci/cisteps`, part of
`go test ./...` in the unit job) fails on any check name reported by two
workflows. It reads both values of a `${{ <cond> && 'x' || 'y' }}` name, so a
second workflow with a job called `vulncheck-other` fails too (ADR-001-E4
E4-5). Any other expression in a job name fails the test.

`make check-ci-steps` compares the whole workflow, comment lines aside, with
its checked-in copy `tools/ci/cisteps/govulncheck.copy.yml` (TICK-1149,
ADR-001-E4 contract rule 9), and fails when any `run:` line of the workflow
runs make (ADR-001-A7 rule 9, TICK-1187). The scan jobs run
`go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...` with their Go settings
in the step `env:`, so no makefile can change what they scan; `make
check-pins` (V-6) requires one govulncheck version in `Makefile`,
`docs/pins.md` and the workflow (TICK-1188). An edit of only one of the
workflow and its copy fails `lint`; a deliberate edit of both that adds no make
passes and is the reviewer's to catch (RS3). Both scans run with
`GOWORK=off` (rule 7), in the workflow, `make vulncheck-ci` and
`task vulncheck`. The trade-off of scanning only the module whose library list
changed (rule 3): a code-only change that starts calling an already-listed
vulnerable symbol, or an advisory published after a merge, is caught by the
next scheduled run, up to two days later. Locally:
`make vulncheck vulncheck-temporal-server` (the workflow's command; the
installed Go must be at least the module's `go` line, TICK-1189), or
`make vulncheck-ci` as part of `make ci-lint`. `go test ./tools/ci/vulngate`
runs the detect and gate tables (V-1, V-2).

**The published image.** Since TICK-693 the stack job pulls
`nava/temporal-server` with the generic mechanism in "Published CI images"
below; the key (`git rev-parse HEAD:temporal-server`), registry and label are
unchanged, so tags published under TICK-641 still hit.

### Published CI images (TICK-641, TICK-693)

Some stack images change rarely but cost minutes to build: `temporal-server`
compiles the whole Temporal server, and `keycloak` runs the Quarkus
augmentation (`kc.sh build`) even on a gha cache hit. The `prebuilt-images`
workflow publishes them to GHCR from `main`, and the `stack` job pulls them
instead of baking them.

| Service | Registry | Key (the tag) | Label checked on pull |
| --- | --- | --- | --- |
| `temporal-server` | `ghcr.io/navaladi2019/nava-temporal-server` | `git rev-parse HEAD:temporal-server`, git's hash of the whole build context (sources, `go.mod`, the Dockerfile and its pinned base images) | `nava.temporal-server.tree` |
| `keycloak` | `ghcr.io/navaladi2019/nava-keycloak` | sha256 over `<path> <blob id>` of `deploy/compose/keycloak/Dockerfile` and `deploy/compose/keycloak/quarkus.properties` | `nava.keycloak.key` |

`keycloak`'s build context is the repository root, so its tree hash would
change on every commit; the key hashes exactly the files the build reads. The
Dockerfile pins the base image (`quay.io/keycloak/keycloak:<version>`), so a
base bump changes the key. `import/` and `test-realms/` are mounted at run
time, not copied, and are not in the key. The same inputs give the same tag
whatever commit holds them.

**Publish.** `make prebuilt-publish SERVICE=<service>`
(`scripts/ci/prebuilt-image.sh <service> publish`), one matrix entry per
service in `PUBLISHED_IMAGES` (`make/stack.mk`). The workflow runs on a push
to `main` that changes a key input, `make/stack.mk`, `make/temporal-server.mk`,
the script or the workflow, and by hand on `main`. It skips a tag that
already exists, so an entry whose inputs did not change costs one manifest
lookup. It is the only workflow with `packages: write`, and it never runs on a
pull request.

**Pull.** The `stack` job runs `make prebuilt-pull` before `make image-ci`.
For each service in `PUBLISHED_IMAGES`:

- **Published:** it pulls the tag, checks that its key label equals the key,
  and tags it as the run's `nava/<service>` (`:dev`, or `:ci-<run id>` on
  self-hosted). The log line is
  `prebuilt-image: using published <ref> as nava/<service>:<tag>`.
- **Not published** (the change edits a key input, `main` has not published
  it yet, the inputs are dirty, the pull failed or the label differs): it logs
  why (`... building <service> from source`) and moves on. A miss is never an
  error.

It then writes the hits as `PREBUILT_SERVICES` to `GITHUB_ENV`, so
`image-ci` bakes `BAKE_TARGETS` without them and reads or writes no gha cache
scope for them. With no hit, `image-ci` bakes every target as before.

**Guard tests** (`deploy/compose`, run by `task test`):

- `TestPublishedImageKeyCoversBuild`: for each published service, every
  `COPY`/`ADD` source of its Dockerfile (resolved against the compose build
  context), and the Dockerfile itself, is one of the script's `inputs=` paths
  or under one. Adding a `COPY` of a file the key does not hash fails it;
  otherwise a change to that file would keep the old key and CI would pull a
  stale image. `TestUncoveredCopySources` tests the guard itself.
- `TestBakeTargetsCoverCompose` keeps `BAKE_TARGETS` equal to the services
  `compose.yaml` builds, and containing every published service, so leaving
  one out never leaves out another.
- `TestPrebuiltWorkflowMatrix` keeps the publish matrix equal to
  `PUBLISHED_IMAGES`.

The repository is public, so the pull needs no login. That matters on the
self-hosted runner, whose Docker config has no credential store. On `main`
the published image counts as "the real Dockerfile": it was built from it by
the publish workflow.

Local runs are unchanged: `make stack-up` and `make image-ci` build from
source unless `PREBUILT_SERVICES` is set after a `make prebuilt-pull`.
Pulling a registry tag in CI is AR-TICK-641-01, which covers both packages.

**Adding a service.** Add a case entry (first line `inputs='...'`) to
`scripts/ci/prebuilt-image.sh`, add it to `PUBLISHED_IMAGES` and to the
workflow's matrix and `paths:`. The guard tests then check the key.

**Bootstrap.** TICK-641's merge published the first temporal-server tag.
TICK-693's merge changes the workflow file, so it publishes the first
keycloak tag (or run the workflow by hand on `main`). After that, a run whose
key inputs are unchanged from `main` pulls it.

### OpenObserve image (TICK-1128, TICK-1131)

A full run starts the operator profile, which includes OpenObserve.
`compose.yaml` pins it by tag and index digest, and the digest is written
nowhere else. `make openobserve-pull` (`scripts/ci/pull-openobserve.sh`) runs
in the `stack` job before `make image-ci`:

1. It pulls that digest from `public.ecr.aws/zinclabs/openobserve` and, when
   that source fails, from `docker.io/openobserve/openobserve`. OpenObserve
   publishes the same index on both.
2. A source fails when the pull fails, gives no answer in 480 s (one attempt
   per source, `timeout -k 10 480`; the log then says `<source> failed: no
   answer in 480 s`), or the image's digest is not the pinned one. The image
   runs only after its digest is checked, with no network. When both fail, the step fails and prints both errors, before any stack
   starts.
3. The pulled binary's `--version` must be the tag's version. Docker ignores
   the tag of a `tag@digest` ref, so without this a tag bumped without its
   digest would run the old version unnoticed.
4. It exports `OPENOBSERVE_REPO=<source>`, the repository without tag or
   digest. `image-ci` then leaves the service out of its registry pull, and
   `stack-up` finds the image locally, so nothing contacts a registry for it
   again. The log line is
   `pull-openobserve: using <source>@<digest> (<version>)`.

`OPENOBSERVE_REPO` chooses the source only: `compose.yaml` adds the tag and the
digest after it, so a value set by hand is held to the pinned digest too
(TICK-1131). A value that carries its own tag or digest makes a reference that
Docker refuses (`invalid reference format`).

A fast run prints `openobserve-pull: skipped`. A local `docker compose up`
pulls the same digest from ECR Public, with no login and no extra step.
Nothing is published and the job holds no registry credential. The tests
(`deploy/compose/openobserve_pull_test.go`, run by `task test`) run the script
and the make targets against a fake `docker`. One of them asks the real
`docker compose` what the variable changes; it skips where that is missing and
fails there when `CI` is set. The tests set `PULL_TIMEOUT` (seconds) to shorten
the limit; nothing else does.

**Remaining limit.** A full run still fails when both registries refuse. Docker
Hub limits unauthenticated pulls. We keep no copy of our own: the image is
AGPL-3.0, and a public copy on ghcr.io cannot be made private again and carries
source-availability duties. Trigger to revisit: one full run red because both
refused. Publishing a copy then needs the human's approval first (TICK-1128).

### Image pulls (TICK-1233)

`make test-integration`, `make isolation` and `make test-commit-check-budget`
pull their images (`postgres`, and for the first two `edoburu/pgbouncer`, at the
`docs/pins.md` tags; `make test-integration` also `prom/prometheus`) through `scripts/ci/pull-images.sh` before they create any network or
container. This is the same on a laptop and in CI.

- An image that is already local is not pulled again.
- Otherwise the script gives it up to `PULL_ATTEMPTS` tries (default 4),
  each stopped after `PULL_TIMEOUT` s (default 300). It waits
  `PULL_BACKOFF` s between tries (default 5), doubling each time:
  5, 10, 20. The log says
  `pull-images: <image>: try <n> of 4 from <registry> failed (<error>); retrying in <s> s`.
- When every try fails, the suite exits **3** before any test runs. A failing
  `go test` exits 1. The log line is
  `pull-images: image pull failed: <image> from registry <registry> after 4 tries; last error: <error>. This is a registry or network fault, not a test failure.`
  Under GitHub Actions the same line is an `::error` annotation titled
  `Image pull failed (<registry>)`, so the run summary shows it.

**Sources other than Docker Hub (TICK-1472).** On 2026-12-16 Docker Hub answered
"authentication required" and "429 Too Many Requests" to GitHub's runners for over
40 minutes; run 49897058155 failed twice, with the retry. TICK-1233 had chosen a
retry over a mirror because such faults were rare (3 network faults in 555 failed
runs in 2026-11), so that choice no longer holds.

- The images, their digests and their sources are the **Image sources** table of
  `docs/pins.md`. One try asks every source in order; Docker Hub is the last. The
  script pulls by digest, so every source gives the same bytes, and tags the
  result with the usual name (`postgres:<tag>`). A local image of that name with
  another digest is replaced.
- `make image-ci` pulls the stack's registry images the same way
  (`scripts/ci/pull-stack-images.sh`), and now fails, with the registry and image
  named, when a pull fails. Before, the stack start failed later.
- `make buildkit-pull` pulls the BuildKit image before the buildx builder is made
  and passes it on as `BUILDKIT_IMAGE`. A persistent `nava-ci` builder keeps the
  BuildKit it was made with until it is removed.
- Dockerfiles name their base images by first source, tag and digest, and buildx
  pulls them, not `pull-images.sh`. `make check-pins` fails on a `FROM`
  that names Docker Hub or another digest for an image in the table.
- **Second source for base images (TICK-1854).** ECR Public limits downloads per IP
  address, and GitHub's runners share theirs. On 2026-12-26 and 27 it answered
  `toomanyrequests: Data limit exceeded` to every try of several runs. So when
  a registry refuses, `make image-ci` moves all the base images it serves to their next
  source in `docs/pins.md` and builds again at once
  (`scripts/ci/base-sources.sh`). This also covers a layer refused in the middle
  of the bake. A buildx named context replaces the `FROM` ref, by the same
  digest, so the Dockerfiles don't change and other bytes fail the build. The
  step ends with one line per image, `base-sources: <FROM ref> from <source>@<digest>`.
  When both refuse, the error names both. Docker Hub isn't asked while ECR Public
  answers. The acceptance kits' `fresh-stack.sh` does the same (TICK-1890).
  `make prebuilt-publish` and `make image` still use the first source only.
- `make image-ci` always builds `nava-worker-interptest`, also with the real
  Dockerfiles, because `docker compose up --build` in the interpreter cases would
  ask ECR Public only. CI sets `NAVA_INTERPTEST_PREBUILT=1`.
- **Base image refusals.** A bake asks for all its base images in the same instant,
  and on 2026-12-16 ECR Public refused that burst with "429 Too Many Requests"
  (run 49925044236). So `make image-ci` first runs
  `scripts/ci/fetch-base-images.sh`, which fetches the manifests of the
  digest-pinned base images one at a time. BuildKit keeps them by digest, and the
  bake does not ask for them again. It still downloads the layers it needs.
- **Build retry.** `scripts/ci/retry-registry.sh` runs each fetch, both build
  commands of `image-ci` and the build of `make prebuilt-publish`. It makes up to
  `PULL_ATTEMPTS` tries (4), waiting `PULL_BACKOFF` s (10 here), doubling: 10, 20,
  40. It reads BuildKit's final error only. A refusal or network fault is retried;
  a failed Dockerfile step, such as a compile error, ends at once, even when its
  output mentions a 429. After the last try it exits 3 and names the registry:
  `image build failed: registry <registry> refused or did not answer after 4 tries`.
- **Still on Docker Hub alone.** PgBouncer and the Temporal UI are published there
  only, so a refusal that outlasts the retries still stops a run. Accepted on
  TICK-1472: we keep no copies of third-party images. Look at it again if it
  fails a run. BuildKit comes from ECR Public first.

- **Acceptance kits (TICK-1642).** `scripts/acceptance/fresh-stack.sh` does the same
  three things, on a laptop too: it fetches the base images one at a time, builds
  with `docker buildx bake` under `retry-registry.sh`, with the second source
  above (TICK-1890), and pulls the registry images
  with `pull-stack-images.sh`, all before it removes the old stack. ECR Public had
  refused its build on PRs #1472 and #1484 (run 51945798854).
  When the operator profile starts, it also runs `pull-openobserve.sh`, so
  OpenObserve has its second source in the kits too (TICK-1678; ECR Public refused it
  in run 52643568179). Each source gets one try, as in the `stack` job.
  It stops at the start if only `.env` sets `COMPOSE_FILE`: export it, because the
  bake doesn't read it from there.

Not covered: an acceptance workflow that does not start its stack with
`fresh-stack.sh` (`acceptance-s21`), and a plain `docker compose up`, which is also
the second start of `acceptance-s23`, pull as before.

Tests: `tools/ci/pullimages` runs the real script and
`scripts/ci/test-integration.sh` against a fake `docker` on PATH (in `make
test`, the `unit` job). It covers one reset then a successful pull, a
persistent outage (exit 3, registry and image named, annotation), the try
bound, a local image, that `test-integration.sh` creates nothing after a failed
pull, the order of the sources, and that no image in `compose.yaml` (except
PgBouncer and the Temporal UI) or a Dockerfile depends on Docker Hub alone. `deploy/compose/image_build_retry_test.go`
covers the build retry, the one-at-a-time fetch and `fresh-stack.sh`, and
`base_image_sources_test.go` next to it the second source.

### Story branches (TICK-322)

The `story-branches` job runs `make check-story-branches` on every event, and
every 6 hours on `main` (`schedule`; a scheduled run skips every other job). It
reads the remote's branches and every pull request, not the checked-out tree,
so its result is about the repository: it can go red on a pull request that
did not cause it. It is not a branch-protection check and not in `main-red`'s
`needs`.

CI cannot read Multica, so **a merged story PR, or an entry in
`tools/ci/storybranches/closed.yaml`, is the "story closed" signal**
(TICK-379).
A **story branch** is a `TICK-<n>/<slug>` branch that at least one merged pull
request targets (task PRs merge into it). Its **story PR** is the newest merged
pull request out of it, into `main` or, for a nested branch, into another
story branch. An open pull request out of it means the story is still in
flight, and nothing below fires for it. So does a branch with no PR out of
it whose story `closed.yaml` does not list: under
`docs/delivery/branching-strategy.md` the story PR opens only after every task
has merged, so until then the branch is in flight, not orphaned. A done story
normally has a merged story PR. When a story closes without one (usually a
cancellation), the Technical Lead deletes its branch or adds a `closed.yaml`
entry (`branch`, `status: done|cancelled`, `issue`) in the same change. A bad
entry makes the tool exit 2.

| Finding | Fires when | Clear it by |
| --- | --- | --- |
| `story PR #N merged …, but changes since then are not on main` | the branch gained changes after its story PR merged (a PR merged into it, or a push) and they are not on `main` | a PR into `main` that carries them (TICK-316, #267), or a `resolved.yaml` entry |
| `orphaned: story TICK-<n> is <status> (closed.yaml), …` | `closed.yaml` lists its story as done or cancelled, the branch has merged task PRs, no merged or open PR out of it, and its changes are not on `main` | open its story PR (TICK-314, #266), delete the branch if the work is abandoned, or a `resolved.yaml` entry |
| `open PR #N targets it, but its story PR #M merged …` | an open pull request targets a story branch whose story PR has merged | retarget the pull request to `main` |

**"On main" compares trees, not commits.** Squash merges keep the tree and drop
the ancestry, so `git merge-base --is-ancestor` cannot answer. For each
first-parent `main` commit `c` since the story PR merged (newest first, from an
hour before the merge, at most 500), the check runs
`git merge-tree --write-tree --merge-base=<story PR head> c <branch>` (git 2.40
or later). If any result is `c`'s own tree, the branch's changes since its
story PR were all on `main` at `c`, by whichever PR they got there. The search
covers more than `main`'s tip because, once the changes land, `main` may edit
the same files again, and merging the old branch into the tip would then
conflict although nothing is missing. A conflict at `c` means "not on main at
`c`". For an orphan, git picks the merge base and the search starts at the
branch head's commit time. The story PR's head is GitHub's `headRefOid`, which
stays fetchable even when the branch was force-pushed. The cost of searching
history: a change that landed and was later reverted on `main` on purpose
counts as on `main`.

**Accepting a branch.** `tools/ci/storybranches/resolved.yaml` lists a branch
with its full head sha and why (the issue that decided it). It is accepted at
that head only; a later push flags it again. Deleting an abandoned branch is
usually better.

**The issue.** On `main` (push, schedule or manual run), a red check opens one
issue, `Story branches out of step with main`, labelled `story-drift`, with the
report (`scripts/ci/story-branches-issue.sh`, `make story-branches-issue`). A
later red run comments only when the findings differ from the last report the
workflow posted (people's comments do not count); the first green run closes
it. Runs that can touch the issue share the job concurrency group
`story-drift-issue`, so they queue rather than race; a newer queued run can
replace an older pending one, which then shows as cancelled. If two issues
open anyway, a red run keeps the oldest and closes the others as duplicates,
and a green run closes them all. A red check with no `story-branches.md` means
the tool errored (exit 2): the issue step logs that and leaves the issue
alone. Pull requests and other branches never touch the issue.

**Replay.** `-as-of <RFC 3339 time>` judges the pull requests as they stood
then (created later: ignored; merged or closed later: open). Branch heads stay
current. Locally, with `gh` signed in:

```sh
make check-story-branches                                          # now
go run ./tools/ci/storybranches -as-of 2026-10-28T18:00:00Z        # before #266 opened
```

**Not covered.** A story closed in Multica while its story PR is still open
(S6 since #266 opened on 2026-10-28 18:04Z): CI sees an open PR and treats the
story as in flight. Branches outside `TICK-<n>/` (`agent/...`), and pull
requests from forks, are not story branches.

## Runners (TICK-641)

The `ci` workflow runs on GitHub-hosted runners (`ubuntu-latest`, the
default) or on the owner's self-hosted WSL runner (labels `self-hosted`,
`wsl`). The first job, `runner` (`make ci-runner`, `scripts/ci/runner.sh`),
picks one, and every suite job (`changes`, `lint`, `unit`, `temporal-server`,
`integration`, `stack`, `coverage`) takes
`runs-on: ${{ fromJSON(needs.runner.outputs.runs_on) }}`. `runner`,
`full-suite`, `story-branches` and `main-red` stay on `ubuntu-latest`: they
use no Docker and take seconds. `commit-check-budget` stays there too: its
rows are measured against that runner (ADR-004-E3/E4), so a number from the
WSL host compares with nothing (it failed `fail_flat` there).

**How to pick.**

| Where | Value | Wins over |
| --- | --- | --- |
| manual run: Actions → ci → Run workflow → `runner`, or `gh workflow run ci --ref <branch> -f runner=self-hosted` | `github` or `self-hosted` | the variable |
| repository variable `CI_RUNNER` (Settings → Secrets and variables → Actions → Variables) | `github` or `self-hosted`; unset is `github` | nothing: it is the default of push, pull request and manual runs without the input |

Any other value fails the `runner` job (so every suite job is skipped and the
run is red) rather than guess. The schedule runs `story-branches` alone, on
`ubuntu-latest`.

**Forks never run on self-hosted.** On a pull request whose head repository is
a fork (`head.repo.fork`) or any other repository than this one
(`head.repo.full_name != github.repository`), `runner` returns `github`
whatever the input or variable say: a fork's code must never run on the
owner's machine. `TestRunner` (`tools/ci/cichanged/runner_test.go`) covers
the input/variable precedence, the fork rule and the unknown values.

**What differs per runner.**

| | GitHub-hosted | Self-hosted (WSL) |
| --- | --- | --- |
| image layer cache | Actions cache (`IMAGE_CACHE=gha`); `docker/setup-buildx-action` and `crazy-max/ghaction-github-runtime`; only `main` writes it (`CACHE_WRITE`, TICK-400) | the persistent buildx builder `nava-ci` (docker-container driver, `IMAGE_CACHE=local`), created by `make ci-builder` when missing and selected through `BUILDX_BUILDER` for the job only (not `docker buildx use`, which would change the owner's default builder). Neither action runs: `setup-buildx-action` makes a throwaway builder whose cache would be lost every job |
| who writes the image cache | `main` only | every run, whatever its branch. Accepted: the runner has one owner, and a local BuildKit cache has no per-ref scope and no 10 GB repository limit to evict `main`'s layers, the reason for TICK-400's rule |
| image cache size | GitHub's 10 GB per repository | trimmed after every run to `CI_BUILDX_KEEP_GB` (repository variable, default 20) by `make ci-builder-prune`, least recently used first; never a full prune |
| Go build and module cache, pinned tools | `actions/cache` per job (restore always, save on `main`) | no Actions cache at all: `~/.cache/go-build`, `~/go/pkg/mod`, `~/.cache/golangci-lint` and `~/go/bin` persist on the host's disk, and an upload to GitHub would buy nothing. `make tools` runs every lint job (seconds with a warm Go cache) |
| compose project, image tag, host ports | `nava`, `nava/*:dev`, 18080/18081/17233/18233/5080/9091 (a fresh VM per job) | per run (`make ci-self-hosted-env ID=ci-<run id>`): project `nava-ci-<run id>`, tag `nava/*:ci-<run id>`, six ports in 22000-24999 from a checksum of the id (nava-core, Keycloak, Temporal, Temporal UI, `OPENOBSERVE_PORT`, `PROMETHEUS_PORT`), skipping ports a running container publishes. `KEYCLOAK_PUBLIC_URL` (the pinned issuer) follows the run's Keycloak port: on the default `localhost:18081` the identity tests reached the owner's own Keycloak and failed `invalid_token: kid`. Never the owner's own `nava` project, `:dev` images or ports |
| integration clusters | removed by their scripts | the same, now with `docker rm -v` (the postgres image's anonymous data volume went unremoved before), and labelled `nava.ci.owner=nava-ci-<run id>` for the cleanup |
| after the run | the VM is discarded | the `self-hosted-cleanup` job (below) |

**The cleanup job.** `self-hosted-cleanup` needs `integration`, `stack` and `stack-stories`
(the self-hosted jobs that use Docker), runs on
`[self-hosted, wsl]` with `if: always()` whenever the runner is self-hosted,
so it runs after a green, a red and a cancelled run alike. `make
ci-self-hosted-cleanup ID=ci-<run id>` (`scripts/ci/self-hosted-cleanup.sh`),
run a second time with `ID=ci-<run id>-stories` for `stack-stories`, removes:

- the containers (with their anonymous volumes), named volumes and networks
  labelled `com.docker.compose.project=nava-ci-<run id>` or `...-int` (the
  internal overlay's project), by label, so a service of an overlay that
  `compose down` would not know is caught too;
- the containers and networks labelled `nava.ci.owner=nava-ci-<run id>` (the
  integration, isolation, commit-check-budget and CI-5 clusters, and the
  health integration test's container);
- the image tags `nava/*:ci-<run id>` and compose's default names
  `nava-ci-<run id>-*` (untag only: shared layers stay);
- the overlay's log in `${TMPDIR:-/tmp}`.

It selects only by an exact label value or tag, never by `prune` or a name
prefix, and then fails if anything of the run is left. It never touches the
`nava-ci` builder (its second step only trims the cache) or anything without
those labels, so the owner's own containers and volumes are safe.
`make test-self-hosted-cleanup` (in the `integration` job and
`ci-integration`) proves both halves on throwaway objects: this run's go, an
id that merely starts with this run's stays, and so do an unlabelled
container and volume and the `:dev` tag of the same image.
Workspace leftovers (`.ci-bin/`, coverage files, the dev certificates) are not
removed by the job: the next job's `actions/checkout` cleans the workspace
(`git clean -ffdx`) before it starts.

**One runner, and a second later.** One self-hosted runner runs one job at a
time. The per-run project, tag and port slot mean a second runner on the same
Docker host, or the owner's own stack running beside a CI run, does not
collide: every host port `compose.yaml` publishes has a variable
(`OPENOBSERVE_PORT` and `PROMETHEUS_PORT` since TICK-641, `ALERTMANAGER_PORT`
since TICK-1804; the first
self-hosted run failed on `Bind for 127.0.0.1:9091 failed: port is already
allocated` before), and the defaults stay 5080, 9091 and 9093 for local use.

**Parallel jobs on the WSL host.** GitHub hands each job to an idle runner
with matching labels, and one runner process runs one job at a time. With one
runner the jobs of a run queue behind each other (about 44 minutes of jobs
back to back, against 11 minutes in parallel on GitHub-hosted). For parallel
jobs, register more runner instances on the same WSL host, each in its own
folder with the labels `self-hosted,wsl`; the workflow needs no change. The
widest point of a run is `unit`, `temporal-server`, `integration` and `stack`
at once, so four instances in total run every job without queueing. Jobs of
one run on one Docker host do not collide: `stack` owns the compose project,
image tags and port slot; the integration clusters have random names and
ports; `self-hosted-cleanup` runs after both. Size WSL for it in
`.wslconfig` (for example `processors=12`, `memory=16GB`): `stack` alone
holds Keycloak, Temporal, PostgreSQL and the services.

**Docker credentials on WSL.** Docker Desktop's WSL integration writes
`"credsStore": "desktop.exe"`, a Windows program called over WSL interop for
every pull; under four parallel jobs that call timed out ("error getting
credentials") and failed the image build. `make ci-self-hosted-env` points the
self-hosted jobs at `DOCKER_CONFIG=~/.docker-ci`: no credential store
(anonymous pulls of public images, inside Docker Hub's anonymous limit given
the local cache), with `buildx` and `contexts` linked back to `~/.docker` so the
`nava-ci` builder is the same one.

**Runner prerequisites** (the owner's WSL, out of scope here): Docker with the
buildx and compose plugins, `make`, `git` 2.38 or newer (`git merge-tree --write-tree`, used by `tools/ci/storybranches` and its tests; Ubuntu 22.04 ships 2.34: `sudo add-apt-repository ppa:git-core/ppa && sudo apt install git`), `gcc` (`go test -race`), Node.js 20 or 22 with `npx` (the `s8_entity_types` stack case; GitHub-hosted runners have it preinstalled), `python3`
(`make check-guide`), `curl`, and the runner registered with the labels
`self-hosted` and `wsl`, at version 2.327.1 or newer (`actions/setup-go` v6
runs on Node 24). Go comes from `actions/setup-go` into the runner's
tool cache.

**Reset the `nava-ci` builder by hand** (a corrupt cache, or to measure a cold
build):

```sh
docker buildx du --builder nava-ci            # how big the cache is
docker buildx prune --builder nava-ci -af     # empty the cache, keep the builder
docker buildx rm nava-ci                      # or drop the builder; the next stack job recreates it
```

**Leftovers of a killed runner.** If the runner itself died before the
cleanup job ran, run the cleanup by hand with that run's id:
`make ci-self-hosted-cleanup ID=ci-<run id>` from a checkout on the WSL host.

## Parallel runs (TICK-147)

`make ci-isolated ID=<pr-or-sha>` (`task ci:isolated ID=...`) runs the same four
stages as `make ci`, all at once (TICK-153 O4; `PARALLEL=0` runs them in
order), on a stack nothing else shares, so several checkouts run
CI at once on one Docker host. Run it from each PR's own checkout; one run per
checkout at a time (the dev certificates and `ci6-report.md` live in it).

| Shared on the host before | Per run now | Set by |
| --- | --- | --- |
| compose project `nava` (containers, networks, volumes) | `nava-<ID>` | `COMPOSE_PROJECT_NAME` |
| image tags `nava/*:dev` | `nava/*:<ID>` | `NAVA_IMAGE_TAG` (compose.yaml, `TEMPORAL_SERVER_IMAGE`, the stack tests) |
| host ports 18080, 18081, 17233, 18233, 18082 | five ports in 20000-21999 from a checksum of ID, skipping ports a running container publishes; printed at the start | `NAVA_CORE_PORT`, `KEYCLOAK_PORT`, `TEMPORAL_TEST_PORT`, `UI_PORT`, `NAVA_OPERATOR_PORT` |

The ID is lowercased; characters other than `a-z 0-9 _ -` become `-`; `dev`
is refused. On exit, pass or fail, the run removes its project
(`down -v --remove-orphans`) and untags its seven `nava/*:<ID>` images (keycloak,
nava-core, nava-db, nava-relay, nava-worker, otel-collector, temporal-server). It never
prunes, so shared layers and the build cache stay. It then fails if any
`nava-<ID>` container, volume, network or `nava/*:<ID>` image tag is left, so
an image added to compose.yaml but not to the script's list fails the run.
`STAGES="ci-unit ci-stack"` runs a subset. Each stage writes its own log
to `$TMPDIR/ci-isolated-<ID>/`, printed whole when the stage ends. A run killed outright (SIGKILL,
a closed session) skips that cleanup; `make ci-isolated-down ID=<ID>` does it.
It first untags every `nava/*:<ID>` tag Docker lists, not only the seven, so a
tag of an image renamed or dropped since the killed run no longer fails every
later run with that ID (TICK-211; `make test-ci-isolated-down` checks it on
throwaway tags).
The `integration` stage takes random host ports and, since TICK-182, names
its `nava-it-*` and `nava-iso-*` containers and networks by PID plus a random
suffix (a PID alone repeated across PID namespaces on one Docker host, and one
run's cleanup removed another's cluster). It labels each with
`nava.ci.run=<name>` and `nava.ci.owner=<COMPOSE_PROJECT_NAME>` (`none`
outside ci-isolated); the teardown removes and then leak-checks the objects
labelled with its own project only. A cluster removed under a run fails its
health gate at once with "container ... vanished", not after 120 s of
`No such object`.

**Caches, shared by every run.** Nothing is set per run and nothing is cleaned.
- Go: the per-user `GOCACHE`, `GOMODCACHE` and golangci-lint cache, safe for
  concurrent use. The `go1.27.5` toolchain downloads once (`GOTOOLCHAIN=auto`).
- Pinned tools: `make tools` runs only when `make check-tools` fails.
- Images: `IMAGE_CACHE=local` makes `ci-stack` build with `make image-ci`
  (`buildx bake`) on the local builder. Its BuildKit cache is shared by every
  tag and safe for concurrent builds, so per-run tags still share layers. There
  is no `type=local` cache directory, because two concurrent exports to one
  directory can corrupt it.
- Registry images: `image-ci` pulls with `--policy missing`, `compose up`
  pulls only missing images, and the integration script's `docker run` uses the
  local copy.

**How many fit.** Measured on this host (16 CPU, about 20 GB for Docker); see
TICK-147 for the runs. One stack holds about 1.2 GB at rest; Keycloak (about
0.8 GB) is the largest part. The limit is memory during `ci-unit`, not the
stacks: `go test -race ./...` across both modules peaks at several GB, and a
fully loaded host has hit `fatal error: runtime: cannot allocate memory`
there. The race lock (D3) now runs those one at a time on the host, so
parallel runs queue in `ci-unit` instead of running out of memory.

**Stack slots (TICK-153 D4).** At most 7 compose stacks on the host at once;
`ci-stack` holds 1 (2 with `STACK_INTERNAL=beside`) through `tools/ci/racelock
-slots 7` on `127.0.0.1:47620-47626`, and waits, saying so every 30 s, when
fewer are free. N = 7 comes from the memory a stack holds while its tests run
(1.34 GB, `docker stats`, two stacks up) against the Docker budget (19.4 GiB),
less about 4 GB for the other agents' containers and the integration
clusters, with half again as headroom for Keycloak's start-up:
(19.4 - 4) / (1.34 x 1.5) = 7.6. `STACK_SLOTS` changes N;
`NAVA_STACK_SLOTS=off` skips the queue.

`make ci` and `make stack-up` with no variables behave as before (project
`nava`, tag `dev`, the old ports). The GitHub workflow is unchanged.

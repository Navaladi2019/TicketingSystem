---
type: review-standard
subsystem: core (nava-core, platform packages, background binaries, temporal-server)
owner: Technical Lead
reviewed-by: Technical Architect
source: TICK-89 (how the OpenTelemetry gap got past the T01 review), TICK-93
date: 2026-10-16
---

# Review standard: core

These rules bind every review of a PLAN-001 or later task in the core subsystem, whoever the reviewer is. They add to the `change-review` skill and to PLAN-001 D-P10 (security paths); they do not replace either.

## Why this exists

The T01 review (TICK-89) checked the code against its spec and found a real bug inside that frame. It never checked the frame. The spec fixed a telemetry stack, an inbound-trace rule and two metric names that later tasks (Temporal, pgx, the relay) would have had to retrofit, and the review accepted a new platform-wide dependency on one reviewer's say. Both gaps are closed here.

## Rule 1: spec challenge first

Before reviewing code against a task's spec, check the spec itself:

1. **Consumers.** List the PLAN tasks that consume what this change produces: a library, a protocol or wire format, a metric or attribute shape, a config key, a table or column, an error code. For each one, does the spec's choice fit how that task will use it?
2. **Trust boundaries.** Which boundary does the change touch: the public listener, tenant data, the identity port, Temporal certificates, the database roles? Does the spec say what crosses it and what must not (raw paths, tenant or principal ids, emails, baggage, tokens)?
3. **Invariants.** Tenant id only from the validated token, validation before every write, no unbounded label or attribute, no globals.

If the spec is the problem, say so in the verdict and route it to the spec's owner (the Technical Lead for PLAN tasks). Do not block the implementer for building what was asked.

When the spec itself fixes a cross-cutting choice, rule 2 wins: `VERDICT: CHANGES`, with the choice routed to the Technical Architect and the implementer recorded as not at fault.

**Every verdict states the result**, as one line before the findings:

```
Spec challenge: done. Consumers checked: <tasks> | none (<reason>). Boundaries: <list> | none (<reason>). Result: no conflict | conflict → <issue>.
```

A verdict without this line is incomplete, and the Technical Lead sends it back.

## Rule 2: new dependencies and cross-cutting choices go to the Technical Architect

A **cross-cutting choice** is any choice that other tasks will inherit:

- a new direct Go module or container image (a `require` without `// indirect`, a service in compose), or a major-version change of one; indirect requires and patch/minor bumps of pinned modules are not choices unless `pins.md` marks the target version known-broken;
- a protocol, wire format or propagation rule (headers, trace context, cursor or token format);
- a new metric, span or log attribute key, or a shape outside the telemetry row below, that other code or dashboards will read; a metric whose name and bounded attributes the task spec already states is not a new choice;
- a shared construction point (HTTP client, DB pool, telemetry providers, router);
- a listener, port or network placement.

The Technical Architect stress-tests the choice before the Technical Lead accepts it. In practice:

- The implementer names the choice in the PR description (`New dependency:` / `Cross-cutting choice:`), with the version and the reason.
- The reviewer does not approve a PR with an unexamined choice. The verdict either links the Technical Architect's comment that accepted it, or is `VERDICT: CHANGES` with the choice routed to the Technical Architect.
- The reviewer reads `git diff <base> -- '**/go.mod' 'compose*.y*ml'` rather than relying on the PR description alone. Once T05 lands, CI fails on any direct require that is not in `pins.md`.
- An accepted dependency is added to `docs/pins.md` with its reason in the same PR; until T05 creates the file, the PR description and the accepting TICK-94 comment are the record, and T05 copies them in.
- Choices already decided in ADR-001, in a PLAN-001 decision (D-Pxx) or in the decision log need no new stress test; cite the decision. A choice that appears only in a task description is not a decision: it goes through this rule even if the PLAN fixed it.

## Rule 3: no approval before the full suite is green on the reviewed head

Applies to every pull request into a `TICK-*` story branch (TICK-638).

- The reviewer does not post `VERDICT: APPROVE` until the `ci` workflow run on the exact head SHA under review is visible and finished, and every one of `changes`, `lint`, `unit`, `temporal-server`, `integration`, `commit-check-budget`, `stack`, `coverage` and `full-suite` shows **success**. Check with `gh pr checks <pr>` and compare the run's SHA with the head you read.
- A **skipped** suite job is not green. GitHub shows it as passed; this rule does not. The `full-suite` job enforces the same: it fails when any suite job did not succeed.
- A push after the approval makes it stale: the new head needs its own green run before the PR merges.
- A run started only by adding an unrelated label skips every job; it is not the full-suite run and does not count either way. Read the run for `opened`, `synchronize` or `reopened` on that head.
- The verdict cites the run: `CI: <run URL> on <short sha>, full suite green.` No line, no approval; the Technical Lead sends it back.

## What a core review checks

| Area | Expectation |
|---|---|
| Telemetry | Providers passed explicitly, no `otel.Set*` globals. Metric attributes bounded: never tenant, principal, workflow or request ids, never raw paths or client-supplied strings. Spans pass the attribute filter on server **and** client side. |
| Public listener | Everything on it is treated as external: new trace root, inbound `traceparent` only as a link, no inbound baggage. |
| Errors | Never echo values (tokens, emails, ids from the request). |
| Tenant data | Through `tenancy.InTenantTx` only, cross-tenant negative test present. |
| Workflow panics | In `internal/workflow/`, workflow code never panics with a value built from data (a record field, a definition value, an activity result, an error's text): the panic value and stack go to the worker's log, which the guard hides only for `nava.agent`. The history is safe: `nava-worker`'s failure converter replaces the text of every failed workflow task (AR-042, closed). Panic only with constant text; return an error instead, which the guard checks. |
| Migrations: foreign keys under FORCE RLS | A migration that validates a foreign key, or adds one without `NOT VALID`, on a FORCE-RLS table does it in one transaction under `nava_migrator` SELECT policies on both tables, dropped before COMMIT. Run bare by the owner, the check reads no rows and passes over any orphan. Pattern and evidence: [`docs/data/fk-validate-force-rls.md`](../data/fk-validate-force-rls.md). `db/fk_validate_force_rls_test.go` enforces it in `task test`. |
| Tests | Risky paths have a failing-case test; integration tests against real PostgreSQL, Keycloak or Temporal where the risk lives there (`testing-ci`). |
| Tests: timing (synctest) | A unit test that waits on a ticker, timer, timeout or another goroutine runs inside `synctest.Test` (`testing/synctest`). It waits with `synctest.Wait()` and moves the fake clock by an exact amount, so it asserts *which* tick changes the state, not "eventually within 5 s". There is no `time.Sleep` and no poll-with-deadline loop. An HTTP server in such a test is `httptest.NewTestServer(t, h)` (in-memory network; call `srv.Client()` before reading `srv.URL`). `httptest.NewServer`, a real `net.Listen` or a client with its own dialer is I/O outside the bubble and does not belong in one. Do not use it when the test must prove behaviour against real PostgreSQL, Keycloak, Temporal, sockets or the filesystem racing another writer: those stay real, tagged and polled. Advancing fake time runs every timer due in that span, so advance by a few intervals, not hours, when each tick does real work (an `os.Stat` poll). Examples: `internal/platform/health/health_test.go`, `internal/relay/edges_test.go` (TICK-968). |
| Tests: API operations | Every API operation × documented status has an HTTP→PostgreSQL integration test asserting the rows written/read, plus: invalid input writes nothing, idempotent replay writes once, cross-tenant is refused. Stub-only tests do not count. The link is a `// covers: <operationId> <status>` marker on the test, gated by `api/integration_coverage_test.go`; exemptions with a reason in `api/integration-coverage-exempt.json`. |
| TDD | The PR has a test-only commit before the implementation commit, and its description shows that commit's failing test output. The reviewer checks out the test commit and confirms it fails for the stated reason. A bug fix starts with a test that reproduces the bug. A tests-only change shows red by deliberately breaking the behaviour. No red evidence → `VERDICT: CHANGES`. |
| Size | One task per PR; a rewrite found in review is a new task unless the human says otherwise. |

## Change log

| Date | Change | By |
|---|---|---|
| 2026-10-16 | Created with rules 1 and 2 after TICK-89. | Technical Lead |
| 2026-10-17 | Technical Architect review (TICK-95) applied: rule 2 exemption limited to recorded decisions (R2-1); definitions narrowed to direct requires and new attribute keys; diff check and pre-T05 pin record; rule 2 wins over rule 1; `none (<reason>)` form. | Technical Lead |
| 2026-11-01 | "Workflow panics" row added for AR-042 (P3-26, TICK-362). | Security & Multi-Tenancy Reviewer |
| 2026-11-03 | "Tests: API operations" and "TDD" rows added (standing rules from vknavaladi; gate in TICK-510). | Quality, Testing & CI Advisor |
| 2026-11-09 | Rule 3 added: no approval of a story-branch PR before the full suite is green on the reviewed head; skipped is not green (TICK-638, raised on TICK-619). | Quality, Testing & CI Advisor |
| 2026-11-12 | "Migrations: foreign keys under FORCE RLS" row added (TICK-715, found in P3-40 / TICK-709). | Postgres & Data Modeling Specialist |
| 2026-11-19 | "Tests: timing (synctest)" row added: timing-dependent unit tests use `testing/synctest` and `httptest.NewTestServer` (TICK-968). | Quality, Testing & CI Advisor |

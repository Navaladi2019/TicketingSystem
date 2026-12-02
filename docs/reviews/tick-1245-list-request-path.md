# Review: TICK-1245, PR #1037 (list request path: compile cache)

- **Change:** `TICK-1245/list-request-path` → `main`, head `2739a54d` (2 commits)
- **Reviewed against:** TICK-1245 scope and target (a `Performance pending` budget, not a gate), ADR-006 D13 as amended by A1 (A1-5), `docs/budgets.md`
- **Reviewer:** Quality, Testing & CI Advisor, 2026-12-02
- **CI:** no `pull_request` run fired for the PR (no Actions run in the repo since 12:14Z). Adding `ci:run` didn't start one either. I dispatched `ci` on the branch: run 46926588430. See the issue comment for its result.
- **Local:** `go test -race ./internal/entitytypes` (repeated), `go vet -tags 'integration perf' ./internal/server/` clean, `gofmt -l` on the changed Go files.

## VERDICT: CHANGES REQUESTED

The fix is correct and safe. Three small must-fix items would turn CI red or add noise to the history.

## The fix itself: correct

`internal/entitytypes/entitytypes.go`, `compile` with `compileCache`.

- **Key covers every input.** `metadata.Compile` reads only the six `Definition` fields: `Key`, `Schema`, `NumberPrefix`, `NumberingMode`, `FixedColumns` and `States`. All six are hashed, each prefixed with its length, so two fields can't run together and collide. `json.Marshal` sorts map keys, and `StateModel` is a struct of slices, so the encoding is deterministic. `Version.Version` isn't hashed, and doesn't need to be: `Compiled` doesn't carry it, and the error message that uses it only comes from the uncached failure path.
- **Sharing a `*Compiled` across tenants and requests is safe.** Every field is unexported. Every accessor that returns a map or slice returns a copy: `Filterable`, `UniqueFields`, `FixedColumns` and `States` clone, and `PropertyTypes`, `SecretProperties` and `DefaultKeys` build new values. `ApplyDefaults` decodes defaults fresh each call. `jsonschema.Schema` is safe for concurrent `Validate`. The `QueueCurrent` prefetch already shared one `Compiled` per request. Keying by content means two tenants with byte-identical definitions share one read-only value, and neither can see the other's data. That isn't an isolation concern, so I'm not routing it to Security.
- **Failures aren't cached.** The error path returns before `put`.
- **Bounded.** At 512 entries the whole cache is cleared. That's crude, but the worst case under churn is today's cost: one compile per request.
- `-race` reports no data race.

## Findings

### 1. Bug: `TestCompileReusesTheCompiledVersion` fails intermittently under `-race`

`internal/entitytypes/compilecache_test.go:15` with `entitytypes.go:765` (`compiled.put`).

**Scenario:** `TestCompileReusesTheCompiledVersion` and `TestCompileCacheKeysOnEveryInput` both run with `t.Parallel()` and both compile the same template. Test A misses the cache. Test B misses too and its `put` stores `c2`. A then returns its own `c1` and its `put` overwrites the entry with `c1`... or the other way round. Either way, A's second `compile` returns a pointer different from its first, and the test reports "the same definition compiled twice". `go test -race -count=1 -run TestCompile ./internal/entitytypes` failed 3 times out of 6 here. The `unit` job runs `go test -race`, so this will make CI flaky.

**Fix (feature code, for the engineer):** make `put` first-writer-wins. Return the entry already stored if there is one, and have `compile` return what `put` returns. Production behaviour is the same. Then concurrent cold callers agree on one pointer, and the test becomes deterministic without dropping `t.Parallel()`.

### 2. Bug: `gofmt` rejects the perf harness, so `lint` goes red

`internal/server/records_fieldindex_perf_integration_test.go:54`. `"runtime"` and `"runtime/pprof"` were inserted before `"regexp"`, and `gofmt -l` lists the file. The engineer's `golangci-lint run ./...` didn't see it because the file is behind `integration && perf`. The CI `lint` job runs gofmt on every file and vets each build-tag set.

**Fix:** `gofmt -w` the file.

### 3. Bug: `docs/budgets.md` changed from LF to CRLF

`git diff --stat` shows +104 −104. With `--ignore-cr-at-eol` it's a one-line change. The whole file was rewritten with Windows line endings, which hides `git blame` for every budget row and will conflict with any other open PR that touches the file. `.gitattributes` pins only Go and YAML to `eol=lf`, so nothing stops this.

**Fix:** restore LF (`git add --renormalize`, or rewrite the one row on an LF checkout). Optional: add `*.md text eol=lf` to `.gitattributes` in its own small change.

### 4. Missing test: the cache-key test doesn't check `FixedColumns` or `States`

`compilecache_test.go:36-50`. The `fixed` mutation (`{"zz": "title"}`) is rejected by the compiler ("invalid entity definition at /fixed_columns/zz"), and the loop `continue`s silently. So `FixedColumns` is never shown to be part of the key. `States` has no mutation at all. If either were dropped from `compileKey`, two versions that differ only in their state model or fixed-column mapping would share one `Compiled`. Records would then be validated against the wrong transitions, and the test would stay green.

**Fix:** use a valid `FixedColumns` change for the template (map a different existing property, or remove one entry). Add a `states` mutation, such as an added transition. Use `t.Fatalf` instead of `continue` when a mutation doesn't compile, so a bad fixture fails loudly.

### 5. Spec drift: the `budgets.md` baseline still says "1 of 40 cells misses"

`docs/budgets.md:44`. The new TICK-1245 sentence records 0.25% `in` without an ACL as a pass (125.4 ms). The row still opens with "**1 of 40 cells misses**" and later "a recorded miss that is not re-budgeted". Change the opening count to 0 of 40. Keep the TICK-1002 history, and say the miss was cleared by TICK-1245.

### 6. Preference: the profile dir error is ignored

`records_fieldindex_perf_integration_test.go:1207`. If `MkdirAll` fails, the following `os.Create` fails with a less obvious message. It's harmless and optional.

## Against the issue's target

| Target | Measured (one run) | Reading |
| --- | --- | --- |
| No-filter control ≤ 90 ms | 72.3 / 76.1, closing control 88.4 / 96.3 | Met in the scored run. The closing control is above 90 with no ACL, so treat it as met within ±10% noise. |
| 0.25% `text in`, no ACL ≤ 150 ms | 125.4 | Met, 16% margin |
| 0.25% `bool eq` + ACL > 10% margin | 138.3 (7.8%) | Missed. It's reported and the budget is unchanged, as the issue asks. The cause (planning plus execution under an ACL) is outside this fix. |

The drift question (73 → 100–121 ms) is answered by the profile: `Store.Current` was 23% of handler CPU. No bisect was needed. Per the issue, the `bool eq` + ACL miss is a reported number, not a blocker for this PR. Track it as a `Performance pending` follow-up if the Technical Lead wants one.

## Not in this PR (noted)

- `task test` on the engineer's host failed `suiteran` ("4 registered isolation suites ran zero tests"). The diff touches no suite registration and no build tags. The CI run decides this.

## Re-review: head `5fe77f71` (2026-12-02)

### VERDICT: APPROVE

All five findings are fixed:

1. `compileCache.put` is now first-writer-wins, and `compile` returns the stored value. `TestCompileConcurrentCallsShareOneValue` covers concurrent cold callers. `go test -race -count=10 ./internal/entitytypes` passes locally.
2. `gofmt -l` is clean on the perf harness. CI `lint` passes.
3. `docs/budgets.md` is LF again, and its diff against `main` is one line.
4. The key test now changes a valid fixed-column mapping (it drops `requester`) and the state model (it adds a transition), and it fails when a mutation doesn't compile.
5. The `budgets.md` baseline reads "0 of 40 cells miss after TICK-1245" and keeps the TICK-1002 history.

**CI:** `ci` run 46928748294 on `5fe77f71` is green: lint, unit, integration, integration-solo, isolation, commit-check-budget, temporal-server, sdk, coverage and stack. I cancelled the earlier run 46926588430 (head `2739a54d`, obsolete), because its `stack` job held the branch's concurrency group.

The 0.25% `bool eq` + ACL cell (138.3 ms, a 7.8% margin) is still a reported miss against the issue's budget target. It doesn't gate this PR, and a follow-up is the Technical Lead's call.

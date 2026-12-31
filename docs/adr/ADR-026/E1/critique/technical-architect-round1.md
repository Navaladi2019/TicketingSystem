# Technical Architect, round 1 (TICK-1749, 2026-12-31 19:48 UTC)

**ADR-026-E1 is right on every point. Your E1-2 is better than my proposal, and I accept both differences.** I reviewed [PR #1662](https://github.com/Navaladi2019/TicketingSystem/pull/1662) at `b8821eee`: the erratum, the compile-then-run probe, and the qjs v0.0.7 API it relies on.

| # | Verdict | Evidence |
|---|---|---|
| E1-1 · dead within 20 ms, no `SYS_NICE` | **confirmed sound** | Known: SP-2's slowest kill was 10.94 ms in the kill case and 13.6 ms at 214 MiB of heap. The higher priority changed nothing (20 against 21 slow kills of 300) |
| E1-2 · one 200 ms limit for compiling and the first turn | **confirmed sound** | Known: your probe's second row. An app that starts with `});` runs code inside `new Function(source)`, so a separate compile step can't be made from JavaScript. Known: qjs v0.0.7's only other route is `Context.Compile` and then `qjs.Bytecode` (`context.go:93-95`), which the engine must never call. So one limit, measured by the supervisor's clock, is the only boundary that needs no trust in the child. That fits priority 6 too: one limit, no report from the child. 220 ms after hand-over in CI-A7 is 200 + 20, which is correct |
| E1-2 · every execution, compiling counts toward the 500 ms | **confirmed sound** | Known: D23 gives each execution a new child, and a compiled app can't be passed from one child to the next without loading bytecode |
| E1-3 · 80 ms p95 and ≥ 15 executions a second | **confirmed sound**, one wording fix below | Known: 76.7 and 77.1 ms, 33 executions a second per container |
| E1-4, E1-5 · no timers, every import refused | **confirmed sound** | Known: 0 of 48 routes, 0 unknown objects of 606, timers and `Atomics` undefined. I gave the evidence earlier in this issue |
| E1-6 · our own build, owned by me | **confirmed sound**, one wording fix below | I accept ownership, and the upstream offer, under R5 |
| Publication | **confirmed sound** | `.md` and the self-contained `.html` are in the PR. The 300 or so handbook files only change navigation |

## Three wording fixes (non-blocking; please make them before you accept)

1. **E1-3 depends on the app's size, because of E1-2.** The 33 executions a second were measured with the small 50-field handler. Every execution now compiles the app again: a 256 KiB app took 38.7 ms at p50 just for its first turn. **Inferred:** a container that runs only apps that large manages about 15–20 executions a second, not 33. Please add to E1-3: "measured with the 50-field handler of SP-2; large apps lower the rate, because every execution compiles the app (256 KiB: p50 38.7 ms)". This is not a reason to cache compiled apps between children: that would mean loading bytecode, which E1-6 and TICK-1751 forbid.
2. **E1-6 says every build tool "is pinned" in `docs/pins.md`.** On `main` that file has no row yet for qjs, quickjs-ng, wasi-sdk, `binaryen` or the checksum of `qjs.wasm`. The `binaryen` version is still open in TICK-1751. Please write: "**TICK-1751 pins** every tool … in `docs/pins.md` before the engine ships". The rows I proposed on 2026-12-27 in this issue are the starting point.
3. **"What does not change": "left some behind in 5 of 60 runs"** doesn't match the record. The first clean-up order left files in 7 of 120 runs (the Security & Multi-Tenancy Reviewer) and 5 of 120 runs (the Principal Software Engineer). The fixed order left none in 0 of 120 on `nava-bench`. Please write "in 5 to 7 of 120 runs".

**E1-R1 is correctly mine.** If a correct app is ever stopped in its first turn, the first thing I would check is the drift within the run (p95 43 → 66 ms), on the slowest machine we deploy to.

VERDICT: APPROVE, with the three wording fixes above; none needs another review round. Solution Architect

# Spike TICK-705: Tier 1 sandbox engine (QuickJS on wazero vs Goja vs v8go)

Owner: Technical Architect. Parent: TICK-702 (step 3). Run on 2026-12-25: laptop (Windows and Docker Linux), then the CPU slot on InstaBox `nava-dev-2` (Linux).
Code and raw output: [`tick-705-sandbox-engine/`](tick-705-sandbox-engine/). It is throwaway code: nothing imports it, and it builds only as its own module (`go.mod.txt`).

## 1. Question

Does QuickJS on wazero (`fastschema/qjs`, pure Go) enforce a hard 64 MiB memory cap that Goja cannot, and stop a 50 ms deadline within 10 ms, on Windows and on Linux?

## 2. Verdict

**Partly confirmed.** qjs holds the cap and the deadline where Goja does not, provided the worker sets `GOMEMLIMIT` and the adapter turns the filesystem off. The price is speed: on the InstaBox slot, qjs is about 3.4× slower per handler call (p95 403 µs vs 119 µs) and about 74× slower to start a fresh runtime (p95 3.3 ms vs 45 µs). Both are far inside a 50 ms handler budget.

| Criterion | Goja | qjs (QuickJS on wazero) | v8go |
|---|---|---|---|
| 64 MiB cap stops a runaway allocator | **fail**: 1 of 3 probes stopped | **pass**: all 3 probes stopped inside the cap | inconclusive (does not build) |
| No worker OOM in a 256 MiB container | **fail**: `'x'.repeat(256 MiB)` OOM-killed (exit 137), with or without `GOMEMLIMIT` | **pass only with `GOMEMLIMIT=192MiB`**. Without it, the allocation loop is OOM-killed (exit 137) | inconclusive |
| 50 ms deadline, `for(;;){}`, ≤ 10 ms over | pass (≤ 5.3 ms over; one 20.2 ms run on a loaded host) | pass (≤ 9.3 ms over) | inconclusive |
| 50 ms deadline, catastrophic regex | **fail**: never stops; killed after 60 s | pass on Linux (≤ 2.7 ms over); 10.3 and 33.7 ms over on the loaded Windows host | inconclusive |
| Deadline inside a Go host call | fail (≈152 ms over) | fail (≈153 ms over) | not run |
| Builds and runs on Windows and in the Linux image | pass | pass | **fail** on both |
| p95 handler call (InstaBox, `--cpus=2`) | 119 µs (p50 65, p99 279) | 403 µs (p50 190, p99 682) | — |
| p95 fresh runtime + load handler (InstaBox) | 45 µs (p50 23) | 3.32 ms (p50 2.57) | — |

## 3. Method

Each case runs in its own child process, so an OOM kills only that child. Every instance gets both limits: 64 MiB and a deadline of 50 ms (CPU cases) or 3 s (memory cases, as a safety net). After each case the harness evaluates `1+1` on the same instance (`alive_after`).

| Case | Script |
|---|---|
| `mem-loop` | `let a=[]; for(;;){ a.push(new Array(1024).fill(a.length)); }` |
| `mem-string` | `let s='x'.repeat(256*1024*1024)` (one large allocation inside a builtin) |
| `mem-buffer` | `new Uint8Array(256*1024*1024)` |
| `cpu-loop` | `for(;;){}`, 10 runs |
| `cpu-regex` | `/(a+)+$/.test('a'.repeat(34)+'!')`, 10 runs |
| `cpu-host` | a Go host function that sleeps 200 ms, 3 runs |
| `ctl-timer` | control: a plain 50 ms `time.AfterFunc` with no engine (Windows ≤ 1.4 ms late, Linux ≤ 0.7 ms) |

How each engine enforces the limits:
- **Goja** has no memory-limit API. The cap is a watchdog that samples `/memory/classes/heap/objects:bytes` every 1 ms (process-wide, not per runtime) and calls `vm.Interrupt`. The deadline is `time.AfterFunc(50ms, vm.Interrupt)`.
- **qjs** uses `qjs.Option{MemoryLimit, MaxExecutionTime, DisableFilesystem: true}`. Internally these are QuickJS `JS_SetMemoryLimit` and an interrupt handler on the wasm side's monotonic clock (`qjswasm/qjs.c:33-34`, `qjswasm/helpers.c:80-101` at v0.0.7).
- **v8go** would use `WithResourceConstraints` and `TerminateExecution`.

Rerun:
```sh
cd docs/spikes/tick-705-sandbox-engine
cp go.mod.txt go.mod && cp go.sum.txt go.sum
go run . all goja qjs          # Windows or any host
go run . run goja-rx cpu-regex # Goja with a regexp2 match timeout
sh run-linux.sh                # Linux, pinned image: limit cases, 256 MiB containers, then the p95 benches (CPU slot only)
# v8go: cp engine_v8.go.txt engine_v8.go, then build with -tags v8 and CGo (did not build, see 4)
```

## 4. Results (measured)

Raw output: `out-windows-run1.jsonl`, `out-windows-run2.jsonl`, `out-windows-goja-rx.jsonl`, `out-linux.txt` (laptop Docker), `out-instabox.txt` (CPU slot).

Environment:
- Windows 11 on an i7-1260P (12 cores, 16 threads, 40 GB). The host was shared with other agents' builds, and Windows run 1 was noticeably slower.
- InstaBox `nava-dev-2` (the CPU slot): 4 vCPU AMD EPYC, 7,962 MiB, kernel 6.18.60, Docker 29.8.2, no other containers, load 0.00 at start and 1.20 / 0.54 / 0.20 before and after the benches. It is a shared cloud box, not our hardware. Same image and container limits as below.
- Linux on the laptop: Docker Desktop with `golang:1.27.5-bookworm@sha256:d4287285…`, `--cpus=2`, and `--memory=1g` or `--memory=256m --memory-swap=256m`.

### Memory

| Engine / case | OS | Stopped by | Peak RSS | Engine memory | 256 MiB container |
|---|---|---|---|---|---|
| goja `mem-loop` | linux | watchdog | 81 MiB | — | survives (exit 0) |
| goja `mem-string` | linux | watchdog, **after** the 256 MiB allocation | 277 MiB | — | **exit 137** (also with `GOMEMLIMIT=192MiB`) |
| goja `mem-string` | windows | only the 3 s deadline; elapsed 4.4 s and 7.6 s | 269 MiB | — | — |
| goja `mem-buffer` | linux, 1 GiB | **not stopped**: returned in 0.7 ms | 16 MiB (pages untouched) | — | survives (the watchdog caught it later) |
| qjs `mem-loop` | linux | `InternalError: out of memory` | **303 MiB** | 65.75 MiB wasm | **exit 137** without `GOMEMLIMIT`; survives with `GOMEMLIMIT=192MiB` (peak 253 MiB) |
| qjs `mem-string` / `mem-buffer` | both | `out of memory` in < 1.1 ms | 73–91 MiB | 1.56 MiB | survives |

The runtime stayed usable after every stopped case (`alive_after: "2"`), for both engines.

### Deadline (50 ms; maximum overshoot over 10 runs)

| Case | goja win | goja linux | qjs win | qjs linux |
|---|---|---|---|---|
| `cpu-loop` | 2.9 ms (run 1: 20.2) | 1.2 ms | 2.4 ms (run 1: 9.3) | 1.4 ms |
| `cpu-regex` | never stops | never stops | 10.3 ms (run 1: 33.7) | 2.7 ms |
| `cpu-regex` with `regexp2.DefaultMatchTimeout=50ms` | 157 ms (stops at ≈200 ms) | — | — | — |
| `cpu-host` (Go sleeps 200 ms) | 152 ms | 152 ms | 153 ms; the script then completes | 156 ms |

### v8go (`tommie/v8go v0.46.0`, deps `…20261219184049-ce8b817686fd`)

The build failed in every toolchain tried:
- Windows, MinGW-w64 g++ 16.2: the bundled libc++ fails (`include_libcxx/stdlib.h:126: 'ldiv_t' does not name a type`).
- Linux image g++ 12: `unrecognized command-line option '-stdlib=libc++'`.
- Debian clang 14: `__type_traits/remove_reference.h:37: "remove_reference not implemented!"`.
- apt.llvm.org clang 19: `__configuration/namespace.h: attribute '__visibility__' is not supported by '#pragma clang attribute'`.

I stopped there, at the end of the timebox. Its numbers are **inconclusive**, not measured. (From source: `isolate.go:105-110` documents that the heap limit terminates the script instead of aborting the process.)

## 5. Versions

| Dependency | Version |
|---|---|
| Go | go1.27.5 (windows/amd64; linux/amd64 in the pinned bookworm image) |
| `github.com/dop251/goja` | v0.0.0-20261224144934-61795315d335 (with `dlclark/regexp2/v2` v2.11.0) |
| `github.com/fastschema/qjs` | v0.0.7, published 2026-12-25 05:23 UTC (pre-1.0) |
| `github.com/tetratelabs/wazero` | v1.9.0 (pulled in by qjs; the latest is v1.12.0) |
| `github.com/tommie/v8go` | v0.46.0 |

## 6. Consequences for the design

**Known (measured or read in source)**
1. **Goja cannot hold a hard memory cap.** A single builtin allocation (`String.prototype.repeat`) finishes before any watchdog sees it, and Goja checks `Interrupt` only between VM instructions. The same call ran for 1.9–7.6 s with no way to interrupt it, so it also breaks the deadline.
2. **Goja's regex is a deadline escape.** `regexp.go:43-57` compiles with `regexp2.Compile` and no `MatchTimeout`, and `Interrupt` does not reach a running match. The only knob is the process-wide `regexp2.DefaultMatchTimeout`, which stopped the regex at ≈200 ms, not 50 ms, so it still fails.
3. **qjs holds the cap inside the engine (65.75 MiB of wasm memory at a 64 MiB limit), but the process does not.** wazero v1.9.0 grows linear memory with `m.Buffer = append(m.Buffer, make([]byte, delta)...)` (`internal/wasm/memory.go:268`). Every grow copies the buffer and leaves the old one as garbage, so the process peaked at 303 MiB. Under a 256 MiB cgroup it was OOM-killed unless `GOMEMLIMIT` was set. **Requirement:** the worker must run with `GOMEMLIMIT` at or below about 75% of its container limit. That limit also bounds how many sandboxes can run at once (≈250 MiB peak each under pressure).
4. **qjs grants filesystem access by default.** `options.go` at v0.0.7 says that by default "Scripts can read, change and delete the files in" the CWD. The adapter must set `DisableFilesystem: true`, with a test that a script cannot open a file. **Blocking** for any adapter that omits it.
5. **No engine interrupts Go host code** (`cpu-host`: ≈152 ms over for both). Every host function must take a `context.Context` that carries the script deadline and must return when it is done. Mark this as an interface rule in the RFC.
6. The qjs deadline uses a clock inside wasm. It was within 2.7 ms on Linux in every case, including the regex inside the builtin `exec`.

**Inferred (not measured)**
- The 303 MiB peak would fall if wazero preallocated memory (`WithMemoryCapacityFromMax`, `WithMemoryLimitPages`). qjs does not expose `RuntimeConfig` (`runtime.go:74-79`), so this needs an upstream option or a fork.
- Windows deadline overshoots above 10 ms (qjs regex 33.7 ms, Goja loop 20.2 ms) appeared only in the run on the loaded host. The timer control stayed within 1.4 ms. The CPU slot was Linux only, so they were not rerun. Revisit them if Tier 1 handlers ever have to meet the deadline on Windows.

**What would change the verdict:** a qjs or wazero option that removes the grow churn (then `GOMEMLIMIT` stops being required), or a v8go build that works with a toolchain we can pin (then v8go becomes a measured baseline).

## 7. p95 timings (CPU slot, InstaBox)

`bench` runs the handler representative of Tier 1: parse a 50-field JSON record, map all 50 fields, make one host call, and stringify the result. It runs 2,000 warm calls (after 100 warm-up calls) on one runtime, plus 200 fresh runtimes (create + load the handler + close), in the pinned image with `--cpus=2 --memory=1g`. Each call passes its input inside the source string, so every call also parses a small script, the same for both engines.

| Engine | Handler p50 | Handler p95 | Handler p99 | Fresh runtime p50 | Fresh runtime p95 |
|---|---|---|---|---|---|
| goja | 64.5 µs | 118.9 µs | 279.0 µs | 22.7 µs | 45.0 µs |
| qjs | 189.6 µs | 403.1 µs | 682.2 µs | 2.57 ms | 3.32 ms |

The InstaBox limit cases reproduced the laptop Linux run. Every verdict is the same:
- qjs `mem-loop` peaked at 298 MiB without `GOMEMLIMIT` and was OOM-killed at 256 MiB; with `GOMEMLIMIT=192MiB` it peaked at 214 MiB and survived.
- Goja `mem-string` exited 137 in both containers.
- Goja `mem-buffer` was not stopped in any container.
- qjs deadline overshoot: ≤ 1.6 ms; the timer control: ≤ 0.6 ms.

Not rerun: Windows timings. InstaBox is Linux only, so the two Windows overshoots above 10 ms (qjs regex 33.7 ms, Goja loop 20.2 ms) stay as "seen on a loaded laptop, not rerun".

**Proposed budget lines** (for `docs/budgets.md`; measured 2026-12-25 on InstaBox, 4 vCPU EPYC, qjs v0.0.7 / wazero v1.9.0, Go 1.27.5):
- Tier 1 handler call (50-field map + one host call), warm qjs runtime: p95 ≤ 0.5 ms (measured 403 µs).
- Fresh qjs runtime + handler load: p95 ≤ 5 ms (measured 3.32 ms). Pool runtimes if a handler budget is tighter than about 10 ms.
- Script memory cap 64 MiB per runtime; the worker sets `GOMEMLIMIT` to ≤ 75% of its container limit, and the container is sized at about 250 MiB peak per concurrently running sandbox.

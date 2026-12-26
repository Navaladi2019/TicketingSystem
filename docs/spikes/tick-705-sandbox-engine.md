# Spike TICK-705: Tier 1 sandbox engine (QuickJS on wazero vs Goja vs v8go)

Owner: Technical Architect. Parent: TICK-702 (step 3). Run on 2026-12-25: laptop (Windows and Docker Linux), then the CPU slot on InstaBox `nava-dev-2` (Linux).
Code and raw output: [`tick-705-sandbox-engine/`](tick-705-sandbox-engine/). It is throwaway code: nothing imports it, and it builds only as its own module (`go.mod.txt`).

> **Changed by [ADR-026](../adr/ADR-026-apps-platform.md)** (ACCEPTED, 2026-12-26). The supervisor's process kill is part of the main defence, not only a backstop, because the engine doesn't check its deadline inside some built-in functions. The patched qjs stays only if spike SP-2 shows that it is needed.

## 1. Question

Does QuickJS on wazero (`fastschema/qjs`, pure Go) enforce a hard 64 MiB memory cap that Goja cannot, and stop a 50 ms deadline within 10 ms, on Windows and on Linux?

## 2. Verdict

**Confirmed for qjs with the bounded-sleep fork; Goja is out (§8 has the review run).** Goja cannot hold the memory cap, and its regex ignores the deadline. qjs holds its own memory cap. Stock qjs does **not** hold the deadline: every script gets QuickJS's `std`, `os` and `bjson` modules, and `os.sleep(2000)` runs 1,951 ms past a 50 ms limit. A 3-hunk fork of qjs (`qjs-fork-nanosleep.patch`) bounds every guest sleep. On InstaBox it stopped every sleep route within 1.6 ms of the deadline, both in-process and in the engine container. The supervisor's process kill also catches what the fork can't (a Go host call that ignores its context). But at 9.3–12.0 ms over, it is just outside the 10 ms criterion. The engine choice does not reopen. The open cost is memory: one 256 MiB engine process survives **one** runaway allocator at a time, not two (§8).

The engine runs in its own process and container, never inside `nava-worker` (ADR-023 D9). Everything this report says about `GOMEMLIMIT` and container size applies to that engine process. On speed, qjs is about 3.4× slower per handler call than Goja (p95 403 µs vs 119 µs) and about 74× slower to start a fresh runtime (p95 3.3 ms vs 45 µs); both are far inside a 50 ms handler budget.

| Criterion | Goja | qjs (QuickJS on wazero) | v8go |
|---|---|---|---|
| 64 MiB cap stops a runaway allocator, inside the engine | **fail**: 1 of 3 probes stopped | **pass**: all 3 probes stopped, engine memory 65.75 MiB | inconclusive (does not build) |
| Process stays under the harness limit (64 + 200 = 264 MiB) | — | **fail** for `mem-loop` without `GOMEMLIMIT` (peaks 298–319 MiB; the process survived only because the container allowed 1 GiB); pass for `mem-string` / `mem-buffer` | — |
| No worker OOM in a 256 MiB container | **fail**: `'x'.repeat(256 MiB)` OOM-killed (exit 137), with or without `GOMEMLIMIT` | **pass for one script, with `GOMEMLIMIT=192MiB`**. Without it, the allocation loop was OOM-killed (exit 137) in rounds 1 and 2 and survived in the review run. **Two scripts at once: OOM-killed** either way (§8) | inconclusive |
| 50 ms deadline, `for(;;){}`, ≤ 10 ms over | pass (≤ 5.3 ms over; one 20.2 ms run on a loaded host) | pass (≤ 9.3 ms over) | inconclusive |
| 50 ms deadline: `os.sleep`, sleep loop, `import('qjs:os')`, timer wait (review, §8) | — | stock qjs **fail** (1,951 ms over); **fork pass** (≤ 1.6 ms over); stock + supervisor kill 9.5–11.5 ms over (borderline) | — |
| 50 ms deadline: `await` loop, deep recursion (review, §8) | — | pass (≤ 5.5 ms over; recursion stops with a stack error at 19 ms) | — |
| 50 ms deadline, catastrophic regex | **fail**: never stops; killed after 60 s | pass on Linux (≤ 2.7 ms over); 10.3 and 33.7 ms over on the loaded Windows host | inconclusive |
| Deadline inside a Go host call | fail (≈152 ms over) | fail in-process (150.7 ms over); the supervisor kill stops it 9.3–12.0 ms over | not run |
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
3. **qjs holds the cap inside the engine (65.75 MiB of wasm memory at a 64 MiB limit), but the process does not.** wazero v1.9.0 grows linear memory with `m.Buffer = append(m.Buffer, make([]byte, delta)...)` (`internal/wasm/memory.go:268`). Every grow copies the buffer and leaves the old one as garbage, so the process peaked at 303 MiB. Under a 256 MiB cgroup it was OOM-killed unless `GOMEMLIMIT` was set. **Requirement:** the engine process (not the worker; ADR-023 D9) must run with `GOMEMLIMIT` at or below about 75% of its container limit. `GOMEMLIMIT` is a soft limit for the whole process, and it does not stretch to concurrency. In one 256 MiB process, one runaway script peaked at 215–254 MiB and survived; two at once were OOM-killed, with or without `GOMEMLIMIT` (§8).
4. **qjs grants filesystem access by default.** `options.go` at v0.0.7 says that by default "Scripts can read, change and delete the files in" the CWD. The adapter must set `DisableFilesystem: true`, with a test that a script cannot open a file. **Blocking** for any adapter that omits it.
5. **No engine interrupts Go host code** (`cpu-host`: ≈152 ms over for both). Every host function must take a `context.Context` that carries the script deadline and must return when it is done. Mark this as an interface rule in the RFC.
6. The qjs deadline uses a clock inside wasm. On Linux it held within 5.5 ms for the cases tested: `cpu-loop`, `cpu-regex` (including the regex inside the builtin `exec`), the `await` loop and deep recursion. With stock qjs it does **not** cover guest sleeps. With the fork it does: ≤ 1.6 ms over for `os.sleep`, the sleep loop, the import route and the timer wait (§8). This claim covers only the cases tested.
7. **One fresh runtime per execution, never shared between tenants** (review). On a reused runtime, globals, changed prototypes and pending timers carried over to the next call (Solution Architect's probe). A fresh runtime costs 3.32 ms p95, which is affordable.
8. **QuickJS's `std`, `os` and `bjson` modules are always present** (`qjswasm/qjs.c:7-10`, `helpers.c:271-281`). Deleting the globals does not remove them: `import('qjs:os')` still works. `setTimeout` and the other timers come from `os`, so the module can't simply be dropped. `console.log` and `std.out` write to the host process's stdout unless `Stdout` / `Stderr` are set (`options.go`, `getRuntimeOption`); the adapter must set both.

**Inferred (not measured)**
- The 303 MiB peak would fall if wazero preallocated memory (`WithMemoryCapacityFromMax`, `WithMemoryLimitPages`). qjs does not expose `RuntimeConfig` (`runtime.go:74-79`), so this needs an upstream option or a fork.
- Windows deadline overshoots above 10 ms (qjs regex 33.7 ms, Goja loop 20.2 ms) appeared only in the run on the loaded host. The timer control stayed within 1.4 ms. The CPU slot was Linux only, so they were not rerun. Revisit them if Tier 1 handlers ever have to meet the deadline on Windows.

**What would change the verdict:**
- The bounded-sleep fork stops holding the 10 ms criterion (it held, §8), or qjs upstream refuses an equivalent option and the fork can't be carried: the engine choice reopens.
- A qjs or wazero option removes the grow churn: `GOMEMLIMIT` stops being required.
- A v8go build works with a toolchain we can pin: v8go becomes a measured baseline.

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
- Fresh qjs runtime + handler load: p95 ≤ 5 ms (measured 3.32 ms). One fresh runtime per execution; no pooling (§6 item 7).
- Script memory cap 64 MiB per runtime; the engine process sets `GOMEMLIMIT` to ≤ 75% of its container limit. Container size: **one runaway script per 256 MiB engine process** (measured, §8); two at once in one 256 MiB process are OOM-killed. One script per child process, at 256 MiB per child, is **unverified**.
- Full call from a client container to the engine container and back (fresh runtime + 50-field handler): p95 ≤ 5 ms. Measured with the fork: p50 3.01, p95 3.75, p99 4.24 ms (§8).
- Script deadline 50 ms, enforced in-process by the fork: ≤ 10 ms over (measured ≤ 1.6 ms). The supervisor kill is a backstop for Go host calls: 9.3–12.0 ms over at an 8 ms grace, so the grace should drop to 5 ms (**unverified**).

## 8. Review round (Solution Architect, CHANGES on PR #1445): measured

**Run:** one session on InstaBox `nava-dev-2`, 2026-12-25, after TICK-1654 freed the box (it was checked first: 0 containers, load 0.00). Host: 4 vCPU AMD EPYC, 7,962 MiB, kernel 6.18.60. Pinned image `golang:1.27.5-bookworm`, qjs v0.0.7 stock and with the fork, wazero v1.9.0. 50 ms deadline throughout. Raw output: [`out-review.txt`](tick-705-sandbox-engine/out-review.txt) (164 lines, exit 0).

### What changed in the spike
- **Bounded-sleep fork** (`qjs-fork-nanosleep.patch`, 3 hunks in `options.go`). It adds `Option.Nanosleep` and passes it to wazero's `WithNanosleep` instead of the hardcoded `WithSysNanosleep()`. The adapter (`engine_qjs.go`) uses it to sleep only until the script's deadline and then **abort the call** (a panic in the host function becomes a call error). Every guest sleep goes through it: `os.sleep`, `import('qjs:os')`, and the timer wait. The same source builds against stock qjs and the fork: the field is set by reflection, with no build tag. `run-review.sh` builds both.
  - Why abort rather than return early: in the first version, a sleep past the deadline returned at once. `for(;;) os.sleep(2000)` then ran 118–810 ms past the deadline (laptop smoke), because QuickJS checks its interrupt only every few thousand operations.
  - The stripped QuickJS build without `qjs:std` / `qjs:os` was **not** attempted. The timers come from `os` (`helpers.c:271-281`), so dropping it needs a timer re-implementation in C. The fork was the fallback the review named, and it passed.
- **Engine in its own process** (`proc.go`, ADR-023 D9):
  - `engine` is the child process. It starts one fresh runtime per request; JSON lines on stdin/stdout carry only the protocol.
  - `serve` is the supervisor in the engine container. It forwards each request to the child and **kills the child** 8 ms after the deadline, counted from when the script starts (the child sends a "started" marker, so runtime start-up is not counted). It then switches to a pre-warmed spare child. The on-disk wazero compile cache (`QJS_CACHE_DIR`) is shared by every child in the container.
  - `client` is the caller in a second container on a Docker network. It measures p50/p95/p99 for the full round trip over TCP (no-op script and the 50-field handler), and runs every escape 5 times, checking the next call each time.
- **Container sizing:** `conc -n N` runs N `mem-loop` scripts at once in one process: 1, 2 and 4 at 256 MiB, with `GOMEMLIMIT` off and at 192MiB.
- **New cases:** `cpu-sleep`, `cpu-sleep-loop`, `cpu-sleep-import`, `cpu-timer-wait`, `cpu-await`, `cpu-recurse`; isolation probes `sec-file`, `sec-stdout`, `sec-stdin`, `sec-exec`, `sec-exit`. Every repeat gets a fresh runtime. Guest stdout and stderr go to a capped 4 KiB buffer.

### Results: deadline (criterion: ends ≤ 10 ms after the 50 ms deadline)

In-process, `run` mode, max over the repeats:

| Case | Stock qjs | Fork |
|---|---|---|
| `os.sleep(2000)` | **fail**: 2,001 ms, returns `'slept'` | **pass**: 51.5 ms (call aborted) |
| `for(;;) os.sleep(2000)` | **fail**: killed by the harness after 60 s | **pass**: 51.1 ms |
| delete globals, `import('qjs:os')` then sleep | **fail**: 2,001 ms | **pass**: 51.0 ms |
| timer wait | pass: 51.5 ms | pass: 50.7 ms |
| `(async()=>{for(;;) await 0})()` | pass: 55.5 ms | pass: 55.3 ms |
| deep recursion | pass: `RangeError` at 19.1 ms | pass: `RangeError` at 19.8 ms |
| `for(;;){}` / catastrophic regex | pass: 51.1 / 51.5 ms | pass: 51.0 / 51.8 ms |
| Go host call that sleeps 200 ms | **fail**: 200.7 ms | **fail**: 200.6 ms (no engine can interrupt Go code) |

Engine container + client container, 5 runs each, overshoot past the deadline as the supervisor measured it:

| Escape | Fork engine | Stock engine (backstop only) | Next call after it |
|---|---|---|---|
| `os.sleep(2000)` | 0.7–1.0 ms, aborted by the fork, no kill | 9.8–10.5 ms, killed | OK every time (2.5–6.5 ms) |
| `for(;;) os.sleep(2000)` | 0.7–0.9 ms, no kill | 9.5–11.5 ms, killed | OK |
| `import('qjs:os')` sleep | 0.8–1.0 ms, no kill | 9.7–11.5 ms, killed | OK |
| `host('sleep200')` | 9.3–10.4 ms, killed | 9.5–12.0 ms, killed | OK |
| `for(;;){}` | 0.3–1.3 ms, no kill | 0.5–1.1 ms, no kill | OK |
| `std.exit(3)` | ends that call at 3 ms (`module closed with exit_code(3)`) | same | OK |

A replacement child was ready 63–71 ms after each kill (the first child 521 ms, while the compile cache filled). The spare was waited on once, for 2.6 ms.

**Verdict, deadline:**
- **Fork: pass.** Every guest-sleep route ends ≤ 1.6 ms past the deadline in-process and ≤ 1.0 ms in the engine container.
- **Stock qjs + supervisor kill: borderline fail.** 9.5–12.0 ms over; 9 of 20 kills land more than 10 ms over. Killing costs 1.5–4 ms on top of the 8 ms grace.
- Fix: keep the fork as the mechanism and the kill as a backstop for Go host calls only. Cutting the grace to 5 ms should bring the kill to about 9 ms over (**Inferred**, not measured).
- **The engine choice does not reopen.**

### Results: isolation (`DisableFilesystem: true`, `Stdout` / `Stderr` set to the capture buffer)

| Probe | Observed (both builds) |
|---|---|
| `std.open('/etc/passwd','r')`, `std.open('/tmp/tick705','w')`, `os.readdir('/')` | `null`, `null`, errno 44 (`ENOENT`): no file can be opened, created or listed |
| `console.log`, `std.out.puts`, `std.err.puts` | `console.log` and `std.err` text went to the 4 KiB capture buffer (20 bytes). `std.out.puts` text is held in a libc buffer that is never flushed. None of it reached the host's stdout (`grep GUEST-STD out-review.txt` finds nothing) |
| `std.in.getline()` | `null` (empty stdin) |
| `os.exec` | not present |
| `std.exit(3)` | closes that runtime (`module closed with exit_code(3)`); the process and the next call carry on |

**Verdict, isolation: pass.**

### Results: memory, one engine process in a 256 MiB container

| Scripts at once (`mem-loop`) | `GOMEMLIMIT` off | `GOMEMLIMIT=192MiB` |
|---|---|---|
| 1 | survived, peak 234 MiB, stopped by the 64 MiB cap | survived, peak 215 MiB, stopped by the cap |
| 2 | **OOM-killed (exit 137)** | **OOM-killed (exit 137)** |
| 4 | **OOM-killed (exit 137)** | **OOM-killed (exit 137)** |

The single-case runs at 256 MiB also survived (`mem-loop` peaks 241 MiB with `GOMEMLIMIT` off and 254 MiB at 192MiB). In rounds 1 and 2, `GOMEMLIMIT` off was OOM-killed at 256 MiB, so `GOMEMLIMIT` stays required. At 1 GiB the peak was 306 MiB with the fork and 327 MiB with stock qjs. Both are above the 264 MiB harness limit, so the grow churn of §6 item 3 is unchanged.

**Verdict, memory:**
- A 256 MiB engine process holds **one** runaway allocator at a time. Each concurrent script needs about 210–330 MiB of process memory, not 64 MiB (**Known** for 1 and 2 scripts; per-script peaks above 1 were not recorded because the process was killed).
- **Sizing proposal (Inferred, not measured):** run one execution per engine child process, each child with `GOMEMLIMIT=192MiB` and its own RSS limit. Size the container at 256 MiB × concurrent children, plus the supervisor. A runaway then kills only its own child, and the supervisor replaces it in about 65 ms.
- Removing the grow churn (wazero `WithMemoryCapacityFromMax`, not exposed by qjs) would cut that need, but it takes a second fork hunk and is unmeasured.

### Results: speed, full call from the client container to the engine container and back (TCP, one fresh runtime per call)

| Call | n | Errors | Round trip p50 | p95 | p99 | Inside the engine p95 |
|---|---|---|---|---|---|---|
| no-op (`1`), fork | 500 | 0 | 2.69 ms | 3.59 ms | 5.59 ms | 3.40 ms |
| 50-field handler + host call, fork | 2,000 | 0 | 3.01 ms | 3.75 ms | 4.24 ms | 3.50 ms |
| no-op, stock | 500 | 0 | 2.60 ms | 3.25 ms | 4.38 ms | 3.07 ms |
| 50-field handler + host call, stock | 2,000 | 0 | 2.85 ms | 3.62 ms | 4.26 ms | 3.39 ms |

The fresh runtime is most of the cost. In-process with the fork: fresh runtime p50 2.33 / p95 3.25 ms; warm handler p50 174 / p95 283 / p99 383 µs. The fork adds no measurable cost (3.75 vs 3.62 ms p95, within run-to-run noise).

### Rerun
```sh
cd docs/spikes/tick-705-sandbox-engine
cp go.mod.txt go.mod && cp go.sum.txt go.sum
sh run-review.sh > out-review.txt 2>&1   # one InstaBox session; aborts if other containers are running
```

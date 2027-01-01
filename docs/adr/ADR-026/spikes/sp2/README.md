# SP-2: the app engine on Linux

**Status, 2026-12-31: finished. The Technical Architect and the Security & Multi-Tenancy Reviewer have both approved the results.** The design holds. Three cases missed the pass line they were measured against, and those three lines were changed (section 4). This is throwaway code: its own Go module, imported by nothing.

| Question | Answer |
|---|---|
| Can app code import the engine's built-in modules? | **Yes in qjs v0.0.7 as shipped: the check fails.** With our patch: **pass** |
| Do we need our own patch of qjs? | **Yes, one: `qjs-refuse-imports.patch`** |
| Do we still need TICK-705's sleep patch? | **No.** The engine never sleeps longer than 1 ms for an app, and stops by itself at the limit |
| Is a child dead in time? | **Not always within 10 ms:** 21 of 300 kills took longer, the slowest 10.94 ms. All are within 20 ms, which is now the pass line |
| Does it fit in 512 MiB? | **Yes.** Highest peak 266 MiB, no kernel kill |
| Does it leave anything behind? | **No.** Nothing was left in 20 of 20 runs |

## 1. Import check

`sp2 imports` runs on both engines. Raw output: [`out-imports-stock.txt`](out-imports-stock.txt), [`out-imports-patched.txt`](out-imports-patched.txt).

| | As shipped | With `qjs-refuse-imports.patch` |
|---|---|---|
| Ways to reach `os`, `std` and `bjson`: 16 for each, with the `./qjs:` names, static imports, `new Function` and the globals | 27 of 48 open | **0 of 48 open** |
| `bjson.read` of bytecode that the script supplies, with the flag | Accepted | Not reachable |
| `bjson.read` of a compiled regular expression, without a flag | Accepted, and it runs | Not reachable |
| `setTimeout`, `setInterval`, `clearTimeout`, `clearInterval` | Defined | `undefined` |
| `Atomics` | `undefined` | `undefined` |
| Objects reachable from `globalThis` that aren't in `allowed-globals.txt` | 4, the timers | **0 of 606** |

**`allowed-globals.txt`** lists what may be reachable: everything the shipped engine has once its three modules and the timers are taken away. On that engine, the walk finds the modules' functions by identity, and only the four timers were left. A qjs upgrade that adds something shows up as an unknown object.

**The patch** is in C. It no longer registers the three modules, drops the script that made them and the timers global, and refuses every import. QuickJS asks the patched function before it looks up any module, so the spelling of the name doesn't matter.

**What it costs:** `qjs.wasm` has to be rebuilt. `build-engine.sh` does that with quickjs-ng v0.19.0 (the commit that qjs pins) and wasi-sdk 21 (the version named in the shipped file).

- Two builds gave the same file, byte for byte.
- A build **without** the patch isn't byte-identical to the shipped file, but gives the same check output.
- Production would need this build step too. That is a new build tool, so the Technical Architect has to decide on it.

**Sleep check** (`sp2 sleeps`, output in `out-trial.txt`, section 1a). `await new Promise(() => {})` ran on the patched engine. It asked for 41 sleeps, none longer than 1 ms, and ended by itself after 52 ms with a limit of 50 ms. The builds for this check use the hook of TICK-705's patch only to write down each sleep; they sleep as asked. As a control, the hook saw an `os.sleep(20)` on the shipped engine.

## 2. Harness

```mermaid
flowchart LR
  subgraph C["container: 512 MiB, 2 CPUs, read-only"]
    S["supervisor<br/>process 1"]
    A["child in use<br/>user 20001"]
    B["spare child<br/>user 20002"]
    S -->|"turn, clock starts"| A
    S -.->|"kill at 55 ms"| A
    S --- B
  end
  W["worker<br/>start case only"] -->|"TLS, both certificates"| S
```

- **One child per execution.** A child counts as ready when its runtime exists and it has seen no app code.
- **Timing.** The supervisor's own monotonic clock starts before it writes the turn. It records the kill signal and the moment the child is reaped. The child's own time is printed for diagnosis only.
- **Every child gets a user that is never used again.** After the kill, one system call ends every process of that user, and the supervisor waits until the last one is gone. Only then does it remove that user's files and System V objects, because a dying process can still finish creating a file. The spare has another user, so it isn't touched.
- **Child:** `GOMEMLIMIT=192MiB`, `oom_score_adj` 1000, no capabilities. It can read the compile cache but not write it.
- **No seccomp profile beyond Docker's default.** RFC-052 D23 says a child can't start processes. Here it can, so the leftovers case tests the clean-up alone.

| File | What it holds |
|---|---|
| `run.sh` | All cases and fallbacks, in order |
| `supervisor.go`, `sweep_linux.go` | Start, hand-over, kill, clean-up |
| `child.go`, `engine.go` | The JavaScript child |
| `hostile_linux.go` | The escaped child, and the next child that looks for leftovers |
| `cases_linux.go`, `channel.go`, `scripts.go` | The cases, the TLS channel, the scripts |
| `imports.go`, `allowed-globals.txt`, `qjs-refuse-imports.patch`, `build-engine.sh` | The import check, the sleep check and the patch |

### Where the harness goes beyond the issue, or reads it in one way

- **Memory** has three scripts, each in a container of its own, and all must pass:
  - `mem-loop`, killed at the 50 ms limit.
  - `mem-loop`, killed after 500 ms, which is all the code time one execution may use. It starts again just below the 64 MiB cap, because it has to allocate until the kill.
  - `mem-hold`, the worst case: it fills the engine's memory to the cap and holds it for 3 s. A run that doesn't reach the cap doesn't count. Added by the Technical Architect, because memory stays allocated between turns.
- **Heap and file cache** are printed for each memory case. Cached file pages count toward the peak, but the kernel can drop them.
- **Memory fallbacks** run `mem-hold`. For 768 MiB, the issue names no pass line for it. The harness uses 675 MiB, the same share as 450 of 512.
- **Start:** the channel uses TLS with both certificates (RFC-052 D20). Plain TCP is measured beside it, to compare with TICK-705. `host()` is JavaScript, because D21 exposes no Go function.
- **256 KiB app:** the limit is 2 s in this case, so that a slow turn is measured and not cut off.
- **A run that ends before the limit is counted as invalid**, not as a pass.
- **Throttling:** each kill run records how long the container's CPU limit paused it, to explain a miss.
- **Leftovers:** beyond the issue's list, the hostile child also leaves System V objects, closed folders and a process that keeps changing its pid. It also tries to signal or trace the spare and to read the engine's key.
- **Clean-up race** (`sp2 race`, from the Security & Multi-Tenancy Reviewer): three processes create new files without a pause while the sweep runs, 60 times in `/dev/shm` and 60 times in a folder of their own. The first version of the sweep removed files before the processes were gone, and left files behind in 5 of 60 runs.
- **Leftovers control:** one run without the clean-up has to find leftovers. Otherwise the check proves nothing.

## 3. Run it

```sh
cd docs/adr/ADR-026/spikes/sp2
sh run.sh trial > out-trial.txt 2>&1   # every case and fallback once
sh run.sh full  > out-full.txt  2>&1   # the measurement, only inside a CPU slot
```

- **Cores:** 4. Two containers with 2 CPUs each run in the load case; every other case uses at most 3.
- **Duration:** `full` took 10 minutes on the machine of section 4, with the fallbacks for the kill and the app size. The trial before it took just over 1 minute, first build included.
- **Needs:** Docker, about 1.5 GiB of memory, and internet access for the first build (Go modules, quickjs-ng, wasi-sdk, two Debian packages).
- **On a machine that never ran it, fill the module cache first.** `build-engine.sh` calls `go list -m`, which doesn't download anything, so the first run stops with `cp: cannot stat ''`. In this folder, after `cp go.mod.txt go.mod; cp go.sum.txt go.sum`, run `go mod download` in the pinned image with the volume `sp2-gomod` mounted at `/go/pkg/mod`.
- Other running containers are recorded as a `FLAG` line. They don't stop the run.

[`out-trial.txt`](out-trial.txt) shows that every case and fallback runs. **Its times are not results:** one run each, on a laptop that was busy with other work.

**The run stops early in two cases**, so that a slot isn't wasted:

- A kernel counter that a case needs is missing (exit code 4).
- The import check fails (exit code 5).

## 4. Results

Measured on 2026-12-31 with the harness at `31102811`. Raw output: [`out-full.txt`](out-full.txt), and the trial just before it, [`out-trial-slot.txt`](out-trial-slot.txt).

**Machine:** InstaBox virtual machine `nava-bench`, 4 virtual CPUs (AMD EPYC), 8 GB, kernel 6.18.60, cgroup v2, Docker 29.8.2. No other container was running. **4 cores leave none to spare in the load case:** its two containers may use 2 each, so the supervisors, the children, Docker and the kernel share them.

| Case | Pass line before the run | Measured | Result, as judged |
|---|---|---|---|
| Child dead after the limit | ≤ 10 ms, 50 of 50 per script | 279 of 300. Slowest 10.94 ms | Missed. **The fallback of 20 ms applies**, without the higher priority |
| Memory in 512 MiB | Peak < 450 MiB, no kernel kill | 115, 216 and 266 MiB, no kernel kill | **Pass**, all three scripts |
| Replacing a child under load | p95 ≤ 75 ms | 76.7 and 77.1 ms, 33 executions a second per container | Missed by about 2 ms. **Pass under the new line:** p95 ≤ 80 ms and at least 15 executions a second per container |
| First turn of a 256 KiB app | p95 ≤ 50 ms | 58.4 ms, slowest 75.9 ms | Missed. **The fallback of 200 ms applies**, for the first turn only |
| Start with a spare ready, 50 fields | p95 ≤ 5 ms | 3.54 ms with TLS | **Pass** |
| Leftovers of an escaped child | None | None in 20 of 20 runs | **Pass.** No container restart after every execution is needed |

**Why the three lines could change** (Technical Architect, TICK-1749):

- **Kill:** the slowest kill in any case was 13.6 ms after the limit (`mem-loop` after 500 ms), so 20 ms leaves 6.4 ms.
- **Replacing a child:** no part of the design depends on 75 ms. With a spare ready, a request doesn't wait for the replacement.
- **First turn:** at 50 ms, about one execution in eight of a correct 256 KiB app would be killed.

**The clean-up is not shortened to save time** (Security & Multi-Tenancy Reviewer): the next execution starts only when it has finished. The race test wasn't run with the old clean-up order on this machine, so its 0 of 120 supports the fix but doesn't prove it.

The import check and the sleep check passed again on this machine, and `qjs.wasm` has the same SHA-256 as in the first trial.

### Kill after the limit

50 runs per script. The next execution was right in all 600, fallback included.

| Script | Dead within 10 ms | Limit to dead, p95 | Slowest | With the fallback: slowest |
|---|---|---|---|---|
| `repeat` | 49 | 7.18 ms | 10.49 ms | 9.31 ms |
| `fill` | 49 | 7.96 ms | 10.61 ms | 8.95 ms |
| `sort` | **41** | 10.52 ms | 10.94 ms | 11.49 ms |
| `JSON.stringify` | 50 | 7.96 ms | 8.30 ms | 9.54 ms |
| Allocation of strings | 50 | 9.16 ms | 9.46 ms | 9.51 ms |
| Allocation of arrays | **40** | 10.33 ms | 10.85 ms | 10.00 ms |

- **Where the time goes:** the design waits 5 ms before the signal. The signal went out 5.1 to 6.1 ms after the limit, apart from one run at 9.19 ms (`repeat`). `sort` and arrays then took up to 5.3 ms to die, so the two parts together pass 10 ms.
- **The CPU limit doesn't explain the misses:** of the 21 slow kills, it had paused the container in one (`fill`).
- **The higher priority made no visible difference:** 20 of 300 kills took longer than 10 ms with it, 21 of 300 without. Every kill without it was also within 20 ms.

### Memory

20 runs each. The file cache was 0 MiB in every case.

| Script | Peak of the container | Heap just before a kill |
|---|---|---|
| `mem-loop`, killed after 50 ms | 115 MiB | 113 MiB |
| `mem-loop`, killed after 500 ms | 216 MiB | 214 MiB |
| `mem-hold`, at the engine's cap for 3 s (20 of 20 reached it) | 266 MiB | 178 MiB |

### Replacing a child under load

| | Replacements in 5 minutes | p50 | p95 | p99 | Slowest |
|---|---|---|---|---|---|
| Container 1 | 9,972 | 58.10 ms | 76.72 ms | 84.88 ms | 217.67 ms |
| Container 2 | 9,943 | 58.37 ms | 77.05 ms | 85.41 ms | 220.09 ms |

Each container ran about 33 executions a second with no wrong answer. The CPU limit paused them for 5 and 12 ms in total, so it doesn't explain the miss. Whether a machine with spare cores would pass was not measured.

### First turn, by size of the app

200 runs each.

| Size | p50 | p95 | Slowest |
|---|---|---|---|
| 256 KiB | 38.70 ms | **58.42 ms** | 75.89 ms |
| 128 KiB | 16.96 ms | 20.73 ms | 24.82 ms |
| 64 KiB | 8.98 ms | 18.15 ms | 28.48 ms |

- 26 of the 200 runs with 256 KiB took longer than 50 ms.
- **The time wasn't steady:** in groups of 40 runs, the p95 went from about 43 ms in the first two groups to 66 ms in the third. The cause isn't known; another user of the shared host is possible.

### Start with a spare ready

1,000 runs each, from opening the channel to the answer.

| Channel | p50 | p95 | p99 | Slowest |
|---|---|---|---|---|
| TLS with both certificates | 2.32 ms | **3.54 ms** | 9.27 ms | 24.86 ms |
| Plain TCP, as in TICK-705 | 1.18 ms | 1.48 ms | 1.79 ms | 3.01 ms |

### Leftovers

- Nothing was left in 20 of 20 runs, and no write to the compile cache succeeded.
- **Clean-up race:** 0 of 120 runs left a file, and no clean-up failed.
- **Control:** without the clean-up, the check found leftovers in its one run.

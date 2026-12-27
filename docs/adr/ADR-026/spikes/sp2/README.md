# SP-2: the app engine on Linux

**Status, 2026-12-27: import check done, harness ready, nothing measured yet.** The measurement waits for a CPU slot of the owner (TICK-1749, step 3). This is throwaway code: its own Go module, imported by nothing.

| Question | Answer |
|---|---|
| Can app code import the engine's built-in modules? | **Yes in qjs v0.0.7 as shipped: the check fails.** With our patch: **pass** |
| Do we need our own patch of qjs? | **Yes, one: `qjs-refuse-imports.patch`** |
| Do we still need TICK-705's sleep patch? | **No.** The engine never sleeps longer than 1 ms for an app, and stops by itself at the limit |
| Is a child dead in time, does it fit, does it leave anything? | Not measured |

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
- **Duration:** about 30 minutes, or 40 if every fallback runs. Estimated from the trial, first build included.
- **Needs:** Docker, about 1.5 GiB of memory, and internet access for the first build (Go modules, quickjs-ng, wasi-sdk, two Debian packages).
- Other running containers are recorded as a `FLAG` line. They don't stop the run.

[`out-trial.txt`](out-trial.txt) shows that every case and fallback runs. **Its times are not results:** one run each, on a laptop that was busy with other work.

**The run stops early in two cases**, so that a slot isn't wasted:

- A kernel counter that a case needs is missing (exit code 4).
- The import check fails (exit code 5).

## 4. Results

Not measured yet. One line per case follows here after the slot, with the machine and the raw output.

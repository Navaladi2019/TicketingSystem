# SP-2: the app engine on Linux

**Status, 2026-12-27: import check done, harness ready, nothing measured yet.** The measurement waits for a CPU slot of the owner (TICK-1749, step 3). This is throwaway code: its own Go module, imported by nothing.

| Question | Answer |
|---|---|
| Can app code import the engine's built-in modules? | **Yes, in qjs v0.0.7 as shipped: the check fails.** With our patch every import is refused: **pass** |
| Do we need our own patch of qjs? | **Yes, for the imports.** Whether we also need TICK-705's sleep patch is open until the measurement |
| Is a child dead in time, does it fit, does it leave anything? | Not measured |

## 1. Import check

`sp2 imports` tries six routes for each module: `import()`, `import()` after deleting the globals, a static import, `new Function`, the name without `qjs:`, and the global. Raw output: [`out-imports-stock.txt`](out-imports-stock.txt), [`out-imports-patched.txt`](out-imports-patched.txt).

| | As shipped | With `qjs-refuse-imports.patch` |
|---|---|---|
| `qjs:os` | Open on 5 of 6 routes, 49 entries | Refused on all 6 |
| `qjs:std` | Open on 5 of 6 routes, 88 entries | Refused on all 6 |
| `qjs:bjson` | Open on 5 of 6 routes, 8 entries | Refused on all 6 |
| `std.getenv` of a variable that is set | Nothing | Not reachable |
| `setTimeout`, `setInterval` and their `clear` functions | Work | Work |

**`bjson.read` accepts compiled bytecode that the script supplies as plain bytes**, if the script sets a flag. QuickJS doesn't verify bytecode, so crafted bytes could corrupt the engine's own memory, which holds the memory cap and the time limit. That last part is inferred, not tested. The patch refuses `bjson` too; the Technical Architect and the Security & Multi-Tenancy Reviewer judge it.

**The patch** is about 20 lines of C. App code no longer gets the globals `os`, `std` and `bjson`, and after start-up every import is refused, files included. QuickJS asks the patched function before it looks at modules that are already loaded, so there is no way round it by name.

**What it costs:** the patch is in C, so `qjs.wasm` has to be rebuilt. `build-engine.sh` does that with quickjs-ng v0.19.0 (the commit that qjs pins) and wasi-sdk 21 (the version named in the shipped file).

- Two builds gave the same file, byte for byte.
- A build **without** the patch isn't byte-identical to the shipped file, but gives the same import list.
- Production would need this build step too. That is a new build tool, so it needs a decision by the Technical Architect.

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
- **Every child gets a user that is never used again.** After the kill, one system call ends every process of that user, and the supervisor removes its files and System V objects. The spare has another user, so it isn't touched.
- **Child:** `GOMEMLIMIT=192MiB`, `oom_score_adj` 1000, no capabilities, and it can only read the compile cache.
- **No seccomp profile beyond Docker's default.** RFC-052 D23 says a child can't start processes. Here it can, so the leftovers case tests the clean-up alone.

| File | What it holds |
|---|---|
| `run.sh` | All cases and fallbacks, in order |
| `supervisor.go`, `sweep_linux.go` | Start, hand-over, kill, clean-up |
| `child.go`, `engine.go` | The JavaScript child |
| `hostile_linux.go` | The escaped child, and the next child that looks for leftovers |
| `cases_linux.go`, `channel.go`, `scripts.go` | The cases, the TLS channel, the scripts |
| `imports.go`, `qjs-refuse-imports.patch`, `build-engine.sh` | The import check and the patch |

### Where the harness goes beyond the issue, or reads it in one way

- **`os.sleep`:** the patch leaves no route open, so there is nothing to run on the measured engine. The three sleep scripts run on the engine as shipped, for information.
- **Memory:** `mem-loop` runs twice: killed at the 50 ms limit, and killed after 500 ms, which is all the code time one execution may use. Both must pass. The script starts again just below the 64 MiB cap, because the engine ends a script that hits the cap, and then there is no kill.
- **Memory fallback of 768 MiB:** the issue names no pass line for it. The harness uses 675 MiB, the same share as 450 of 512. (The recorded trial still used 706.)
- **Start:** the channel uses TLS with both certificates (RFC-052 D20). Plain TCP is measured beside it, to compare with TICK-705. `host()` is JavaScript, because D21 exposes no Go function.
- **256 KiB app:** the limit is 2 s in this case, so that a slow turn is measured and not cut off.
- **A run that ends before the limit is counted as invalid**, not as a pass.
- **Throttling:** each kill run records how long the container's CPU limit paused it, to explain a miss.
- **Leftovers control:** one run without the clean-up has to find leftovers. Otherwise the check proves nothing.

## 3. Run it

```sh
cd docs/adr/ADR-026/spikes/sp2
sh run.sh trial > out-trial.txt 2>&1   # every case and fallback once
sh run.sh full  > out-full.txt  2>&1   # the measurement, only inside a CPU slot
```

- **Cores:** 4. Two containers with 2 CPUs each run in the load case; every other case uses at most 3.
- **Duration:** about 25 minutes, or 35 if every fallback runs. Estimated from the trial, first build included.
- **Needs:** Docker, about 1.5 GiB of memory, and internet access for the first build (Go modules, quickjs-ng, wasi-sdk, two Debian packages).
- Other running containers are recorded as a `FLAG` line. They don't stop the run.

[`out-trial.txt`](out-trial.txt) shows that every case and fallback runs. **Its times are not results:** one run each, on a laptop that was busy with other work.

## 4. Results

Not measured yet. One line per case follows here after the slot, with the machine and the raw output.

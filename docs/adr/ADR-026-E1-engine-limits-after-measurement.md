---
type: adr-erratum
id: ADR-026-E1
title: "Erratum E1 to ADR-026: the engine's limits after the measurement, no timers for apps, and our own build of the engine"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1749, PR #1662)
issue: TICK-1749
rfc: "none (results of spike SP-2, and the decisions on them in TICK-1749)"
supersedes: none
amends: "[[ADR-026-apps-platform]] D21, D22, D23, D25, CI-A2, CI-A7 and R5; RFC-052 D21, D22, D23, D25, §5, §8 (SP-2) and §10"
evidence: "docs/adr/ADR-026/spikes/sp2/README.md; docs/adr/ADR-026/E1/spikes/compile-then-run/README.md; docs/adr/ADR-026/E1/critique/"
deciders: "Solution Architect (author); Technical Architect (decided the three changed limits on SP-2's results; round 1 APPROVE, three wording fixes, included); Security & Multi-Tenancy Reviewer (approved SP-2's import check and clean-up)"
---

# ADR-026 erratum E1: the engine's limits after the measurement

**Status: ACCEPTED, 2027-01-01** by the Solution Architect, after the Technical Architect approved, the three wording fixes went in, and the comprehension check.

**What changes:** customers' own programs ("apps") get slightly different time limits from the ones we planned. They also can't use timers, which are commands such as "run this in five seconds". And we build the program that runs their code ourselves, without three built-in parts that apps should never reach.
**Why:** we measured the plan on a Linux server. It holds, but three limits were too tight: one would have stopped correct large apps at random. We also found that an app could open built-in parts meant for working with files and with the machine it runs on.
**What you'll see when it's done:** a correct app of the largest allowed size starts every time. An app that never ends is gone at most 20 thousandths of a second after its limit, and the next one runs normally. An app that calls a timer gets an error.
**Codes used below:**
- **[ADR-026](ADR-026-apps-platform.md)** = the design of the apps platform; **D*n***, **CI-A*n*** and **R*n*** are its decisions, acceptance tests and risks. **[RFC-052](ADR-026/rfc/RFC-052-apps-platform.md)** = its proposal, which holds the decisions in full.
- **[SP-2](ADR-026/spikes/sp2/README.md)** = the measurement of the engine on Linux. **TICK-705** = the earlier test that chose the engine. **TICK-1751** = the task that builds the engine we ship.
- **Engine** = the program that runs app code. Its **supervisor** starts one **child**, a separate process, for each **execution** (one run of an app's function) and keeps a **spare** child ready for the next one. They share one **container**, which runs one execution at a time. **Worker** = our service that hands app code to the engine and does what the app asks for.
- **Turn** = one uninterrupted stretch of app code. An app that asks the worker for something ends its turn, and the answer starts a new one.
- **qjs** = the library that runs JavaScript inside the engine. `qjs.wasm` is the compiled part of it. **`os`**, **`std`**, **`bjson`** = its built-in modules for the operating system, for files, and for reading and writing raw values.
- **Sleep** = a call that makes the engine wait and do nothing, such as `os.sleep(2000)`. In TICK-705 such a wait ignored the time limit, so that test patched qjs. **`nava`** = the object through which an app asks the worker for something.
- **p95** = the time that 95 of 100 runs stay within.

> **Invariants source.** The project's description is empty, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 instead: all hold. E1-5 protects I1, the wall between tenants, and I8, the limits on tenant code.

## Decision

| # | Replaces | Now |
|---|---|---|
| **E1-1 · dead within 20 ms** | CI-A7: 10 ms. RFC-052 §5 and §8: 5 ms | The child is dead **at most 20 ms after its turn's limit**. The supervisor still sends the kill 5 ms after the limit (D22). It gets no higher priority, so the container doesn't need the right `SYS_NICE` |
| **E1-2 · first turn 200 ms** | D21, RFC-052 §8: 50 ms for every turn | **The first turn of every execution may take 200 ms, compiling included.** Every later turn: 50 ms. The limits of 500 ms of code in total and 120 s in all stay, and compiling counts toward both |
| **E1-3 · replacing a child** | RFC-052 §5 and §8: p95 ≤ 75 ms. D23: "expect about 15 executions a second" | From the kill until a new spare is ready: p95 ≤ 80 ms, **and at least 15 executions a second per container**. Both are measured with two containers that run executions back to back, and with SP-2's small handler of 50 fields. **Large apps lower the rate,** because every execution compiles the app (256 KiB: 38.7 ms at the median) |
| **E1-4 · no timers** | Not said in D21 | `setTimeout`, `setInterval`, `clearTimeout` and `clearInterval` don't exist for apps |
| **E1-5 · no modules** | RFC-052 §8: passed also if only sleep, clock and timers were left | **Every import is refused** with a `TypeError`. `os`, `std` and `bjson` don't exist in the engine |
| **E1-6 · our own build** | D25: our patch stays only if sleeps need it | We ship our own build of `qjs.wasm`, with one patch that does E1-4 and E1-5. TICK-705's patch for sleeps isn't used: without `os` and timers, an app has no way to sleep |

### More on E1-2: the first turn

- **It is every execution, not only a new app's first one.** Each execution gets a new child (D23), and that child compiles the app again. The worker's check of a new version (D5) has the same limits.
- **The supervisor's clock decides.** It starts when the code is handed to the child, and at 200 ms the turn is over, whatever the child says.
- **Recommended, not required: the engine also stops the app's own code 50 ms after compiling ends**, if that is earlier. The child reports that moment. A false or missing report gains nothing, because the 200 ms hold anyway. TICK-1751 may leave it out and say so in its pull request.
- **How to compile first and run later** is up to TICK-1751. qjs's own way is `qjs.Bytecode(...)`, which the engine must never call, because it loads compiled code unchecked. My [probe](ADR-026/E1/spikes/compile-then-run/README.md) shows that `new Function(source)` compiles without running, but an app can close that function early and run code during compiling. That is why the 200 ms include everything. The other way is a small C function of our own, added to the patch of E1-6.

### More on E1-4: what apps use instead

- **To try again later:** `throw new nava.RetryLater(seconds)` (D13). **For regular work:** a schedule (D8).
- **A library that calls a timer fails** with a `ReferenceError`. If that happens while the app loads, the version is refused (D5). Otherwise the execution ends with `script_error`.
- **Why not allow them:** an execution lasts at most 120 s. A timer could only keep an engine busy without doing anything. Adding timers later breaks no app; taking them away would.

### More on E1-6: owning the build

- **Owner:** the Technical Architect, who also offers the patch to qjs's authors. If they take it, we go back to their file.
- **The build is repeatable. TICK-1751 pins** every tool (the qjs source, the C compiler and the optimiser) to an exact version in `docs/pins.md` before the engine ships, and the checksum of the result with them. CI rebuilds `qjs.wasm` and fails if the checksum differs.
- **On every upgrade of qjs or wazero** (the WebAssembly runtime under it), CI reruns the import check, SP-2's `race` test (programs that keep creating files during the clean-up), and the sleep, allocation and isolation tests.

### What does not change

**The clean-up between two customers is never shortened to save time.** The supervisor kills the child, waits until no process of that child's user is left, and only then removes its files. The next execution gets the spare child, which is ready by then, but only after that clean-up has finished. A first version of SP-2 removed files too early and left some behind in 5 to 7 of 120 runs. The measured version waits, and left none in 120.

The size limits stay too: 256 KiB of code, 64 MiB of memory for one app's JavaScript and 512 MiB per container.

## What SP-2 measured

On 2026-12-31, on a virtual machine with 4 processors. Full tables and raw output: [SP-2](ADR-026/spikes/sp2/README.md).

| Case | Planned | Measured | Result |
|---|---|---|---|
| Child dead after the limit | ≤ 10 ms | 279 of 300 kills; slowest 10.94 ms. Slowest in any case, with 214 MiB in use: 13.6 ms | Line changed to 20 ms |
| First turn of a 256 KiB app | p95 ≤ 50 ms | p95 58.4 ms, slowest 75.9 ms; 26 of 200 took over 50 ms | Line changed to 200 ms |
| Replacing a child under load | p95 ≤ 75 ms | 76.7 and 77.1 ms; 33 executions a second per container | Line changed to 80 ms, plus the rate |
| Memory of the container | < 450 MiB | 266 MiB at most | Pass |
| Start with a spare ready | p95 ≤ 5 ms | 3.54 ms | Pass |
| Left behind by a hostile program | Nothing | Nothing, 20 of 20 | Pass |
| Ways to open `os`, `std` or `bjson` | 0 | 27 of 48 as shipped, **0 of 48 with our patch** | Pass with E1-6 |
| Longest single sleep, waiting for an answer that never comes | 1 ms | 1 ms, and it stops by itself at the limit | Pass without TICK-705's patch |

## Tests

| # | Changed or added |
|---|---|
| **CI-A2** | "SP-2's result still holds" means: none of the 48 ways to import a module that SP-2 tries works, and a walk over everything that app code can reach finds no object missing from SP-2's list `allowed-globals.txt` |
| **CI-A7** | "Within 10 ms of the limit" becomes **20 ms**. The sleep case becomes a check that the four timer functions, `os` and `Atomics` are undefined. `Atomics.wait` would be another way to sleep; qjs's WebAssembly build already comes without it |
| **CI-A7**, added | A correct 256 KiB app answers, 20 of 20. An endless loop at the top level of an app, and one that runs during compiling because the app closes the function early, are both dead at most 220 ms after the code was handed over |
| **E1-3** | Measured by SP-2; no test in CI. Its limit is in [budgets](../budgets.md) |
| **E1-6** | CI rebuilds `qjs.wasm` and compares its checksum with the pinned one |

E1 adds or changes no API operation.

## Consequences

- **Nothing to migrate:** no engine exists yet. TICK-1751 builds it with these limits.
- **A hostile app gains at most 150 ms** in one turn per execution. Its total stays at 500 ms.
- **One more thing to maintain:** a build of a C library with its own compiler. An upgrade of qjs now means rebuilding and rechecking, not only a new version number.
- **Apps of the largest size run at about 15 to 20 executions a second per container,** not 33. That is worked out from the compile time, not measured. We don't keep compiled apps for the next child, because it would have to load compiled code unchecked.
- **Not measured:** whether a machine with spare processors replaces a child faster, and how long one request takes from the app to the worker and back. TICK-1751 measures the second.

## Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R5**, changed | We depend on an engine library that hasn't reached 1.0, **and on our own patch and build of it** | Technical Architect | A security report, a qjs upgrade, or its authors take the patch |
| **E1-R1** | The first turn of a large app wasn't steady: between groups of 40 runs, p95 went from 43 to 66 ms, and we don't know why. On a much slower machine a correct app could reach 200 ms | Technical Architect | A correct app is stopped in its first turn |
| **E1-R2** | JavaScript libraries that need timers don't work in apps | Solution Architect | A customer needs such a library |

## Rejected options

| Option | Why |
|---|---|
| Send the kill earlier than 5 ms after the limit, and keep 10 ms | Probably possible, but not measured. The 20 ms cost at most about 10 ms more for each app that never ends |
| Give the supervisor a higher priority | It made no difference: 20 of 300 kills took over 10 ms with it, 21 without. It needs an extra right |
| Largest app 128 KiB instead of 256 KiB | It passes at 50 ms (p95 20.7 ms), but halves what customers may write, to save 150 ms in a turn that is limited anyway |
| 200 ms for compiling, then another 50 ms | A hostile app could use 250 ms. With one limit for both, the slowest measured start still leaves 124 ms |
| Start the next execution before the clean-up is done | It would leak one customer's files to the next |
| Keep timers and take out the rest of `os` | More patch to maintain, for a function that only waits |
| Only delete the modules' global names | `import('qjs:os')` still opened them |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects limits of a design that no user can reach yet. ADR-026's own gate names SP-2 as a reason to look again: the time limits are now measured, and a limit can still be hit after a side effect.

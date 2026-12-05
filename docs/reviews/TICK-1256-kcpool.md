# Review: TICK-1256 kcpool (InstaBox pool for Keycloak, OpenObserve, Prometheus)

- PR: #1074, head `6da9a7fe`, base `main`
- Reviewer: Quality, Testing & CI Advisor
- CI: run 47317621132 (`ci:run` label). `unit` **failed** in `tools/dev/kcpool`; `coverage` failed only because `unit` left no `coverage.out`. lint, integration, integration-solo, isolation and stack passed.
- Verdict (first pass, head `6da9a7fe`): **CHANGES REQUESTED**. Final verdict: **APPROVE** (see Re-review).

Scope: dev tooling only. `compose.yaml`, `ci.yml` and the `make stack-*` targets are not touched, as the issue requires.

## Findings, most severe first

### 1. Bug: `TestForwarderStartAliveStop` fails on Linux because a zombie counts as alive
`tools/dev/kcpool/forward.go` (`Start`) calls `cmd.Process.Release()` and never waits for the child. After `Stop`, the forward exits but stays a zombie of the calling process. `processAlive` in `proc_unix.go` uses `kill(pid, 0)`, which succeeds for a zombie, so `Alive` stays true. CI log: `adapters_test.go:202: forward still alive after Stop`. The test passes on Windows, which is why your local run passed.
Fix: replace `Release()` with `go func() { _ = cmd.Wait() }()`. `Setsid` already keeps the child running after kcpool exits, and init reaps it then. Optionally also treat state `Z` as dead in `processAlive`. The existing test catches it.

### 2. Breaks under PID reuse (reboot, or a forward that died): `down` can kill an unrelated process
The lease file stores only `ForwardPID`. After a reboot or a crashed forward, the PID can belong to another process:
- `teardown` and `reclaim` call `Stop`, which runs `taskkill /T /F /PID <pid>` on Windows or sends SIGTERM to the process group `-pid` on Unix. That kills whatever process now has the PID, and on Windows its child processes too.
- `bring` sees `Alive(pid) == true` and does not restart the forward. `waitHealthy` checks only the containers on the box, so `up` reports success and the stack then fails its JWKS fetch.

Fix: store the process start time with the PID and check that it matches before `Alive` or `Stop` (Windows `GetProcessTimes`; Unix `/proc/<pid>/stat` field 22 or `ps -o lstart`). Also have `bring` check that the forwarded port answers (`Net.Listening(l.HTTPPort)`), not only the PID.
Test: a fake `Forwarder` or `procInfo` that reports a live PID with a different start time. Assert that `Stop` is not called and the forward is restarted.

### 3. Breaks under a session longer than `KCPOOL_LEASE_TTL` (12 h): a live lease is dropped and its containers are left behind
`reclaim` (`app.go`) drops any lease older than the TTL, even when its containers and forward are running. It kills the forward but never runs `compose down` on the box. Consequences:
- The task that owned the lease loses Keycloak mid-session.
- Its later `down` prints "no lease: nothing to remove", so Keycloak and Postgres keep running on the box and hold a slot.
- The next placement can choose the same box ports (`usedPorts` no longer sees them), so `compose up` fails with "port is already allocated".

Fix: reclaim only when the containers are gone, or tear the lease down (`teardown`) before dropping it. Do not drop a lease whose forward is alive.
Test: a `reclaim` case with an expired TTL and containers still present. Assert that either the lease is kept or `compose down` ran on that machine.

### 4. Breaks under a failed `up` after its containers started: orphaned containers on the box
In `Up`, when `bring` fails after `compose up` (for example, Keycloak not healthy within `HealthWait` on a cold box where the image build and realm import are slow), the fresh lease is `release`d, but its containers keep running and keep the box ports. The comment "not yet started: nothing runs under it" holds for the leases after `i`, but not for lease `i` itself. A box that this run created is also never stopped on this path.
Fix: for a fresh lease that fails, run `teardown(ctx, l, true)` before `release`, then `stopIdleBoxes`.
Test: a fake machine whose `docker inspect` never reports healthy. Assert that `compose ... down -v` ran for `kc-<task>` and the lease is gone.

### 5. Breaks under a concurrent `down` and `up`: shared telemetry torn down under a new user
`Down` decides "last Keycloak lease" inside `Store.Update`, but tears down the `obs` lease after releasing the lock. An `up` for another task in that gap reuses the `obs` lease. Then `down` runs `compose down` on OpenObserve and Prometheus and removes the lease, while the new task's collector points at them. This affects telemetry only, so the impact is low.
Fix: in the same `Update`, mark the obs lease as draining (or remove it) so that `leaseObs` places a new one, or hold the lock across the obs teardown.
Test: an `Update` hook in the fake store that runs a second `Up` between the two steps.

### 6. Note for the Security & Multi-Tenancy Reviewer (not reviewed here)
In `compose.remote-infra.yaml`, `nava-onboard` and `nava-groupsync` also join `default`, which gives them a host route and egress that `internal` alone does not. This is dev only and documented, but it is a network-boundary change in an override, so I am routing it to that reviewer rather than judging it.

### 7. Preference
`App.BoxNamePrefx` should be spelled `BoxNamePrefix`.

## What is covered well
The allocator's placement, caps, account-1-only telemetry, local fallback, port choice, lease-file locking, scrubbing of keys from output and errors, and the per-account child environment all have unit or fake-CLI tests. The test layer fits this change: the remote InstaBox path is verified by hand, which the PR records.

## How to verify
- Local: `task test` (on Linux or WSL as well; finding 1 does not reproduce on Windows).
- CI: push to the PR branch. The PR has the `ci:run` label, so `unit` runs; check it with `gh pr checks 1074`.

## Re-review (heads `96839071`, `f06b666a`, `6836ed6a`)

- CI: run 47332707064 on `6836ed6a` is green on every job, including `unit`, `lint` and `coverage` (the repo-wide 95% gate).
- **1 Fixed.** `Start` reaps the forward (`go cmd.Wait()`). `processStart` reads `/proc/<pid>/stat` and treats state `Z` or `X` as dead. `TestForwarderStartAliveStop` passes on Linux.
- **2 Fixed.** The lease stores `forward_start`. `Alive` and `Stop` act only when both pid and start time match, and `bring` restarts the forward when its port does not answer. Test: `TestForwardWithAReusedPidIsNotTouchedAndIsRestarted`.
- **3 Fixed.** A TTL-expired lease that still has containers is torn down before it is dropped, and kept if the teardown fails. Test: `TestReclaimTearsDownALiveLeaseBeforeDroppingIt`.
- **4 Fixed.** A failed fresh lease is torn down before it is released. Test: `TestFailedUpTearsDownWhatItStarted`.
- **7 Fixed.** `BoxNamePrefix`.
- **5 Open, accepted as low impact** (telemetry only, needs a concurrent `down` and `up`).
- **6 Routed** to the Security & Multi-Tenancy Reviewer.
- New, non-blocking. **Breaks under several stale leases with slow teardowns:** `reclaim` now tears down while holding the lease lock (up to 10 min each), and `StaleAfter` is 20 min. **Preference:** a lease file written before `forward_start` existed leaves its old forward running; run `down` and then `up` once after upgrading.
- Lint fix: `#nosec G304` on the `/proc` read. Coverage: the new tests in `more_test.go` assert real error paths (failures on down and up, corrupt state, adapter errors, cooldown and wake, stale remote leases).

Final verdict: **APPROVE**.

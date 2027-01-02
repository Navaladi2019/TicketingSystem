# Review: method of SP-F2, 32 file transfers beside ticket creation (TICK-2021, PR #1701)

Reviewer: Quality, Testing & CI Advisor. Date: 2027-01-02. Reviewed commit: `341365b2`. Nothing was measured for this review: I read the patches and the raw output of the trial, and gave `report.py` made-up rows.

**VERDICT: CHANGES.** The measurement itself is sound. The report can print PASS without load, and the slot has no smoke run.

## Must change before the slot

### 1. Bug: the first line says PASS when nothing was measured

`report.py`, `verdict` and `overall`, look only at the p95. Made-up rounds gave:

| Made-up rounds | First line today |
|---|---|
| Every save failed: `pct` returns 0 ms for an empty list | `PASS` / `PASS` |
| No transfer ran | `PASS` / `PASS` |
| One process 60 ms; two processes 45 ms with 5 of 32 transfers moving bytes | `FAIL` / `PASS`, and no flag at all |

**Fix.** Keep every round. Two kinds of reason, handled differently:

| Reason, in any counted round of that deployment | First line |
|---|---|
| **The load is missing:** the median of `active` is under 28; failed transfers are over 1% of the files finished; or no file finished in one direction | `PASS NOT PROVEN: <reason>` instead of PASS. The Technical Architect rules |
| **Saves are missing:** over 1% of them failed, or none succeeded. This also applies to the rounds of "today" | The same |
| **Anything else that is flagged** (slow probe, other containers, pause, CPU taken by the host, a few failures) | `PASS, with flagged rounds: <reason>` or `FAIL, with flagged rounds: <reason>` |

A p95 over 50 ms stays FAIL when load is missing: more load wouldn't make it faster. FAIL names its flags too, because it moves the deployment.

**Tests** in `test_report.py`: the three rows of the first table, and one flagged FAIL.

### 2. Bug: the proof of load counts transfers that wait for a database connection

`round` in `harness.patch` flags `Running < 30`. `running` counts requests open at the client, also those that wait in the server for a connection. In the trial it was 32 at every sample, while the server moved far fewer:

| Trial round 1, large tenant | `running` | `active`, each sample | Requests waiting for a connection, on average (`pool_wait_ms` / time) |
|---|---|---|---|
| One process, pool of 20 | 32 | 14, 17, 13, 17 | 2.0 |
| Two processes, pool of 4 | 32 | 13, 5, 10, 12 | 24.6 |

The trial's files are ten times smaller, so database work weighs more there, and the full run should look better. But the report couldn't tell us if it didn't. This matters most for the second deployment: its pool of 4 can hold back the load it is judged under.

**Fix.** Flag a median of `active` under 28. Show the average number of requests waiting for a connection in the machine table; today it shows only how many had to wait.

### 3. Spec drift: the slot has no smoke run

Step 3 of the issue asks for a smoke run in the slot. `run.sh slot` goes straight to seeding at full size, so the first transfers of 25 MiB at full speed run about 20 minutes in, and a failure there costs a large part of the slot.

**Fix.** `slot` starts with the trial's small data and short rounds, but files of 25 MiB and the slot's own PostgreSQL and CPU settings, into a folder of its own. It stops if a round has a reason from the first two rows of point 1.

## Should change

| Label | Finding | Smallest fix |
|---|---|---|
| Breaks under a cut | `spf2Write` opens `<unit>.part` with `os.Create`. If the run stops in round 14, the next start overwrites 13 finished rounds. That breaks "record, don't void" | Rename an old `.part` to `.cut-<time>` first. The table still runs again as a whole |
| Breaks under load outside Docker | Flags see containers and the Linux machine in which Docker runs. They may not see a build on Windows itself: CPU taken by the host read 0 in every trial round | Ask in the slot request that no other agent run or build is active on the machine |
| Preference | Ticket creation is timed in the same program that moves the 32 clients' bytes, so its p95 can include the load program's own delay. That makes a pass harder, not easier | One line under "What this doesn't measure". If both deployments fail, look at the driver's CPU first |
| Preference | "Sign-in" is the test's token table, not a check of a Keycloak token | The same section |

## The four questions

1. **A pass without load:** the proposal is right for a slow host, not for missing load. A pass line that says "with 32 transfers running" isn't met when they didn't run. See point 1.
2. **A pass inside the noise:** yes, show both. The line stays at 50 ms. First line, for each table: p95, distance to 50 ms, noise. If the distance is not larger than the noise, write `PASS, WITHIN THE NOISE` or `FAIL, WITHIN THE NOISE`. For this, noise is the larger of the table's noise and the farthest distance of that state's own rounds from their median: rounds under load can vary more than "today".
3. **Comparing the two deployments:** MB/s is enough; don't pace the transfers. 32 places that each start the next file is how the product will work, and the pass line is about that. But show it where the decision is read: beside the verdict for two processes, its MB/s as a percentage of one process. A pass at much lower MB/s means "tickets stay fast because files are slower", and the Technical Architect should see that.
4. **"Today" over HTTP, and the allocator:** both are right.
   - "Today" has to go the same way as the state it is compared with. The result gets its own row in `docs/budgets.md` and doesn't replace 42.4 and 47.2 ms.
   - The budget counts the allocator's 4 apart from the 20 (`docs/budgets.md`, "Connection sizing"). PgBouncer's `nava_alloc` is capped at 4 for both processes together, so the total stays 247. The content routes never take a number.

## Checked and fine

- No connection is held while bytes move, each block is checked before it is sent, and both have a test that fails when the route is broken.
- The order of states is balanced, every round starts after `VACUUM` and `CHECKPOINT`, and round 0 is dropped.
- The median of four rounds' p95, the noise pair and the resampling follow TICK-1748.
- Each table gets a new database and an empty store.
- **Corrected:** I also wrote here that CPU isn't limited in the slot. That was wrong: a helper in `run.sh` would have capped each container at 2 CPUs. The repeated trial found it, and `58f1b26c` fixes it.
- Two hours are enough for the estimated 80 minutes plus the smoke run.

## Re-check, 2027-01-02, commit `58f1b26c`

**VERDICT: APPROVE, with one small change to `smoke()` in `report.py` before the slot.** No further re-check is needed.

| Point | Result |
|---|---|
| 1. False PASS | Fixed. All 16 report tests pass here too, and my own made-up rounds give `PASS NOT PROVEN` or a flagged `FAIL` |
| 2. Load check | Fixed. The median of `active` decides, and the tables show the average number of requests waiting |
| 3. Smoke run | Added, with the slot's own settings. The rule for stopping changes, see below |
| CPU limit | The limit asked for now reaches every container, and `run.sh` stops if Docker reports another one for a server container |
| Rounds before a cut | Kept as `.cut-<time>`, with a test |

**When the smoke run stops the slot.** It should stop for a broken harness, not for a result we'd want to know.

| In a smoke round | Slot |
|---|---|
| No save succeeded, over 1% of saves failed, over 1% of transfers failed, or there are no rounds | Stops |
| No block moved in one direction (`blocks_hashed` or `blocks_checked` is 0) | Stops |
| Median of `active` under 28 | Goes on, and prints it as a note |
| No file finished in one direction, but blocks moved | Goes on, and prints it as a note |

- **Low `active`:** a deployment that can't keep 28 transfers moving is a finding about that deployment. A FAIL still counts, and a low p95 gives `PASS NOT PROVEN` with the numbers the Technical Architect needs. My first review asked for the stop; that was too strict.
- **Files finished:** smoke rounds last 10 s. In the trial, two rounds finished only 5 and 8 uploads, so a slow but working round could reach 0 and end the slot for nothing. The counted rounds last 60 s and keep the rule as it is.

**Tests:** one for each row that goes on, and one for no block in one direction.

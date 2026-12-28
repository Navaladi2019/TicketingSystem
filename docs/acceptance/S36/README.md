# S36 acceptance kit: running workflows number their signals and save their position

Story TICK-1329 · task TICK-1346 (P13-08) · ADR-012 D11, ADR-021, ADR-024 D6 and D7.

**Result: all seven checks are in the kit; the first full run is pending.** Checks 1 to 4 and 7 passed twice in a row on one fresh stack on 2026-12-27 ([run 52188869919](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52188869919)), before TICK-1589 was merged. That run ended red on the kit's own tenant B check, which counted tenant B's start; it is corrected.

## What you can now do

Nothing changes on screen. Save a ticket three times quickly while its workflow waits, and the workflow wakes up in the order of the saves. The database shows, for each running workflow, its current step and when its wait ends. A workflow that fails no longer counts as running: the same query shows its failed step and the reason.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s36
```

This **deletes the stack's volumes**, brings up a fresh stack and runs `scripts/acceptance/s36.sh` twice on it. You should see `PASS` on every line and a closing `s36-kit: PASS (both runs)`. With a stack already up, `sh scripts/acceptance/s36.sh` runs the kit once.

The kit signs in as `admin@tenant-a.test` and `admin@tenant-b.test`. The story names the tenant `acme`; the local stack's seeded tenants are `tenant-a` and `tenant-b`. It creates its own incident type, `s36_incident_<run>`, so no other workflow starts for its tickets.

To look for yourself, afterwards:

```sql
SELECT record_id, step_id, wait_until, signal_taken_seq, signal_seq, closed_at, outcome, failed_step_id, failure_code
  FROM workflow_ref ORDER BY created_at DESC LIMIT 10;
```

## The checks

| # | Check | How the kit tests it |
|---|---|---|
| 1 | Three saves within a second wake the workflow three times, in save order; nothing is marked dead | Three `PATCH` requests in one `curl` call. The signal ids in the run's Temporal history equal the outbox rows in save order |
| 2 | A signal enqueued in the same second as the start is delivered after it | The relay is stopped, so the start and the signal both wait. After it starts again: the start went out first, and the workflow received the signal |
| 3 | A run from before the migration, with a pending signal numbered the old way: a new save is delivered after the pending one | SQL puts one run into that state and runs the migration's seed statement for it. Then a signal without a save, and a save. The history shows old, then new |
| 4 | A save's response and the ticket's `version` are as before S36 | Members of the answer, `version` and `ETag`, for a ticket with and without a waiting workflow |
| 5 | The `workflow_ref` row shows the step, the end of the wait and the definition version, then the new step and the signal it took | The row while the workflow waits at its first step, then after one save |
| 6 | A signal sent 8 days ago and not taken survives a purge run; once taken, it is deleted | The worker is stopped, so the signal is sent but not taken. SQL makes it 8 days old, and purge is restarted. Another sent row of the same age must go, which shows that purge ran. Then the worker takes the signal, and purge runs again |
| 7 | A workflow that writes a refused value closes as `failed`, with its step and the reason `validation`; the next save writes no signal for it | A workflow that sets a value its enum does not have, then one more save |

## The CI checks, by name

`make acceptance-s36-tests` runs the tests below on throwaway PostgreSQL containers (needs Docker) and fails if one is missing. `sh scripts/acceptance/s36-tests.sh unit` runs the part without Docker.

| Check | What it proves |
|---|---|
| ADR-012 CI-17 | Signals are numbered per run and arrive in order, whichever producer wrote them |
| ADR-021 CI-16 | The database refuses a number that is used twice for one run |
| ADR-024 CI-5 | A failed run closes with the right step and code |
| ADR-024 CI-6 | Every recorded workflow history replays: those in `internal/workflow/testdata/histories` and those that kits exported to `docs/acceptance/*/history-*.json` |
| ADR-024 CI-13, write half | A closed run writes nothing |
| ADR-024 CI-11 | A late attempt can't move a saved position back, the three known exceptions of ADR-024-E2 included |
| ADR-021 CI-13, purge half | Purge keeps a signal until its run has taken it |
| Position | What a run saves about where it is, and that a worker reaches only its own tenant's |

The GitHub workflow `acceptance-s36` runs both make targets on every pull request into the story branch and uploads the transcripts.

## Isolation check

Tenant B has the same type and its own waiting workflow. While tenant A's tickets are saved, B's run gets no signal, its counter stays 0 and its saved position does not move. Reading or saving tenant A's ticket as tenant B's admin is 404, and the ticket keeps its version.

## Not included

- A screen. The run view comes with story S89.
- Moving a customer's running workflows to another copy of the platform (ADR-021, deferred).

## Known limits

- Check 3 does not run the old release. It rewrites one run's rows to what that release leaves. The migration itself, up, down and up again, is `TestTICK1345SeedUpDownUp`.
- Check 4 compares with a fixed list of members, not with a running copy of `main`.
- In checks 2 and 3, SQL plays the producer that signals a run without saving its ticket. The first real one is S38.
- Late attempts (CI-11) can't be produced on a running stack, so only the tests by name cover them.
- The kit stops `nava-relay` and `nava-worker` for a few seconds, restarts `nava-purge`, and leaves `temporal-ui` running.

# S78 acceptance kit: publish a workflow that starts on a date

Story TICK-1567 · task TICK-1581 (P19-08) · ADR-019 D10, D11.

**Result: PASS**, twice in a row on one fresh stack, on 2026-12-19 in GitHub Actions ([run 50534853079](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50534853079), images `4d827e470009`). The transcript of both runs is `fresh-stack-run.txt`.

## What you can now do

An administrator publishes a workflow that starts a number of days before or after a date on a record, such as 30 days before a contract ends, and only when a condition holds, such as "the contract is active". A trial publish first says how many records are already past that point. The administrator then leaves those alone (the default) or starts their workflow too. There is no screen for this yet: the kit uses API requests.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s78
```

This deletes the stack's volumes, brings up a fresh stack and runs `scripts/acceptance/s78.sh` twice on it, about 25 minutes with the image build. You should see `PASS` on every line and a closing `s78-kit: PASS (both runs)`. With a stack already up, `sh scripts/acceptance/s78.sh` runs the kit once, about 6 minutes. The GitHub workflow `acceptance-s78` runs the same target and uploads the transcript as the artifact `s78-acceptance-transcript`.

The kit signs in as `admin@tenant-a.test`, `alice@tenant-a.test` (not an admin) and `admin@tenant-b.test`.

## The checks

| # | Check | How the kit tests it |
|---|---|---|
| 1 | A trial publish of "30 days before `end_date`, when `status` is `active`, set `renewal` to `due`" says 1 contract is already due and stores nothing; then it is published | `POST /workflow-definitions/{key}/versions?dry_run=true`, a count in the database, then the same request without `dry_run` |
| 2 | The contract that was already due stays untouched. One that becomes due afterwards gets `renewal = due` once. A second workflow with `include_already_due=true` also starts for the first contract | fired rows, start rows, finished runs and workflow writes after the sweeps; `renewal` read through the API |
| 3 | A new active contract that ends in 10 days starts with its save. A draft starts nothing, not even once it is `active` | start rows right after the save, and again after a sweep |
| 4 | A new end date exactly 30 days from now starts the first contract once more | start rows of both workflows after the `PATCH`, and after one more sweep |
| 5 | `end_date` can't stop being filterable: 422 `trigger_reference`. Publishing as a user who is not an admin is 403 | a new version of the record type without the flag; the publish as Alice |
| C4 | `when` on `record.updated` is checked on every edit: two edits of an active contract give two starts, an edit of a draft none | start rows after each `PATCH` |

## Isolation check

Tenant B has the same record type and an active contract that is just as due. It gets no fired row, no start row and no workflow write, and reading tenant A's workflow or contract as tenant B's admin is 404.

## Not included

- A screen for publishing: the kit uses API requests.
- A stopped sweep, its alerts and the restart: S77 (`docs/operator/date-sweep.md`).

## Known limits

- No day passes during a run. For step 2 the kit moves tenant A's time zone through the API, from `Etc/GMT+12` to `Pacific/Kiritimati`, where the date is always at least one day later. It puts the zone back to `UTC` when it ends.
- The sweep runs every minute (`NAVA_DATE_SWEEP_INTERVAL=1m`) instead of every hour. The kit leaves `nava-worker` so.
- `deploy/compose/test/cases/s78_date_triggers.sh` repeats the date trigger, two tenants, C4 and a restart of the worker and the relay in the `ci` workflow's `stack` job, on full runs (every day on `main`, and pull requests labelled `ci:full`).

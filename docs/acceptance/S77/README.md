# S77 acceptance kit: the date triggers engine

Story TICK-1566 · task TICK-1578 (P19-05) · ADR-019 D10, D11, D14.

**Result: PASS** on a fresh stack, on 2026-12-19 in GitHub Actions ([run 50460516033](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50460516033)).

> **This kit stops passing once S78 is merged.** Step 1 expects publishing a `date.due` or `when` workflow to be refused; from S78 on it is accepted, so `make acceptance-s77` fails. That is expected, not a regression. Use the [S78 kit](../S78/README.md) (`make acceptance-s78`) from then on. The S78 kit does not repeat step 4 (a stopped sweep, its alert and the restart). From S78 on, `TestRestartDateSweep*` and `deploy/compose/prometheus/tests/datesweep_test.yml` cover it. To repeat this kit, check out a commit before S78, such as `082fd2608`.

## What you can now do

The system starts a workflow on a date, such as 30 days before a contract ends, and only when a condition is true. In this release publishing such a workflow is still refused (S78 allows it), so this kit loads one by hand. If the hourly check stops for a tenant, operators get the alert `DateSweepChainDead`, and that tenant's admin restarts it with `POST /api/v1/workflows/date-sweep:restart`. `docs/operator/date-sweep.md` explains each alert.

## Try it

From the repository root, at a commit before S78, such as `082fd2608`:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
make acceptance-s77
```

`make acceptance-s77` (`docs/acceptance/S77/tools/run-kit.sh`) brings up a fresh stack, runs `scripts/acceptance/s77.sh` (steps 1 to 4) and then the S11b case (step 5), and writes the transcript to `docs/acceptance/S77/fresh-stack-run.txt`. You should see `PASS` on every line and a closing `s77-kit: PASS (steps 1-5)`. `s77.sh` restarts `nava-worker` with `NAVA_DATE_SWEEP_INTERVAL=1m` and starts Prometheus (the `operator` profile). About 20 minutes with the image build. The GitHub workflow `acceptance-s77` (manual runs only) runs the same target and uploads the transcript as the artifact `s77-acceptance-transcript`.

## The checks

| # | Check | How the kit tests it |
|---|---|---|
| 1 | A `date.due` workflow, and one with `when`, are refused: 422 `workflow_definition_invalid`, rule `not_available`; nothing is stored | `POST /workflow-definitions/{key}/versions` as tenant A's admin, then a count in the database |
| 2 | An active contract due in 30 days starts the workflow once; three more sweeps start nothing; a draft contract due the same day starts nothing | the definition, its state, the head and the first `date.sweep` row are loaded with SQL (publish refuses them); the kit counts `nava.interpreter` start rows |
| 3 | Saving the active contract with an end date that is already due starts it once more, at once; tenant B starts nothing | `PATCH` the record, then the counts. Tenant B's admin creates the same `s77_contract` type and an active contract due today; after another tenant A sweep, and again after step 4, it has no start row, no `date_trigger_fired` row, and tenant B has no start row on A's version |
| 4 | With the next run dead and 11 minutes late, `DateSweepChainDead` fires in Prometheus within 2 minutes; the admin's restart is 200 and a record that came due meanwhile fires once; a second restart is 409 `date_sweep_alive` | SQL on `date_sweep_head` and the outbox, `GET /api/v1/alerts`, then the restart route |
| 5 | The S11b folder still passes: workflows without these triggers behave as before | `deploy/compose/test/cases/s11b_workflows.sh` (seed, the Bruno folder S11b, its database checks), run by `run-kit.sh` on the same stack |

## Known limits

- Step 4's alert is read from Prometheus' `/api/v1/alerts` on `PROMETHEUS_PORT` (default 9091).
- The kit does not run `DateSweepStuck`: its Go test (a definition whose records all fail while booking works, `last_completed_at` four hours back) and the promtool test cover it.

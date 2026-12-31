# S103 acceptance kit: two people get an email when workflows can't run

Story TICK-1801 · task TICK-1804 (P27-02) · ADR-027 D5 to D7.

**Result: PASS** on a fresh stack on 2026-12-28, images built from `main` at `9083fe66`. The transcript is `fresh-stack-run.txt`.

## What you can now do

When the engine that runs approvals and reminders stops, or the program that hands it work stops, two people get an email within minutes. It says what has stopped, how much time is left before work is lost, and which page says what to do. When it is over, they get another email, and the work that waited runs.

## Try it

From the repository root, with Docker, Go, Node, `make` and `curl`:

```sh
make dev-ca
export COMPOSE_PATH_SEPARATOR=, COMPOSE_FILE=compose.yaml,deploy/compose/compose.portal.yaml
export COMPOSE_PROFILES=operator
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
docker compose build
docker compose down -v
docker compose up -d --wait --no-build
sh scripts/acceptance/s103.sh
```

`docker compose down -v` deletes this stack's data. The kit takes about 30 minutes, most of it waiting for alerts. You should see `PASS` on every line and a closing `s103: PASS`.

To see it with your own eyes in ten minutes, without the script:

1. Open the mail catcher, `http://localhost:18084`, and run `docker compose stop temporal temporal-server`.
2. About six minutes later two emails `[FIRING:1] TemporalUnreachable dev pod1 (critical)` are there, one to `alerts-1@nava.test` and one to `alerts-2@nava.test`.
3. Run `docker compose start temporal-server temporal`. Within about six minutes two emails that start with `[RESOLVED]` follow.

Prometheus is on `http://localhost:9091` (Alerts), Alertmanager on `http://localhost:9093`. The kit signs in as `admin@tenant-a.test` and `bob@tenant-b.test`.

## The checks

| # | Criterion | How the kit tests it | Expected |
|---|---|---|---|
| 1 | Temporal stops: within 8 minutes both addresses get `TemporalUnreachable`, which names the environment, the pod and the page. It starts: both are told that it is over, and a ticket saved meanwhile gets its workflow | stops `temporal` and `temporal-server`, saves a ticket, reads the mail catcher; after the start, reads the ticket | two emails within 480 s with `environment = dev`, `pod = pod1` and `docs/operator/temporal-outage.md`; the ticket's outbox row waits; two `[RESOLVED]` emails; the ticket's `renewal` becomes `due` |
| 2 | The relay stops: within 8 minutes `RelayCheckDown` arrives | stops `nava-relay`, then starts it | two emails within 480 s; two `[RESOLVED]` emails |
| 3 | A lock blocks the relay's claims: each ends after 10 seconds with an error in the log, and work goes on when the lock is gone | locks `outbox` for 45 s as the superuser, reads the relay's log, then saves a ticket | `outbox relay poll failed` every 10 to 11 s; the new ticket gets its workflow |
| 4 | The rule tests: each of the eight alerts fires just above its limit and not before, and a large import sets none off | runs `deploy/compose/prometheus/tests/relay_test.yml` with `promtool`, and asks the running Prometheus for each of the eight rules | the tests pass; all eight are loaded as `critical` |
| – | No false alarm | the alerts emailed during the whole run | of the outage alerts, only `TemporalUnreachable` and `RelayCheckDown` |

## Isolation check

The alerts carry no tenant: no email names tenant A or tenant B, by id or by name. Reading tenant A's ticket as tenant B's user is 404.

## Not included

- The real addresses and mailbox: TICK-1814 (P27-12), which waits for the owner's answer to O3.
- How fast a day's backlog clears: TICK-1813 (P27-11).
- Staging that watches production's monitoring: S107.

## Known limits

- The six other alerts need 30 minutes to 24 hours of trouble, so the kit shows them only in the rule tests.
- The mail catcher accepts everything. That a real mail server delivers the emails is what the monthly test email is for.
- After Temporal is back, the `[RESOLVED]` email can take up to 5 minutes: Alertmanager tells a group about changes every 5 minutes. A waiting ticket's next try comes at most 5 minutes after the last one.
- While Temporal is stopped for more than 10 minutes, other alerts about work that needs it, such as `AuditDeadLineage`, can also be emailed. They are correct, and end by themselves or as their own pages say.

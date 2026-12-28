# Temporal outage: what each alert means and what to do

You got an email from Alertmanager, or you see one of these alerts in Prometheus. This page says what has stopped, how much time is left, and what to do.

**What is at stake.** Every saved change that starts or moves a workflow also writes a row to the table `outbox`. The program `nava-relay` (the relay) sends these rows to Temporal, the engine that runs the workflows. While that doesn't work, rows wait. **A row that is 24 hours old and has been tried is thrown away**: the relay sets its `dead_at` and never sends it. The approval, reminder or workflow start it stood for is lost.

**Your target: Temporal is back before the oldest row is 20 hours old.** That leaves 4 hours to send the backlog. If you can't make it, go to [When 20 hours can't be met](#when-20-hours-cant-be-met) as soon as you know, not at hour 20.

Design: `docs/adr/ADR-027-encrypted-connections-and-outage-alert.md`, "The alerts". Rules: `deploy/compose/prometheus/rules/relay.yml`. Emails: `deploy/compose/alertmanager/alertmanager.yml`.

## Which alert, and how long you have

| Alert | Fires when | Time left before work can be lost |
|---|---|---|
| [`TemporalUnreachable`](#temporalunreachable) | No relay in the pod has reached Temporal for 5 minutes | At least 22 h 55 min |
| [`RelayLoopStalled`](#relayloopstalled) | The relay's last poll returned over 3 minutes ago, for 2 more minutes | At least 22 h 55 min |
| [`RelayCheckDown`](#relaycheckdown) | For 5 minutes the pod has no relay, or the relay can't read the outbox | At least 22 h 55 min |
| [`RelayNotSending`](#relaynotsending) | The oldest due row is over 30 minutes late and nothing was sent for 30 minutes, for 5 minutes | At least 22 h 25 min |
| [`OutboxRedeliveryLate`](#outboxredeliverylate) | A row that failed at least once is over 2 hours old, for 5 minutes | 21 h 55 min |
| [`OutboxRedeliveryUrgent`](#outboxredeliveryurgent) | The same row is over 12 hours old | 12 h |
| [`OutboxOverdue`](#outboxoverdue) | The oldest due row is over 12 hours late, even if others go out | At least 11 h |
| [`OutboxRowsDead`](#outboxrowsdead) | A row was thrown away for its age | **None: work is lost** |

All eight are critical. An email comes about 30 seconds after the alert fires, again every 4 hours while it lasts, and once more when it is over.

The times count from the moment the alert fires, and assume that the relay had no backlog before. With one, less time is left; [the waiting rows](#the-waiting-rows) show how much.

## First checks

Commands are for the compose stack, from the repository root. Elsewhere, run the same checks with that system's own tools.

### Temporal

```sh
docker compose ps temporal temporal-server
docker compose exec nava-relay wget -qO- http://127.0.0.1:9090/healthz
docker compose logs --since 30m temporal-server
```

The relay's `/healthz` shows `"temporal":"ok"` when it reaches Temporal. Temporal keeps its own data in the same PostgreSQL server (databases `temporal` and `temporal_visibility`), so check PostgreSQL as well. To start it again: `docker compose up -d --no-build temporal-server temporal`.

### The relay

```sh
docker compose ps nava-relay
docker compose logs --since 30m nava-relay
```

| Log line | Meaning |
|---|---|
| `outbox relay poll failed` | A claim failed. A claim ends after 10 seconds, so a blocked one shows here every 10 seconds |
| `outbox dispatch failed; row backed off` | Temporal refused or didn't answer; `cause` has the code. The row is tried again, at most 5 minutes later |
| `outbox relay backlog: oldest row` | The oldest late or failing row, with its `tenant_id` and `outbox_id` |
| `outbox relay backlog read failed; its gauges are withdrawn` | The relay can't read the outbox; `RelayCheckDown` follows |
| `outbox row passed its max redelivery age and was marked dead` | This row is lost |

### The database

```sh
docker compose ps postgres pgbouncer
docker compose exec postgres pg_isready
docker compose logs --since 30m postgres pgbouncer
```

### The waiting rows

Run the queries on this page as the bootstrap superuser, `pgadmin`, over PostgreSQL's Unix socket. No other role sees every tenant's rows. The password is read inside the container:

```sh
docker compose exec -it postgres sh -c \
  'PGPASSWORD="$(cat /run/pg_superuser_password)" exec psql -h /var/run/postgresql -U pgadmin -d nava -v ON_ERROR_STOP=1'
```

Never select `payload`: these queries don't need it, and their output ends up in chats and tickets.

```sql
-- What waits, by kind. lost_from is when the oldest row gets 24 hours old,
-- tried or not: while Temporal is down, a row of that age dies on its next
-- failed try, even its first. lost_at_next_claim counts the rows that die as
-- soon as the relay claims them, although Temporal is healthy.
SELECT kind, count(*) AS rows, count(DISTINCT tenant_id) AS tenants,
       count(*) FILTER (WHERE attempts > 0) AS tried,
       count(*) FILTER (WHERE attempts > 0 AND created_at <= now() - interval '24 hours') AS lost_at_next_claim,
       now() - min(created_at) AS oldest_age,
       min(created_at) + interval '24 hours' AS lost_from
  FROM outbox
 WHERE dispatched_at IS NULL AND dead_at IS NULL AND available_at <= now() + interval '5 minutes'
 GROUP BY kind
 ORDER BY lost_from;
```

`available_at <= now() + 5 minutes` leaves out rows booked for later, such as the next date sweep; a failing row waits at most 5 minutes for its next try.

## The alerts

### `TemporalUnreachable`

Temporal is down, or the relay can't connect to it.

1. Check [Temporal](#temporal), then [the database](#the-database).
2. If Temporal is up, look in the relay's log for a TLS or certificate error. The relay's certificate is `nava-relay.pem`.
3. Start what is down. The relay tries again by itself; don't restart it.
4. The alert ends within about a minute of the first contact, and its email follows within 5 minutes. Then watch [the waiting rows](#the-waiting-rows) go down.

### `RelayLoopStalled`

The relay runs, but its loop hangs. A blocked claim can't cause this, because a claim ends after 10 seconds.

1. Save the relay's log: `docker compose logs nava-relay > relay.log`.
2. Restart it: `docker compose restart nava-relay`. This loses nothing; a row in work comes back after 30 seconds.
3. Give the log to the Technical Lead. This alert means there is a fault in the relay.

### `RelayCheckDown`

Either the pod has no running relay, or the relay can't read the outbox. **While this alert lasts, the other alerts can't see this pod**, so treat it as a full outage.

If the relay or PostgreSQL was down for more than 24 hours, read [the warning about long stops](#after-the-relay-or-postgresql-was-down-for-more-than-24-hours) **before** you start the relay.

1. `docker compose ps nava-relay`. If it isn't running, read why in its log and start it: `docker compose up -d --no-build nava-relay`.
2. If it runs, check [the database](#the-database). The relay doesn't report the row gauges when its reads fail, and PostgreSQL is the usual cause.
3. If both are fine, check that Prometheus reaches the relay: Status > Targets, `nava-relay:9090`.

### `RelayNotSending`

The relay polls, but gets nothing out: every claim fails, or claims find nothing although rows are due.

1. Look for `outbox relay poll failed` in [the relay's log](#the-relay).
2. If the error is a timeout, something holds a lock on `outbox`. Find it as the superuser:

   ```sql
   SELECT l.pid, l.mode, a.usename, a.application_name, a.state, now() - a.xact_start AS open_for
     FROM pg_locks l JOIN pg_stat_activity a USING (pid)
    WHERE l.relation = 'outbox'::regclass AND l.granted
    ORDER BY open_for DESC NULLS LAST;
   ```

   A migration or a maintenance job may hold it on purpose. Ask its owner before you end it with `SELECT pg_terminate_backend(<pid>);`.
3. If there is no error but rows wait, give the relay's log to the Technical Lead.

### `OutboxRedeliveryLate`

A row keeps failing although it was tried. If `TemporalUnreachable` is also firing, work on that one. If it isn't, Temporal answers but can't work, most often because it can't use its own database.

1. Look in the relay's log for `outbox dispatch failed; row backed off`. The `cause` has the code, and `oldest row` names the tenant.
2. Check [Temporal's log](#temporal) for database errors, then [the database](#the-database).
3. If only one tenant's rows fail, give the log lines to the Technical Lead.

### `OutboxRedeliveryUrgent`

The same row, 12 hours old. Half of the time is gone.

1. Tell the Technical Lead now if they don't know yet.
2. Decide whether the cause will be fixed before the row is 20 hours old. If you aren't sure, start [When 20 hours can't be met](#when-20-hours-cant-be-met).

### `OutboxOverdue`

Rows are over 12 hours late, although others may go out. There are two usual causes:

- **A very large import.** Rows go out all the time, and [the waiting rows](#the-waiting-rows) go down when you run the query twice. Stop the import until they are gone.
- **Some tenants' rows are stuck.** The count doesn't go down. The log line `oldest row` names the tenant. Give it to the Technical Lead.

### `OutboxRowsDead`

Work is lost. The alert ends by itself after 15 minutes, but the loss stays. If Prometheus itself was down for more than 15 minutes, an earlier loss can be emailed once more; compare `last_died` in [the count](#count-the-dead-rows).

1. If the cause is still there, fix it first. More rows die every minute.
2. [Count the dead rows](#count-the-dead-rows).
3. [Restart what can be restarted](#restart-what-can-be-restarted).
4. Give the counts to the Technical Lead, who decides what to tell the customers.

### `AlertEmailTest`

Nothing is wrong. On the 1st of each month, between 08:00 and 09:00 UTC, this email proves that both people get the alerts. **Both reply to it.** If a reply is missing, check that person's address in Alertmanager's settings and their mailbox. A second email says that the test is over; it needs no reply.

## When 20 hours can't be met

Start this as soon as you see that Temporal won't be back in time.

1. **Tell the Technical Lead**: what is down, since when, and `lost_from` of the first row.
2. **Stop imports** and other programs that save many records. Each saved record adds rows, and a longer backlog takes longer to send.
3. **List what will be lost, by kind**, with the query in [the waiting rows](#the-waiting-rows). Save the output. Run it again every hour.
4. Go on with the repair. Rows are lost one by one as each gets 24 hours old, so every hour that you save rescues work.

Nothing extends the 24 hours. Don't change `created_at` or `dead_at` by hand: Temporal's workers remember for 48 hours what they have already handled, and a row sent later could act twice.

## After the relay or PostgreSQL was down for more than 24 hours

**Rows that were tried before the stop die at the relay's next claim, although Temporal is healthy.** The age counts from when the row was written, and the relay checks it before it sends. Rows that were never tried are still sent.

So before you start the relay again:

1. Keep it stopped: `docker compose stop nava-relay`.
2. If PostgreSQL is down, start it. Run the query in [the waiting rows](#the-waiting-rows): the rows in `lost_at_next_claim` will be lost. Save the output.
3. Tell the Technical Lead, then start the relay.
4. Go on with [`OutboxRowsDead`](#outboxrowsdead).

## Count the dead rows

As the superuser, [over the socket](#the-waiting-rows):

```sql
SELECT kind, tenant_id, count(*) AS dead,
       min(created_at) AS oldest, max(dead_at) AS last_died
  FROM outbox
 WHERE dead_at IS NOT NULL
 GROUP BY kind, tenant_id
 ORDER BY dead DESC;
```

Dead rows are kept for at least 30 days (`NAVA_PURGE_OUTBOX_DEAD_RETENTION`), then deleted. The count holds every dead row, so also those that died for another reason, such as a workflow that had already ended. To see only one outage, add `AND dead_at > '<start of the outage>'`.

## Restart what can be restarted

Two kinds of work are chains, in which each run books the next one. A dead row breaks the chain, and a call starts it again. Nothing is missed: the new run does what the lost ones would have done.

| `kind` | What stopped | Restart | Who may call it |
|---|---|---|---|
| `audit.seal` | The tenant's audit log is no longer sealed | `POST /api/v1/audit/chain:reseed` | An admin of that tenant, or a member of its auditors group |
| `date.sweep` | The tenant's workflows that start on a date no longer start | `POST /api/v1/workflows/date-sweep:restart` | An admin of that tenant only |

- An operator can't call them: the tenant comes from the caller's sign-in. Ask the tenant's admin, once for each tenant in the count.
- Both need an `Idempotency-Key` header and have no body.
- Both are refused with 409 while the chain is alive, which it counts as until its next run is over 10 minutes late (`chain_alive`, `date_sweep_alive`). The refusal is stored under its key, so use a new key when you try again.
- `date-sweep:restart` also answers 409 `date_sweep_absent`: the tenant has no workflow that starts on a date, so there is nothing to restart. More on the sweep: `docs/operator/date-sweep.md`.

**All other dead rows can't be sent again.** There is no command for it. A row of the kind `nava.interpreter` is a workflow that never started, and `nava.interpreter.signal` is a message, such as an approval, that a running workflow never got. Give their counts to the Technical Lead.

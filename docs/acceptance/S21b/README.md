# S21b acceptance kit: slow filtered lists are watched, and the unmeasured D13 bands are measured (TICK-1006)

Kit task TICK-1010 (PLAN-007-A1 T-A1-4). Story branch `TICK-1006/d13-watch` at `d78071b4`: T-A1-1 TICK-1007 (metric and slow line), T-A1-2 TICK-1008 (alert), T-A1-3 TICK-1009 (S1/S2 measurements) are all merged. Design: ADR-006-A1 A1-4 and A1-7.

**Result on a fresh stack (2026-11-29 16:49Z to 16:51Z, `fresh-stack-run.txt`): RED. Criteria 3 and 4 pass. Criteria 1 and 2 fail on one cause: an admin who reads every incident is recorded as `row_acl="true"`.** Under the default incident ACL, no list ever records `row_acl="false"`. Bug, fix task **TICK-1231** (`internal/server/records_list.go:566`, the `narrowing` test). Every other check in criteria 1 and 2 passes: the deltas for Alice and for lists with no data filter, the label set, `le="0.35"`, exactly one slow line, its tenant, type, operator, count and duration, and no field name, field id or filter value in it.

| # | Criterion | Result | Evidence (`fresh-stack-run.txt`) |
|---|---|---|---|
| 1 | One filtered list as the agent and one as the admin give `row_acl="true"` and `row_acl="false"`, and no tenant, type, field or value label. A list with no data filter adds no observation | ❌ (TICK-1231) | Alice's filtered list: `row_acl="true"` +1 ✅. **The admin's filtered list: `row_acl="true"` +1, want `row_acl="false"` +1 ❌.** No filter (admin, Alice) and a fixed-column filter (`filter[state]=new`): +0 ✅. Prometheus: 12 series, labels `{__name__, instance, job, le, otel_scope_name, row_acl}` ✅; `le="0.35"` is an edge ✅. Prometheus has no `row_acl="false"` series ❌, the same cause |
| 2 | A forced slow request writes exactly one `records list slow` line with `tenant_id`, `entity_definition_id`, the operator, `row_acl`, the count and the duration, and never the filter value or the field name | ❌ on `row_acl` only (TICK-1231) | psql held `ACCESS EXCLUSIVE` on `rfv_text`. The list's backend (`nava_app`, its statement reads `rfv_text`) queued 207 ms after the lock was taken and waited 501 ms; the client saw 521 ms. One new slow line: `tenant_id` A ✅, `entity_definition_id` = incident ✅, `op` `eq` ✅, `count` 15 ✅, `duration_ms` 509 ✅, **`row_acl` true for the admin ❌**. No other key beyond the logger's own ✅. Field name, field id and filter value absent ✅ |
| 3 | `promtool test rules` shows `RecordsDataFilterListSlow` firing at 2% over 350 ms for 1 h and silent at 0.5% | ✅ | `records_test.yml`: SUCCESS (cases at lines 164, 210, 231: 2% sustained fires, 0.5% sustained silent, 2% for 25 min silent). The same tests against the rule with its threshold moved from 1% to 3% FAIL, so the 2% case is load-bearing |
| 4 | `docs/budgets.md` has scored S1/S2 rows with plans, and says which A1-7 outcome applies | ✅ | Row "List with one data filter: S1 band edge (5%, 10%, 20%) and S2 ACL breadth" (`docs/budgets.md:45`), TICK-1009, 2026-11-28. **A1-7 outcome:** S1 5% with an ACL passes against 350 ms; without one, `num lt` 358.3 ms is a provisional miss and `text eq` 343.5 a provisional pass, with a fan-out plan. **10% and 20% with an ACL run 208.7 to 421.5 ms: a new band over 150 ms**, reported, not re-budgeted. S2 passes at every breadth (186.5 to 215.5 ms at 6%, 26%, 50%). Plans: `docs/data/field-index-measured.md` § TICK-1009 and `tick1009-edges-explain.md` |

## Try it (about 5 minutes after the image build)

From the repository root, on this branch, with Docker, Node.js 22 and Git Bash (or any POSIX shell):

```sh
make dev-ca                                    # once per checkout
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh           # build, down -v, up --wait, check the tags
docker compose --profile operator up -d --wait --no-build prometheus
sh docs/acceptance/S21b/run.sh 2>&1 | tee docs/acceptance/S21b/fresh-stack-run.txt
```

The verified run used `COMPOSE_PROJECT_NAME=nava-s21b` with the default ports. Prometheus is in the `operator` profile and listens on **`http://localhost:9091`** (`PROMETHEUS_PORT`), not the 9090 the story text says. 9090 is nava-core's admin listener inside the container. Query `nava_records_list_data_filter_seconds_bucket` there.

`run.sh` does this, in order, and exits non-zero on any failed check:

1. Checks that every `nava/*` container runs this checkout's tag and that Prometheus is up. Then seeds tenants A and B (`docs/acceptance/guide/tools/seed.sh`).
2. `tools/kit.mjs setup`: as `admin@tenant-a`, publishes incident version 2 with one new optional text property, **`s21b_site_code`, flagged `x-nava-filterable`**. It waits until a filter on it answers 200, then creates **300 incidents through the API**. Every 20th has the probe value (15 records). Every 4th is in `/service-desk` (75 records, so Alice can read some).
3. **Criterion 1** (`kit.mjs metric`): reads nava-core's `/metrics` before and after each list and asserts the count delta per `row_acl`. Then it waits for Prometheus to scrape the same counts (15 s scrape interval) and asserts the label allow-list (`ALLOWED_LABELS` in `kit.mjs`) on every series of the metric.
4. **Criterion 2**: `tools/lock.sql` takes `LOCK TABLE rfv_text IN ACCESS EXCLUSIVE MODE` and waits until a client backend queues behind it. It holds the lock 500 ms more, then commits, and prints who queued and whether that statement reads `rfv_text`. Meanwhile `kit.mjs slow-request` sends one filtered list as the admin. `kit.mjs slow-line` reads the nava-core log lines the request added. It asserts exactly one `records list slow` line, every attribute in **`SLOW_LINE_ATTRS`** with its expected value, no key beyond the logger's own, and that neither `s21b_site_code`, its registry id, nor the probe value appears anywhere in the line.
5. **Criterion 3**: `promtool test rules records_test.yml` in the pinned `prom/prometheus` image. Then the same tests against a copy of the rule with 3% instead of 1%, which must fail.
6. **Criterion 4**: checks that the S1/S2 row is in `docs/budgets.md`.

Users (dev-only seed users, passwords in `docs/acceptance/guide/bruno/environments/local.bru`):

| Story user | Seeded user | Here |
|---|---|---|
| `admin@tenant-a` | `admin@tenant-a.test` | publishes the flag, seeds, lists (expected `row_acl="false"`), sends the slow request |
| `agent@tenant-a` | `alice@tenant-a.test` (service-desk) | lists (`row_acl="true"`) |

### Why `s21b_site_code` on `rfv_text`

The locked table must be the one the list statement reads (ADR-006-A3 / TICK-1205: some fields may later move to promoted slots). On the story branch, every flagged field is stored in a side table: slots exist only in the TICK-1205 perf harness. A text field's rows are in `rfv_text`. The kit checks this two ways. `slow-line` asserts the field's `record_index_fields.value_type` is `text`, and `lock.sql` prints that the backend waiting on the lock runs a statement that reads `rfv_text`. A new text field was used, not `priority`, so that "the filter value never appears" can be asserted. A value like `1` would match inside any UUID.

### Extending the slow line (TICK-1226, T8)

The expected attributes are in one place: `SLOW_LINE_ATTRS` at the top of `tools/kit.mjs`, one entry per attribute with its check. Add the side-table / slot attribute there. The "no unexpected key" check reads the same object, so nothing else changes.

## Isolation check

This kit does not repeat the isolation suite. It checks only that the metric has no tenant, type, field or value label, and that the slow line carries the caller's own tenant. Tenant B is seeded but not exercised.

## Not included

- Re-measuring S1/S2: criterion 4 links TICK-1009's scored rows. The 400k seed is not needed here.
- Firing the alert on the live stack. It needs an hour of traffic; promtool covers it (criterion 3).

## Known limits

- **Runs once per stack**: `setup` refuses an incident type that already has `s21b_site_code`.
- **The slow request is forced by a lock**, not by load. It shows the line and the bucket, not a realistic slow plan.
- **The slow line carries `tenant_id` twice**: `slowListAttrs` adds it, and so does the logger's context handler. The values are equal, and the kit accepts it. It is noted as a Preference on TICK-1231.
- **Docker on Windows**: run from Git Bash. `run.sh` sets `MSYS_NO_PATHCONV`.

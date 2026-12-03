# S21b acceptance kit: slow filtered lists are watched, and the unmeasured D13 bands are measured (TICK-1006)

Kit task TICK-1010 (PLAN-007-A1 T-A1-4). Story branch `TICK-1006/d13-watch` at `c0887d34` (every task PR merged: #920, #995, #999, #1000, #1001, #1004, #1005, #1006, #1042, #1047, #1049, #1050), plus this kit's cross-tenant step. That covers T-A1-1 TICK-1007 (metric and slow line) and its fix TICK-1231 (`row_acl` from the plan), T-A1-2 TICK-1008 (alert), T-A1-3 TICK-1009 (S1/S2 measurements), TICK-1226 (`storage` on the slow line) and TICK-1252 (the kit expects it). Design: ADR-006-A1 A1-4 and A1-7.

**Result on a fresh stack (2026-12-03 12:41Z, images `080061e35b8e`, `fresh-stack-run.txt`): GREEN, criteria 1 to 4 and the cross-tenant check pass, `s21b: PASS`.** The previous green run (2026-11-29 22:26Z, `f753eaee2c72`) predates TICK-1226's `storage` key. The run before it (22:15Z, `d7bacc24f411`) was also green, before criteria 3 and 4 were hardened (TICK-1232). The first run (2026-11-29 16:49Z, images `25631b69156e`, before TICK-1231) failed criteria 1 and 2 on one bug: under the default ACL, a tenant admin who reads every incident was recorded `row_acl="true"`. TICK-1231 fixed it.

| # | Criterion | Result | Evidence (`fresh-stack-run.txt`) |
|---|---|---|---|
| 1 | One filtered list as the agent and one as the admin give `row_acl="true"` and `row_acl="false"`, and no tenant, type, field or value label. A list with no data filter adds no observation | ✅ | Alice's filtered list: `row_acl="true"` +1. The admin's: `row_acl="false"` +1. No filter (admin and Alice) and a fixed-column filter (`filter[state]=new`): +0. Prometheus `sum by (row_acl)` equals `/metrics` (true 1, false 2; the extra false is setup's readiness poll). 24 series with labels `{__name__, instance, job, le, otel_scope_name, row_acl}`; `le="0.35"` is an edge |
| 2 | A forced slow request writes exactly one `records list slow` line with `tenant_id`, `entity_definition_id`, the operator, `row_acl`, the count and the duration (and, since TICK-1226, `storage`), and never the filter value or the field name | ✅ | psql held `ACCESS EXCLUSIVE` on `rfv_text`. The list's backend (`nava_app`, its statement reads `rfv_text`) queued 452 ms after the lock was taken and waited 501 ms more; the client saw 551 ms. One new slow line: `tenant_id` A, `entity_definition_id` = incident, `op` `eq`, `row_acl` false (the admin), `storage` `side`, `count` 15, `duration_ms` 518. No key beyond `SLOW_LINE_ATTRS` and the logger's own. Field name, field id and filter value absent |
| 3 | `promtool test rules` shows `RecordsDataFilterListSlow` firing at 2% over 350 ms for 1 h and silent at 0.5% | ✅ | `records_test.yml`: SUCCESS. Each case alone: the sustained 2% case passes against the rule and FAILS against a 3% threshold. The sustained 0.5% case passes against the rule and FAILS against a 0.4% threshold, firing at 2h10m and 3h. Both cases are load-bearing |
| 4 | `docs/budgets.md` has scored S1/S2 rows with plans, and says which A1-7 outcome applies | ✅ | Every band, operator and ACL arm, the plan reference and scored values are asserted on the row. Row "List with one data filter: S1 band edge (5%, 10%, 20%) and S2 ACL breadth" (`docs/budgets.md`), TICK-1009, 2026-11-28. **A1-7 outcome:** S1 5% with an ACL passes against 350 ms; without one, `num lt` 358.3 ms is a provisional miss and `text eq` 343.5 a provisional pass, with a fan-out plan. **10% and 20% with an ACL run 208.7 to 421.5 ms: a new band over 150 ms**, reported, not re-budgeted. S2 passes at every breadth (186.5 to 215.5 ms at 6%, 26%, 50%). S2 was measured at 26%, not the 25% the story names: that is the breadth TICK-1009's fixture produced, accepted by the Technical Lead (TICK-1232). Plans: `docs/data/field-index-measured.md` § TICK-1009 and `tick1009-edges-explain.md` |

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
4. **Criterion 2**: `tools/lock.sql` takes `LOCK TABLE rfv_text IN ACCESS EXCLUSIVE MODE` and waits until a client backend queues behind it. It holds the lock 500 ms more, then commits, and prints who queued, and fails unless that statement reads `rfv_text`. Meanwhile `kit.mjs slow-request` sends one filtered list as the admin. `kit.mjs slow-line` reads the nava-core log lines the request added. It asserts exactly one `records list slow` line, every attribute in **`SLOW_LINE_ATTRS`** with its expected value, no key beyond the logger's own, and that neither `s21b_site_code`, its registry id, nor the probe value appears anywhere in the line.
5. **Criterion 3**: `promtool test rules records_test.yml` in the pinned `prom/prometheus` image. Then each criterion-3 case runs on its own: the sustained 2% case and the sustained 0.5% case are cut out of `records_test.yml` into a test file holding exactly one case. Each must pass against the rule and **fail** against a mutant of the rule. For the 2% case the threshold moves from 1% to 3%, so it never fires. For the 0.5% case it moves from 1% to 0.4%, so it fires at 130m and 180m. A case that is missing, emptied, loosened, or given weaker input fails the step. Each of these was tried by hand before the run.
6. **Criterion 4**: on the one S1/S2 row of `docs/budgets.md`, asserts every band, operator and ACL arm: `5%`, `10%`, `20%` (matched exactly, so `5%` is not found inside `25%`), `num lt`, `text eq`, `with ACL`, `without ACL`, `6%`, `26%`, `50%`. It also asserts the plan reference `field-index-measured.md` § TICK-1009 and at least one scored value (`NNN.N ms`). Then it checks that this README states the A1-7 outcome. Any miss fails the step.

Users (dev-only seed users, passwords in `docs/acceptance/guide/bruno/environments/local.bru`):

| Story user | Seeded user | Here |
|---|---|---|
| `admin@tenant-a` | `admin@tenant-a.test` | publishes the flag, seeds, lists (expected `row_acl="false"`), sends the slow request |
| `agent@tenant-a` | `alice@tenant-a.test` (service-desk) | lists (`row_acl="true"`) |

### Why `s21b_site_code` on `rfv_text`

The locked table must be the one the list statement reads (ADR-006-A3 / TICK-1205: some fields may later move to promoted slots). Since `main` (with ADR-006-A3 slots) was merged into the story branch, a field moves to a slot only when it is promoted; the kit's new field is never promoted, so it stays in a side table and the slow line says `storage` `side`. A text field's rows are in `rfv_text`. The kit checks this two ways. `slow-line` asserts the field's `record_index_fields.value_type` is `text`, and `lock.sql` prints that the backend waiting on the lock runs a statement that reads `rfv_text`. A new text field was used, not `priority`, so that "the filter value never appears" can be asserted. A value like `1` would match inside any UUID.

### Extending the slow line (TICK-1226, T8)

The expected attributes are in one place: `SLOW_LINE_ATTRS` at the top of `tools/kit.mjs`, one entry per attribute with its check. TICK-1226 added `storage` (`side` for the kit's field) there. The "no unexpected key" check reads the same object, so nothing else changes.

## Isolation check

This kit does not repeat the isolation suite. `kit.mjs cross-tenant` (run after criterion 2) checks that tenant B sees none of tenant A's series or lines, as `bob@tenant-b`, who is in B's `/service-desk` (the path Alice has in A):

- B's incident type has no `s21b_site_code`: A's version 2 did not leak.
- Bob's filter on it is refused (400 `validation_failed`), returns no record and no probe value, and adds no observation to the metric.
- Bob creates one B incident as a control. His full incident list holds it and none of A's 300 S21b records.
- Each of A's 15 probe records answers 404 to Bob by id.
- Every `records list slow` line in the whole nava-core log names tenant A; none carries B's id.

Series: the metric has no tenant label (criterion 1), so there is no per-tenant series to see. Result on the 2026-12-03 run: all pass.

## Not included

- Re-measuring S1/S2: criterion 4 links TICK-1009's scored rows. The 400k seed is not needed here.
- Firing the alert on the live stack. It needs an hour of traffic; promtool covers it (criterion 3).

## Known limits

- **Runs once per stack**: `setup` refuses an incident type that already has `s21b_site_code`.
- **The slow request is forced by a lock**, not by load. It shows the line and the bucket, not a realistic slow plan.
- **The slow line carries `tenant_id` twice**: `slowListAttrs` adds it, and so does the logger's context handler. The values are equal, and the kit accepts it. Noted as a Preference on TICK-1231; still present after it.
- **Docker on Windows**: run from Git Bash. `run.sh` sets `MSYS_NO_PATHCONV`.

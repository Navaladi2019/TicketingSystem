# S21d acceptance kit: an operator promotes a heavy custom field to a fast filter slot (TICK-1212)

Kit task TICK-1224 (PLAN-007-A3 T10). Story branch `TICK-1212/promoted-slots`. Design: [[ADR-006-A3-promoted-filter-slots]] A3-1 to A3-8, with errata E3 and E4; ADR-006 D6, D9 to D12; ADR-009 D12 (S29's default window).

**Run 4 (2026-12-03, `evidence/run-4/`, TICK-1248): PASS, run validity VALID. Criterion 1 is scored on a settled table.** Fresh stack `nava-s21d` from `e1f17908`, which is the story branch at `8c0a0fb2` (PR #1039 merged) plus the kit gaps A and B (PR #1041). The run went from 01:48Z to 03:31Z on an idle host: `host-check.txt` and `host-check-end.txt` are both `quiet`, and only the Multica stack ran beside it. Bruno: 30 requests, 0 failed tests. `verify.sql`: 22 of 22 `ok`. Log check: 0 `px_*` lines, 0 marker values.

At the time of the run, `main` was 9 commits ahead of the story branch: #1037 (TICK-1245, list request path) and #1038 (TICK-1243). The branch did not contain them.

| # | Criterion | Run 4 |
|---|---|---|
| 1 | Same rows on side and slot; p95 ≤ 150 ms | ✅ Rows: Alice 2,401 and 4,877 ids = scan md5, on side, on slot and after the demote. **Scored on the slot: Alice `priority=2` p95 47 ms, `priority=3` 36 ms** (limit 150). Settle (`settle.txt`): `n_dead_tup` 72,002 → 0 of 400,052 after `VACUUM (ANALYZE)` (1 s), settled in 63 s. Control gate: admin no-filter p95 38 ms ≤ 80.3 ms (`slot-cells.json`, `build.txt`). Unscored at-`ready` readings: Alice 47 / 49 ms, admin 40 / 40 ms, controls 36 / 50 ms. Side tables (S21d.7, reported): Alice 279 / 221 ms. Promote `ready` in 538 s |
| 2 | Writes during `promoting` / `demoting`: new value, never old | ✅ both directions; demote 1,372 s |
| 3 | Tenant B slot 1 isolated; masked 400; no `px_*` in payloads, audit, logs | ✅ B's slot 1 lists its 12 rows only; A's filter on B's field answers 400 `validation_failed`; masked promoted field 400 `masked_field`; logs clean |
| 4 | Over quota 422, nothing written; unflag NULLs before freeing | ✅ type and tenant quota 422 `index_quota_exceeded`; 8 small promotions on slots 1-5 and 1-3; the freed slot 2 holds no stale value |
| 5 | Default on a promoted field matches old tickets at once | ✅ 313 ms after the publish: exactly the 2,000; the same ids in six samples while the S29 job rewrites |

**Run 3 (2026-12-02, `evidence/run-3/`, TICK-1248): every functional check passes; criterion 1's p95 is not scored, because the no-filter control missed the host gate.** Fresh stack `nava-s21d` from `88ee348c`, the story branch with `main` merged (`ahead_by: 0`, TICK-1247). The run went from 16:55Z to 18:56Z on an idle host: `host-check.txt` and `host-check-end.txt` are both `quiet`, and only the Multica platform stack ran beside it (`host-before-run3.txt`, `host-during-run3.txt`). Bruno: 30 requests, 0 failed tests. `verify.sql`: 22 of 22 `ok`. The script ended `FAILED: log-check` for a kit bug, not a leak. Its marker regex `98765[45]` matched one nava-core access-log line, `"duration":98765417` (nanoseconds). The regex now needs a whole number. A recheck of the same stack's logs found 0 `px_*` lines and 0 marker values (`log-check-recheck.txt`).

| # | Criterion | Run 3 |
|---|---|---|
| 1 | Same rows on side and slot; p95 ≤ 150 ms | Rows ✅ (Alice 2,401 and 4,877 ids = scan md5, on side, on slot and after the demote). **p95 not scored.** The slot cells started at 17:44:55Z, the second the 400k-row promote sweep reached `ready` (809 s). Every slot cell was slower than its side-table twin, including the controls: admin no-filter p95 **89 ms**, over the TICK-1205 gate of 80.3 ms (side run: 47 ms); admin `priority=3` 291 ms (side run: 60 ms). The host was quiet, so the load came from inside the stack, from the work after the sweep. Readings, not scored: Alice `priority=2` **137 ms**, `priority=3` **94 ms** (limit 150). |
| 2 | Writes during `promoting` / `demoting`: new value, never old | ✅ both directions; promote `ready` in 809 s, demote in 1,405 s |
| 3 | Tenant B slot 1 isolated; masked 400; no `px_*` in payloads, audit, logs | ✅ B's slot 1 lists its 12 rows only; A's filter on B's field answers 400 `validation_failed`; masked promoted field 400 `masked_field`; no `px_*` in any body; logs clean (recheck) |
| 4 | Over quota 422, nothing written; unflag NULLs before freeing | ✅ 422 `index_quota_exceeded`; 8 small promotions on slots 1-5 and 1-3; the freed slot 2 holds no stale value; S21d.30 never takes a slot |
| 5 | Default on a promoted field matches old tickets at once | ✅ 587 ms after the publish: exactly the 2,000; the same ids in six samples while the S29 job rewrites |

**Run 2 (2026-12-02, `evidence/run-2/`): every functional check passes; the timed cell was contended and is not scored.** Fresh stack `nava-s21d` from `9045a283` (the story branch with T1-T7 plus the kit fixes), 05:34Z to 07:46Z, beside TICK-927's slot run (stack `nava` on the default ports, so this run used shifted ports in a local `.env`; `host-before-run2.txt`, `host-during-run2.txt`). Bruno: 30 requests, 1 failed test, the contended timed cell. `verify.sql`: 22 of 22 `ok`. Log check: 0 `px_*` lines, 0 marker values.

| # | Criterion | Run 2 |
|---|---|---|
| 1 | Same rows on side and slot; p95 ≤ 150 ms | Rows ✅ (Alice 2,401 / 4,877 ids = scan md5, before and after). **p95 not scored: contended.** The slot cells ran 06:32-06:34Z while TICK-927's Postgres used 80-205% CPU; the no-filter controls doubled against run 1 (admin p95 107 ms vs 44). Readings: Alice `priority=2` 130 ms, `priority=3` 156 ms. Run 1's uncontended readings were 63 and 49 ms. A short slot reruns the timed cells only |
| 2 | Writes during `promoting` / `demoting`: new value, never old | ✅ both directions; demote 1,367 s |
| 3 | Tenant B slot 1 isolated; masked 400; no `px_*` in payloads, audit, logs | ✅ (tenant A's filter on B's field: 400 `validation_failed`) |
| 4 | Over quota 422, nothing written; unflag NULLs before freeing | ✅ type quota, tenant cap (8 small promotions, the 11th refused), unflag of a promoted field, freed slot without stale values, unflag of a never-promoted field (S21d.30); audit counts 12 / 1, no refused entry |
| 5 | Default on a promoted field matches old tickets at once | ✅ 0.9 s after the publish: exactly the 2,000 (md5); stable across six samples while the S29 job rewrites |

Two setup retries in run 2, both host-related and in the evidence: a port clash with TICK-927's stack (fixed with the shifted ports), and a Keycloak master-realm token that expired during `seed.sh` on the loaded host (seed re-run on the same fresh stack, then `S21D_KEEP_STACK=1`).

**Status (2026-12-02): first fresh-stack run done; the product passed every check it reached, and the kit had four bugs, now fixed. A rerun in a new CPU slot is needed for a clean pass.** Run 1 (`evidence/run-1-kit-bugs/`): stack `nava-s21d` from `207b6be4` (the story branch with T1-T7, PR #1030 merged), 02:48Z to 05:09Z; Bruno 29 requests, 10 failed tests, `verify.sql` 2 of 22 checks failed, log check clean. Result `FAILED`, validity `VOID` (another session's `go test` was running at the start and at the end).

| Criterion | Run 1 | Note |
|---|---|---|
| 1 | **pass**: same rows on side and slot (2,401 and 4,877 ids, scan md5); scored cell Alice `priority=2` p95 **63 ms**, `priority=3` **49 ms** (limit 150); side tables 93 ms / 67 ms p50 recorded | promote of 400k: `ready` 568 s after the 202 |
| 2 | **pass**: writes while `promoting` and `demoting` found with the new value, never the old; demote took 1,670 s | |
| 3 | **pass** except one kit expectation: tenant B's slot 1 lists only its 12 rows (md5); masked promoted field 400 `masked_field`; no `px_*` in any payload, audit entry or log. Tenant A's filter on B's field answers 400 `validation_failed` (unknown property), not `field_not_filterable` as the kit expected | kit fixed |
| 4 | type quota 422 **pass**; unflag of a promoted field **pass** (`removing` → `side` → row gone; the freed slot 2 took `s21d_score` and `s21d_score`=1..4 match nothing); px_num_1 NULL on all 400k after the demote. The tenant-cap case did not run as designed: S21d.21's first small-type promote ran before its backfill was `ready` (409, correct) and its own request lost its token (401), so S21d.22 was the 10th, not the 11th (202). verify.sql's audit counts failed as a consequence | kit fixed: waits up to 900 s for `ready` and fails loudly; every long pre-request signs in again at its end |
| 5 | **pass in substance**: right after the publish the old tickets matched through the slot, but the kit counted 2,002: its narrowing `s21d_score >= 2000` also caught two of criterion 2's marker records (987654), created without `s21d_level`. S21d.24 waited 20 min for the S29 job, which walks all 400k records (its default keys include the template's `priority` and `state`) at about 37 records/s, about 3 hours | kit fixed: narrowing is `2000 <= s21d_score < 2010`; S21d.24 samples the job six times instead of waiting for its end |

Also fixed after run 1: `run-kit.sh` seeds `admin@tenant-b` (as the S29 kit does), its host check no longer counts the always-on Multica platform stack as load, and S21d.30 (unflag a never-promoted field), which run 1 did not have, is in the folder.

## What you can now do

- As the operator, promote a flagged number, text or date-time field of a ticket type into one of five shared slots on the ticket table, with a reason. The answer is 202 `promoting`. A background sweep copies the values in; the field becomes `ready` on its slot.
- Filters on a promoted field then read the slot. On the seeded 400,000-ticket type, an agent who sees about 6% of the tickets lists a 10% or 20% filter in under 150 ms, where the side table took 200-400 ms. The rows are the same before, during and after.
- Writes during the move are found with their new value, never their old one.
- A third number field on one type, or an 11th promoted field in a tenant, is refused with 422 `index_quota_exceeded`, and nothing is written.
- Unflagging a promoted field frees its slot, and the next field given that slot never matches the old values.
- A default published on a promoted field (S29) matches old tickets at once.
- The operator can demote a field back to its side table.

## Try it (about 75 minutes, most of it backfills and sweeps)

From the repository root, on the story branch, with Docker running, Git Bash or any POSIX shell, and Node.js 22:

```sh
sh docs/acceptance/S21d/tools/run-kit.sh
```

It deletes the stack's volumes (`docker compose down -v`), then:

1. starts a fresh stack with the `operator` profile, runs `docs/acceptance/guide/tools/seed.sh` (tenants A and B and their users) and `tools/tunnels.sh up` (the operator API at `{{onboard_url}}`);
2. `tools/kit.mjs setup`: tenant A's `incident` gains `s21d_level` (integer 1-4) and `s21d_score` (integer), with every flag removed, and `s21d_level` is masked to tenant A's admins. Tenant B's `incident` gains `s21d_weight` (integer 1-4, flagged), and admin B creates 50 incidents through the API;
3. `tools/seed.sql`: **400,000 tenant A incidents**, as the database superuser, in one statement (about 30 s);
4. `tools/kit.mjs flag`: flags `priority`, `s21d_level` and `s21d_score`, then waits until the platform has backfilled their side tables (about 25 minutes);
5. `tools/expect.sql`: what a plain JSON scan of the records gives for every filter the kit checks, passed to Bruno;
6. the Bruno folder **S21d promoted filter slots** (`docs/acceptance/guide/bruno/S21d/`, 30 requests). While it runs, `evidence/registry-samples.txt` records the registry rows every 10 s, plus how many incidents have `px_num_1` and `px_num_2` set while a field is moving;
7. `tools/verify.sql`: the database end state. Every `check|` line must end `|ok`;
8. the logs of every `nava-*` service: no `px_*` column name and no criterion-2 marker value (`evidence/log-check.txt`).

You should see `s21d: PASS ... run validity VALID`. The folder runs once per prepared stack: it promotes, creates types and publishes versions. `S21D_P95_SECONDS` (default 15) sets the length of each p95 cell. `S21D_KEEP_STACK=1` reuses a stack that has had nothing but `seed.sh` and `tunnels.sh`.

**Host rule (as in the S21 kit).** Criterion 1's p95 counts only on a fresh stack on an idle host. `host-check.txt` (at the start) and `host-check-end.txt` (right after the folder) list other `nava-it-*`, `nava-a2gate-*` and `nava-aclperf-*` containers, other compose projects and `go test`/`vet`/`list` jobs. If either shows `host: busy`, the script ends `run validity VOID` with exit code 3: re-run on an idle host, do not score. A run with a busy host still counts for the functional checks. This kit's cells are short (6 cells of 17 s, twice); they are not a CPU-slot benchmark, but a busy host makes them meaningless.

**Settled table (decision on TICK-1248).** Criterion 1 is scored on a settled table, as the side-table cells are. S21d.13 runs each slot cell once right at `ready` as an unscored reading. It then calls `tools/settle.sh`: `VACUUM (ANALYZE) records`, then no autovacuum worker in `pg_stat_activity` for 60 s in a row, with a 15 min cap. `evidence/settle.txt` records `n_dead_tup` before and after and the settle time. Only then does it run the scored cells. The table counts as settled only if `n_dead_tup` is at most 1% of `n_live_tup` after the quiet window. Otherwise a snapshot is holding the xmin horizon, and `settle.txt` lists the holders. If the cap is hit or dead tuples are left, the cells count as contended, the p95 is not asserted, and the run is VOID.

**Control gate (applied by the script, TICK-1248).** S21d.13 writes its cells to `evidence/slot-cells.json`. `run-kit.sh` reads the admin no-filter control's p95 from that file. If it is over the TICK-1205 host gate of 80.3 ms (`S21D_CONTROL_GATE_MS`), or missing, the run is VOID. `build.txt` records the control and the reason, so a `PASS` / `VALID` result scores criterion 1 with no reading by hand.

| Story user | Seeded user | What they do here |
|---|---|---|
| `operator@nava.local` | `operator@nava.test` (client `nava-operator-cli` in realm `nava-operators`, password and one-time code) | promotes and demotes fields (tenants A and B) |
| `admin@tenant-a` | `admin@tenant-a.test` | publishes versions, writes records, lists |
| `agent@tenant-a` | `alice@tenant-a.test` (service-desk) | the narrow-ACL agent: about 6% of the incidents visible |
| `admin@tenant-b` | `admin@tenant-b.test` | lists tenant B, whose slot 1 holds a different field |

Passwords: dev-only seed users, `docs/acceptance/guide/bruno/environments/local.bru`.

## The seed

`tools/seed.sql` writes records directly, as the S21 kit does. Every value is a hash of the record's ordinal, so reruns give the same rows.

| Field | Values in tenant A |
|---|---|
| `priority` | 1: 1% · **2: 10%** · **3: 20%** · 4: 69% |
| `s21d_level` | 1-4, evenly; **absent on 2,000 records** (every 200th: criterion 5's old tickets). Masked to the admins group |
| `s21d_score` | 1000-1999 where `s21d_level` is set; 2000-2009 where it is absent. Never below 1000, never 987654 or 987655 |
| assignment group | service-desk for 6%, none for the rest. Alice reads only the service-desk ones |

So `filter[s21d_score][gte]=2000` is exactly the 2,000 records without `s21d_level`, and any hit for `s21d_score` = 1 to 4 would be a stale `s21d_level` value left in a slot.

Tenant B: 50 incidents, `s21d_weight` and `priority` both `1 + n % 4`.

## The run, in order

| Steps | What happens | Registry end state |
|---|---|---|
| S21d.5-S21d.7 | three fields `ready` on side tables; Alice's 10%/20% lists and their side-table p95 (recorded) | |
| S21d.8-S21d.13 | promote `priority`, replay, writes while `promoting`, wait for `ready` on slot 1, same lists, **scored cell** | `priority` slot 1 |
| S21d.14-S21d.18 | tenant B promotes `s21d_weight` (its slot 1); 404 across tenants; 403 for a tenant token; promote `s21d_level` (slot 2), masked from Alice | `s21d_level` slot 2; B `s21d_weight` slot 1 |
| S21d.19-S21d.22 | third `num` on the type: 422; 8 promotions on two empty types bring tenant A to 10; the 11th: 422 | tenant A: 10 promoted |
| S21d.23-S21d.24 | default 3 on `s21d_level`: the 2,000 old tickets match at once, then the S29 job ends | |
| S21d.25-S21d.26 | unflag `s21d_level`: 400 at once, registry row gone; `s21d_score` takes the freed slot 2, no stale match | `s21d_score` slot 2; tenant A: 10 |
| S21d.27-S21d.29 | demote `priority`, writes while `demoting`, wait for `side`; same lists | `priority` side, no slot; tenant A: 9 |
| S21d.30 | unflag q2's `t2`, flagged but never promoted: the plain removal path | `t2` gone; q2's slots unchanged |

## Acceptance criteria

| # | Criterion | Steps | What is asserted | Result |
|---|---|---|---|---|
| 1 | After promotion reaches `ready`, Alice's 10% and 20% filtered lists answer p95 ≤ 150 ms in the kit's scored cell, and return exactly the rows they returned on side tables | S21d.6, S21d.7, S21d.11-S21d.13, S21d.29 | S21d.6: Alice's `priority=2` and `priority=3`, page by page, equal the JSON scan (count and md5 of the sorted ids) on side tables. S21d.11: the registry row goes `promoting` → `ready`, storage `slot`, slot 1. S21d.12: the same lists on the slot: the same md5 as S21d.6 and the scan. S21d.13: 8 clients, 15 s each, 40 requests/s: Alice `priority=2` and `priority=3` **p95 ≤ 150 ms**; admin lists and no-filter controls reported. S21d.7 records the side-table p95 for comparison (A3-7 band (iii): a measured miss on side tables). S21d.29: the lists are still the scan's rows after the demote. | not run |
| 2 | During promotion (`promoting`) and demotion (`demoting`), a ticket saved mid-sweep is found with its new value and never with its old one | S21d.10, S21d.11, S21d.26, S21d.28, S21d.29; verify.sql; `registry-samples.txt` | While the row is `promoting` (checked before and after the writes): 3 seeded records move from priority 1 to 4 and 2 are created with 4, all with `s21d_score` 987654. `priority=4 AND s21d_score=987654` lists exactly those 5, `priority=1 AND …` none, during the move and again on the slot (S21d.11) and through `s21d_score`'s own slot (S21d.26). The same while `demoting` with marker 987655 (S21d.28), and again after the demote (S21d.29). `registry-samples.txt` shows `px_num_1`'s fill rising around the write times, so the writes land mid-sweep. verify.sql: the 10 written records hold priority 4; the rebuilt side rows equal the JSON scan. | not run |
| 3 | Tenant B, using slot 1 for a different field, never sees tenant A's values; masked fields still answer 400, and slot values never appear in a payload, export or log | S21d.14-S21d.18; verify.sql; `log-check.txt` | S21d.14/15: tenant B's `s21d_weight` takes its own slot 1 (`px_num_1`, where tenant A's `priority` sits). Admin B's `s21d_weight=1` lists exactly B's scan (md5); tenant A's `s21d_weight` filter is 400 `field_not_filterable`. S21d.16: tenant B's field named under tenant A, 404. S21d.17: tenant token on the operator route, 403. S21d.18: `s21d_level`, promoted to slot 2 and masked to admins: Alice's filter is 400 `masked_field`; Alice's list and record read never show it; no `px_*` key in any list item, record read, 202 body or problem body (checked on every request that reads records). verify.sql: B's `px_num_1` equals its `s21d_weight` on every row, no B side row under an A field id, no audit entry (the source of the audit export) names a `px_` column. `log-check.txt`: 0 log lines name a `px_*` column, 0 carry a marker value. | not run |
| 4 | A promotion over quota answers 422 `index_quota_exceeded` and writes nothing; unflagging a promoted field leaves every `px_<s>` NULL for the type before the slot is freed | S21d.19-S21d.22, S21d.25, S21d.26, S21d.30; verify.sql; replay gate | S21d.19: a third `num` on `incident`, 422; S21d.20: `s21d_score` still `ready`, `side`, no slot. S21d.21/22: tenant A at 10 promoted fields (across `num`, `text` and `ts` slots); an 11th, inside its type's quota, 422. S21d.25: the unflag answers 201; filters 400 at once; the registry row is deleted in the end. S21d.26: `s21d_score` takes the freed slot 2, and `s21d_score` = 1, 2, 3, 4 lists nothing (no stale `s21d_level` value). verify.sql: `px_num_2` equals `s21d_score` on every incident, none below 1000; no audit entry for a refused request (every refusal's reason says `S21d kit refused`); exactly 12 audit entries for tenant A's accepted operator requests and 1 for tenant B's (the replay of S21d.9 added none). The exact ordering "NULL before the slot is cleared" is T6's integration test (a hook between its steps 4 and 5); the kit checks its outcome. S21d.30: unflagging a field that never held a slot answers 201 and 400 at once, its row is deleted, and the type's other slots stay. **Replay gate** (`internal/fieldindex/backfill/replay_test.go`, in `task test`): three `FieldIndexRemove` histories recorded before T6's `tick-1222-unflag-slot` GetVersion gate replay against today's worker, so a removal in flight at the rollout does not fail with a non-determinism error. | not run (replay gate: passes) |
| 5 | Publishing a default for a promoted field (S29) makes old tickets match the default right away, through the slot | S21d.23, S21d.24; verify.sql | S21d.23: before the publish, `s21d_level=3 AND s21d_score>=2000` lists 0. Right after the publish of `default: 3`, with `s21d_level` on slot 2, it lists exactly the 2,000 records that lack the key (scan md5); `s21d_level=4 AND …` lists 0. S21d.24: once the S29 job is `done`, the same 2,000. | not run |

## Assumptions

| # | The kit assumes | Status |
|---|---|---|
| A-1 | A read of the field's registry row: `GET {{onboard_url}}/api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}` returns `{ field, value_type, state, storage, slot }`, and 404 once the row is deleted | **confirmed**: `getFieldIndex`, added by TICK-1218 (PR #1022) at the kit's request |
| A-2 | `{type}` and `{field}` are the type key and the property name | **confirmed** (PR #1022) |
| A-3 | The 202 body is the same registry row, top-level `state`, `storage` and `slot` | **confirmed** (`FieldIndexAssignment`) |
| A-4 | Refusals: cross-tenant 404 `not_found`; tenant token 403 `forbidden`; over quota 422 `index_quota_exceeded`, with the tenant cap checked before the per-type slot | **confirmed** in `internal/fieldindex/promote/promote.go` (S21d.19 hits the type limit at 2 promoted in the tenant; S21d.22 the tenant cap) |
| A-5 | Demote ends with `state = ready`, `storage = side`, `slot = null` | to confirm on the run (T4 clears `slot` in `slot_batch.go`) |
| A-6 | The unflag of a promoted field (T6) deletes the registry row in the end, as S22's removal does | to confirm on the run (T6, PR #1030) |

## The removal replay gate

`FieldIndexRemove` changed in T6: a promoted field now goes through `storage = side`, the barrier and a NULL sweep before its slot is freed, behind the `tick-1222-unflag-slot` GetVersion gate. A removal running when the new worker rolls out must replay down the old branch. `internal/fieldindex/backfill/testdata/histories/` holds three removals recorded **before** that gate (story branch at `8fd3b96a`): one batch, two batches, and a Retire that finds a late side row. `TestReplayRemoveHistories` replays them against today's workflow, behind the worker guard, as `cmd/nava-worker` runs it. `TestRemoveHistoriesShape` pins each history's activity sequence.

- Record more (a developer target, never a CI step): `make fieldindex-record-histories`. It starts a Temporal dev server and writes only missing files. Histories are append-only.
- Checked on 2026-12-02 against PR #1030's head `0368ce81`: green. With the gate bypassed (`v := UnflagSlotVersion`), all three fail with TMPRL1100, so the gate test catches the regression it exists for.

## Not included

- The exact interleavings of CI-A3-5 (a write between a batch and the flip, between the flip and `ready`): T4's race tests with hooks. The kit's writes land at whatever point of the sweep they hit, recorded in `registry-samples.txt`.
- The write-cost and sweep budgets (A3 §2, D10's +25%): SP-4 and TICK-1205, measured on a CPU slot, not here.
- Broad values the newest tickets lack (residual R-e), and sorts other than `updated_at`.
- The per-type flag quota raise (S22's kit).

## Known limits

- **Runs once per prepared stack** (it promotes, creates two types and publishes versions; `seed.sql` refuses a tenant that already has incidents).
- **The seed bypasses the API**, as in the S21 kit: no audit entries or history for the 400,000 seeded incidents. Every record the folder writes goes through the API.
- **p95 at the client, paced** to 40 requests/s (the tenant rate limit is 50/s), through nava-core and PgBouncer: close to, not the same as, the in-process numbers of the design spikes.
- **Docker on Windows:** run the script from Git Bash. `run-kit.sh` sets `MSYS_NO_PATHCONV`.

<!-- TICK-1558 comment 01a27304-4924-74f6-ab0a-336bb3f0e6fa, 2026-12-14T05:26:30Z -->

## ADR-019 data-layer re-check (Postgres & Data Modeling Specialist)

**VERDICT: CHANGES.** Four text edits (P1–P4) go into the Solution Architect's one edit; no new round is needed.

- **SP-1:** the two partial unique indexes are **confirmed**, but the index set is **incomplete**.
- **Sweep query:** both date indexes serve it.
- **`date_trigger_fired`:** its growth is acceptable without a purge.

**How I checked:** PostgreSQL 16.10 (the `compose.yaml` version) in a throwaway container with 1 CPU. I used 20,000 records in two tenants and 47,760 links, with RLS forced and a non-owner role. This shows plan shape and constraint behaviour, **not speed at scale**; SP-2 still owns that. The script and output are attached. Repo facts are from `main` @ `9ecad9d97`.

### Must change

| # | Where | Problem | Fix |
|---|---|---|---|
| **P1** | D3 | **No index serves a many-to-many link from its "to" end**, or a record's links when no type is given. Both lookups read the whole table: 543 buffers to return 3 rows. This affects `GET …/links`, `linked` and purge "from both ends". | Key `(tenant_id, from_id, link_type, to_id)`, plus one index `(tenant_id, to_id, link_type, from_id)`. Both lookups then take **4 buffers**, index-only. Cost: about 78 bytes per link for the extra index. The partial indexes hold only single-parent or single-child links. |
| **P2** | D3 | **Nothing ties the flags to the link type.** One insert with the wrong `single_from` gave a child two parents. "Can't change while links exist" is also only a Go check, so a link inserted during a publish can slip past it. | Add a small table `record_link_types (tenant_id, key, single_from, single_to)`, written at publish. `record_links` gets a foreign key on all four columns. PostgreSQL then refused the wrong flag, a cardinality change and removing a type in use. It is rows, not DDL per tenant. |
| **P3** | D11 | **Dates can be missed silently if the field stops being indexed.** When a field is un-flagged, its index rows are deleted. The sweep then finds nothing, but `swept_through` still moves on. D2's "in use" rule covers only the ontology, and D11 ships before it. | (a) Refuse to un-flag or remove a field that a published `date.due` trigger uses. (b) Sweep only when the field is `ready`, `promoting` or `demoting`. Otherwise leave `swept_through` alone and raise C2's alert. |
| **P4** | D11 | **"Skipped" records can still start.** A contract skipped at publish has no fired row, so any later edit, even to its title, starts it through "already due when saved". The two-day overlap also picks up records that fell due in the two days before publish. | (a) The save path queues a start only if **the date itself changed** in that write, or the record is new. (b) Store a `sweep_from` date per definition at publish; the overlap never goes below it. Reset it when the offset or field changes. |

### Sweep query

| Storage | Index used | Result for a 3-day window |
|---|---|---|
| `rfv_ts` | `rfv_ts_value`, index-only | 84 candidates, 4 buffers |
| `px_ts_1` | `records_px_ts_1_plain`, index-only | 84 candidates, 5 buffers |

No new index is needed. The tenant, field or type, and date range are all index conditions under RLS. Add these rules to D11:

- **Compare the bare column with computed bounds.** Dates are stored as midnight UTC, so turn the tenant's "today" into a date, add the offset, then convert to midnight UTC. Putting the arithmetic on the column reads the whole table (228 buffers).
- **Leave out already-fired records in the query** (`NOT EXISTS` on `date_trigger_fired`). Otherwise the overlap retries about three days of fired records, one transaction each, 24 times a day.
- **Read the field's storage and its due records in one snapshot:** one statement, or a `REPEATABLE READ` read-only transaction. Promotion deletes the side rows after a barrier that waits for writers, not readers. This race is inferred, not reproduced. The transaction that queues starts stays `READ COMMITTED`.
- **Page by `(date, record_id)`.** Move `swept_through` only after the last page has committed.
- **Say what a false `when` does.** As written, the record is re-checked hourly until it leaves the overlap, so it can still start up to two days late. I would keep that and document it.

### `date_trigger_fired`

- **Size:** 208 bytes per row with its key, measured on 100,000 rows. At 800,000 contracts firing once a year, that is about **166 MB a year** per trigger (calculated).
- **Retention:** keep rows for the life of the record, as `cascade_start` does. Each start already adds a row there. Purging early would let a date changed away and back fire twice.
- **Key:** `(tenant_id, record_id, definition_id, due_value)`, with `due_value` as `date`. Putting `record_id` first lets the same key serve a future record purge, so no second index is needed.
- **DDL:** tenant-composite foreign keys, forced RLS, and select and insert only for `nava_app` and `nava_worker`.

### Also needed in the migration

- **Sweep state needs its own table.** `nava_worker` has no `UPDATE` on `workflow_definitions`. Use one row per definition for `swept_through` and `sweep_from`, and one row per tenant naming the next valid run, which is also C1's fence.
- **`workflow_definition_versions_trigger_on_check`** allows only `record.created` and `record.updated`. Widen it in D14's first release.

**SP-2 additions:** both link directions at 800,000 records with one large tenant, and a sweep day with 10,000 due records. I have not run either.

RESULT: DONE
VERDICT: CHANGES

# SP-1: is "Waiting for my approval" fast enough on a large tenant?

TICK-2005, 2027-01-01, for RFC-066 section 10. Spike code, never used by the product.

**As designed: no.** The list and its count both miss their limits. **No table and no index has to change. The query and the API do:** check access first, and examine a limited number of requests per call. For a reader in one team that makes the count about 27 times cheaper. **Not confirmed:** that the changed version stays within the limits with 8 clients. The machine was too busy to show it.

## Result for the design in RFC-066

p95 in ms, 8 clients, 3 repeats. Limits: list 150, count 50.

| Reader | List | Count | Fastest single run, one client: list / count |
|---|---|---|---|
| 1 team | 2,424 / 3,075 / 1,730 **fail** | 1,317 / 2,635 / 1,352 **fail** | 211 / 195 |
| 5 teams | 1,199 / 2,356 / 1,470 **fail** | 297 / 692 / 458 **fail** | 239 / 67 |
| 20 teams | 1,471 / 3,845 / 2,528 **fail** | 145 / 171 / 128 **fail, but see below** | 277 / 17 |
| 1 team, can read almost no ticket (my addition) | 804 / 1,707 / 1,398 **fail** | 1,174 / 1,989 / 1,222 **fail** | 274 / not taken |

The last column is the time in PostgreSQL alone, without planning. Every list is over 150 ms there already, and so is the count for 1 team over 50 ms, so the load on the machine doesn't explain these fails. **Only the count for 20 teams** could pass on a quiet machine.

**Why:** PostgreSQL runs the same-person check before the access check, on each of the reader's live requests (6,041 for the big team). It reads 3 accounts and compares their logins each time: about 111,000 buffers for one count.

## What to change

| # | Change | Where |
|---|---|---|
| 1 | **Access first, then "already decided", then same person,** in deadline order, until the page is full. `OFFSET 0` keeps PostgreSQL from reordering it. Same rows as before | The query. `keys-first` in `runner/main.go` |
| 2 | **The count examines at most 500 requests,** nearest deadline first, and says if there may be more. The menu shows "18+", also below 99 | API: `GET /approval-requests/count` gets `more` |
| 3 | **The list examines at most 500 requests per page.** A page can be short or even empty and still have a next page, which starts after the last examined request | API: `GET /approval-requests?view=to_decide` |

Change 1 alone isn't enough: the count stayed over 50 ms in every run, and the list failed for the reader who can read almost nothing.

**What stays:** all tables, `approval_excluded` as a table, and the list index as RFC-066 has it. An index that also holds `record_id` showed no clear gain ([`cost-covering-index.md`](out/cost-covering-index.md)).

**The price:** someone whose first 500 requests are mostly unreadable sees a low number with "+", or even "0+".

## Result for the changed version

p95 in ms, 8 clients. Each number is one repeat; all ran on a busy machine.

| Reader | Count, at most 500 (limit 50) | List, at most 500 (limit 150) |
|---|---|---|
| 1 team | 33 / 94 / 101 / 95 / 71 / 47 | 56 / 88 / 109 |
| 5 teams | 23 / 103 / 120 / 52 / 58 / 60 | 50 / 142 / 150 |
| 20 teams | 37 / 170 / 127 / 213 / 111 / 110 | 59 / 167 / 103 |
| 1 team, can read almost no ticket | 23 / 94 / 101 / 81 / 138 / 61 | 41 / 108 / 84 |

- **List:** 11 of 12 cells pass. **Count:** 5 of 24 pass.
- **In the calmest repeat** (`scored-2-capped.md`, the control's p95 was 5.0 ms) every cell passes: count 23 to 37 ms, list 41 to 59 ms. In the others the control's p95 was 7 to 16 ms.
- **Fastest single run, planning included:** count 7 to 14 ms, list 9 to 13 ms ([`cost-capped.md`](out/cost-capped.md)). So I expect a pass on a quiet machine, but **that is an inference, not a measurement.**
- **At most 1,000 instead:** the list passes 11 of 19 cells and the count 2 of 16. That is why I recommend 500 for both.
- **To settle it:** `quietcells.sh`, about 10 minutes with nothing else running on the machine. The three `quiet-*.md` runs timed the list at 1,000; the script now times it at 500.

## How it was measured

- **Machine:** the owner's laptop, Intel i7-1260P (4 fast and 8 slow cores, 16 threads), Windows 11, Docker on WSL 2. PostgreSQL 16.10 with 8 CPUs, 8 GB, `shared_buffers` 2 GB, warm cache. The clients ran in the same container.
- **Noise:** Windows Defender and other agents' tests kept the machine at 60 to 100% CPU. The scored files list the threads busy outside Docker for each cell, as an estimate. **Every cell is flagged `NOISY`.** Nothing was thrown away.
- **Data:** the repo's own migrations plus the RFC's three tables. 800,000 tickets in 3 types, 9,998 live, 10,002 expired but pending and 1,000,000 closed requests, 3 excluded people each, 5,000 people, 50 teams. Team 1 holds 6,041 of the live requests; each reader has decided 1 in 12 of them. Nine more tenants with 10,000 tickets each.
- **Queries:** as `nava_app` with forced row security, one transaction per request, the access predicate from `authz.CompileRead` for each type. The list includes the page's checks for "Needs asking again". The RFC has no SQL, so the "as designed" query is my direct reading of it.
- **Checked:** all versions return the same rows when nothing is capped, and nothing under another tenant's setting ([`check.txt`](out/check.txt)).
- **Not measured:** HTTP, sign-in and loading the rules; more than 3 record types with approvals (the access condition grows with each); a second page.

## Files

| File | What |
|---|---|
| `setup.sh`, `load.sh`, `01_ddl.sql`, `02_seed.sql`, `03_indexes.sql` | Container, tables, data |
| `runner/main.go` | The queries, and the client that measures them |
| `scored.sh`, `quietcells.sh`, `quiet.ps1`, `hostload.ps1` | The runs and the load on the machine |
| `out/plans.txt` | `EXPLAIN (ANALYZE, BUFFERS)` of every query |
| `out/scored-*.md`, `out/quiet-*.md`, `out/host-*.txt` | Each timed cell, and the load. The repeat is in the file's name |
| `out/scored-extra.md` | Two readers who see every ticket, run once. The one without an email is the worst case for the same-person check: 178 ms for the count and 183 ms for the list at a cap of 1,000, 64 and 71 ms at 500 |
| `out/cost*.md` | Fastest of 200 runs with one client. `cost.md` stops early: I ended it because the slow queries took too long |

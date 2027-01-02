# SP-1: is "Waiting for my approval" fast enough on a large tenant?

TICK-2005, 2027-01-01, for RFC-066 section 10. Spike code, never used by the product.

**As ADR-032 rev 4 has it: yes.** The list, its count, "My teams" and "least busy" stay within their limits for every reader, in all three repeats, on a machine with nothing else running. **The first design: no.** Its list and count were too slow.

**No change to the tables or indexes in ADR-032 rev 4 is needed.**

## Result of the repeat run

p95 in ms, 8 clients, 3 repeats, with "ask one person first" (RFC-066 section 18). Limits: count 50, lists 150. At most 500 requests are examined.

| Reader | Count, half picked | Count, worst case | List, half picked | List, worst case | "My teams" |
|---|---|---|---|---|---|
| 1 team | 19 / 20 / 20 | 27 / 28 / 28 | 22 / 20 / 24 | 32 / 28 / 32 | 16 / 17 / 18 |
| 5 teams | 18 / 20 / 22 | 29 / 28 / 31 | 22 / 22 / 25 | 38 / 31 / 34 | 19 / 22 / 23 |
| 20 teams | 24 / 26 / 29 | 33 / 32 / 34 | 24 / 24 / 29 | 39 / 32 / 36 | 21 / 20 / 24 |
| 1 team, can read almost no ticket | 16 / 15 / 17 | 21 / 18 / 20 | 16 / 16 / 19 | 23 / 20 / 21 | 16 / 16 / 16 |

| "Least busy" (limit 50) | Half picked | Worst case |
|---|---|---|
| Team of 50 | 4 / 4 / 4 | 5 / 4 / 4 |
| 500 people | 12 / 12 / 13 | 16 / 13 / 12 |

- **Half picked:** half of the pending requests have one person asked. **Worst case:** in the big team all but about 115 of 6,037 live requests are still held back, so the query reads past about 5,900 rows.
- **Machine:** InstaBox `naval1`, 4 vCPUs (AMD EPYC), 8 GB, PostgreSQL 16.10, clients in the same container. Nothing else used more than 0.5 vCPU during any cell.
- **The first design on the same machine,** one run: list 267 to 384 ms. Count 255 ms (1 team), 88 ms (5 teams), 24 ms (20 teams) and 279 ms (can read almost nothing). **So the count for 20 teams passes there:** the fail below came from the busy laptop.
- **Readers who see every ticket,** one run, half picked: at most 20 ms, also for the one without an email.
- **Checked:** the new query returns the same rows as the rule written out plainly, and nothing under another tenant's setting (`check.txt`, `check-worst.txt`).

**What isn't needed,** though I tried it:
- **Another index.** `INCLUDE (share_at)` alone can't work: PostgreSQL filters on an included column without reading the table only in an index-only scan, and the query also needs `record_id`. `INCLUDE (record_id, share_at)` does work, and was timed on the laptop only. The limits hold without it.
- **A cap of 300,** timed on the laptop only. It helped the reader in 20 teams very little.
- **Two rewrites of the query** (`tuned` in `runner/main.go`): no gain on the quiet machine.

**Differences from the product:** seven `records_list_*` indexes were dropped on InstaBox to save disk space. No plan uses them.

Files: [`out/repeat-run/instabox`](out/repeat-run/instabox/) has the scored run and its plans. [`out/repeat-run/laptop`](out/repeat-run/laptop/) has the same queries on the busy laptop, where most cells passed and the count for 20 teams mostly didn't. `instabox.sh` and `04_asked.sql` repeat it.

---

# The first run, on a busy laptop

## Result for the design in RFC-066

p95 in ms, 8 clients, 3 repeats. Limits: list 150, count 50.

| Reader | List | Count | Fastest single run, one client: list / count |
|---|---|---|---|
| 1 team | 2,424 / 3,075 / 1,730 **fail** | 1,317 / 2,635 / 1,352 **fail** | 211 / 195 |
| 5 teams | 1,199 / 2,356 / 1,470 **fail** | 297 / 692 / 458 **fail** | 239 / 67 |
| 20 teams | 1,471 / 3,845 / 2,528 **fail** | 145 / 171 / 128 **fail; 24 on a quiet machine** | 277 / 17 |
| 1 team, can read almost no ticket (my addition) | 804 / 1,707 / 1,398 **fail** | 1,174 / 1,989 / 1,222 **fail** | 274 / not taken |

The last column is the time in PostgreSQL alone, without planning. Every list is over 150 ms there already, and so is the count for 1 team over 50 ms, so the load on the machine doesn't explain these fails. **Only the count for 20 teams** passes on a quiet machine.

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
- **Fastest single run, planning included:** count 7 to 14 ms, list 9 to 13 ms ([`cost-capped.md`](out/cost-capped.md)). The repeat run confirmed the pass.
- **At most 1,000 instead:** the list passes 11 of 19 cells and the count 2 of 16. That is why I recommend 500 for both.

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

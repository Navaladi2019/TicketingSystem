# List count beside the page (TICK-1099)

A data-filter list (`GET /api/v1/records/{entity}` with a `filter[...]` on an indexed field) runs two statements: the page and its budgeted count (ADR-006-A2, E2, A4). Before TICK-1099 the count ran after the page, on the request's transaction, so the list took their sum. With nava-core's count pool configured (`NAVA_COUNT_DATABASE_URL`), the count starts in a transaction of its own as the page starts, and the list takes about the longer of the two. The ADR-006 amendment from TICK-1099 records the decision. The conditions it builds to are the Technical Architect's C1 to C6 on TICK-1099.

```mermaid
sequenceDiagram
    participant H as ListRecords
    participant S as store.List
    participant P as request tx (nava pool)
    participant C as count tx (nava_count pool)
    H->>S: List(tx, q with CountIn)
    S-)C: acquire (gives up when the page is read)
    S->>P: page statement
    C->>C: BEGIN + tenant, SET LOCAL budget, count
    P-->>S: page rows
    alt count has its connection
        C-->>S: total, or 57014 = unknown
        C->>C: ROLLBACK
    else no connection yet
        S->>P: SAVEPOINT, budgeted count, ROLLBACK TO (as before)
    end
    S-->>H: page + total
```

- **Code:** `ListQuery.CountIn` and `sideCount` in `internal/records/store/list.go`. The handler sets `CountIn` in `internal/server/records_list.go` only when `server.WithCountPool` was given. `cmd/nava-core/countpool.go` opens the pool.
- **Tenant:** the count's transaction is `tenancy.InTenantTx` with the principal's tenant, the same as the page's. RLS scopes it. No tenant comes from the request.
- **No deadlock (C1):** the count pool has its own PgBouncer entry, `nava_count` (`pool_size` 8). Its wait for a connection ends when the page has been read (`tenancy.AcquireContext`). The count then runs after the page on the request's transaction, the pre-TICK-1099 path, and is observed as `count_serial`.
- **Stopping a count (C2, A6 S9):** a short first page (A2-4) or a page error stops the count. A count that has not been sent yet is never sent. One in flight gets `PgConn.CancelRequest`, so the server stops it at once. The leg's state, `not sent → in flight → ended`, is guarded by one lock that is held while `CancelRequest` runs, so the leg cannot hand its connection to another list before the cancel has returned. Once a cancel was sent, the leg closes its connection instead of returning it to the pool, whatever the count returned: a 57014 may be the count's own timeout, with the cancel still on its way to the connection's next statement. The cost is one re-dial per cancelled short page. `List` waits for the count's transaction to end on every path. No goroutine or connection outlives the request (C4).
- **Settings (C3):** the count's transaction runs `SET LOCAL statement_timeout` (`CountBudget`, 170 ms) and `max_parallel_workers_per_gather = 0`, then the count, then `ROLLBACK`. It needs no savepoint.
- **Serial plans:** the list transaction opens with `SET LOCAL max_parallel_workers_per_gather = 0` (ADR-006-E2-2 erratum), so the page runs without workers too. The count leg sets it itself.
- **Driven count:** an unsplit read's one empty `RegionDriver` no longer turns off A4's driven count (`hasCountDriver`).
- **Snapshot:** the request runs at READ COMMITTED, so the count already read its own snapshot when it was the second statement. A2-1's best-known total covers the difference.
- **Metrics (C6):** the data-filter histogram gains `count_acquire` (the count's acquire and `BEGIN` when it ran beside the page) and `count_serial` (a count that fell back). The edge `acquire` phase now sums both pools' waits. The counter `nava_records_list_count_path_total{path="leg"|"fallback"|"cancelled"}` (A6-7) adds one per list whose count was started beside the page, by the path it took (`ListPage.CountPath`); it has no other label. R-A6-2 watches the cancelled share, which the S21 kit prints per cell.
- **Unset:** without `NAVA_COUNT_DATABASE_URL` every count runs after its page, as before.

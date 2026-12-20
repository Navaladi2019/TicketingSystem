# ADR-022-A1 critique spike: deadlines and detached work

By the Technical Architect, 2026-12-20, on TICK-1617, run against the first version of A1 (PR head 9c942f735).

## Spike report

- **Verdict:** deadline on database calls **pass**; "deadline plus 10 s" **fail**.
- **Hypothesis:** no tenant transaction starts later than 10 s after its request's deadline, and none commits after the deadline except detached work.
- **Pass/fail:** S1â€“S4 pass with 0 rows. S5 fails if detached work may run past the deadline plus 10 s.
- **Setup:** PR head `9c942f735`, Go 1.27, pgx 5.11.0, PostgreSQL 16.10, PgBouncer 1.24.1-p1 (transaction mode, pool of 1), Docker on Windows 11. One small table, no load, no timing claims.
- **Limits:** S5 copies the export handler's order of steps; it doesn't run the real export.

```
S1 direct / pgbouncer begin after deadline: fn ran=false rows=0
S2 direct / pgbouncer commit after deadline: rows=0 open=0
S3 sent pipeline, at deadline: err=true rows=0 open(listed)=0
S3 3.5 s past the deadline: rows=0 open=0
S4 queued pipelines, padding 0: 20/20 timed out, 0 committed after the deadline
S4 queued pipelines, padding 200000: 20/20 timed out, 0 committed after the deadline
S5 blocked client: detached tx began 1.0 s after the request deadline, may run until 11.0 s after it; err=<nil> rows=1
```

**Rerun:** save the program as `internal/zzspike/main.go` in a checkout, then run the script from the repository root.

<details><summary>Script and program</summary>

```bash
set -e
docker rm -f a1c-pg a1c-pgb >/dev/null 2>&1 || true; docker network rm a1c >/dev/null 2>&1 || true
docker network create a1c >/dev/null
trap 'docker rm -f a1c-pg a1c-pgb >/dev/null 2>&1; docker network rm a1c >/dev/null 2>&1' EXIT
docker run -d --name a1c-pg --network a1c -e POSTGRES_PASSWORD=x -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55991:5432 postgres:16.10 >/dev/null
until docker exec a1c-pg pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do sleep 0.5; done
docker exec a1c-pg psql -h 127.0.0.1 -U postgres -qc "CREATE ROLE nava_app LOGIN; CREATE TABLE t(tag text, at timestamptz default clock_timestamp()); GRANT INSERT,SELECT ON t TO nava_app"
docker run -d --name a1c-pgb --network a1c -p 127.0.0.1:55992:5432 --entrypoint sh edoburu/pgbouncer:v1.24.1-p1 -c 'printf "[databases]\npostgres = host=a1c-pg port=5432 dbname=postgres pool_size=1\n[pgbouncer]\nlisten_addr=0.0.0.0\nlisten_port=5432\nauth_type=trust\nauth_file=/tmp/u\npool_mode=transaction\nmax_prepared_statements=100\nignore_startup_parameters=extra_float_digits\n" > /tmp/p.ini; printf "\"nava_app\" \"\"\n" > /tmp/u; exec pgbouncer /tmp/p.ini' >/dev/null
sleep 2; docker logs a1c-pgb 2>&1 | tail -3
go run ./internal/zzspike "postgres://postgres@127.0.0.1:55991/postgres" "postgres://nava_app@127.0.0.1:55991/postgres" "postgres://nava_app@127.0.0.1:55992/postgres"
docker logs a1c-pgb 2>&1 | grep -v "login attempt\|stats" | tail -15
```

```go
// ADR-022-A1 critique spike (throwaway). Real tenancy.InTenantTx / AllocTx, pgx v5.11.0.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func pool(dsn string) *pgxpool.Pool {
	c, err := pgxpool.ParseConfig(dsn)
	must(err)
	c.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	p, err := pgxpool.NewWithConfig(context.Background(), c)
	must(err)
	return p
}

func main() {
	bg := context.Background()
	su, direct, bouncer := pool(os.Args[1]), pool(os.Args[2]), pool(os.Args[3])
	tn := uuid.New()
	count := func(tag string) (n int) {
		must(su.QueryRow(bg, "SELECT count(*) FROM t WHERE tag=$1", tag).Scan(&n))
		return
	}
	openTx := func() (n int) {
		must(su.QueryRow(bg, `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
 WHERE l.locktype='virtualxid' AND l.mode='ExclusiveLock' AND l.granted AND a.usename='nava_app'`).Scan(&n))
		return
	}
	ins := func(ctx context.Context, tx pgx.Tx, tag string) error {
		_, err := tx.Exec(ctx, "INSERT INTO t(tag) VALUES ($1)", tag)
		return err
	}
	for name, p := range map[string]*pgxpool.Pool{"direct": direct, "pgbouncer": bouncer} {
		// S1: expired context opens nothing.
		ctx, c := context.WithTimeout(bg, 50*time.Millisecond)
		time.Sleep(100 * time.Millisecond)
		ran := false
		err := tenancy.InTenantTx(ctx, p, tn, func(tx pgx.Tx) error { ran = true; return ins(ctx, tx, "s1"+name) })
		c()
		fmt.Printf("S1 %s begin after deadline: fn ran=%v rows=%d err=%v\n", name, ran, count("s1"+name), err)
		// S2: opened in time, deadline passes before COMMIT.
		ctx, c = context.WithTimeout(bg, 300*time.Millisecond)
		err = tenancy.InTenantTx(ctx, p, tn, func(tx pgx.Tx) error {
			e := ins(ctx, tx, "s2"+name)
			time.Sleep(500 * time.Millisecond)
			return e
		})
		c()
		time.Sleep(200 * time.Millisecond)
		fmt.Printf("S2 %s commit after deadline: rows=%d err=%v open=%d\n", name, count("s2"+name), err, openTx())
	}
	// S3: the whole pipeline, COMMIT included, already sent; the deadline passes while it runs.
	alloc := func(tag string, d time.Duration, sleep float64) error {
		return tenancy.InTenantTx(bg, direct, tn, func(create pgx.Tx) error {
			ctx, c := context.WithTimeout(bg, d)
			defer c()
			_, err := tenancy.AllocTx(ctx, bouncer, create, func(b *pgx.Batch, _ uuid.UUID) {
				b.Queue("SELECT pg_sleep($1)", sleep)
				b.Queue("INSERT INTO t(tag) VALUES ($1)", tag)
			})
			return err
		})
	}
	must(bouncer.Ping(bg))
	err := alloc("s3", 500*time.Millisecond, 3)
	fmt.Printf("S3 sent pipeline, at deadline: err=%v rows=%d open(listed)=%d\n", err != nil, count("s3"), openTx())
	time.Sleep(4 * time.Second)
	fmt.Printf("S3 3.5 s past the deadline: rows=%d open=%d\n", count("s3"), openTx())

	// S4: the pipeline waits in PgBouncer's queue (server pool of 1 is busy) past
	// its deadline. 20 small pipelines (one packet buffer) and 20 of 200 kB.
	for _, pad := range []int{0, 200000} {
		tag, errs := fmt.Sprintf("s4-%d", pad), 0
		for range 20 {
			holder, e := bouncer.Begin(bg)
			must(e)
			_, e = holder.Exec(bg, "SELECT 1")
			must(e)
			err := tenancy.InTenantTx(bg, direct, tn, func(create pgx.Tx) error {
				ctx, c := context.WithTimeout(bg, 150*time.Millisecond)
				defer c()
				_, err := tenancy.AllocTx(ctx, bouncer, create, func(b *pgx.Batch, _ uuid.UUID) {
					b.Queue("INSERT INTO t(tag) VALUES ($1)", tag)
					b.Queue("SELECT length($1::text)", strings.Repeat("x", pad))
				})
				return err
			})
			if err != nil {
				errs++
			}
			time.Sleep(100 * time.Millisecond)
			must(holder.Commit(bg))
			time.Sleep(150 * time.Millisecond)
		}
		fmt.Printf("S4 queued pipelines, padding %d: %d/20 timed out, %d committed after the deadline\n", pad, errs, count(tag))
	}

	// S5: export shape, seconds for minutes. Request deadline 2 s; 1 s of lease
	// transaction first; write deadline 2 s from the start of streaming; the
	// client reads nothing. When does the detached Release transaction begin?
	res := make(chan string, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		time.Sleep(time.Second)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 1<<20)
		var werr error
		for werr == nil {
			_, werr = w.Write(buf)
		}
		late := time.Since(start) - 2*time.Second
		dctx, dc := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second) // lease.go:144
		defer dc()
		err := tenancy.InTenantTx(dctx, direct, tn, func(tx pgx.Tx) error { return ins(dctx, tx, "s5") })
		dl, _ := dctx.Deadline()
		res <- fmt.Sprintf("S5 blocked client: detached tx began %.1f s after the request deadline, may run until %.1f s after it; err=%v rows=%d write error=%v",
			late.Seconds(), dl.Sub(start).Seconds()-2, err, count("s5"), werr)
	}))
	srv.Start()
	cn, e := net.Dial("tcp", srv.Listener.Addr().String())
	must(e)
	defer cn.Close()
	fmt.Fprintf(cn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	fmt.Println(<-res)
}
```

</details>

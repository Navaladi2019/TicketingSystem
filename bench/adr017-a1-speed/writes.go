package main

// Case 4: raising a ticket and moving one, through the real pipeline as
// nava_app, on the database with RFC-059 section 6 and on the one without.
// The two take turns run by run, so both meet the same machine.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// stmt is a statement the pipeline sent.
type stmt struct {
	sql  string
	args []any
}

// keep is a tracer that keeps the last statement on records of each kind, so
// EXPLAIN runs the pipeline's own text and values.
type keep struct {
	mu             sync.Mutex
	insert, update stmt
}

func (k *keep) see(sql string, args []any) {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case strings.Contains(sql, "INSERT INTO records ("):
		k.insert = stmt{sql, slices.Clone(args)}
	case strings.Contains(sql, "UPDATE records SET"):
		k.update = stmt{sql, slices.Clone(args)}
	}
}

func (k *keep) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !strings.HasPrefix(d.SQL, "EXPLAIN") {
		k.see(d.SQL, d.Args)
	}
	return ctx
}
func (*keep) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (k *keep) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	for _, q := range d.Batch.QueuedQueries {
		k.see(q.SQL, q.Arguments)
	}
	return ctx
}
func (*keep) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (*keep) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// side is one of the two databases.
type side struct {
	name  string
	pool  *pgxpool.Pool
	lsn   *pgx.Conn
	pipe  *pipeline.Pipeline
	trace *keep
}

func (e *env) side(ctx context.Context, database string) (*side, error) {
	return e.sideWith(ctx, database, nil)
}

func (e *env) sideWith(ctx context.Context, database string, onConnect func(context.Context, *pgx.Conn) error) (*side, error) {
	s := &side{name: database, trace: &keep{}}
	var err error
	if s.pool, err = e.poolWith(ctx, database, 1, s.trace, onConnect); err != nil {
		return nil, err
	}
	cfg := s.pool.Config().Copy()
	cfg.MaxConns, cfg.MinConns, cfg.ConnConfig.Tracer, cfg.AfterConnect = 1, 1, nil, nil
	if err := tenancy.AllocPoolConfig(cfg); err != nil {
		return nil, err
	}
	alloc, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if s.lsn, err = e.connect(ctx, database, ""); err != nil {
		return nil, err
	}
	s.pipe = pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, entitytypes.Store{},
		quietSink{}, pipeline.PoolRunner{Pool: alloc, AllocTimeout: 5 * time.Second}, pipeline.SystemClock{})
	return s, nil
}

// quietSink has no work for a create, as a type without workflows: the create
// is then written on the commit's round trip, as the route's is (TICK-692).
type quietSink struct{ pipeline.NoopSink }

func (quietSink) CreateTriggeredSQL() string { return "false" }

const (
	// RFC-059 section 4, rules 1 to 3 of the lock: the write code takes the
	// lock in one statement and reads the company in the next.
	lockSharingSQL = `SELECT pg_advisory_xact_lock_shared(hashtextextended('external_sharing:' || $1::text, 0))`
	companySQL     = `SELECT customer_id FROM external_identity WHERE tenant_id = $1 AND principal_id = $2`
)

func (e *env) create(ctx context.Context, s *side, who identity.Principal, stamped bool, n int) (pipeline.Result, time.Duration, error) {
	data := map[string]any{"short_description": "Spike " + strconv.Itoa(n), "description": strings.Repeat("0123456789abcdef", 54), "priority": "3",
		"category": "category-7", "impact": 2, "tags": []any{"t1", "t2"}, "site": "s17"}
	var res pipeline.Result
	start := time.Now()
	err := tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) (err error) {
		cmd := pipeline.Command{Op: pipeline.OpCreate, EntityKey: entityKey, Data: data, Actor: who, Source: pipeline.SourceUser, InsertAtCommit: true}
		if stamped {
			if _, err := tx.Exec(ctx, lockSharingSQL, e.tenant.String()); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, companySQL, e.tenant, who.PrincipalID).Scan(&cmd.SpikeStamp); err != nil {
				return err
			}
		}
		res, err = s.pipe.Write(ctx, tx, cmd)
		return err
	})
	return res, time.Since(start), err
}

func (e *env) move(ctx context.Context, s *side, who identity.Principal, r pipeline.Result) (time.Duration, error) {
	start := time.Now()
	err := tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) error {
		_, err := s.pipe.Write(ctx, tx, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: r.RecordID, ExpectedVersion: r.Version,
			Data: map[string]any{"state": "in_progress"}, Actor: who, Source: pipeline.SourceUser, Transition: true})
		return err
	})
	return time.Since(start), err
}

// wal is how much WAL f writes, everything included: one client, nothing else
// running, so the server's insert position moves only for f.
func (s *side) wal(ctx context.Context, f func() error) (float64, error) {
	var from string
	if err := s.lsn.QueryRow(ctx, "SELECT pg_current_wal_insert_lsn()::text").Scan(&from); err != nil {
		return 0, err
	}
	if err := f(); err != nil {
		return 0, err
	}
	var n float64
	err := s.lsn.QueryRow(ctx, "SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(), $1::text::pg_lsn)::float8", from).Scan(&n)
	return n, err
}

// statementWAL is the WAL of the statement itself, from EXPLAIN (ANALYZE, WAL),
// rolled back each time: the median and the mean over n runs. fresh makes the
// arguments of run i.
func (e *env) statementWAL(ctx context.Context, s *side, st stmt, n int, fresh func(i int, args []any)) (median, mean float64, err error) {
	var all []float64
	rollback := fmt.Errorf("roll back")
	for i := range n {
		args := slices.Clone(st.args)
		fresh(i, args)
		err := tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) error {
			p, err := explainJSON(ctx, tx, "ANALYZE, BUFFERS, WAL", st.sql, args)
			if err != nil {
				return err
			}
			all = append(all, p.maxWAL())
			return rollback
		})
		if len(all) != i+1 {
			return 0, 0, err
		}
	}
	for _, w := range all {
		mean += w / float64(len(all))
	}
	slices.Sort(all)
	return all[len(all)/2], mean, nil
}

type writeCell struct {
	What                          string
	Before, After                 dist
	StatementBefore, StatementNow float64 // median bytes
	MeanBefore, MeanNow           float64
	CallBefore, CallNow           float64 // median bytes of the whole call
	Pass                          bool
	Misses                        []string `json:",omitempty"`
}

func (e *env) writes(ctx context.Context) error {
	before, err := e.side(ctx, baseDB)
	if err != nil {
		return err
	}
	after, err := e.side(ctx, e.platform)
	if err != nil {
		return err
	}
	sides := []*side{before, after}
	probe, err := e.probe(ctx, after.pool)
	if err != nil {
		return err
	}
	// Person 5 of the largest company raises and moves their own tickets.
	who := identity.Principal{TenantID: e.tenant, PrincipalID: personID(1, 5), Kind: identity.PrincipalKindExternal, ExternalMethod: externalaccess.MethodEmail}
	var (
		cells []writeCell
		made  [2][]pipeline.Result // the tickets the stamped cell raised, for the moves
	)
	for _, stamped := range []bool{false, true} {
		c := writeCell{What: "create, not stamped"}
		if stamped {
			c.What = "create, stamped"
		}
		var ds [2][]time.Duration
		var wal [2][]float64
		for i := range e.warm + e.runs {
			for k, s := range sides {
				var r pipeline.Result
				var d time.Duration
				w, err := s.wal(ctx, func() (err error) { r, d, err = e.create(ctx, s, who, stamped && s == after, i); return err })
				if err != nil {
					return fmt.Errorf("%s on %s: %w", c.What, s.name, err)
				}
				if stamped {
					made[k] = append(made[k], r)
				}
				if i >= e.warm {
					ds[k], wal[k] = append(ds[k], d), append(wal[k], w)
				}
			}
		}
		if err := e.finish(ctx, &c, sides, ds, wal, func(s *side) stmt { return s.trace.insert }, func(i int, args []any) {
			// The pipeline's INSERT binds the id second and the number sixth.
			args[1], args[5] = uuid.Must(uuid.NewV7()), "SPK"+strconv.Itoa(i)
		}); err != nil {
			return err
		}
		limit, base := c.StatementBefore*1.02, "2%"
		if stamped {
			limit, base = c.StatementBefore+700, "700 bytes"
		}
		if c.StatementNow > limit {
			c.Misses = append(c.Misses, "WAL over "+base)
		}
		cells = append(cells, c)
	}
	var stampedNow bool
	if err := after.lsn.QueryRow(ctx, "SELECT shared_customer_id = $2 FROM records WHERE id = $1", made[1][0].RecordID, companyID(1)).Scan(&stampedNow); err != nil || !stampedNow {
		return fmt.Errorf("the stamped create left no stamp: %w", err)
	}
	c := writeCell{What: "move, stamped"}
	var ds [2][]time.Duration
	var wal [2][]float64
	for i := range e.warm + e.runs {
		for k, s := range sides {
			var d time.Duration
			w, err := s.wal(ctx, func() (err error) { d, err = e.move(ctx, s, who, made[k][i]); return err })
			if err != nil {
				return fmt.Errorf("move on %s: %w", s.name, err)
			}
			if i >= e.warm {
				ds[k], wal[k] = append(ds[k], d), append(wal[k], w)
			}
		}
	}
	// The UPDATE binds the id second and the expected version twelfth: the
	// last moved ticket is now at version 2, and each run is rolled back. State
	// (fourth) and updated_at (eighth) have to change again: the same values
	// would make it a HOT update, which writes to no index at all.
	if err := e.finish(ctx, &c, sides, ds, wal, func(s *side) stmt { return s.trace.update }, func(i int, args []any) {
		args[3], args[7], args[11] = "closed", time.Now().UTC().Add(time.Duration(i)*time.Millisecond), int64(2)
	}); err != nil {
		return err
	}
	if c.StatementNow <= c.StatementBefore {
		return fmt.Errorf("move: %.0f bytes of WAL with the two indexes, %.0f without: the replay wrote to no index", c.StatementNow, c.StatementBefore)
	}
	cells = append(cells, c)

	r := result{Probe: probe, Notes: []string{"Round trip of `SELECT 1`, p50 / p95: " + probe.String() + " ms.",
		"Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged."},
		Table: [][]string{{"What", "Before, p50 / p95 ms", "After, p50 / p95 ms", "p50 more, ms (limit 1)", "Statement WAL before, bytes", "after", "more", "Whole call WAL before", "after", "Result"}}}
	for i := range cells {
		c := &cells[i]
		if c.After.P50-c.Before.P50 > 1 {
			c.Misses = append(c.Misses, "p50")
		}
		c.Pass = len(c.Misses) == 0
		res := verdict(c.Pass)
		if !c.Pass {
			res += ": " + strings.Join(c.Misses, ", ")
		}
		r.Table = append(r.Table, []string{c.What, c.Before.String(), c.After.String(), fmt.Sprintf("%.2f", c.After.P50-c.Before.P50),
			fmt.Sprintf("%.0f (%.0f)", c.StatementBefore, c.MeanBefore), fmt.Sprintf("%.0f (%.0f)", c.StatementNow, c.MeanNow),
			fmt.Sprintf("%.0f (%.1f%%)", c.StatementNow-c.StatementBefore, 100*(c.StatementNow/c.StatementBefore-1)),
			fmt.Sprintf("%.0f", c.CallBefore), fmt.Sprintf("%.0f", c.CallNow), res})
	}
	r.Cells = cells
	return e.save("case4", r)
}

func (e *env) finish(ctx context.Context, c *writeCell, sides []*side, ds [2][]time.Duration, wal [2][]float64, of func(*side) stmt, fresh func(int, []any)) error {
	c.Before, c.After = distOf(ds[0]), distOf(ds[1])
	for k := range wal {
		slices.Sort(wal[k])
	}
	c.CallBefore, c.CallNow = wal[0][len(wal[0])/2], wal[1][len(wal[1])/2]
	for k, s := range sides {
		st := of(s)
		if st.sql == "" {
			return fmt.Errorf("%s on %s: the pipeline's statement was not seen", c.What, s.name)
		}
		med, mean, err := e.statementWAL(ctx, s, st, 50, fresh)
		if err != nil {
			return fmt.Errorf("%s on %s: %w", c.What, s.name, err)
		}
		if k == 0 {
			c.StatementBefore, c.MeanBefore = med, mean
		} else {
			c.StatementNow, c.MeanNow = med, mean
		}
	}
	return nil
}

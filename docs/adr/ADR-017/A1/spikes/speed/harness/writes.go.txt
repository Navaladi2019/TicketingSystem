package main

// Case 4: raising a ticket and moving one, through the real pipeline as
// nava_app, on the database with RFC-059 section 6 and on the one without.
// All versions of a cell take turns run by run, so they meet the same machine.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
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

// stampReuseSQL lets the stamp's trigger keep its plan, for that function only.
//
//go:embed sql/stamp_reuses_plan.sql
var stampReuseSQL string

const stampAsWrittenSQL = "ALTER FUNCTION records_stamp_check() RESET ALL"

// How a create gets its stamp.
type stamping int

const (
	noStamp  stamping = iota
	twoTrips          // the lock and the company, one round trip each
	oneTrip           // the same two statements in one round trip
)

// made is one write: the ticket, and how long all of it and its extra
// statements took.
type made struct {
	res        pipeline.Result
	all, extra time.Duration
}

func (e *env) create(ctx context.Context, s *side, who identity.Principal, how stamping, n int) (m made, err error) {
	data := map[string]any{"short_description": "Spike " + strconv.Itoa(n), "description": strings.Repeat("0123456789abcdef", 54), "priority": "3",
		"category": "category-7", "impact": 2, "tags": []any{"t1", "t2"}, "site": "s17"}
	start := time.Now()
	err = tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) (err error) {
		cmd := pipeline.Command{Op: pipeline.OpCreate, EntityKey: entityKey, Data: data, Actor: who, Source: pipeline.SourceUser, InsertAtCommit: true}
		t := time.Now()
		switch how {
		case twoTrips:
			if _, err := tx.Exec(ctx, lockSharingSQL, e.tenant.String()); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, companySQL, e.tenant, who.PrincipalID).Scan(&cmd.SpikeStamp); err != nil {
				return err
			}
		case oneTrip:
			// Still two statements: under READ COMMITTED the second gets its
			// snapshot after the first has the lock.
			b := &pgx.Batch{}
			b.Queue(lockSharingSQL, e.tenant.String())
			b.Queue(companySQL, e.tenant, who.PrincipalID).QueryRow(func(row pgx.Row) error { return row.Scan(&cmd.SpikeStamp) })
			if err := tx.SendBatch(ctx, b).Close(); err != nil {
				return err
			}
		}
		m.extra = time.Since(t)
		m.res, err = s.pipe.Write(ctx, tx, cmd)
		return err
	})
	m.all = time.Since(start)
	return m, err
}

// move moves r. read is candidate C's read in the move's transaction, or nil.
func (e *env) move(ctx context.Context, s *side, who identity.Principal, r pipeline.Result, read func(context.Context, pgx.Tx) error) (m made, err error) {
	start := time.Now()
	err = tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) (err error) {
		if read != nil {
			t := time.Now()
			if err := read(ctx, tx); err != nil {
				return err
			}
			m.extra = time.Since(t)
		}
		m.res, err = s.pipe.Write(ctx, tx, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: r.RecordID, ExpectedVersion: r.Version,
			Data: map[string]any{"state": "in_progress"}, Actor: who, Source: pipeline.SourceUser, Transition: true})
		return err
	})
	m.all = time.Since(start)
	return m, err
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

// version is one way to do a cell's write. The first of a cell is the database
// without section 6, which the others are compared with.
type version struct {
	name  string
	s     *side
	write func(i int) (made, error)
}

// inTurns runs every version, each round starting one later.
func (e *env) inTurns(ctx context.Context, vs []version) (out [][]made, wal [][]float64, err error) {
	out, wal = make([][]made, len(vs)), make([][]float64, len(vs))
	for i := range e.warm + e.runs {
		for j := range vs {
			k := (i + j) % len(vs)
			var m made
			w, err := vs[k].s.wal(ctx, func() (err error) { m, err = vs[k].write(i); return err })
			if err != nil {
				return nil, nil, fmt.Errorf("%s on %s: %w", vs[k].name, vs[k].s.name, err)
			}
			out[k], wal[k] = append(out[k], m), append(wal[k], w)
		}
	}
	return out, wal, nil
}

type writeCell struct {
	What                          string
	Before, After, Extra          dist
	StatementBefore, StatementNow float64 // median bytes
	MeanBefore, MeanNow           float64
	CallBefore, CallNow           float64 // median bytes of the whole call
	Pass                          bool
	Misses                        []string `json:",omitempty"`
}

// cells compares every version but the first with it.
func (e *env) cells(ctx context.Context, vs []version, out [][]made, wal [][]float64, of func(*side) stmt, fresh func(int, []any), limit func(before float64) (float64, string)) ([]writeCell, error) {
	times := func(ms []made, extra bool) dist {
		var ds []time.Duration
		for _, m := range ms[e.warm:] {
			if extra {
				ds = append(ds, m.extra)
			} else {
				ds = append(ds, m.all)
			}
		}
		return distOf(ds)
	}
	call := func(w []float64) float64 { return slices.Sorted(slices.Values(w[e.warm:]))[(len(w)-e.warm)/2] }
	statement := func(v version) (median, mean float64, err error) {
		st := of(v.s)
		if st.sql == "" {
			return 0, 0, fmt.Errorf("%s: the pipeline's statement was not seen", v.name)
		}
		return e.statementWAL(ctx, v.s, st, 50, fresh)
	}
	bm, ba, err := statement(vs[0])
	if err != nil {
		return nil, err
	}
	var cells []writeCell
	for k := 1; k < len(vs); k++ {
		c := writeCell{What: vs[k].name, Before: times(out[0], false), After: times(out[k], false), Extra: times(out[k], true),
			StatementBefore: bm, MeanBefore: ba, CallBefore: call(wal[0]), CallNow: call(wal[k])}
		if c.StatementNow, c.MeanNow, err = statement(vs[k]); err != nil {
			return nil, err
		}
		if c.After.P50-c.Before.P50 > 1 {
			c.Misses = append(c.Misses, "p50")
		}
		if l, name := limit(bm); c.StatementNow > l {
			c.Misses = append(c.Misses, "WAL over "+name)
		}
		c.Pass = len(c.Misses) == 0
		cells = append(cells, c)
	}
	return cells, nil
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
	// A's connection, for C's read in a move.
	prepared, err := e.sideWith(ctx, e.platform, portalsession.SpikePrepare)
	if err != nil {
		return err
	}
	probe, err := e.probe(ctx, after.pool)
	if err != nil {
		return err
	}
	super := after.lsn
	defer func() { _, _ = super.Exec(context.WithoutCancel(ctx), stampAsWrittenSQL) }()
	// C's read is timed for the person in 10 groups at the cap.
	p := e.tenGroups()
	if err := p.signIn(ctx, super); err != nil {
		return err
	}
	if err := execAll(ctx, super, stampAsWrittenSQL, "TRUNCATE external_customer_group_right"); err != nil {
		return err
	}
	if err := fillRights(ctx, super, 20, 50); err != nil {
		return err
	}
	if err := execAll(ctx, super, "VACUUM (ANALYZE) external_customer_group_right"); err != nil {
		return err
	}
	// Person 5 of the largest company raises and moves their own tickets.
	who := identity.Principal{TenantID: e.tenant, PrincipalID: personID(1, 5), Kind: identity.PrincipalKindExternal, ExternalMethod: externalaccess.MethodEmail}
	create := func(name string, s *side, how stamping) version {
		return version{name, s, func(i int) (made, error) { return e.create(ctx, s, who, how, i) }}
	}
	insert := func(s *side) stmt { return s.trace.insert }
	freshInsert := func(i int, args []any) {
		// The pipeline's INSERT binds the id second and the number sixth.
		args[1], args[5] = uuid.Must(uuid.NewV7()), "SPK"+strconv.Itoa(i)
	}
	stampedWAL := func(b float64) (float64, string) { return b + 700, "700 bytes" }

	vs := []version{create("before", before, noStamp), create("create, not stamped", after, noStamp)}
	out, wal, err := e.inTurns(ctx, vs)
	if err != nil {
		return err
	}
	all, err := e.cells(ctx, vs, out, wal, insert, freshInsert, func(b float64) (float64, string) { return b * 1.02, "2%" })
	if err != nil {
		return err
	}

	// Stamped, with section 6 as written and with the candidates.
	var split splitter
	var tickets [][]made
	for _, reuse := range []bool{false, true} {
		vs := []version{create("before", before, noStamp), create("create, stamped, section 6 as written", after, twoTrips),
			create("create, stamped, lock and company in one round trip", after, oneTrip)}
		if reuse {
			vs[1].name, vs[2].name = "create, stamped, trigger keeps its plan", "create, stamped, both"
			if err := execAll(ctx, super, stampReuseSQL); err != nil {
				return err
			}
		}
		out, wal, err := e.inTurns(ctx, vs)
		if err != nil {
			return err
		}
		cells, err := e.cells(ctx, vs, out, wal, insert, freshInsert, stampedWAL)
		if err != nil {
			return err
		}
		all = append(all, cells...)
		if tickets == nil {
			tickets = out
		} else {
			tickets = append(tickets, out[1])
		}
		if err := e.split(ctx, &split, before, after, reuse, freshInsert); err != nil {
			return err
		}
	}
	var stamped bool
	if err := super.QueryRow(ctx, "SELECT shared_customer_id = $2 FROM records WHERE id = $1", tickets[1][0].res.RecordID, companyID(1)).Scan(&stamped); err != nil || !stamped {
		return fmt.Errorf("the stamped create left no stamp: %w", err)
	}

	// The move, without C's read and with each form of it.
	var target string
	if err := super.QueryRow(ctx, "SELECT move_states[20] FROM external_customer_group_right WHERE group_id = $1 AND entity_definition_id = $2", id("cgroup25/10"), e.def).Scan(&target); err != nil {
		return err
	}
	planned := portalsession.PGStore{SpikePlanned: true}
	move := func(name string, s *side, ts []made, read func(context.Context, pgx.Tx) error) version {
		return version{name, s, func(i int) (made, error) { return e.move(ctx, s, who, ts[i].res, read) }}
	}
	vs = []version{move("before", before, tickets[0], nil), move("move, stamped", after, tickets[1], nil),
		move("move, stamped, C reads all states", prepared, tickets[2], func(ctx context.Context, tx pgx.Tx) error {
			states, err := planned.SpikeMoveStates(ctx, tx, p.token(), e.def)
			if err != nil || len(states) != 200 {
				return fmt.Errorf("%d states, want 200: %w", len(states), err)
			}
			return nil
		}),
		move("move, stamped, C asks for one state", prepared, tickets[3], func(ctx context.Context, tx pgx.Tx) error {
			ok, err := planned.SpikeMoveAllowed(ctx, tx, p.token(), e.def, target)
			if err != nil || !ok {
				return fmt.Errorf("state allowed: %v, want true: %w", ok, err)
			}
			return nil
		})}
	if out, wal, err = e.inTurns(ctx, vs); err != nil {
		return err
	}
	// The UPDATE binds the id second and the expected version twelfth: the
	// last moved ticket is now at version 2, and each run is rolled back. State
	// (fourth) and updated_at (eighth) have to change again: the same values
	// would make it a HOT update, which writes to no index at all.
	cells, err := e.cells(ctx, vs, out, wal, func(s *side) stmt { return s.trace.update }, func(i int, args []any) {
		args[3], args[7], args[11] = "closed", time.Now().UTC().Add(time.Duration(i)*time.Millisecond), int64(2)
	}, stampedWAL)
	if err != nil {
		return err
	}
	for _, c := range cells {
		if c.StatementNow <= c.StatementBefore {
			return fmt.Errorf("%s: %.0f bytes of WAL with the two indexes, %.0f without: the replay wrote to no index", c.What, c.StatementNow, c.StatementBefore)
		}
	}
	all = append(all, cells...)
	if err := e.movePlans(ctx, prepared, p, target); err != nil {
		return err
	}

	r := result{Probe: probe, Cells: all, Notes: []string{"Round trip of `SELECT 1`, p50 / p95: " + probe.String() + " ms.",
		"\"Before\" is the database without section 6, in turns with the versions of its cell. Extra statements: the lock and the company of a stamped create, or C's read in a move; they are part of \"after\". C's read is that of a person in 10 groups with 20 states of 50 bytes each, planned once.",
		"Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged."},
		Table: [][]string{{"What", "Before, p50 / p95 ms", "After, p50 / p95 ms", "p50 more, ms (limit 1)", "Extra statements, p50 / p95 ms", "Statement WAL before, bytes", "after", "more", "Whole call WAL before", "after", "Result"}}}
	for _, c := range all {
		res := verdict(c.Pass)
		if !c.Pass {
			res += ": " + strings.Join(c.Misses, ", ")
		}
		r.Table = append(r.Table, []string{c.What, c.Before.String(), c.After.String(), fmt.Sprintf("%.2f", c.After.P50-c.Before.P50), c.Extra.String(),
			fmt.Sprintf("%.0f (%.0f)", c.StatementBefore, c.MeanBefore), fmt.Sprintf("%.0f (%.0f)", c.StatementNow, c.MeanNow),
			fmt.Sprintf("%.0f (%.1f%%)", c.StatementNow-c.StatementBefore, 100*(c.StatementNow/c.StatementBefore-1)),
			fmt.Sprintf("%.0f", c.CallBefore), fmt.Sprintf("%.0f", c.CallNow), res})
	}
	if err := e.save("case4", r); err != nil {
		return err
	}
	return e.save("case4-split", split.result())
}

// splitter collects where the time of the INSERT goes inside PostgreSQL.
type splitter struct{ rows []splitRow }

type splitRow struct {
	What                                     string
	Planning, Stamp, StampFK, OtherFKs, Rest dist
}

// split explains the pipeline's INSERT in turns: without section 6, with it,
// and with it while every plan inside the statement is a kept one, which shows
// what planning the foreign keys' checks costs. EXPLAIN's own timing is in the
// numbers, so they show shares, not the time of a create.
func (e *env) split(ctx context.Context, sp *splitter, before, after *side, reuse bool, fresh func(int, []any)) error {
	kinds := []struct {
		name    string
		s       *side
		generic bool
	}{{"without section 6", before, false}, {"section 6 as written", after, false}, {"section 6, every inner plan kept", after, true}}
	if reuse {
		kinds = kinds[:2]
		kinds[0].name, kinds[1].name = "without section 6, second round", "section 6, trigger keeps its plan"
	}
	parts := make([][5][]time.Duration, len(kinds))
	rollback := fmt.Errorf("roll back")
	for i := range e.warm + e.runs {
		for j := range kinds {
			k := (i + j) % len(kinds)
			st := kinds[k].s.trace.insert
			args := slices.Clone(st.args)
			fresh(i, args)
			var raw string
			if err := tenancy.InTenantTx(ctx, kinds[k].s.pool, e.tenant, func(tx pgx.Tx) error {
				if kinds[k].generic {
					if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_generic_plan"); err != nil {
						return err
					}
				}
				if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+st.sql, args...).Scan(&raw); err != nil {
					return err
				}
				return rollback
			}); raw == "" {
				return fmt.Errorf("split: %w", err)
			}
			if i == 0 {
				name := strings.NewReplacer(" ", "-", ",", "").Replace(kinds[k].name)
				if err := os.WriteFile(filepath.Join(e.out, "plans", "case4-create-"+name+".json"), []byte(raw+"\n"), 0o644); err != nil {
					return err
				}
			}
			if i < e.warm {
				continue
			}
			var x []struct {
				Planning  float64 `json:"Planning Time"`
				Execution float64 `json:"Execution Time"`
				Triggers  []struct {
					Name       string  `json:"Trigger Name"`
					Constraint string  `json:"Constraint Name"`
					Time       float64 `json:"Time"`
				}
			}
			if err := json.Unmarshal([]byte(raw), &x); err != nil || len(x) != 1 {
				return fmt.Errorf("split: %w", err)
			}
			ms := [5]float64{x[0].Planning, 0, 0, 0, x[0].Execution}
			for _, t := range x[0].Triggers {
				at := 0
				switch {
				case t.Name == "records_stamp_insert":
					at = 1
				case t.Constraint == "records_shared_customer_fkey":
					at = 2
				case strings.HasPrefix(t.Name, "RI_ConstraintTrigger"):
					at = 3
				default:
					continue
				}
				ms[at] += t.Time
				ms[4] -= t.Time
			}
			for n, v := range ms {
				parts[k][n] = append(parts[k][n], time.Duration(v*float64(time.Millisecond)))
			}
		}
	}
	for k := range kinds {
		p := parts[k]
		sp.rows = append(sp.rows, splitRow{kinds[k].name, distOf(p[0]), distOf(p[1]), distOf(p[2]), distOf(p[3]), distOf(p[4])})
	}
	return nil
}

func (sp splitter) result() result {
	r := result{Cells: sp.rows, Table: [][]string{{"The INSERT of a create", "Planning it", "Stamp's trigger", "Stamp's foreign key", "Other foreign keys", "Rest: row and indexes"}},
		Notes: []string{"Inside PostgreSQL, p50 / p95 ms, from `EXPLAIN ANALYZE` of the pipeline's own statement, rolled back. Its timing costs something itself, so read the shares. The create's extra statements are in case4."}}
	for _, s := range sp.rows {
		r.Table = append(r.Table, []string{s.What, s.Planning.String(), s.Stamp.String(), s.StampFK.String(), s.OtherFKs.String(), s.Rest.String()})
	}
	return r
}

// movePlans keeps the plans of C's two reads, from the connection that has them.
func (e *env) movePlans(ctx context.Context, s *side, p caller, target string) error {
	tok := p.token()
	return tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) error {
		set, _ := portalsession.PGStore{SpikePlanned: true}.SpikeSettings()
		for _, q := range set {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		args := fmt.Sprintf(`'%s', '\x%x', '%s'`, p.Tenant, tok.TokenHash, e.def)
		for name, call := range map[string]string{
			"all-states": portalsession.SpikeStatement(portalsession.SpikeMoveSQL) + "(" + args + ")",
			"one-state":  portalsession.SpikeStatement(portalsession.SpikeMoveAllowedSQL) + "(" + args + ", '" + target + "')",
		} {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) EXECUTE "+call)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(e.out, "plans", "case4-move-"+name+".txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				return err
			}
		}
		return nil
	})
}

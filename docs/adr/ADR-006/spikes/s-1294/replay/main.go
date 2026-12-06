//go:build ignore

// Design spike S-1294 (TICK-1295, RFC-027 §6): the statement-level half of the
// harness. docs/adr/ADR-006/spikes/s-1294/run.sh drives it; it is built for
// linux and copied into the kit stack's postgres container, so the loops
// reach PostgreSQL over the Unix socket as nava_app, with no PgBouncer and no
// HTTP in the timings.
//
// Modes:
//
//	capture -log <pg.log> -names a,b,... -out cells.json
//	    Reads a PostgreSQL log written with log_min_duration_statement = 0
//	    while capture.mjs sent one list request per cell, and keeps, per
//	    cell, the page and count statements nava-core executed, with their
//	    bound parameters. What the loops replay is what the server ran.
//	explain -cells cells.json -run a,b [-value V -suffix S] [-k K] [-proto]
//	    Per cell, in a tenant transaction as nava_app: the value estimate
//	    (rfv_num, field and value of the filter), then EXPLAIN (ANALYZE,
//	    BUFFERS, SETTINGS) of the page and of the count, the count after the
//	    savepoint's SET LOCALs (statement_timeout = budget, serial). Prints
//	    markdown, and one shape line per statement for the summary.
//	loop -cells cells.json -run a,b [-value V -suffix S] [-k K] [-proto]
//	    clients x seconds of requests per cell (after a warm-up): page, then,
//	    when the page is full, the budgeted count, as store.List does. With
//	    -proto, RFC-027 P1-P3: the probe first, then the driven page and
//	    count when it is under k, today's statements otherwise.
//
// Every execution is QueryExecModeExec, the server's mode (a custom plan
// each time). Not part of CI.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Stmt is one captured statement and its bound parameters (nil is NULL).
type Stmt struct {
	SQL  string    `json:"sql"`
	Args []*string `json:"args"`
}

// Cell is one list request: its page and count, the tenant (the server's
// BEGIN) and the placeholders of the filter's field and value in both.
type Cell struct {
	Name     string `json:"name"`
	Tenant   string `json:"tenant"`
	Page     Stmt   `json:"page"`
	Count    Stmt   `json:"count"`
	FieldArg int    `json:"field_arg"` // 1-based placeholder of v.field_id
	ValueArg int    `json:"value_arg"` // 1-based placeholder of v.value
	Limit    int    `json:"limit"`     // the page's fetch size (limit + 1)
}

var (
	dsn     = flag.String("dsn", "host=/var/run/postgresql user=nava_app dbname=nava", "nava_app connection (password from PGPASSWORD)")
	cellsF  = flag.String("cells", "cells.json", "cells file (capture writes it)")
	runF    = flag.String("run", "", "comma-separated cell names")
	valueF  = flag.String("value", "", "replace the filter value (an adversarial fixture)")
	suffixF = flag.String("suffix", "", "appended to the cell names in the output")
	kF      = flag.Int("k", 8000, "P1's cap: 2% of the type size")
	protoF  = flag.Bool("proto", false, "RFC-027 P1-P3 instead of today's statements")
	budgetF = flag.Duration("budget", 170*time.Millisecond, "CountBudget")
	clients = flag.Int("clients", 8, "loop clients")
	seconds = flag.Int("seconds", 20, "loop length per cell")
	warmF   = flag.Int("warmup", 2, "loop warm-up seconds per cell (not measured)")
	labelF  = flag.String("label", "", "a tag written into every summary line (the cycle)")
	csvF    = flag.String("csv", "", "append one summary line per cell/statement here")
	logF    = flag.String("log", "pg.log", "capture: the PostgreSQL log")
	namesF  = flag.String("names", "", "capture: cell names, in request order")
	outF    = flag.String("out", "cells.json", "capture: output")
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: s-1294 capture|explain|loop [flags]")
		os.Exit(2)
	}
	mode := os.Args[1]
	_ = flag.CommandLine.Parse(os.Args[2:])
	var err error
	switch mode {
	case "capture":
		err = capture()
	case "explain", "loop":
		err = withCells(mode)
	default:
		err = fmt.Errorf("unknown mode %q", mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "s-1294:", err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------- capture

var (
	logPrefix = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d+)? \S+ \[(\d+)\] (\S*) `)
	execRE    = regexp.MustCompile(`(?s)^LOG:  duration: [0-9.]+ ms  execute [^:]*: (.*)$`)
	paramsRE  = regexp.MustCompile(`(?si)^DETAIL:  parameters: (.*)$`)
	valueRE   = regexp.MustCompile(`v\.value = \$(\d+)`)
	fieldRE   = regexp.MustCompile(`v\.field_id = \$(\d+)`)
	beginRE   = regexp.MustCompile(`set_config\('app\.tenant_id', '([0-9a-f-]{36})', true\)`)
)

type entry struct{ pid, who, text string }

func readLog(r io.Reader) ([]entry, error) {
	var out []entry
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if m := logPrefix.FindStringSubmatch(line); m != nil {
			out = append(out, entry{pid: m[2], who: m[3], text: line[len(m[0]):]})
		} else if len(out) > 0 {
			out[len(out)-1].text += "\n" + line
		}
	}
	return out, sc.Err()
}

// parseParams reads "$1 = '...', $2 = NULL, ..." (quotes doubled inside).
func parseParams(s string) ([]*string, error) {
	var out []*string
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); {
		if s[i] != '$' {
			return nil, fmt.Errorf("params: expected $ at %d", i)
		}
		eq := strings.Index(s[i:], " = ")
		if eq < 0 {
			return nil, errors.New("params: no ' = '")
		}
		n, err := strconv.Atoi(s[i+1 : i+eq])
		if err != nil || n != len(out)+1 {
			return nil, fmt.Errorf("params: bad placeholder %q", s[i:i+eq])
		}
		i += eq + 3
		switch {
		case strings.HasPrefix(s[i:], "NULL"):
			out = append(out, nil)
			i += 4
		case s[i] == '\'':
			var b strings.Builder
			i++
			for {
				if i >= len(s) {
					return nil, errors.New("params: unterminated quote")
				}
				if s[i] == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						b.WriteByte('\'')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(s[i])
				i++
			}
			v := b.String()
			out = append(out, &v)
		default:
			return nil, fmt.Errorf("params: bad value at %d", i)
		}
		if strings.HasPrefix(s[i:], ", ") {
			i += 2
		}
	}
	return out, nil
}

// onePlaceholder is the placeholder number re captures in sql, or 0 when it
// captures none or more than one distinct one.
func onePlaceholder(re *regexp.Regexp, sql string) int {
	n := 0
	for _, m := range re.FindAllStringSubmatch(sql, -1) {
		v, _ := strconv.Atoi(m[1])
		if n != 0 && v != n {
			return 0
		}
		n = v
	}
	return n
}

func isPage(sql string) bool {
	return strings.Contains(sql, "rfv_num") && strings.Contains(sql, "ORDER BY") && !strings.HasPrefix(sql, "SELECT count(*)")
}
func isCount(sql string) bool {
	return strings.Contains(sql, "rfv_num") && strings.HasPrefix(sql, "SELECT count(*)")
}

func capture() error {
	names := strings.Split(*namesF, ",")
	f, err := os.Open(*logF)
	if err != nil {
		return err
	}
	defer f.Close()
	es, err := readLog(f)
	if err != nil {
		return err
	}
	tenant := map[string]string{} // pid -> tenant of its open transaction
	pending := map[string]*Cell{} // pid -> page seen, count not yet
	var cells []Cell
	for i, e := range es {
		if !strings.HasPrefix(e.who, "nava_app@nava") {
			continue
		}
		if m := beginRE.FindStringSubmatch(e.text); m != nil {
			tenant[e.pid] = m[1]
		}
		m := execRE.FindStringSubmatch(e.text)
		if m == nil {
			continue
		}
		sql := strings.TrimSpace(m[1])
		var args []*string
		for _, d := range es[i+1:] {
			if d.pid != e.pid {
				continue
			}
			if p := paramsRE.FindStringSubmatch(d.text); p != nil {
				if args, err = parseParams(p[1]); err != nil {
					return err
				}
			}
			break
		}
		switch {
		case isPage(sql):
			// store.PageStatement binds $1 = tenant and the fetch size last;
			// the BEGIN's tenant, when logged, must agree.
			c := &Cell{Page: Stmt{sql, args}}
			if len(args) > 0 && args[0] != nil && args[len(args)-1] != nil {
				c.Tenant = *args[0]
				c.Limit, _ = strconv.Atoi(*args[len(args)-1])
			}
			if t := tenant[e.pid]; t != "" && t != c.Tenant {
				return fmt.Errorf("capture: pid %s: BEGIN set tenant %s, the page binds %s", e.pid, t, c.Tenant)
			}
			// A branched page repeats Where in every arm, with the same placeholders.
			c.ValueArg, c.FieldArg = onePlaceholder(valueRE, sql), onePlaceholder(fieldRE, sql)
			pending[e.pid] = c
		case isCount(sql):
			c := pending[e.pid]
			if c == nil {
				return fmt.Errorf("capture: a count with no page before it on pid %s", e.pid)
			}
			delete(pending, e.pid)
			c.Count = Stmt{sql, args}
			cells = append(cells, *c)
		}
	}
	if len(cells) != len(names) {
		return fmt.Errorf("capture: %d page+count pairs in the log, want %d (%s)", len(cells), len(names), *namesF)
	}
	for i := range cells {
		c := &cells[i]
		c.Name = names[i]
		if c.Tenant == "" || c.FieldArg == 0 || c.ValueArg == 0 || c.Limit == 0 {
			return fmt.Errorf("capture: cell %s: tenant %q field $%d value $%d limit %d: one filter on one side-table field is expected",
				c.Name, c.Tenant, c.FieldArg, c.ValueArg, c.Limit)
		}
		if len(c.Count.Args) < c.ValueArg || len(c.Page.Args) < c.ValueArg {
			return fmt.Errorf("capture: cell %s: the count binds fewer parameters than the filter's", c.Name)
		}
	}
	b, _ := json.MarshalIndent(cells, "", "  ")
	return os.WriteFile(*outF, append(b, '\n'), 0o600)
}

// ---------------------------------------------------------------- statements

var recordsFrom = regexp.MustCompile(`FROM records r(\s)`)

// driven is RFC-027 P2/P3's driven set, a MATERIALIZED CTE: at most k
// value-index entries of the filter, then each record by primary key (LIMIT 1
// keeps the LATERAL from being flattened into a join the planner could
// reorder). Every "FROM records r" of the statement reads it instead, so the
// term's own WHERE, the ACL predicate included, still applies to r on top.
// MATERIALIZED, as C3's acl_m (ADR-010-A2 A2-5): computed once. The smoke run
// showed a plain derived table rescanned once per outer row (3,955 x 3,955).
func driven(c Cell, k int) string {
	return fmt.Sprintf(`s1294_drv AS MATERIALIZED (SELECT rr.* FROM (SELECT v0.record_id FROM rfv_num v0 WHERE v0.tenant_id = $1 AND v0.field_id = $%d::uuid AND v0.value = $%d::double precision LIMIT %d) d0 CROSS JOIN LATERAL (SELECT * FROM records r1 WHERE r1.tenant_id = $1 AND r1.id = d0.record_id LIMIT 1) rr)`,
		c.FieldArg, c.ValueArg, k)
}

func toDriven(c Cell, s Stmt, k int) Stmt {
	body := recordsFrom.ReplaceAllString(s.SQL, "FROM s1294_drv r$1")
	cte := driven(c, k)
	if rest, ok := strings.CutPrefix(body, "WITH "); ok {
		return Stmt{"WITH " + cte + ", " + rest, s.Args}
	}
	return Stmt{"WITH " + cte + "\n" + body, s.Args}
}

// probe is RFC-027 P1.
func probe(c Cell, k int) Stmt {
	return Stmt{
		fmt.Sprintf(`SELECT count(*) FROM (SELECT 1 FROM rfv_num WHERE tenant_id = $1 AND field_id = $2::uuid AND value = $3::double precision LIMIT %d) p`, k),
		[]*string{&c.Tenant, c.Page.Args[c.FieldArg-1], c.Page.Args[c.ValueArg-1]},
	}
}

func estimate(c Cell) Stmt {
	return Stmt{`SELECT 1 FROM rfv_num v WHERE v.tenant_id = $1 AND v.field_id = $2::uuid AND v.value = $3::double precision`,
		[]*string{&c.Tenant, c.Page.Args[c.FieldArg-1], c.Page.Args[c.ValueArg-1]}}
}

func (s Stmt) args() []any {
	a := make([]any, len(s.Args))
	for i, v := range s.Args {
		if v != nil {
			a[i] = *v
		}
	}
	return a
}

func withValue(c Cell, v string) Cell {
	if v == "" {
		return c
	}
	cp := func(s Stmt) Stmt {
		a := slices.Clone(s.Args)
		a[c.ValueArg-1] = &v
		return Stmt{s.SQL, a}
	}
	c.Page, c.Count = cp(c.Page), cp(c.Count)
	return c
}

// ---------------------------------------------------------------- explain

type planNode struct {
	NodeType     string     `json:"Node Type"`
	Relation     string     `json:"Relation Name"`
	Index        string     `json:"Index Name"`
	Parent       string     `json:"Parent Relationship"`
	PlanRows     float64    `json:"Plan Rows"`
	ActualRows   float64    `json:"Actual Rows"`
	ActualLoops  float64    `json:"Actual Loops"`
	SharedHit    float64    `json:"Shared Hit Blocks"`
	SharedRead   float64    `json:"Shared Read Blocks"`
	Plans        []planNode `json:"Plans"`
	CTEName      string     `json:"CTE Name"`
	SubplanName  string     `json:"Subplan Name"`
	ActualTotalT float64    `json:"Actual Total Time"`
}

// shape names a plan by the relation its outermost join is driven from:
// driven (rfv_num first), walked (records first, probing rfv_num per row),
// hash (a hash join of the two), or other.
func shape(n planNode) (string, string) {
	var walk func(n planNode, top string) (string, string)
	walk = func(n planNode, top string) (string, string) {
		if top == "" && strings.Contains(n.NodeType, "Join") || top == "" && n.NodeType == "Nested Loop" {
			top = n.NodeType
		}
		if n.Relation != "" {
			return n.Relation + "/" + n.Index, top
		}
		kids := []planNode{}
		for _, k := range n.Plans {
			if k.Parent == "InitPlan" || k.Parent == "SubPlan" {
				continue
			}
			kids = append(kids, k)
		}
		for _, k := range kids {
			if k.Parent == "Outer" {
				return walk(k, top)
			}
		}
		if len(kids) > 0 {
			return walk(kids[0], top)
		}
		return "", top
	}
	first, top := walk(n, "")
	switch {
	case strings.HasPrefix(top, "Hash"):
		return "hash", first
	case strings.HasPrefix(first, "rfv_num"):
		return "driven", first
	case strings.HasPrefix(first, "records"):
		return "walked", first
	}
	return "other", first
}

// rfvProbe is the rfv_num node of a plan: its estimate per loop, actual rows
// per loop and loops.
func rfvProbe(n planNode) (est, rows, loops float64, ok bool) {
	if strings.HasPrefix(n.Relation, "rfv_num") || strings.HasPrefix(n.Index, "rfv_num") {
		return n.PlanRows, n.ActualRows, n.ActualLoops, true
	}
	for _, k := range n.Plans {
		if e, r, l, ok := rfvProbe(k); ok {
			return e, r, l, true
		}
	}
	return 0, 0, 0, false
}

func begin(ctx context.Context, conn *pgxpool.Conn, tenant string) (pgx.Tx, error) {
	return conn.BeginTx(ctx, pgx.TxOptions{BeginQuery: "BEGIN; SELECT set_config('app.tenant_id', '" + tenant + "', true)"})
}

func openBudget(budget time.Duration) string {
	return "SAVEPOINT list_count; SET LOCAL statement_timeout = '" + strconv.FormatInt(budget.Milliseconds(), 10) +
		"'; SET LOCAL max_parallel_workers_per_gather = 0"
}

func is57014(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "57014"
}

func explainOne(ctx context.Context, conn *pgxpool.Conn, c Cell, name string, s Stmt, budgeted bool) (string, error) {
	tx, err := begin(ctx, conn, c.Tenant)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var b strings.Builder
	timedOut := false
	runJSON := func() ([]byte, error) {
		var raw []byte
		err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON) "+s.SQL, s.args()...).Scan(&raw)
		return raw, err
	}
	if budgeted {
		if _, err := tx.Exec(ctx, openBudget(*budgetF)); err != nil {
			return "", err
		}
	}
	raw, err := runJSON()
	if budgeted && is57014(err) {
		// The plan that ran out of budget: again, same settings, no timeout.
		timedOut = true
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT list_count; SET LOCAL statement_timeout = 0; SET LOCAL max_parallel_workers_per_gather = 0"); err != nil {
			return "", err
		}
		raw, err = runJSON()
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	var doc []struct {
		Plan          planNode `json:"Plan"`
		ExecutionTime float64  `json:"Execution Time"`
		PlanningTime  float64  `json:"Planning Time"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc) != 1 {
		return "", fmt.Errorf("%s: plan json (%d plans): %w", name, len(doc), err)
	}
	sh, first := shape(doc[0].Plan)
	est, rows, loops, _ := rfvProbe(doc[0].Plan)
	// The text form, for the record (a second, warm execution).
	if budgeted {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT list_count; SET LOCAL statement_timeout = 0; SET LOCAL max_parallel_workers_per_gather = 0")
	}
	rs, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, SETTINGS) "+s.SQL, s.args()...)
	if err != nil {
		return "", fmt.Errorf("%s text: %w", name, err)
	}
	var lines []string
	for rs.Next() {
		var l string
		if err := rs.Scan(&l); err != nil {
			return "", err
		}
		lines = append(lines, l)
	}
	rs.Close()
	to := ""
	if timedOut {
		to = fmt.Sprintf(" **57014 at %d ms; plan below from a rerun without the timeout**", budgetF.Milliseconds())
	}
	fmt.Fprintf(&b, "#### %s: %s, %.1f ms (planning %.2f ms)%s\n\n", name, sh, doc[0].ExecutionTime, doc[0].PlanningTime, to)
	fmt.Fprintf(&b, "outer relation `%s`; rfv_num node: estimate %.0f rows/loop, actual %.2f rows/loop x %.0f loops\n\n```\n%s\n```\n\n",
		first, est, rows, loops, strings.Join(lines, "\n"))
	summary(name, "explain", map[string]string{
		"shape": sh, "outer": first, "ms": fmt.Sprintf("%.1f", doc[0].ExecutionTime),
		"timed_out": strconv.FormatBool(timedOut), "rfv_est": fmt.Sprintf("%.0f", est),
		"rfv_rows": fmt.Sprintf("%.2f", rows), "rfv_loops": fmt.Sprintf("%.0f", loops),
	})
	return b.String(), nil
}

func estimateLine(ctx context.Context, conn *pgxpool.Conn, c Cell, name string) (string, error) {
	tx, err := begin(ctx, conn, c.Tenant)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	s := estimate(c)
	var raw []byte
	if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+s.SQL, s.args()...).Scan(&raw); err != nil {
		return "", err
	}
	var doc []struct {
		Plan planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc) != 1 {
		return "", fmt.Errorf("estimate json (%d plans): %w", len(doc), err)
	}
	p := doc[0].Plan
	summary(name, "estimate", map[string]string{"est": fmt.Sprintf("%.0f", p.PlanRows), "actual": fmt.Sprintf("%.0f", p.ActualRows*p.ActualLoops)})
	return fmt.Sprintf("value estimate (field $%d, value %s): planner %.0f rows, actual %.0f\n\n", c.FieldArg, *c.Page.Args[c.ValueArg-1], p.PlanRows, p.ActualRows*p.ActualLoops), nil
}

func probeCount(ctx context.Context, conn *pgxpool.Conn, c Cell, k int) (int, error) {
	tx, err := begin(ctx, conn, c.Tenant)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	p := probe(c, k)
	var n int
	err = tx.QueryRow(ctx, p.SQL, p.args()...).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------- loop

type sample struct {
	probe, page, count, total time.Duration
	counted, unknown, drove   bool
	err                       error
}

// request is one list request at statement level, as store.List runs it.
func request(ctx context.Context, conn *pgxpool.Conn, c Cell, proto bool, k int) sample {
	var s sample
	t0 := time.Now()
	tx, err := begin(ctx, conn, c.Tenant)
	if err != nil {
		return sample{err: err}
	}
	defer func() { _ = tx.Rollback(ctx) }()
	page, count := c.Page, c.Count
	if proto {
		p := probe(c, k)
		tp := time.Now()
		var n int
		if err := tx.QueryRow(ctx, p.SQL, p.args()...).Scan(&n); err != nil {
			return sample{err: fmt.Errorf("probe: %w", err)}
		}
		s.probe = time.Since(tp)
		if n < k {
			s.drove = true
			page, count = toDriven(c, page, k), toDriven(c, count, k)
		}
	}
	tp := time.Now()
	rows, err := tx.Query(ctx, page.SQL, page.args()...)
	if err != nil {
		return sample{err: fmt.Errorf("page: %w", err)}
	}
	got := 0
	for rows.Next() {
		got++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return sample{err: fmt.Errorf("page: %w", err)}
	}
	s.page = time.Since(tp)
	if got >= c.Limit {
		s.counted = true
		if _, err := tx.Exec(ctx, openBudget(*budgetF)); err != nil {
			return sample{err: err}
		}
		tc := time.Now()
		var n int64
		cerr := tx.QueryRow(ctx, count.SQL, count.args()...).Scan(&n)
		s.count = time.Since(tc)
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT list_count"); err != nil {
			return sample{err: err}
		}
		if cerr != nil {
			if !is57014(cerr) {
				return sample{err: fmt.Errorf("count: %w", cerr)}
			}
			s.unknown = true
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return sample{err: err}
	}
	s.total = time.Since(t0)
	return s
}

func pct(d []time.Duration, p float64) float64 {
	if len(d) == 0 {
		return 0
	}
	slices.Sort(d)
	i := int(float64(len(d))*p+0.999999) - 1
	i = max(0, min(i, len(d)-1))
	return float64(d[i].Microseconds()) / 1000
}

func loopCell(ctx context.Context, pool *pgxpool.Pool, c Cell, name string, proto bool, k int) (string, error) {
	var mu sync.Mutex
	var all []sample
	var firstErr error
	run := func(d time.Duration, keep bool) {
		end := time.Now().Add(d)
		var wg sync.WaitGroup
		for range *clients {
			wg.Add(1)
			go func() {
				defer wg.Done()
				conn, err := pool.Acquire(ctx)
				if err != nil {
					mu.Lock()
					firstErr = cmpErr(firstErr, err)
					mu.Unlock()
					return
				}
				defer conn.Release()
				for time.Now().Before(end) {
					s := request(ctx, conn, c, proto, k)
					mu.Lock()
					if s.err != nil {
						firstErr = cmpErr(firstErr, s.err)
					} else if keep {
						all = append(all, s)
					}
					mu.Unlock()
					if s.err != nil {
						return
					}
				}
			}()
		}
		wg.Wait()
	}
	run(time.Duration(*warmF)*time.Second, false)
	run(time.Duration(*seconds)*time.Second, true)
	if firstErr != nil {
		return "", fmt.Errorf("%s: %w", name, firstErr)
	}
	var probeD, pageD, countD, totalD []time.Duration
	unknown, counted, drove := 0, 0, 0
	for _, s := range all {
		pageD, totalD = append(pageD, s.page), append(totalD, s.total)
		if proto {
			probeD = append(probeD, s.probe)
		}
		if s.counted {
			counted++
			countD = append(countD, s.count)
		}
		if s.unknown {
			unknown++
		}
		if s.drove {
			drove++
		}
	}
	share := 0.0
	if counted > 0 {
		share = 100 * float64(unknown) / float64(counted)
	}
	m := map[string]string{
		"n": strconv.Itoa(len(all)), "counted": strconv.Itoa(counted), "unknown": strconv.Itoa(unknown),
		"unknown_pct": fmt.Sprintf("%.1f", share),
		"page_p50":    fmt.Sprintf("%.1f", pct(pageD, .5)), "page_p95": fmt.Sprintf("%.1f", pct(pageD, .95)),
		"count_p50": fmt.Sprintf("%.1f", pct(countD, .5)), "count_p95": fmt.Sprintf("%.1f", pct(countD, .95)),
		"req_p50": fmt.Sprintf("%.1f", pct(totalD, .5)), "req_p95": fmt.Sprintf("%.1f", pct(totalD, .95)),
	}
	line := fmt.Sprintf("| %s | %s | %d | %s / %s | %s / %s | %s / %s | %d (%.1f%%) |",
		name, map[bool]string{true: "P1-P3", false: "today"}[proto], len(all),
		m["page_p50"], m["page_p95"], m["count_p50"], m["count_p95"], m["req_p50"], m["req_p95"], unknown, share)
	if proto {
		m["probe_p50"], m["probe_p95"] = fmt.Sprintf("%.1f", pct(probeD, .5)), fmt.Sprintf("%.1f", pct(probeD, .95))
		m["drove"] = strconv.Itoa(drove)
		line += fmt.Sprintf(" probe %s / %s, driven %d of %d |", m["probe_p50"], m["probe_p95"], drove, len(all))
	} else {
		line += " |"
	}
	summary(name, map[bool]string{true: "loop-proto", false: "loop"}[proto], m)
	return line + "\n", nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// ---------------------------------------------------------------- driver

func withCells(mode string) error {
	b, err := os.ReadFile(*cellsF)
	if err != nil {
		return err
	}
	var cells []Cell
	if err := json.Unmarshal(b, &cells); err != nil {
		return err
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(*dsn)
	if err != nil {
		return err
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.MaxConns = int32(min(max(*clients, 1), 64)) // #nosec G115 -- clamped to 64
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if mode == "loop" {
		fmt.Println("| cell | shape | n | page p50 / p95 ms | count p50 / p95 ms | request p50 / p95 ms | 57014 (share of counts) | |")
		fmt.Println("|---|---|---|---|---|---|---|---|")
	}
	for _, name := range strings.Split(*runF, ",") {
		i := slices.IndexFunc(cells, func(c Cell) bool { return c.Name == name })
		if i < 0 {
			return fmt.Errorf("no cell %q in %s", name, *cellsF)
		}
		c := withValue(cells[i], *valueF)
		label := name + *suffixF
		switch mode {
		case "explain":
			conn, err := pool.Acquire(ctx)
			if err != nil {
				return err
			}
			out := "### " + label + map[bool]string{true: " (P1-P3)", false: ""}[*protoF] + "\n\n"
			l, err := estimateLine(ctx, conn, c, label)
			if err != nil {
				conn.Release()
				return err
			}
			out += l
			page, count := c.Page, c.Count
			if *protoF {
				p, err := explainOne(ctx, conn, c, label+" probe", probe(c, *kF), false)
				if err != nil {
					conn.Release()
					return err
				}
				out += p
				// The statements the probe picks, as request does.
				n, err := probeCount(ctx, conn, c, *kF)
				if err != nil {
					conn.Release()
					return err
				}
				if n < *kF {
					page, count = toDriven(c, page, *kF), toDriven(c, count, *kF)
					out += fmt.Sprintf("probe %d < k = %d: driven page and count (P2, P3)\n\n", n, *kF)
				} else {
					out += fmt.Sprintf("probe %d >= k = %d: today's page and count\n\n", n, *kF)
				}
			}
			pg, err := explainOne(ctx, conn, c, label+" page", page, false)
			if err != nil {
				conn.Release()
				return err
			}
			ct, err := explainOne(ctx, conn, c, label+" count", count, true)
			conn.Release()
			if err != nil {
				return err
			}
			fmt.Print(out + pg + ct)
		case "loop":
			l, err := loopCell(ctx, pool, c, label, *protoF, *kF)
			if err != nil {
				return err
			}
			fmt.Print(l)
		}
	}
	return nil
}

// summary appends one key=value line to -csv.
func summary(name, kind string, m map[string]string) {
	if *csvF == "" {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\t%s\t%s\t%s", time.Now().UTC().Format(time.RFC3339), *labelF, name, kind)
	for _, k := range keys {
		fmt.Fprintf(&b, "\t%s=%s", k, m[k])
	}
	f, err := os.OpenFile(*csvF, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "summary:", err)
		return
	}
	defer f.Close()
	fmt.Fprintln(f, b.String())
}

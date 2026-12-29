package main

// Cases 1, 2, 3 and 5, and the index sizes.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// serialSQL is the list route's own setting (internal/server, listSerialSQL).
const serialSQL = "SET LOCAL max_parallel_workers_per_gather = 0"

// inList runs f as the list route does: nava_app, the tenant's transaction,
// row-level security, serial plans.
func (e *env) inList(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	return tenancy.InTenantTx(ctx, pool, e.tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, serialSQL); err != nil {
			return err
		}
		return f(tx)
	})
}

func (e *env) page(ctx context.Context, pool *pgxpool.Pool, q pipeline.ListQuery) (page *pipeline.ListPage, d time.Duration, err error) {
	q.SkipCount = true
	start := time.Now()
	err = e.inList(ctx, pool, func(tx pgx.Tx) (err error) { page, err = store.List(ctx, tx, q); return err })
	return page, time.Since(start), err
}

func (e *env) count(ctx context.Context, pool *pgxpool.Pool, q pipeline.ListQuery) (page *pipeline.ListPage, d time.Duration, err error) {
	start := time.Now()
	err = e.inList(ctx, pool, func(tx pgx.Tx) (err error) { page, err = store.SpikeCount(ctx, tx, q); return err })
	return page, time.Since(start), err
}

// at is the query of page n of c, or of the last page there is.
func (e *env) at(ctx context.Context, pool *pgxpool.Pool, c listCell, n int) (q pipeline.ListQuery, page int, err error) {
	var after []byte
	for page = 1; ; page++ {
		if q, err = c.query(e.compiled, e.tenant, e.def, after); err != nil || page == n {
			return q, page, err
		}
		got, _, err := e.page(ctx, pool, q)
		if err != nil {
			return q, page, err
		}
		next, err := server.SpikeAfter(e.compiled, c.Filter, c.Sort, pageLimit, got)
		if err != nil || next == nil {
			return q, page, err
		}
		after = next
	}
}

// measured is one timed statement.
type measured struct {
	Cell, What   string
	Time         dist
	Rows         int
	Total        string
	Buffers      int64
	SortInBranch bool
	Indexes      []string
	Estimate     []estimate `json:",omitempty"`
	LimitMS      float64
	BufferLimit  int64
	Judged, Pass bool
	Misses       []string `json:",omitempty"`
}

// estimate is one branch's rows as planned and as they are.
type estimate struct {
	Branch          string
	Planned, Actual float64
}

func (s estimate) off() float64 {
	a, b := max(s.Planned, 1), max(s.Actual, 1)
	return max(a/b, b/a)
}

func (e *env) lists(ctx context.Context, n int) error {
	pool, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer pool.Close()
	probe, err := e.probe(ctx, pool)
	if err != nil {
		return err
	}
	var out []measured
	for _, c := range listCells() {
		if c.Case != n {
			continue
		}
		for _, p := range c.Pages {
			q, got, err := e.at(ctx, pool, c, p)
			if err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
			if got != p && got == 1 {
				continue // page 1 again: the company has one page
			}
			m, err := e.measure(ctx, pool, c, fmt.Sprintf("page %d", got), q)
			if err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, m)
		}
		q, err := c.query(e.compiled, e.tenant, e.def, nil)
		if err != nil {
			return err
		}
		m, err := e.measure(ctx, pool, c, "count", q)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		out = append(out, m)
	}
	r := result{Probe: probe, Cells: out, Notes: []string{"Round trip of `SELECT 1`, p50 / p95: " + probe.String() + " ms."},
		Table: [][]string{{"Cell", "What", "p50 / p95 ms", "Limit", "Rows or total", "Buffers", "Sort in a branch", "Worst estimate", "Indexes", "Result"}}}
	for _, m := range out {
		worst := ""
		for _, s := range m.Estimate {
			worst += fmt.Sprintf("%s %.0f for %.0f; ", s.Branch, s.Planned, s.Actual)
		}
		rows := strconv.Itoa(m.Rows)
		if m.What == "count" {
			rows = m.Total
		}
		res := "recorded"
		if m.Judged {
			res = verdict(m.Pass)
			if !m.Pass {
				res += ": " + strings.Join(m.Misses, ", ")
			}
		}
		r.Table = append(r.Table, []string{m.Cell, m.What, m.Time.String(), fmt.Sprintf("%.0f", m.LimitMS), rows, strconv.FormatInt(m.Buffers, 10),
			strconv.FormatBool(m.SortInBranch), strings.TrimSuffix(worst, "; "), strings.Join(m.Indexes, ", "), res})
	}
	return e.save(fmt.Sprintf("case%d", n), r)
}

func (e *env) measure(ctx context.Context, pool *pgxpool.Pool, c listCell, what string, q pipeline.ListQuery) (measured, error) {
	isCount := what == "count"
	m := measured{Cell: c.Name, What: what, LimitMS: c.LimitMS, Judged: isCount || c.PageJudged}
	var ds []time.Duration
	for i := range e.warm + e.runs {
		one := e.page
		if isCount {
			one = e.count
		}
		page, d, err := one(ctx, pool, q)
		if err != nil {
			return m, err
		}
		if i >= e.warm {
			ds = append(ds, d)
		}
		m.Rows, m.Total = min(len(page.Records), pageLimit), string(page.TotalState)+" "+strconv.FormatInt(page.Total, 10)
	}
	m.Time = distOf(ds)
	fail := func(ok bool, why string) {
		if !ok {
			m.Misses = append(m.Misses, why)
		}
	}
	sql, args := pipeline.CountStatement(q), append(append([]any{q.TenantID, q.DefinitionID}, q.Args...), q.CountArgs...)
	if !isCount {
		var err error
		if sql, args, err = pipeline.PageStatement(q); err != nil {
			return m, err
		}
	}
	plan, err := e.explain(ctx, pool, c.Name+"-"+strings.ReplaceAll(what, " ", ""), sql, args)
	if err != nil {
		return m, err
	}
	m.Buffers, m.SortInBranch, m.Indexes = plan.buffers(), plan.sortInBranch(false), plan.indexes()
	if c.Case == 3 && isCount && !c.PageJudged {
		// The group rule: the count has to stop at the budget, 170 ms. 30 ms is
		// for the cancel, the savepoint and the transaction around it.
		fail(m.Time.P95 <= 200, "count doesn't stop at the budget")
	} else {
		fail(m.Time.P95 <= c.LimitMS, "time")
	}
	if c.Case == 1 {
		m.BufferLimit = 1000
		if isCount {
			m.BufferLimit = 2500
		}
		fail(m.Buffers <= m.BufferLimit, "buffers")
		fail(c.Company != 1 || !m.SortInBranch, "sort in a branch")
		if isCount {
			if m.Estimate, err = e.estimates(ctx, pool, q); err != nil {
				return m, err
			}
			for _, s := range m.Estimate {
				fail(s.off() <= 10, "estimate of "+s.Branch)
			}
		}
	}
	m.Pass = len(m.Misses) == 0
	return m, nil
}

var placeholderRE = regexp.MustCompile(`\$(\d+)`)

// estimates compares each branch's planned rows with its real ones, without a
// LIMIT. A placeholder the branch doesn't use gets a term that folds away,
// because PostgreSQL can't type a parameter that is never named.
func (e *env) estimates(ctx context.Context, pool *pgxpool.Pool, q pipeline.ListQuery) ([]estimate, error) {
	var out []estimate
	for i, b := range q.Branches {
		sql := "SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND " + q.Where + " AND " + b
		used := map[string]bool{}
		for _, m := range placeholderRE.FindAllStringSubmatch(sql, -1) {
			used[m[1]] = true
		}
		args := append([]any{q.TenantID, q.DefinitionID}, q.Args...)
		for n := range args {
			if !used[strconv.Itoa(n+1)] {
				sql += fmt.Sprintf(" AND ($%d::text IS NULL OR true)", n+1)
			}
		}
		p, err := e.explain(ctx, pool, "", sql, args)
		if err != nil {
			return nil, err
		}
		name := "own"
		if i == 1 {
			name = "company"
		}
		out = append(out, estimate{name, p.PlanRows, p.ActualRows * max(p.Loops, 1)})
	}
	return out, nil
}

// planNode is the part of EXPLAIN (FORMAT JSON) the report reads.
type planNode struct {
	Type       string     `json:"Node Type"`
	Index      string     `json:"Index Name"`
	PlanRows   float64    `json:"Plan Rows"`
	ActualRows float64    `json:"Actual Rows"`
	Loops      float64    `json:"Actual Loops"`
	Hit        int64      `json:"Shared Hit Blocks"`
	Read       int64      `json:"Shared Read Blocks"`
	WALBytes   float64    `json:"WAL Bytes"`
	WALFPI     float64    `json:"WAL FPI"`
	Plans      []planNode `json:"Plans"`
}

func (p planNode) buffers() int64 { return p.Hit + p.Read }

func (p planNode) sortInBranch(inside bool) bool {
	if inside && (p.Type == "Sort" || p.Type == "Incremental Sort") {
		return true
	}
	inside = inside || p.Type == "Append" || p.Type == "Merge Append"
	for _, k := range p.Plans {
		if k.sortInBranch(inside) {
			return true
		}
	}
	return false
}

func (p planNode) indexes() []string {
	seen, out := map[string]bool{}, []string{}
	var walk func(planNode)
	walk = func(n planNode) {
		if strings.HasPrefix(n.Index, "records_") && !seen[n.Index] {
			seen[n.Index] = true
			out = append(out, n.Index)
		}
		for _, k := range n.Plans {
			walk(k)
		}
	}
	walk(p)
	return out
}

func (p planNode) maxWAL() float64 {
	w := p.WALBytes
	for _, k := range p.Plans {
		w = max(w, k.maxWAL())
	}
	return w
}

// explain runs sql under EXPLAIN as nava_app in a list's transaction. With a
// name it keeps the readable plan too. Never part of a timed run.
func (e *env) explain(ctx context.Context, pool *pgxpool.Pool, name, sql string, args []any) (planNode, error) {
	var p planNode
	err := e.inList(ctx, pool, func(tx pgx.Tx) (err error) {
		if name != "" {
			var lines []string
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
			if err != nil {
				return err
			}
			if lines, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(e.out, "plans", name+".txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				return err
			}
		}
		p, err = explainJSON(ctx, tx, "ANALYZE, BUFFERS", sql, args)
		return err
	})
	return p, err
}

func explainJSON(ctx context.Context, tx pgx.Tx, options, sql string, args []any) (planNode, error) {
	var raw string
	if err := tx.QueryRow(ctx, "EXPLAIN ("+options+", FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
		return planNode{}, fmt.Errorf("explain: %w", err)
	}
	var plans []struct{ Plan planNode }
	if err := json.Unmarshal([]byte(raw), &plans); err != nil || len(plans) != 1 {
		return planNode{}, fmt.Errorf("explain: %w", err)
	}
	return plans[0].Plan, nil
}

// probe is the machine's own noise: 300 round trips of nothing.
func (e *env) probe(ctx context.Context, pool *pgxpool.Pool) (dist, error) {
	var ds []time.Duration
	for range 300 {
		start := time.Now()
		if _, err := pool.Exec(ctx, "SELECT 1"); err != nil {
			return dist{}, err
		}
		ds = append(ds, time.Since(start))
	}
	return distOf(ds), nil
}

// readers is case 5: case 1's requests from 20 readers at once.
func (e *env) readers(ctx context.Context) error {
	const readers, limit = 20, 150.0
	pool, err := e.pool(ctx, e.platform, readers, nil)
	if err != nil {
		return err
	}
	defer pool.Close()
	r := result{Table: [][]string{{"Cell", "What", "Readers", "Runs", "p50 / p95 ms", "Limit", "Result"}}}
	var cells []any
	for _, c := range listCells() {
		if c.Case != 1 {
			continue
		}
		whats := []string{"page 1", "page 20", "count"}
		for _, what := range whats {
			n := 1
			if what == "page 20" {
				n = 20
			}
			q, got, err := e.at(ctx, pool, c, n)
			if err != nil {
				return err
			}
			if got != n && got == 1 {
				continue
			}
			if got != n {
				what = fmt.Sprintf("page %d", got)
			}
			one := e.page
			if what == "count" {
				one = e.count
			}
			each := max(e.runs/4, 1)
			var (
				mu    sync.Mutex
				ds    []time.Duration
				first error
				wg    sync.WaitGroup
			)
			for range readers {
				wg.Go(func() {
					for i := range each + each/5 {
						_, d, err := one(ctx, pool, q)
						mu.Lock()
						if err != nil && first == nil {
							first = err
						}
						if i >= each/5 {
							ds = append(ds, d)
						}
						mu.Unlock()
						if err != nil {
							return
						}
					}
				})
			}
			wg.Wait()
			if first != nil {
				return first
			}
			d := distOf(ds)
			cells = append(cells, map[string]any{"cell": c.Name, "what": what, "time": d})
			r.Table = append(r.Table, []string{strings.Replace(c.Name, "case1", "case5", 1), what, strconv.Itoa(readers), strconv.Itoa(d.N), d.String(), fmt.Sprintf("%.0f", limit), verdict(d.P95 <= limit)})
		}
	}
	r.Cells = cells
	return e.save("case5", r)
}

// sizes is the ADR's estimate of 95 MB for 500,000 stamped tickets: the two
// indexes as the load left them, and built afresh, as the migration builds them.
func (e *env) sizes(ctx context.Context) error {
	c, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	defer func() { _ = c.Close(ctx) }()
	var stamped, total int64
	if err := c.QueryRow(ctx, "SELECT count(*) FILTER (WHERE shared_customer_id IS NOT NULL), count(*) FROM records").Scan(&stamped, &total); err != nil {
		return err
	}
	r := result{Table: [][]string{{"Object", "MB after the load", "MB built afresh"}}}
	var sumLoad, sumFresh float64
	for _, ix := range []string{"records_list_shared_customer", "records_list_shared_customer_state"} {
		var def string
		var load, fresh float64
		if err := c.QueryRow(ctx, "SELECT pg_get_indexdef($1::text::regclass), pg_relation_size($1::text::regclass) / 1048576.0", ix).Scan(&def, &load); err != nil {
			return err
		}
		if _, err := c.Exec(ctx, strings.Replace(def, "INDEX "+ix+" ", "INDEX spike_fresh ", 1)); err != nil {
			return err
		}
		if err := c.QueryRow(ctx, "SELECT pg_relation_size('spike_fresh') / 1048576.0").Scan(&fresh); err != nil {
			return err
		}
		if _, err := c.Exec(ctx, "DROP INDEX spike_fresh"); err != nil {
			return err
		}
		sumLoad, sumFresh = sumLoad+load, sumFresh+fresh
		r.Table = append(r.Table, []string{ix, fmt.Sprintf("%.1f", load), fmt.Sprintf("%.1f", fresh)})
	}
	r.Table = append(r.Table, []string{"both", fmt.Sprintf("%.1f", sumLoad), fmt.Sprintf("%.1f", sumFresh)})
	for _, q := range []struct{ name, sql string }{
		{"records, heap", "SELECT pg_relation_size('records') / 1048576.0"}, {"records, all indexes", "SELECT pg_indexes_size('records') / 1048576.0"},
		{"database", "SELECT pg_database_size(current_database()) / 1048576.0"}} {
		var mb float64
		if err := c.QueryRow(ctx, q.sql).Scan(&mb); err != nil {
			return err
		}
		r.Table = append(r.Table, []string{q.name, fmt.Sprintf("%.1f", mb), ""})
	}
	var version, settings string
	if err := c.QueryRow(ctx, "SELECT version()").Scan(&version); err != nil {
		return err
	}
	// As nava_app has them: c sets synchronous_commit for its own session.
	pool, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.QueryRow(ctx, `SELECT string_agg(name || '=' || current_setting(name), ', ' ORDER BY name) FROM pg_settings
		WHERE name IN ('shared_buffers','work_mem','effective_cache_size','random_page_cost','max_connections','fsync','synchronous_commit','full_page_writes','jit','default_statistics_target')`).Scan(&settings); err != nil {
		return err
	}
	r.Notes = []string{fmt.Sprintf("%d stamped tickets of %d in the table.", stamped, total), version + ". " + settings + "."}
	return e.save("sizes", r)
}

// statistics is a candidate, not part of RFC-059 section 6: case 1's counts
// with a target of 200 for the MCV statistic, and with the default. At the
// default of 100, each tenant's unstamped tickets of a type take one of its 100
// places. It puts the schema back to section 6 at the end.
func (e *env) statistics(ctx context.Context) (err error) {
	c, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	defer func() { _ = c.Close(ctx) }()
	pool, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer pool.Close()
	set := func(target int) (time.Duration, error) {
		if _, err := c.Exec(ctx, fmt.Sprintf("ALTER STATISTICS records_shared_customer_mcv SET STATISTICS %d", target)); err != nil {
			return 0, err
		}
		start := time.Now()
		_, err := c.Exec(ctx, "ANALYZE records")
		return time.Since(start), err
	}
	defer func() {
		if _, rerr := set(-1); err == nil {
			err = rerr
		}
	}()
	r := result{Table: [][]string{{"Statistics target", "Company with", "Count, p50 / p95 ms", "Buffers", "Company arm, rows planned", "Real rows", "Off by", "ANALYZE records, s", "Limits of case 1"}},
		Notes: []string{"The target of 100 is section 6 as written, the default. 200 is the candidate."}}
	var cells []measured
	for _, target := range []int{-1, 200} {
		took, err := set(target)
		if err != nil {
			return err
		}
		for _, cell := range listCells() {
			if cell.Case != 1 {
				continue
			}
			q, err := cell.query(e.compiled, e.tenant, e.def, nil)
			if err != nil {
				return err
			}
			shown := target
			if target == -1 {
				shown = 100
			}
			cell.Name += fmt.Sprintf("-target%d", shown)
			m, err := e.measure(ctx, pool, cell, "count", q)
			if err != nil {
				return err
			}
			cells = append(cells, m)
			s, res := m.Estimate[1], verdict(m.Pass)
			if !m.Pass {
				res += ": " + strings.Join(m.Misses, ", ")
			}
			r.Table = append(r.Table, []string{strconv.Itoa(shown), cell.Size, m.Time.String(), strconv.FormatInt(m.Buffers, 10), fmt.Sprintf("%.0f", s.Planned), fmt.Sprintf("%.0f", s.Actual),
				fmt.Sprintf("%.1f", s.off()), fmt.Sprintf("%.1f", took.Seconds()), res})
		}
	}
	r.Cells = cells
	return e.save("statistics", r)
}

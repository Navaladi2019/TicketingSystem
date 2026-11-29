//go:build integration && perf

// ADR-006-E3 E3-2 (TICK-1213): the diagnostic window for SP-4's delete tail,
// run as phase sp4 with NAVA_PERF_SP4_DIAG=1. It records what the SP-4 (d)
// cells could not: every op's start and duration, each cell's real length,
// per-second client latency, every delete over 40 ms with the wait events of
// nava_app backends sampled at that moment, and a 250 ms server sampler
// (checkpointer and bgwriter counters, vacuum progress on any table, the
// checkpointer's own wait event, n_dead_tup of records and audit_log).
// run.sh samples docker stats per second when NAVA_PERF_CONTENTION_SECONDS=0
// and saves the server log (log_checkpoints, log_autovacuum_min_duration = 0,
// log_lock_waits, set here) beside the report. Recorded, never scored.

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// sp4Op is one timed op.
type sp4Op struct {
	at time.Time
	d  time.Duration
}

// sp4OpLog collects ops from concurrent clients; a nil log records nothing.
type sp4OpLog struct {
	mu  sync.Mutex
	ops []sp4Op
}

func (l *sp4OpLog) add(at time.Time, d time.Duration) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.ops = append(l.ops, sp4Op{at, d})
	l.mu.Unlock()
}

// sp4Sample is one server sampler reading.
type sp4Sample struct {
	at                       time.Time
	ckptTimed, ckptReq       int64
	bufCkpt, bufClean, bufBk int64
	vacuum                   string // relation:phase of every running vacuum
	ckptWait                 string // the checkpointer's wait event, if any
	waits                    string // wait events of active nava_app backends, with counts
	waiting                  int    // active nava_app backends in a wait event
	deadRec, deadAudit       int64
}

// sp4DiagCell is one diagnostic cell and its ops.
type sp4DiagCell struct {
	arm, op    string
	rep        int
	w          slWrite
	ops        []sp4Op
	start, end time.Time // first op start, last op end
}

type sp4Diag struct {
	mu      sync.Mutex
	samples []sp4Sample
	cells   []*sp4DiagCell
	stop    chan struct{}
	done    chan struct{}
}

// sp4DiagStart turns on server logging for the window and starts the sampler.
func (e *fiEnv) sp4DiagStart(t *testing.T) *sp4Diag {
	t.Helper()
	for _, s := range []string{"log_checkpoints = on", "log_autovacuum_min_duration = 0", "log_lock_waits = on"} {
		e.exec(t, "ALTER SYSTEM SET "+s)
	}
	e.exec(t, "SELECT pg_reload_conf()")
	e.w("- E3-2 server logging: %s", e.scalar(t, `SELECT string_agg(name || '=' || setting, ', ' ORDER BY name) FROM pg_settings WHERE name IN ('log_checkpoints', 'log_autovacuum_min_duration', 'log_lock_waits', 'deadlock_timeout')`))
	conn := e.superConn(t)
	dg := &sp4Diag{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(dg.done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-dg.stop:
				return
			case <-tick.C:
			}
			var s sp4Sample
			if err := conn.QueryRow(t.Context(), `SELECT clock_timestamp(), b.checkpoints_timed, b.checkpoints_req, b.buffers_checkpoint, b.buffers_clean, b.buffers_backend,
					coalesce((SELECT string_agg(p.relid::regclass::text || ':' || p.phase, ',') FROM pg_stat_progress_vacuum p), ''),
					coalesce((SELECT string_agg(coalesce(a.wait_event_type || ':' || a.wait_event, 'cpu'), ',') FROM pg_stat_activity a WHERE a.backend_type = 'checkpointer'), ''),
					coalesce((SELECT string_agg(x.w || '=' || x.n, ',' ORDER BY x.n DESC) FROM (SELECT a.wait_event_type || ':' || a.wait_event AS w, count(*) AS n FROM pg_stat_activity a
						WHERE a.usename = 'nava_app' AND a.state = 'active' AND a.wait_event IS NOT NULL GROUP BY 1) x), ''),
					(SELECT count(*) FROM pg_stat_activity a WHERE a.usename = 'nava_app' AND a.state = 'active' AND a.wait_event IS NOT NULL)::int,
					(SELECT n_dead_tup FROM pg_stat_user_tables WHERE relid = 'records'::regclass),
					coalesce((SELECT sum(n_dead_tup) FROM pg_stat_user_tables WHERE relname LIKE 'audit\_log%'), 0)::bigint
				FROM pg_stat_bgwriter b`).Scan(&s.at, &s.ckptTimed, &s.ckptReq, &s.bufCkpt, &s.bufClean, &s.bufBk, &s.vacuum, &s.ckptWait, &s.waits, &s.waiting, &s.deadRec, &s.deadAudit); err != nil {
				return
			}
			dg.mu.Lock()
			dg.samples = append(dg.samples, s)
			dg.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		select {
		case <-dg.stop:
		default:
			close(dg.stop)
		}
		<-dg.done
	})
	return dg
}

// cell runs one diagnostic cell through slMeasure and keeps its ops.
func (dg *sp4Diag) cell(t *testing.T, e *fiEnv, arm string, rep int, op string, d time.Duration, fn func(log *sp4OpLog) ([]time.Duration, int64, int)) {
	t.Helper()
	log := &sp4OpLog{}
	w := e.slMeasure(t, fmt.Sprintf("%s (rep %d)", arm, rep), op, d, func() ([]time.Duration, int64, int) { return fn(log) })
	c := &sp4DiagCell{arm: arm, op: op, rep: rep, w: w, ops: log.ops}
	sort.Slice(c.ops, func(i, j int) bool { return c.ops[i].at.Before(c.ops[j].at) })
	if len(c.ops) > 0 {
		c.start = c.ops[0].at
		for _, o := range c.ops {
			if end := o.at.Add(o.d); end.After(c.end) {
				c.end = end
			}
		}
	}
	dg.cells = append(dg.cells, c)
	e.w("%s | real length %s", w.row(), c.end.Sub(c.start).Round(10*time.Millisecond))
}

// window returns the samples taken in [from, to].
func (dg *sp4Diag) window(from, to time.Time) []sp4Sample {
	dg.mu.Lock()
	defer dg.mu.Unlock()
	var out []sp4Sample
	for _, s := range dg.samples {
		if !s.at.Before(from) && !s.at.After(to) {
			out = append(out, s)
		}
	}
	return out
}

// at is the sample nearest to t.
func (dg *sp4Diag) at(t time.Time) (sp4Sample, bool) {
	dg.mu.Lock()
	defer dg.mu.Unlock()
	best, ok := sp4Sample{}, false
	for _, s := range dg.samples {
		if !ok || absDur(s.at.Sub(t)) < absDur(best.at.Sub(t)) {
			best, ok = s, true
		}
	}
	return best, ok
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// sp4Server summarises the samples of one window: checkpoints started,
// checkpoint and backend buffer writes, vacuums seen, the most nava_app
// backends waiting at once and the wait events seen.
func sp4Server(ss []sp4Sample) string {
	if len(ss) < 2 {
		return "-"
	}
	a, b := ss[0], ss[len(ss)-1]
	vac := map[string]bool{}
	waits := map[string]bool{}
	maxWait := 0
	ckptBusy := 0
	for _, s := range ss {
		for _, v := range strings.Split(s.vacuum, ",") {
			if v != "" {
				vac[v] = true
			}
		}
		for _, w := range strings.Split(s.waits, ",") {
			if w != "" {
				waits[strings.SplitN(w, "=", 2)[0]] = true
			}
		}
		maxWait = max(maxWait, s.waiting)
		if s.ckptWait != "" && !strings.Contains(s.ckptWait, "CheckpointerMain") {
			ckptBusy++
		}
	}
	keys := func(m map[string]bool) string {
		var k []string
		for x := range m {
			k = append(k, x)
		}
		sort.Strings(k)
		if len(k) == 0 {
			return "none"
		}
		return strings.Join(k, " ")
	}
	return fmt.Sprintf("ckpt +%d timed +%d req, buf ckpt +%d clean +%d backend +%d, ckptr busy %d/%d samples, vacuum: %s, max waiting %d, waits: %s",
		b.ckptTimed-a.ckptTimed, b.ckptReq-a.ckptReq, b.bufCkpt-a.bufCkpt, b.bufClean-a.bufClean, b.bufBk-a.bufBk, ckptBusy, len(ss), keys(vac), maxWait, keys(waits))
}

func (dg *sp4Diag) report(t *testing.T, e *fiEnv, arms []string, reps int) {
	t.Helper()
	close(dg.stop)
	<-dg.done
	e.w("")
	e.w("### E3-2 diagnostic: per-cell summary (recorded, not scored)")
	e.w("")
	e.w("Line references: 3 is delete p95 <= 1.15 x D7's mean; 2a is the promoted-field update. A cell is **high** when its p95 is above 1.15 x D7's mean for that op in this window.")
	e.w("")
	for _, op := range []string{"delete", "update promoted field (score)"} {
		var d7 []float64
		for _, c := range dg.cells {
			if c.op == op && c.arm == "D7" {
				d7 = append(d7, c.w.p95)
			}
		}
		var d7m float64
		for _, v := range d7 {
			d7m += v
		}
		d7m /= float64(max(len(d7), 1))
		e.w("#### %s (D7 mean p95 %.1f ms; high above %.1f ms)", op, d7m, 1.15*d7m)
		e.w("")
		e.w("| Arm | rep | n | real length | p50 ms | p95 ms | max ms | ops > 40 ms | WAL B/op | FPI/op | high | server during the cell |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
		high := map[string]int{}
		cells := map[string]int{}
		var p95s = map[string][]float64{}
		var wal = map[string][]float64{}
		for _, c := range dg.cells {
			if c.op != op {
				continue
			}
			slow := 0
			mx := time.Duration(0)
			for _, o := range c.ops {
				if o.d > 40*time.Millisecond {
					slow++
				}
				mx = max(mx, o.d)
			}
			h := c.w.p95 > 1.15*d7m
			cells[c.arm]++
			if h {
				high[c.arm]++
			}
			p95s[c.arm] = append(p95s[c.arm], c.w.p95)
			wal[c.arm] = append(wal[c.arm], c.w.walPerOp)
			hs := "-"
			if h {
				hs = "**high**"
			}
			e.w("| %s | %d | %d | %s | %.1f | %.1f | %.1f | %d | %.0f | %.2f | %s | %s |", c.arm, c.rep, c.w.n, c.end.Sub(c.start).Round(10*time.Millisecond), c.w.p50, c.w.p95, fiMS(mx), slow, c.w.walPerOp, c.w.fpiPerOp, hs, sp4Server(dg.window(c.start, c.end)))
		}
		e.w("")
		e.w("| Arm | cells | high cells | mean p95 ms | ratio to D7 | median p95 ms | mean WAL B/op |\n| --- | --- | --- | --- | --- | --- | --- |")
		for _, a := range arms {
			ps := slices.Clone(p95s[a])
			slices.Sort(ps)
			var m, wm float64
			for _, v := range ps {
				m += v
			}
			for _, v := range wal[a] {
				wm += v
			}
			m /= float64(max(len(ps), 1))
			wm /= float64(max(len(wal[a]), 1))
			med := 0.0
			if len(ps) > 0 {
				med = ps[len(ps)/2]
			}
			e.w("| %s | %d | %d | %.1f | %.3f | %.1f | %.0f |", a, cells[a], high[a], m, m/d7m, med, wm)
		}
		e.w("")
	}

	// Per-second client latency for every cell, with the server beside it.
	e.w("### E3-2 diagnostic: per-second client latency (wall clock UTC; second = op start)")
	e.w("")
	for _, c := range dg.cells {
		if len(c.ops) == 0 {
			continue
		}
		e.w("#### %s, %s, rep %d (%s to %s)", c.arm, c.op, c.rep, c.start.UTC().Format("15:04:05.000"), c.end.UTC().Format("15:04:05.000"))
		e.w("")
		e.w("| second | ops | p50 ms | p95 ms | max ms | server in that second |\n| --- | --- | --- | --- | --- | --- |")
		bySec := map[int64][]time.Duration{}
		var secs []int64
		for _, o := range c.ops {
			s := o.at.Unix()
			if _, ok := bySec[s]; !ok {
				secs = append(secs, s)
			}
			bySec[s] = append(bySec[s], o.d)
		}
		slices.Sort(secs)
		for _, s := range secs {
			ds := bySec[s]
			from := time.Unix(s, 0)
			e.w("| %s | %d | %.1f | %.1f | %.1f | %s |", from.UTC().Format("15:04:05"), len(ds), pct(ds, .5), pct(ds, .95), fiMS(slices.Max(ds)), sp4Server(dg.window(from, from.Add(time.Second))))
		}
		e.w("")
	}

	// Every delete over 40 ms, with the sample nearest its midpoint.
	e.w("### E3-2 diagnostic: every delete over 40 ms (wait events of active nava_app backends in the sample nearest the op's midpoint)")
	e.w("")
	e.w("| Arm | rep | start (UTC) | ms | sample at | nava_app waiting | waits | checkpointer | vacuum |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	n := 0
	for _, c := range dg.cells {
		if c.op != "delete" {
			continue
		}
		for _, o := range c.ops {
			if o.d <= 40*time.Millisecond {
				continue
			}
			n++
			s, ok := dg.at(o.at.Add(o.d / 2))
			if !ok {
				continue
			}
			e.w("| %s | %d | %s | %.1f | %s | %d | %s | %s | %s |", c.arm, c.rep, o.at.UTC().Format("15:04:05.000"), fiMS(o.d), s.at.UTC().Format("15:04:05.000"), s.waiting, orDash(s.waits), orDash(s.ckptWait), orDash(s.vacuum))
		}
	}
	e.w("")
	e.w("- deletes over 40 ms: %d; server samples: %d (250 ms apart)", n, len(dg.samples))
	_ = reps
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// sp4PatchRunLog is slots' patchRun with every op recorded in log.
func (e *fiEnv) sp4PatchRunLog(t *testing.T, d time.Duration, ids [][]uuid.UUID, ver *slVer, body func(visit int) string, log *sp4OpLog) ([]time.Duration, int64) {
	t.Helper()
	var (
		mu   sync.Mutex
		lat  []time.Duration
		errs atomic.Int64
		wg   sync.WaitGroup
	)
	deadline := time.Now().Add(d)
	for c := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []time.Duration
			for i := 0; time.Now().Before(deadline); i++ {
				id := ids[c][i%len(ids[c])]
				visit := i / len(ids[c])
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/records/ticket/"+id.String(), strings.NewReader(body(visit+c)))
				req.Header.Set("Authorization", "Bearer admin-large")
				req.Header.Set("Content-Type", "application/merge-patch+json")
				req.Header.Set("Idempotency-Key", uuid.NewString())
				req.Header.Set("If-Match", `W/"`+strconv.FormatInt(ver.get(id), 10)+`"`)
				rec := httptest.NewRecorder()
				t0 := time.Now()
				e.h.ServeHTTP(rec, req)
				el := time.Since(t0)
				if et := strings.Trim(strings.TrimPrefix(rec.Header().Get("ETag"), "W/"), `"`); et != "" {
					if n, err := strconv.ParseInt(et, 10, 64); err == nil {
						ver.put(id, n)
					}
				}
				if rec.Code != http.StatusOK {
					errs.Add(1)
					continue
				}
				local = append(local, el)
				log.add(t0, el)
			}
			mu.Lock()
			lat = append(lat, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return lat, errs.Load()
}

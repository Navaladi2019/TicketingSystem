//go:build integration && perf

// The (3e) control gate, as the Technical Architect ruled on TICK-1098
// (2026-12-03, "RULED: accept, with three changes"): for (3e) only, the (2a)
// control gate's fixed 80.3 ms is replaced by a calibration done before block
// 1 of each cell; band (ii) settles first; every gate reading records what
// PostgreSQL did during it.

package server_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// e3NotGated is a gateHost limit that judges the floor alone and prints
// the control without gating it: calibration readings, and band (ii) from
// window 8 on (Technical Architect's ruling (c) on TICK-1098, 2026-12-04).
const e3NotGated = -1.0

// e3A50Window7 returns (3e) window 7's a50 cell (2026-12-04 17:06Z; harness
// b7bd6ad8, T-E2-1 on bdbf14e7), carried over by ruling (c) when a run
// scores band (ii) alone (NAVA_E3_CELLS=band2): arm A 823 unknown of 989,
// arm B 944 of 1,009, no non-200 answers; no Gather under A, a Gather under
// B that launched workers, peak 7.
func e3A50Window7() e3Inputs {
	return e3Inputs{
		name: "a50, pk = 3 (carried over from window 7, 2026-12-04, harness b7bd6ad8)",
		pA:   823.0 / 989, nA: 989, pB: 944.0 / 1009, nB: 1009, p95A: 285.2,
		planned: true, gatherB: true, launchedB: true, peakB: 7,
	}
}

// e3SkipFixture reports whether the S-A2-cancel fixture can be skipped:
// NAVA_E3_CELLS=band2 needs it only for a50, which it carries over, so it is
// skipped unless a (3a) spike cell (any want entry but "serial") also runs.
func e3SkipFixture(cells string, want map[string]bool) bool {
	if cells != "band2" {
		return false
	}
	for k, on := range want {
		if on && k != "serial" {
			return false
		}
	}
	return true
}

const (
	e3CalReadings = 6    // at most this many calibration readings
	e3CalStable   = 1.15 // max/min of three readings in a row
	e3CalCapMS    = 150.0
)

// e3Cal is the state of a cell's calibration after some readings.
type e3Cal struct {
	done     bool   // a gate is set, or the cell is void
	readings int    // readings used, at most e3CalReadings
	chosen   [3]int // the stable three
	median   float64
	gate     float64 // 1.1 x median; 0 when void or not done
	void     string
}

// e3Calibrate applies the stability rule to the readings taken so far: the
// first three in a row whose floors all pass and whose control p95s have
// max/min <= 1.15. The gate is 1.1 x their median. No stable three in 6
// readings, or a median over 150 ms, makes the cell void.
func e3Calibrate(rs []gateHost) e3Cal {
	n := min(len(rs), e3CalReadings)
	for i := 2; i < n; i++ {
		win := rs[i-2 : i+1]
		lo, hi, floorOK := win[0].controlP95, win[0].controlP95, true
		for _, g := range win {
			floorOK = floorOK && g.floorP50 <= perfFloorGateMS
			lo, hi = min(lo, g.controlP95), max(hi, g.controlP95)
		}
		if !floorOK || lo <= 0 || hi/lo > e3CalStable {
			continue
		}
		v := []float64{win[0].controlP95, win[1].controlP95, win[2].controlP95}
		slices.Sort(v)
		c := e3Cal{done: true, readings: i + 1, chosen: [3]int{i - 2, i - 1, i}, median: v[1]}
		if c.median > e3CalCapMS {
			c.void = fmt.Sprintf("control median %.1f ms is over %.0f ms", c.median, e3CalCapMS)
			return c
		}
		c.gate = 1.1 * c.median
		return c
	}
	c := e3Cal{readings: n}
	if n == e3CalReadings {
		c.done = true
		c.void = fmt.Sprintf("control not stationary: no three readings in a row within %.2fx with the floor passing, in %d", e3CalStable, e3CalReadings)
	}
	return c
}

// calibrate takes control-only readings for cell name until e3Calibrate is
// done, sets s.gate, and makes the last reading block 1's before-gate. It
// returns the reason the cell is void, or "". A smoke run records a void
// calibration and goes on with P3-36's gate.
func (s *e3Serial) calibrate(t *testing.T, name string) string {
	t.Helper()
	s.w("- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= %.2f with the floor passing, at most %d; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over %.0f ms.",
		e3CalStable, e3CalReadings, e3CalCapMS)
	var rs []gateHost
	var c e3Cal
	for !c.done {
		rs = append(rs, s.read(t, fmt.Sprintf("%s calibration reading %d", name, len(rs)+1), e3NotGated))
		c = e3Calibrate(rs)
	}
	var p95 []string
	for _, g := range rs {
		p95 = append(p95, fmt.Sprintf("%.1f", g.controlP95))
	}
	if c.void != "" {
		s.w("- calibration of %s: %s (control p95 of the readings, ms: %s)", name, c.void, strings.Join(p95, ", "))
		if !s.smoke {
			return c.void
		}
		s.gate = gateControlLimit
		s.w("- smoke: the void calibration is recorded and ignored; gate %.1f ms", s.gate)
		return ""
	}
	s.gate = c.gate
	a, b, d := rs[c.chosen[0]].controlP95, rs[c.chosen[1]].controlP95, rs[c.chosen[2]].controlP95
	s.w("- calibration of %s: readings %d-%d stable (%.1f, %.1f, %.1f ms; max/min %.3f), median %.1f ms, **cell control gate %.1f ms** (1.1 x median); all readings, ms: %s",
		name, c.chosen[0]+1, c.chosen[2]+1, a, b, d, max(a, b, d)/min(a, b, d), c.median, s.gate, strings.Join(p95, ", "))
	last := rs[len(rs)-1]
	last.limit = s.gate
	s.last = &last
	return ""
}

// settle is band (ii)'s settle step: CHECKPOINT, then no autovacuum worker on
// the database (waiting at most 5 minutes), then 60 s. A smoke run waits at
// most 30 s and then 5 s.
func (s *e3Serial) settle(t *testing.T) {
	t.Helper()
	maxWait, quiet := 5*time.Minute, 60*time.Second
	if s.smoke {
		maxWait, quiet = 30*time.Second, 5*time.Second
	}
	t0 := time.Now()
	s.e.exec(t, "CHECKPOINT")
	ckpt := time.Since(t0)
	w0 := time.Now()
	seen := map[string]bool{}
	still := ""
	for {
		var n int
		var q string
		if err := s.e.super.QueryRow(t.Context(), `SELECT count(*), coalesce(string_agg(query, '; ' ORDER BY pid), '')
			FROM pg_stat_activity WHERE backend_type = 'autovacuum worker' AND datname = current_database()`).Scan(&n, &q); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		for _, x := range strings.Split(q, "; ") {
			seen[x] = true
		}
		if time.Since(w0) >= maxWait {
			still = q
			break
		}
		time.Sleep(5 * time.Second)
	}
	waited := time.Since(w0)
	time.Sleep(quiet)
	autovac := "none"
	if len(seen) > 0 {
		autovac = strings.Join(slices.Sorted(maps.Keys(seen)), "; ")
	}
	s.w("- band (ii) settle: CHECKPOINT took %s; waited %s for autovacuum workers on this database (seen: %s)%s; then %s", ckpt.Round(time.Millisecond), waited.Round(time.Second), autovac,
		map[bool]string{true: "; still running at the " + maxWait.String() + " cap: " + still, false: ""}[still != ""], quiet)
}

// read is one gate reading judged against limit, with what PostgreSQL did
// during it.
func (s *e3Serial) read(t *testing.T, label string, limit float64) gateHost {
	t.Helper()
	a := s.pgStats(t)
	g := s.hostLim(label, limit)
	b := s.pgStats(t)
	s.w("  - PostgreSQL during this reading (counters flush up to ~10 s late): %s", b.since(a))
	return g
}

// e3PGStats is one sample of the counters each gate reading records.
type e3PGStats struct {
	err                                                         error
	pg17                                                        bool
	autovac                                                     string
	ckptTimed, ckptReq, bufCkpt, bufClean, bufBackend, bufAlloc float64
	ioReads, ioReadMS, ioHits, ioWrites, ioEvictions            float64
}

// pgStats samples the autovacuum workers on this database, the checkpointer
// and bgwriter counters (PostgreSQL 16 keeps the checkpointer's in
// pg_stat_bgwriter; pg_stat_checkpointer exists from 17) and pg_stat_io for
// client backends. An error is reported, never fatal.
func (s *e3Serial) pgStats(t *testing.T) e3PGStats {
	t.Helper()
	ctx, c := t.Context(), s.e.super
	var r e3PGStats
	var ver int
	if r.err = c.QueryRow(ctx, `SELECT current_setting('server_version_num')::int`).Scan(&ver); r.err != nil {
		return r
	}
	r.pg17 = ver >= 170000
	if r.err = c.QueryRow(ctx, `SELECT coalesce(string_agg(coalesce(p.relid::regclass::text, '-') || ' [' || a.query || ']', '; ' ORDER BY a.pid), 'none')
		FROM pg_stat_activity a LEFT JOIN pg_stat_progress_vacuum p ON p.pid = a.pid
		WHERE a.backend_type = 'autovacuum worker' AND a.datname = current_database()`).Scan(&r.autovac); r.err != nil {
		return r
	}
	q := `SELECT checkpoints_timed::float8, checkpoints_req::float8, buffers_checkpoint::float8, buffers_clean::float8, buffers_backend::float8, buffers_alloc::float8 FROM pg_stat_bgwriter`
	if r.pg17 {
		q = `SELECT c.num_timed::float8, c.num_requested::float8, c.buffers_written::float8, b.buffers_clean::float8, 0::float8, b.buffers_alloc::float8 FROM pg_stat_checkpointer c, pg_stat_bgwriter b`
	}
	if r.err = c.QueryRow(ctx, q).Scan(&r.ckptTimed, &r.ckptReq, &r.bufCkpt, &r.bufClean, &r.bufBackend, &r.bufAlloc); r.err != nil {
		return r
	}
	r.err = c.QueryRow(ctx, `SELECT coalesce(sum(reads), 0)::float8, coalesce(sum(read_time), 0)::float8, coalesce(sum(hits), 0)::float8,
		coalesce(sum(writes), 0)::float8, coalesce(sum(evictions), 0)::float8 FROM pg_stat_io WHERE backend_type = 'client backend'`).
		Scan(&r.ioReads, &r.ioReadMS, &r.ioHits, &r.ioWrites, &r.ioEvictions)
	return r
}

// since is b - a as one report line.
func (b e3PGStats) since(a e3PGStats) string {
	if a.err != nil || b.err != nil {
		return fmt.Sprintf("counters unavailable (%v, %v)", a.err, b.err)
	}
	view := "pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there)"
	if b.pg17 {
		view = "pg_stat_checkpointer and pg_stat_bgwriter"
	}
	return fmt.Sprintf("autovacuum at start: %s; at end: %s; %s: checkpoints timed +%.0f, requested +%.0f, buffers_checkpoint +%.0f, buffers_clean +%.0f, buffers_backend +%.0f, buffers_alloc +%.0f; pg_stat_io (client backend): reads +%.0f (read_time +%.1f ms), hits +%.0f, writes +%.0f, evictions +%.0f",
		a.autovac, b.autovac, view, b.ckptTimed-a.ckptTimed, b.ckptReq-a.ckptReq, b.bufCkpt-a.bufCkpt, b.bufClean-a.bufClean, b.bufBackend-a.bufBackend, b.bufAlloc-a.bufAlloc,
		b.ioReads-a.ioReads, b.ioReadMS-a.ioReadMS, b.ioHits-a.ioHits, b.ioWrites-a.ioWrites, b.ioEvictions-a.ioEvictions)
}

//go:build integration && perf

package server_test

import (
	"math"
	"strings"
	"testing"
)

// Ruling (c) on TICK-1098 (Technical Architect, 2026-12-04): band (ii) is
// gated on the floor only and scored on arm A's whole-request p95 <= 350 ms
// and the share line; window 7's a50 cell is carried over; e3Verdict is
// unchanged.
func TestE3Band2FloorOnly(t *testing.T) {
	// Window 7's a50 inputs, as the ruling lists them.
	a := e3A50Window7()
	if !a.planned || a.gatherA || !a.gatherB || !a.launchedB || a.peakB != 7 || a.nA != 989 || a.nB != 1009 || a.errsA+a.errsB != 0 || a.hostBad != "" {
		t.Fatalf("e3A50Window7() = %+v", a)
	}
	if math.Abs(a.pA-0.8322) > 5e-5 || math.Abs(a.pB-0.9356) > 5e-5 {
		t.Fatalf("e3A50Window7() shares %.5f / %.5f, want 0.8322 / 0.9356", a.pA, a.pB)
	}
	if !strings.Contains(a.name, "window 7") {
		t.Errorf("e3A50Window7() name %q does not say it is carried over from window 7", a.name)
	}

	band := e3Inputs{name: "band (ii)", band: true, pA: 0, nA: 800, pB: 0, nB: 800, p95A: 200}
	with := func(f func(*e3Inputs)) e3Inputs { x := band; f(&x); return x }
	for _, c := range []struct {
		name string
		in   []e3Inputs
		want string
	}{
		{"floor-clean band p95 351 ms", []e3Inputs{with(func(x *e3Inputs) { x.p95A = 351 })}, "FAIL"},
		{"band p95 350 ms", []e3Inputs{with(func(x *e3Inputs) { x.p95A = 350 })}, "PASS"},
		{"a block failed the floor three times", []e3Inputs{with(func(x *e3Inputs) { x.hostBad = "block 2 (arm B) failed its host gates on 3 tries" })}, "INCONCLUSIVE"},
		{"window 7's a50 plus a passing band (ii)", []e3Inputs{band, e3A50Window7()}, "PASS"},
		{"window 7's a50 plus a failing band (ii)", []e3Inputs{with(func(x *e3Inputs) { x.p95A = 351 }), e3A50Window7()}, "FAIL"},
		{"window 7's a50 plus a void band (ii)", []e3Inputs{with(func(x *e3Inputs) { x.hostBad = "floor" }), e3A50Window7()}, "INCONCLUSIVE"},
	} {
		if got, _, _ := e3Verdict(c.in); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// The floor-only gate: the control is printed, never judged.
	for _, c := range []struct {
		g    gateHost
		want bool
	}{
		{gateHost{floorP50: 1, controlP95: 999, limit: e3NotGated}, true},
		{gateHost{floorP50: 3, controlP95: 999, limit: e3NotGated}, true},
		{gateHost{floorP50: 3.01, controlP95: 50, limit: e3NotGated}, false},
	} {
		if got := c.g.ok(); got != c.want {
			t.Errorf("%+v ok() = %v, want %v", c.g, got, c.want)
		}
		if s := c.g.String(); !strings.Contains(s, "not gated") {
			t.Errorf("%+v String() = %q, want it to say the control is not gated", c.g, s)
		}
	}
}

// NAVA_E3_CELLS=band2 skips the S-A2-cancel fixture only when no (3a) spike
// cell is selected: those cells need it.
func TestE3SkipFixture(t *testing.T) {
	for _, c := range []struct {
		cells string
		want  map[string]bool
		skip  bool
	}{
		{"band2", map[string]bool{"serial": true}, true},
		{"band2", map[string]bool{"serial": true, "base": true}, false},
		{"band2", map[string]bool{"serial": true, "parallel": true}, false},
		{"band2", map[string]bool{"serial": true, "spill": false}, true},
		{"", map[string]bool{"serial": true}, false},
		{"both", map[string]bool{"serial": true}, false},
	} {
		if got := e3SkipFixture(c.cells, c.want); got != c.skip {
			t.Errorf("e3SkipFixture(%q, %v) = %v, want %v", c.cells, c.want, got, c.skip)
		}
	}
}

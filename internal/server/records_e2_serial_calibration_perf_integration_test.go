//go:build integration && perf

package server_test

import (
	"math"
	"strings"
	"testing"
)

// The (3e) per-cell control calibration (Technical Architect's ruling on
// TICK-1098, 2026-12-03): three readings in a row, each with a passing
// floor, with max/min <= 1.15; at most 6 readings; the gate is 1.1 x their
// median; void if no stable three or the median is over 150 ms.
func TestE3Calibration(t *testing.T) {
	r := func(ctl float64) gateHost { return gateHost{floorP50: 1, controlP95: ctl} }
	busy := func(ctl float64) gateHost { return gateHost{floorP50: 4, controlP95: ctl} }
	for _, c := range []struct {
		name     string
		in       []gateHost
		done     bool
		void     string // substring; "" means a gate was set
		gate     float64
		chosen   [3]int
		readings int // readings used
	}{
		{"stable three at once", []gateHost{r(80), r(84), r(78)}, true, "", 1.1 * 80, [3]int{0, 1, 2}, 3},
		{"stable after a drift", []gateHost{r(94), r(143), r(80), r(82), r(85)}, true, "", 1.1 * 82, [3]int{2, 3, 4}, 5},
		{"ratio 1.15 exactly is stable", []gateHost{r(100), r(115), r(110)}, true, "", 1.1 * 110, [3]int{0, 1, 2}, 3},
		{"just over 1.15 is not", []gateHost{r(100), r(115.1), r(110)}, false, "", 0, [3]int{}, 3},
		{"still looking at 4", []gateHost{r(94), r(143), r(128), r(182)}, false, "", 0, [3]int{}, 4},
		{"no stable three in 6: window 5's band (ii)", []gateHost{r(94.2), r(143.5), r(127.8), r(181.5), r(182.3), r(116.7)}, true, "not stationary", 0, [3]int{}, 6},
		{"a floor failure breaks the run", []gateHost{r(80), busy(81), r(82), r(80), r(81)}, true, "", 1.1 * 81, [3]int{2, 3, 4}, 5},
		{"a busy floor in every window voids", []gateHost{r(80), busy(80), r(80), busy(80), r(80), busy(80)}, true, "not stationary", 0, [3]int{}, 6},
		{"median over 150 voids", []gateHost{r(150), r(160), r(155)}, true, "over 150", 0, [3]int{0, 1, 2}, 3},
		{"median of 150 is allowed", []gateHost{r(140), r(150), r(160)}, true, "", 1.1 * 150, [3]int{0, 1, 2}, 3},
		{"stops reading after 6", []gateHost{r(10), r(20), r(40), r(80), r(160), r(320), r(100), r(100), r(100)}, true, "not stationary", 0, [3]int{}, 6},
		{"no readings", nil, false, "", 0, [3]int{}, 0},
	} {
		got := e3Calibrate(c.in)
		if got.done != c.done || got.readings != c.readings {
			t.Errorf("%s: done %v after %d readings, want %v after %d", c.name, got.done, got.readings, c.done, c.readings)
			continue
		}
		if c.void != "" {
			if !strings.Contains(got.void, c.void) {
				t.Errorf("%s: void %q, want it to say %q", c.name, got.void, c.void)
			}
		} else if got.void != "" {
			t.Errorf("%s: void %q, want none", c.name, got.void)
		}
		if math.Abs(got.gate-c.gate) > 1e-9 {
			t.Errorf("%s: gate %.3f, want %.3f", c.name, got.gate, c.gate)
		}
		if (c.void == "" && c.done) || strings.Contains(c.void, "over 150") {
			if got.chosen != c.chosen {
				t.Errorf("%s: chosen %v, want %v", c.name, got.chosen, c.chosen)
			}
		}
	}
}

// okWith is the per-cell gate: the floor is always 3 ms.
func TestGateHostOkWith(t *testing.T) {
	for _, c := range []struct {
		g    gateHost
		lim  float64
		want bool
	}{
		{gateHost{floorP50: 1, controlP95: 88}, 88.0, true},
		{gateHost{floorP50: 1, controlP95: 88.1}, 88.0, false},
		{gateHost{floorP50: 3.01, controlP95: 50}, 88.0, false},
		{gateHost{floorP50: 3, controlP95: 50}, 88.0, true},
	} {
		if got := c.g.okWith(c.lim); got != c.want {
			t.Errorf("%+v okWith(%.1f) = %v, want %v", c.g, c.lim, got, c.want)
		}
	}
}

package fieldindex

import (
	"slices"
	"time"
)

// The bounds of Pacer (D10.4, CTO ruling 5, PLAN-007 D-7-15).
const (
	// InitialPause is the first pause, and the floor: the spike measured
	// +31% live-write p95 at 200 ms.
	InitialPause = 500 * time.Millisecond
	// MaxPause caps the pause. One backfill runs per tenant at a time, so a
	// batch of a few hundred milliseconds then this pause keeps the
	// backfill's share of the database small (TICK-991: a 10 s cap made a
	// 400k-record field take about an hour).
	MaxPause = 4 * time.Second
)

// Pacer is the adaptive pause between pages of background work (ADR-006
// D10.4, D-7-15), built by S21 for the field-index backfill and reused by the
// schema backfill (ADR-009 D7). The zero value is ready to use. Its only input is each
// batch's duration as the workflow measured it, workflow.Now() around the
// activity, so a replay computes the same pauses.
//
// The signal is the median of the last pacerWindow batches, so one slow or
// fast batch moves nothing; until the window is full the pause stays at
// InitialPause. The baseline starts at the first full window's signal and
// then follows the signal by at most 1/pacerCreep a batch, up or down. It is
// not the fastest batch of the run: the first batches are the fastest and
// later ones drift (cache, checkpoints), which ratcheted the pause to its
// cap (TICK-991). A signal more than 1.5× the baseline means the batches
// compete with live writes and the pause doubles, up to MaxPause; a signal
// within 1.25× of it halves the pause, down to InitialPause; in between it
// holds. A sudden doubling backs off for about 18 batches, holds while the
// baseline follows it, and eases after about 30; when the contention ends
// the pause halves at once, the rate it went up.
type Pacer struct {
	pause, baseline time.Duration
	recent          [pacerWindow]time.Duration
	n               int
	floor           time.Duration
	floorSet        bool
	started         bool
}

// NewPacer is a Pacer whose first pause and floor is floor instead of
// InitialPause (TICK-927: the schema backfill's start value, tuned from
// CI-12). A zero floor turns the pause off: every pause is 0, contention or
// not, because doubling 0 stays 0.
func NewPacer(floor time.Duration) Pacer {
	return Pacer{floor: max(floor, 0), floorSet: true}
}

// lowest is the floor: InitialPause unless NewPacer set another.
func (p *Pacer) lowest() time.Duration {
	if p.floorSet {
		return p.floor
	}
	return InitialPause
}

const (
	pacerWindow = 5
	pacerCreep  = 64
)

// Next takes the duration of the page just done, as the workflow measured
// it, and returns the pause before the next one.
func (p *Pacer) Next(d time.Duration) time.Duration {
	if !p.started {
		p.pause, p.started = p.lowest(), true
	}
	if d <= 0 {
		return p.pause
	}
	p.recent[p.n%pacerWindow] = d
	p.n++
	if p.n < pacerWindow {
		return p.pause
	}
	s := median(p.recent[:])
	if p.baseline == 0 {
		p.baseline = s
	} else {
		step := p.baseline / pacerCreep
		p.baseline = min(max(s, p.baseline-step), p.baseline+step)
	}
	switch {
	case s*2 > p.baseline*3:
		p.pause = min(p.pause*2, MaxPause)
	case s*4 <= p.baseline*5:
		p.pause = max(p.pause/2, p.lowest())
	}
	return p.pause
}

// median is the middle of ds, the upper middle for an even count. ds is
// not changed.
func median(ds []time.Duration) time.Duration {
	sorted := slices.Clone(ds)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

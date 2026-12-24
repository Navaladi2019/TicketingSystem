package ratelimit_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
)

func TestKeyedLimitsEachKeyAlone(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Unix(1000, 0)}
	k := ratelimit.NewKeyed[string](10, 20, c.now)
	for i := range 20 {
		if !k.Allow("a").Allowed {
			t.Fatalf("request %d of the burst refused", i+1)
		}
	}
	if d := k.Allow("a"); d.Allowed || d.RetryAfter != 100*time.Millisecond {
		t.Errorf("request 21 = %+v, want refused for 100ms", d)
	}
	if !k.Allow("b").Allowed {
		t.Error("another key is refused with a")
	}
	c.advance(100 * time.Millisecond)
	if !k.Allow("a").Allowed || k.Allow("a").Allowed {
		t.Error("100ms gives back other than one token")
	}
	c.advance(2 * time.Minute)
	k.Allow("c")
	if n := k.Len(); n != 1 {
		t.Errorf("%d buckets after two idle minutes, want c's alone", n)
	}
}

func TestWindowCountsAnyHour(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Unix(1000, 0)}
	w := ratelimit.NewWindow[string](10, time.Hour, c.now)
	var undo func()
	for i := range 10 {
		var d ratelimit.Decision
		if d, undo = w.Take("a"); !d.Allowed {
			t.Fatalf("event %d refused", i+1)
		}
		c.advance(time.Minute)
	}
	// 10 minutes in, a token bucket would have refilled one.
	if d, u := w.Take("a"); d.Allowed || u != nil || d.RetryAfter != 50*time.Minute {
		t.Errorf("event 11 = %+v, want refused for 50m", d)
	}
	if d, _ := w.Take("b"); !d.Allowed {
		t.Error("another key is refused with a")
	}
	undo()
	undo()
	if d, _ := w.Take("a"); !d.Allowed {
		t.Error("an undone event still counts")
	}
	if d, _ := w.Take("a"); d.Allowed {
		t.Error("undoing twice gave back two events")
	}
	c.advance(2 * time.Hour)
	if d, _ := w.Take("c"); !d.Allowed || w.Len() != 1 {
		t.Errorf("%d keys after two idle hours, want c's alone", w.Len())
	}
}

func TestWindowHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	w := ratelimit.NewWindow[string](10, time.Hour, nil)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if d, _ := w.Take("a"); d.Allowed {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if n := allowed.Load(); n != 10 {
		t.Errorf("%d of 50 simultaneous events allowed, want 10", n)
	}
}

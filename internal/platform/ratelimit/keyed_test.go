package ratelimit_test

import (
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
)

func TestKeyedLimitsEachKeyAlone(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Unix(1000, 0)}
	k := ratelimit.NewKeyed[string](20, 20, time.Minute, c.now)
	for i := range 20 {
		if d := k.Allow("a"); !d.Allowed {
			t.Fatalf("request %d refused, want 20 allowed", i+1)
		}
	}
	d := k.Allow("a")
	if d.Allowed || d.RetryAfter <= 0 {
		t.Errorf("request 21 = %+v, want refused with a delay", d)
	}
	if !k.Allow("b").Allowed {
		t.Error("another key was limited by the first")
	}
	c.advance(50 * time.Millisecond) // one token at 20 a second
	if !k.Allow("a").Allowed || k.Allow("a").Allowed {
		t.Error("after 50 ms want exactly one more request")
	}
}

func TestKeyedForgetsIdleKeys(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Unix(1000, 0)}
	k := ratelimit.NewKeyed[int](1, 1, time.Minute, c.now)
	for i := range 100 {
		k.Allow(i)
	}
	c.advance(2 * time.Minute)
	k.Allow(-1)
	if n := k.Len(); n != 1 {
		t.Errorf("%d keys held, want only the live one", n)
	}
	if ratelimit.NewKeyed[int](1, 1, time.Minute, nil).Allow(1) != (ratelimit.Decision{Allowed: true}) {
		t.Error("the default clock refused a first request")
	}
}

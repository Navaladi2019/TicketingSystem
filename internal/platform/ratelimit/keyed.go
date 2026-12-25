package ratelimit

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Keyed is a token bucket per key, for limits that are not a tenant's: a
// network address or a session (ADR-017 D18). Like Memory it is per replica,
// and it forgets a key once its bucket has long been full again, so the map is
// bounded by the keys of the last minute or so.
type Keyed[K comparable] struct {
	rate  rate.Limit
	burst int
	idle  time.Duration
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[K]*entry
	lastSweep time.Time
}

// NewKeyed returns a limiter of perSecond requests a second with the given
// burst for each key. now may be nil (time.Now).
func NewKeyed[K comparable](perSecond float64, burst int, now func() time.Time) *Keyed[K] {
	if now == nil {
		now = time.Now
	}
	full := time.Duration(float64(burst) / perSecond * float64(time.Second))
	return &Keyed[K]{rate: rate.Limit(perSecond), burst: burst, idle: max(time.Minute, 2*full), now: now, buckets: map[K]*entry{}}
}

// Allow takes one token from key's bucket. A refused call takes none.
func (k *Keyed[K]) Allow(key K) Decision {
	now := k.now()
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.lastSweep) >= k.idle/2 {
		k.lastSweep = now
		for id, e := range k.buckets {
			if now.Sub(e.last) >= k.idle {
				delete(k.buckets, id)
			}
		}
	}
	e, ok := k.buckets[key]
	if !ok {
		e = &entry{lim: rate.NewLimiter(k.rate, k.burst)}
		k.buckets[key] = e
	}
	e.last = now
	return reserve(now, e.lim)
}

// Len is the number of live buckets.
func (k *Keyed[K]) Len() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.buckets)
}

// Window allows each key at most limit events in any span of per. A token
// bucket would refill during the span and let nearly twice as many through.
// Per replica, like Keyed.
type Window[K comparable] struct {
	limit int
	per   time.Duration
	now   func() time.Time

	mu        sync.Mutex
	events    map[K][]*time.Time // oldest first, at most limit
	lastSweep time.Time
}

// NewWindow returns a Window. now may be nil (time.Now).
func NewWindow[K comparable](limit int, per time.Duration, now func() time.Time) *Window[K] {
	if now == nil {
		now = time.Now
	}
	return &Window[K]{limit: limit, per: per, now: now, events: map[K][]*time.Time{}}
}

// Take records one event of key. When it is allowed, undo takes the event back
// (calling it twice does no harm): an attempt that came to nothing does not
// count. When it is not, undo is nil.
func (w *Window[K]) Take(key K) (d Decision, undo func()) {
	now := w.now()
	w.mu.Lock()
	defer w.mu.Unlock()
	if now.Sub(w.lastSweep) >= w.per/2 {
		w.lastSweep = now
		for id := range w.events {
			w.prune(id, now)
		}
	}
	w.prune(key, now)
	if ev := w.events[key]; len(ev) >= w.limit {
		return Decision{RetryAfter: ev[0].Add(w.per).Sub(now)}, nil
	}
	at := &now
	w.events[key] = append(w.events[key], at)
	return Decision{Allowed: true}, func() { w.remove(key, at) }
}

// prune drops key's events that have left the window. w.mu is held.
func (w *Window[K]) prune(key K, now time.Time) {
	ev := w.events[key]
	for len(ev) > 0 && now.Sub(*ev[0]) >= w.per {
		ev = ev[1:]
	}
	w.put(key, ev)
}

func (w *Window[K]) remove(key K, at *time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var kept []*time.Time
	for _, e := range w.events[key] {
		if e != at {
			kept = append(kept, e)
		}
	}
	w.put(key, kept)
}

func (w *Window[K]) put(key K, ev []*time.Time) {
	if len(ev) == 0 {
		delete(w.events, key)
		return
	}
	w.events[key] = ev
}

// Len is the number of keys with an event in the window.
func (w *Window[K]) Len() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.events)
}

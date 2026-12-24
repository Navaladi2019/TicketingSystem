package ratelimit

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Keyed is an in-process token bucket per key, for limits that are not a
// tenant's: a visitor's network, a session, a person. Like Memory it is per
// replica. A key idle for idleTTL is forgotten; idleTTL must be at least the
// time a bucket takes to refill, or forgetting one would give tokens back.
type Keyed[K comparable] struct {
	limit   rate.Limit
	burst   int
	idleTTL time.Duration
	now     func() time.Time

	mu        sync.Mutex
	buckets   map[K]*entry
	lastSweep time.Time
}

// NewKeyed allows each key perSecond requests a second, and burst at once. now
// may be nil (time.Now).
func NewKeyed[K comparable](perSecond float64, burst int, idleTTL time.Duration, now func() time.Time) *Keyed[K] {
	if now == nil {
		now = time.Now
	}
	return &Keyed[K]{limit: rate.Limit(perSecond), burst: burst, idleTTL: idleTTL, now: now, buckets: map[K]*entry{}}
}

// Allow takes one token from key's bucket, or none and says when to retry.
func (k *Keyed[K]) Allow(key K) Decision {
	now := k.now()
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.lastSweep) >= k.idleTTL/2 {
		k.lastSweep = now
		for id, e := range k.buckets {
			if now.Sub(e.last) >= k.idleTTL {
				delete(k.buckets, id)
			}
		}
	}
	e, ok := k.buckets[key]
	if !ok {
		e = &entry{lim: rate.NewLimiter(k.limit, k.burst)}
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

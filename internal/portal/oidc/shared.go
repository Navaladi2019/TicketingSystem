package oidc

import (
	"context"
	"errors"
	"sync"
	"time"
)

// How long an answer counts (ADR-017-E3 E3-7).
const (
	keepGood   = time.Hour
	keepFailed = 30 * time.Second
)

// errRemembered is a failure of the last keepFailed: nobody was asked again.
var errRemembered = errors.New("oidc: failed a moment ago")

// shared keeps one thing per connection that is fetched from its company. All
// who need it at once share one fetch, which none of them can cancel by
// leaving. There is one entry per connection and issuer in use.
type shared[T any] struct {
	now     func() time.Time
	mu      sync.Mutex
	entries map[key]*entry[T]
}

type entry[T any] struct {
	value    T
	goodAt   time.Time // when value was fetched; zero for never
	failedAt time.Time // of the last fetch, if it failed; else zero
	forcedAt time.Time // when refresh last started a fetch
	running  *fetch[T]
}

type fetch[T any] struct {
	done  chan struct{} // closed once value and err are set
	value T
	err   error
}

func newShared[T any](now func() time.Time) *shared[T] {
	return &shared[T]{now: now, entries: map[key]*entry[T]{}}
}

func (s *shared[T]) entry(k key) *entry[T] {
	e := s.entries[k]
	if e == nil {
		e = &entry[T]{}
		s.entries[k] = e
	}
	return e
}

func (s *shared[T]) recent(t time.Time, d time.Duration) bool {
	return !t.IsZero() && s.now().Sub(t) < d
}

// get returns the good copy, or fetches one.
func (s *shared[T]) get(ctx context.Context, k key, do func(context.Context) (T, error)) (T, error) {
	var zero T
	s.mu.Lock()
	e := s.entry(k)
	switch {
	case s.recent(e.goodAt, keepGood):
		defer s.mu.Unlock()
		return e.value, nil
	case e.running == nil && s.recent(e.failedAt, keepFailed):
		s.mu.Unlock()
		return zero, errRemembered
	}
	f := s.start(ctx, e, do)
	s.mu.Unlock()
	return f.wait(ctx)
}

// refresh fetches again because the copy lacked something, at most once per
// keepFailed. A copy fetched at or after since is as new as one can be, so it is
// returned as it is; so is the old one when it is too soon to ask again.
func (s *shared[T]) refresh(ctx context.Context, k key, since time.Time, do func(context.Context) (T, error)) (T, error) {
	var zero T
	s.mu.Lock()
	e := s.entry(k)
	if e.running == nil {
		switch {
		case s.recent(e.failedAt, keepFailed):
			s.mu.Unlock()
			return zero, errRemembered
		case !e.goodAt.Before(since), s.recent(e.forcedAt, keepFailed):
			defer s.mu.Unlock()
			return e.value, nil
		}
		e.forcedAt = s.now()
	}
	f := s.start(ctx, e, do)
	s.mu.Unlock()
	return f.wait(ctx)
}

// start returns the fetch under way, or starts one. s.mu is held. The fetch
// ends by itself within callTimeout, so its goroutine does too.
func (s *shared[T]) start(ctx context.Context, e *entry[T], do func(context.Context) (T, error)) *fetch[T] {
	if e.running != nil {
		return e.running
	}
	f := &fetch[T]{done: make(chan struct{})}
	e.running = f
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	go func() {
		defer cancel()
		f.value, f.err = guarded(ctx, do)
		s.mu.Lock()
		defer s.mu.Unlock()
		if f.err == nil {
			e.value, e.goodAt, e.failedAt = f.value, s.now(), time.Time{}
		} else {
			e.failedAt = s.now()
		}
		e.running = nil
		close(f.done)
	}()
	return f
}

// guarded keeps a panic over a company's answer from ending the process: no
// request's recovery covers this goroutine.
func guarded[T any](ctx context.Context, do func(context.Context) (T, error)) (v T, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("oidc: panic while reading an answer")
		}
	}()
	return do(ctx)
}

func (f *fetch[T]) wait(ctx context.Context) (T, error) {
	select {
	case <-f.done:
		return f.value, f.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

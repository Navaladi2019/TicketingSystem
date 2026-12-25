//go:build integration

// TICK-1421 (AR-TICK-1421-01): one access dry run at a time per tenant, and
// none holds a pool connection while it counts.

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// foldHook is called by every dry run before it counts. Unset, it does nothing.
type foldHook struct {
	f atomic.Pointer[func(context.Context, uuid.UUID)]
}

func (h *foldHook) set(f func(context.Context, uuid.UUID)) { h.f.Store(&f) }

func (h *foldHook) call(ctx context.Context, tenant uuid.UUID) {
	if f := h.f.Load(); f != nil {
		(*f)(ctx, tenant)
	}
}

// covers: evaluateEntityTypeAccess 429 403
func TestEvaluateAccessRunsOneAtATimePerTenant(t *testing.T) {
	var hook foldHook
	e := newPatchEnvWith(t, server.WithImpactFold(hook.call))
	draft := evalDraft("", `"read"`, evalIn(e.a.adminGroup))
	started, release := make(chan struct{}), make(chan struct{})
	hook.set(func(_ context.Context, tenant uuid.UUID) {
		if tenant == e.a.id {
			close(started) // a second fold of tenant A would panic here
			<-release
		}
	})
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", draft) }()
	select {
	case <-started:
	case rec := <-first:
		t.Fatalf("the first dry run ended early: %d %s", rec.Code, rec.Body)
	case <-time.After(30 * time.Second):
		t.Fatal("the first dry run never counted")
	}

	if n := e.pool.Stat().AcquiredConns(); n != 0 {
		t.Errorf("a counting dry run holds %d pool connections, want 0", n)
	}
	rec := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", draft)
	if rec.Code != http.StatusTooManyRequests || patchProblemCode(t, rec) != string(problem.RateLimited) || rec.Header().Get("Retry-After") != "1" {
		t.Errorf("second = %d, Retry-After %q: %s, want 429 rate_limited after 1 s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if rec := e.access(t, http.MethodPost, evaluatePath, "user-a", "", "", draft); rec.Code != http.StatusForbidden {
		t.Errorf("a non-admin meanwhile = %d: %s, want 403", rec.Code, rec.Body)
	}
	if rec := e.access(t, http.MethodPost, evaluatePath, "admin-b", "", "", evalDraft("", `"read"`, evalIn(e.b.adminGroup))); rec.Code != http.StatusOK {
		t.Errorf("tenant B meanwhile = %d: %s, want 200", rec.Code, rec.Body)
	}
	close(release)
	if rec := <-first; rec.Code != http.StatusOK {
		t.Errorf("first = %d: %s, want 200", rec.Code, rec.Body)
	}
}

// However a dry run ends, the tenant's next one runs.
func TestEvaluateAccessFreesTheSlotHoweverItEnds(t *testing.T) {
	var hook foldHook
	e := newPatchEnvWith(t, server.WithImpactFold(hook.call))
	draft := evalDraft("", `"read"`, evalIn(e.a.adminGroup))
	send := func(ctx context.Context, token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	cancelled, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, c := range []struct {
		name, token, path, body string
		ctx                     context.Context
		fold                    func(context.Context, uuid.UUID)
		want                    int
	}{
		{name: "success", body: draft, want: http.StatusOK},
		{name: "a draft with problems", body: evalDraft("", `"read"`, evalIn(uuid.New())), want: http.StatusOK},
		{name: "a refused body", body: `{"explain":true}`, want: http.StatusBadRequest},
		{name: "no such entity type", path: "/api/v1/entity-types/nosuch/access:evaluate", body: draft, want: http.StatusNotFound},
		{name: "a non-admin", token: "user-a", body: draft, want: http.StatusForbidden},
		{name: "a cancelled request", body: draft, ctx: cancelled, fold: func(context.Context, uuid.UUID) { cancel() }, want: http.StatusInternalServerError},
		{name: "a panic", body: draft, fold: func(context.Context, uuid.UUID) { panic("fold broke") }, want: http.StatusInternalServerError},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.token == "" {
				c.token = "admin-a"
			}
			if c.path == "" {
				c.path = evaluatePath
			}
			if c.ctx == nil {
				c.ctx = t.Context()
			}
			if c.fold != nil {
				hook.set(c.fold)
			}
			rec := send(c.ctx, c.token, c.path, c.body)
			hook.set(func(context.Context, uuid.UUID) {})
			if rec.Code != c.want {
				t.Errorf("= %d: %s, want %d", rec.Code, rec.Body, c.want)
			}
			if next := send(t.Context(), "admin-a", evaluatePath, draft); next.Code != http.StatusOK {
				t.Errorf("the next dry run = %d: %s, want 200", next.Code, next.Body)
			}
		})
	}
}

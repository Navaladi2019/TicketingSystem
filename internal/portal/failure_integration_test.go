//go:build integration

package portal

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
)

// breaker fails the nth statement after arm: the statement's context is
// cancelled before it reaches the server.
type breaker struct{ left atomic.Int64 }

func (b *breaker) arm(n int64) { b.left.Store(n) }

// fired reports whether an armed statement failed, and disarms.
func (b *breaker) fired() bool { return b.left.Swap(0) <= 0 }

func (b *breaker) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if b.left.Add(-1) == 0 {
		c, cancel := context.WithCancel(ctx)
		cancel()
		return c
	}
	return ctx
}

func (b *breaker) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// breakable is the real handler as nava_portal, on a pool b can fail. Its role
// is confirmed already.
func (e *env) breakable(t *testing.T) (http.Handler, *breaker) {
	t.Helper()
	b := &breaker{}
	pc := e.opts.Pool.Config()
	pc.ConnConfig.Tracer = b
	pool, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	o := e.opts
	o.Pool = pool
	h := e.handler(t, o)
	if w := e.do(t, h, call{method: http.MethodGet, path: "/portal/config"}); w.Code != http.StatusOK {
		t.Fatalf("config = %d %s", w.Code, w.Body)
	}
	return h, b
}

// Whichever statement of a request fails, the visitor gets a 500 and nothing
// of the request stays: no row, no mail, no cookie, no spent puzzle or code.
// The same request then succeeds, so nothing was used up on the way.
func TestAFailedStatementLeavesNothing(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, `{"enabled": true, "methods": {"email": true, "guest": true}, "consent": {"version": "1", "text": "I agree."}}`)
	e.invite(t, e.a, email, nil)
	h, b := e.breakable(t)

	untilItWorks := func(name string, q call, want, atLeast int) {
		t.Helper()
		before := e.rows(t)
		for n := int64(1); n < 60; n++ {
			b.arm(n)
			w := e.do(t, h, q)
			if !b.fired() {
				if w.Code != want {
					t.Fatalf("%s with no failure = %d %s, want %d", name, w.Code, w.Body, want)
				}
				if int(n) <= atLeast {
					t.Errorf("%s ran %d statements, want at least %d", name, n-1, atLeast)
				}
				return
			}
			at := fmt.Sprintf("%s, statement %d", name, n)
			wantProblem(t, at, w, http.StatusInternalServerError, "internal_error")
			if len(w.Result().Cookies()) != 0 {
				t.Errorf("%s: a failed request set a cookie", at)
			}
			if after := e.rows(t); after != before {
				t.Fatalf("%s wrote:\n%s\nbefore\n%s", at, after, before)
			}
			if sent := e.mail.take(); len(sent) != 0 {
				t.Errorf("%s: %d mails", at, len(sent))
			}
		}
		t.Fatalf("%s never succeeded", name)
	}

	puzzle, solution := e.solved(t, hostA)
	untilItWorks("code", call{method: http.MethodPost, path: "/portal/code", body: body(t, map[string]string{"email": email, "puzzle": puzzle, "solution": solution})}, http.StatusAccepted, 8)

	e.later(t, "2 minutes")
	br := &browser{}
	code := e.code(t, br, hostA, email)
	untilItWorks("first sign-in", call{
		method: http.MethodPost, path: "/portal/code/verify", cookies: br.list(),
		body: body(t, map[string]string{"email": email, "code": code, "consent_version": "1"}),
	}, http.StatusOK, 12)
	if p, s := e.count(t, "external_identity", e.a), e.count(t, "external_session", e.a); p != 1 || s != 1 {
		t.Errorf("%d identities and %d sessions, want one of each", p, s)
	}

	e.later(t, "2 minutes")
	code = e.code(t, br, hostA, email)
	br.keep(e.verify(t, br, hostA, email, code, "1"))
	if br.session() == "" {
		t.Fatal("no second session")
	}
	untilItWorks("logout", call{method: http.MethodPost, path: "/portal/logout", cookies: br.list()}, http.StatusNoContent, 5)
	if n := e.count(t, "external_session", e.a); n != 1 {
		t.Errorf("%d sessions after signing one out of two, want 1", n)
	}

	puzzle, solution = e.solved(t, hostA)
	untilItWorks("guest", call{method: http.MethodPost, path: "/portal/guest", body: body(t, map[string]string{"puzzle": puzzle, "solution": solution, "consent_version": "1"})}, http.StatusCreated, 10)
	guest := e.guestIn(t, e.a, hostA, "active", "1")
	puzzle, solution = e.solved(t, hostA)
	untilItWorks("guest lookup", call{method: http.MethodPost, path: "/portal/guest/lookup", body: body(t, map[string]string{"code": guest, "puzzle": puzzle, "solution": solution})}, http.StatusOK, 8)
	if log := e.log.String(); strings.Contains(log, email) || strings.Contains(log, code) {
		t.Error("the log holds the address or a code")
	}
}

func TestNewHandlerRefuses(t *testing.T) {
	e := newEnv(t)
	for name, change := range map[string]func(*Options){
		"no pool":        func(o *Options) { o.Pool = nil },
		"no domain":      func(o *Options) { o.Hosts.Domain = "" },
		"no code key":    func(o *Options) { o.CodeKey = CodeKey{} },
		"no guest key":   func(o *Options) { o.GuestKey = guestcode.Key{} },
		"no daily limit": func(o *Options) { o.NewCodesPerDay = 0 },
		"no companies":   func(o *Options) { o.Companies = nil },
		"no puzzle":      func(o *Options) { o.PuzzleBits = 0 },
		"endless puzzle": func(o *Options) { o.PuzzleBits = maxPuzzleBits + 1 },
	} {
		o := e.opts
		change(&o)
		if _, err := NewHandler(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

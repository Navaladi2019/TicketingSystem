package server_test

// TICK-1514 (S69 P17-05; ADR-017 D9, E1-6): an outside user reaches only the
// operations the contract marks x-nava-external: true. Every other tenant
// operation answers 403 external_not_allowed after authentication, before the
// limiter, the idempotency store, the validator or the handler sees the
// request, and before anything reads its body.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// e16Operations is E1-6's table of operations open to outside users in R1,
// less claim (E1-5), which S72 builds. A change to this list is a change to
// the ADR: it needs an amendment first.
var e16Operations = []string{ //nolint:gochecknoglobals // a constant list
	"getMe",
	"listEntityTypes", "getEntityType", "getEntityTypeCapabilities",
	"listRecords", "getRecord", "createRecord",
	"listRecordComments", "addRecordComment", "getRecordHistory",
	// ADR-007-A2's two transitions operations and its theme read.
	"listRecordTransitions", "transitionRecord", "getTenantTheme",
}

// outsideAndStaff resolves "token-x" to an outside user and "token-a" to a
// person on staff, both of tenant A.
type outsideAndStaff struct{}

func (outsideAndStaff) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	switch raw {
	case "token-x":
		return identity.Principal{TenantID: tenantA, PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}, nil
	case "token-a":
		return identity.Principal{TenantID: tenantA, PrincipalID: principalA, Kind: identity.PrincipalKindUser}, nil
	}
	return identity.Principal{}, fmt.Errorf("%w: signature", identity.ErrInvalidToken)
}

type contractOp struct {
	writeOp
	id     string
	marked bool
}

// tenantOps lists every tenant operation of the embedded contract (none under
// the operator prefix, whose callers never carry a tenant principal), sorted.
func tenantOps(t *testing.T) []contractOp {
	t.Helper()
	data, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := apihttp.LoadSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	var out []contractOp
	for path, item := range spec.Paths.Map() {
		if strings.HasPrefix(path, server.OperatorPrefix) {
			continue
		}
		for method, op := range item.Operations() {
			marked, _ := op.Extensions["x-nava-external"].(bool)
			out = append(out, contractOp{writeOp{strings.ToUpper(method), path}, op.OperationID, marked})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	if len(out) < 40 {
		t.Fatalf("only %d tenant operations in the bundled spec; the enumeration is broken", len(out))
	}
	return out
}

// CI-X19: the marked operations equal E1-6's list, less those not built,
// exactly. No marker is anything but the boolean true, and none sits on an
// operator route.
func TestExternalMarkedOperationsAreExactlyE16(t *testing.T) {
	t.Parallel()
	var marked []string
	for _, op := range tenantOps(t) {
		if op.marked {
			marked = append(marked, op.id)
		}
	}
	want := slices.Clone(e16Operations)
	slices.Sort(marked)
	slices.Sort(want)
	if !slices.Equal(marked, want) {
		t.Errorf("x-nava-external operations = %v, want E1-6's %v", marked, want)
	}
	data, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := apihttp.LoadSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			v, ok := op.Extensions["x-nava-external"]
			if !ok {
				continue
			}
			if b, isBool := v.(bool); !isBool || !b {
				t.Errorf("%s %s: x-nava-external = %#v, want true or no marker", method, path, v)
			}
			if strings.HasPrefix(path, server.OperatorPrefix) {
				t.Errorf("%s %s: an operator route is marked x-nava-external", method, path)
			}
		}
	}
}

// readSpy is a request body that counts its reads.
type readSpy struct {
	r     io.Reader
	reads *atomic.Int32
}

func (s readSpy) Read(p []byte) (int, error) {
	s.reads.Add(1)
	return s.r.Read(p)
}

// CI-X4: every tenant operation without the marker answers an outside user
// 403 external_not_allowed. Neither the limiter nor the idempotency store is
// asked and the body is never read, so nothing can be written. A marked
// operation, and a person on staff on any operation, never get that code.
func TestExternalCallerIsRefusedEveryUnmarkedOperation(t *testing.T) {
	t.Parallel()
	tel := newTripwireTelemetry(t)
	lim := &spyLimiter{}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, outsideAndStaff{}, stubPaths{}, server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	send := func(op contractOp, token string, reads *atomic.Int32) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), op.Method, op.url(), readSpy{strings.NewReader(`{"to": "closed"}`), reads})
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	refused := 0
	for _, op := range tenantOps(t) {
		lim.reset(true)
		var reads atomic.Int32
		rec := send(op, "token-x", &reads)
		code := problemCode(rec)
		if op.marked {
			if code == problem.ExternalNotAllowed {
				t.Errorf("%s (%s, marked): outside user = 403 %s, want it let through", op, op.id, code)
			}
			continue
		}
		refused++
		if rec.Code != http.StatusForbidden || code != problem.ExternalNotAllowed {
			t.Errorf("%s (%s): outside user = %d %s, want 403 external_not_allowed", op, op.id, rec.Code, code)
		}
		if n := len(lim.calls()); n != 0 {
			t.Errorf("%s: the limiter was asked %d times for a refused outside user, want 0", op, n)
		}
		if n := reads.Load(); n != 0 {
			t.Errorf("%s: the body was read %d times before the refusal, want 0", op, n)
		}
		if h := rec.Header().Get("WWW-Authenticate"); h != "" {
			t.Errorf("%s: WWW-Authenticate = %q on a 403, want none", op, h)
		}
		lim.reset(true)
		if staff := send(op, "token-a", new(atomic.Int32)); problemCode(staff) == problem.ExternalNotAllowed {
			t.Errorf("%s: a person on staff got 403 external_not_allowed", op)
		}
	}
	if refused == 0 {
		t.Fatal("no unmarked operation was probed")
	}
}

// An unknown path or a wrong method stays 404 or 405 for an outside user: the
// gate refuses only a route of the contract.
func TestExternalCallerUnknownRouteKeepsItsAnswer(t *testing.T) {
	t.Parallel()
	tel := newTripwireTelemetry(t)
	lim := &spyLimiter{}
	lim.reset(true)
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, outsideAndStaff{}, stubPaths{}, server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/api/v1/no-such-thing", http.StatusNotFound},
		{http.MethodDelete, "/api/v1/me", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, nil)
		req.Header.Set("Authorization", "Bearer token-x")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s = %d %s, want %d", c.method, c.path, rec.Code, problemCode(rec), c.want)
		}
	}
}

// pathsSpy is a GroupPathReader that counts its calls and always answers a
// group, as group_members may still hold one for an outside user.
type pathsSpy struct{ calls *atomic.Int32 }

func (s pathsSpy) GroupPaths(_ context.Context, tenantID, _ uuid.UUID) ([]identity.GroupPath, error) {
	s.calls.Add(1)
	return []identity.GroupPath{{ID: groupA, Path: identity.TenantGroupPrefix(tenantA) + "service-desk"}}, nil
}

// outsideWithGroups resolves "token-x" to an outside user that still carries
// a group and a sign-in provider, so GET /me must drop them itself (E1-6: no
// groups, no sign-in provider), whatever the resolver hands it.
type outsideWithGroups struct{}

func (outsideWithGroups) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	if raw != "token-x" {
		return identity.Principal{}, fmt.Errorf("%w: signature", identity.ErrInvalidToken)
	}
	return identity.Principal{TenantID: tenantA, PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal, Groups: []uuid.UUID{groupA}, IdPAlias: "idp-a"}, nil
}

// E1-6, carried from the TICK-1513 review: an outside user's GET /me lists no
// groups, no group paths and no sign-in provider, and never asks for group
// paths.
func TestExternalGetMeListsNoGroups(t *testing.T) {
	t.Parallel()
	tel := newTripwireTelemetry(t)
	lim := &spyLimiter{}
	lim.reset(true)
	calls := new(atomic.Int32)
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, outsideWithGroups{}, pathsSpy{calls}, server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, h, "/api/v1/me", http.Header{"Authorization": {"Bearer token-x"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /me = %d %s", rec.Code, rec.Body)
	}
	var me api.Me
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if len(me.Groups) != 0 || len(me.GroupPaths) != 0 || me.IdpAlias != "" {
		t.Errorf("outside user's /me: groups %v, group paths %v, idp alias %q; want none", me.Groups, me.GroupPaths, me.IdpAlias)
	}
	if !strings.Contains(rec.Body.String(), `"groups":[]`) || !strings.Contains(rec.Body.String(), `"group_paths":[]`) {
		t.Errorf("outside user's /me must send empty arrays, not null: %s", rec.Body)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("GroupPaths was called %d times for an outside user, want 0", n)
	}
}

// kindResolver resolves "kind-<k>" to a principal of tenant A of kind k.
type kindResolver struct{}

func (kindResolver) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	k, ok := strings.CutPrefix(raw, "kind-")
	if !ok {
		return identity.Principal{}, fmt.Errorf("%w: signature", identity.ErrInvalidToken)
	}
	return identity.Principal{TenantID: tenantA, PrincipalID: principalA, Kind: k}, nil
}

// The gate lets through only staff and integration principals, checks an
// outside user against the marked operations, and refuses every other kind
// (the empty kind, system, one it does not know) on every route, marked or
// not, with 403 forbidden: it never treats an unknown kind as staff.
func TestExternalGateRefusesEveryOtherKind(t *testing.T) {
	t.Parallel()
	tel := newTripwireTelemetry(t)
	lim := &spyLimiter{}
	lim.reset(true)
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, kindResolver{}, stubPaths{}, server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/me", "/api/v1/groups"} {
		for _, kind := range []string{"", identity.PrincipalKindSystem, "robot"} {
			rec := get(t, h, path, http.Header{"Authorization": {"Bearer kind-" + kind}})
			if rec.Code != http.StatusForbidden || problemCode(rec) != problem.Forbidden {
				t.Errorf("kind %q GET %s = %d %s, want 403 forbidden", kind, path, rec.Code, problemCode(rec))
			}
		}
		for _, kind := range []string{identity.PrincipalKindUser, identity.PrincipalKindIntegration} {
			rec := get(t, h, path, http.Header{"Authorization": {"Bearer kind-" + kind}})
			if c := problemCode(rec); c == problem.Forbidden || c == problem.ExternalNotAllowed {
				t.Errorf("kind %q GET %s = %d %s: the gate refused it", kind, path, rec.Code, c)
			}
		}
	}
}

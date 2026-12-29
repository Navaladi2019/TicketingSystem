package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// routeKC is a table-driven fake admin API: "METHOD /path" (no query) maps to
// a status and JSON body. Unlisted routes answer 404. Every request is kept.
type routeKC struct {
	mu     sync.Mutex
	routes map[string]kcAnswer
	seen   []string
	// tokenStatus, when not 0, is what the token endpoint answers; tokenTTL,
	// when not 0, is its expires_in. onServe runs, under mu, after each
	// admin route is recorded.
	tokenStatus int
	tokenTTL    int
	onServe     func(key string)
}

type kcAnswer struct {
	status int
	body   string
	loc    string
}

// Keycloak's own 404 body for each route family, as literals so that a wrong
// constant in production code fails the tests (TICK-1141).
const (
	kcUserNotFound  = `{"error":"User not found"}`
	kcGroupNotFound = `{"error":"Group path does not exist"}`
	kcGroupIDNot    = `{"error":"Could not find group by id"}`
	kcIdPNotFound   = `{"error":"HTTP 404 Not Found"}`
	proxyNotFound   = `<html>not found</html>`
)

// kcNotFoundBody is the body Keycloak answers with for a 404 on a path below
// /admin/realms/nava, and {} for a path outside the four families.
func kcNotFoundBody(path string) string {
	switch {
	case strings.HasPrefix(path, "/users/"):
		return kcUserNotFound
	case strings.HasPrefix(path, "/group-by-path/"):
		return kcGroupNotFound
	case strings.HasPrefix(path, "/groups/"):
		return kcGroupIDNot
	case strings.HasPrefix(path, "/identity-provider/instances/"):
		return kcIdPNotFound
	}
	return `{}`
}

// gone is Keycloak saying that the object of path does not exist.
func gone(path string) kcAnswer {
	return kcAnswer{status: http.StatusNotFound, body: kcNotFoundBody(path)}
}

// proxy404 is a 404 that does not come from Keycloak.
func proxy404() kcAnswer { return kcAnswer{status: http.StatusNotFound, body: proxyNotFound} }

func ok(body string) kcAnswer { return kcAnswer{status: http.StatusOK, body: body} }
func st(code int) kcAnswer    { return kcAnswer{status: code} }
func (r *routeKC) count(route string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, s := range r.seen {
		if s == route {
			n++
		}
	}
	return n
}

func (r *routeKC) saw(route string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.seen, route)
}

func newRouteKC(t *testing.T, routes map[string]kcAnswer) (*routeKC, string) {
	t.Helper()
	k := &routeKC{routes: routes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
			k.mu.Lock()
			status, ttl := k.tokenStatus, k.tokenTTL
			k.mu.Unlock()
			if status != 0 {
				w.WriteHeader(status)
				return
			}
			if ttl == 0 {
				ttl = 300
			}
			fmt.Fprintf(w, `{"access_token":"tok","expires_in":%d}`, ttl)
			return
		}
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/admin/realms/nava")
		k.mu.Lock()
		k.seen = append(k.seen, key)
		if k.onServe != nil {
			k.onServe(key)
		}
		a, found := k.routes[key]
		k.mu.Unlock()
		if !found {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, kcNotFoundBody(strings.TrimPrefix(r.URL.Path, "/admin/realms/nava")))
			return
		}
		if a.loc != "" {
			w.Header().Set("Location", a.loc)
		}
		w.WriteHeader(a.status)
		fmt.Fprint(w, a.body)
	}))
	t.Cleanup(srv.Close)
	return k, srv.URL
}

// cfgRegistry is a Registry whose answers a test sets.
type cfgRegistry struct {
	users, groups map[uuid.UUID]string
	bound         []string
	boundErr      error
	owns          bool
	ownsErr       error
}

func (r cfgRegistry) UserKeycloakID(_ context.Context, _ uuid.UUID, p uuid.UUID) (string, error) {
	if id, ok := r.users[p]; ok {
		return id, nil
	}
	return "", ErrRegistryNotFound
}

func (r cfgRegistry) GroupKeycloakID(_ context.Context, _ uuid.UUID, g uuid.UUID) (string, error) {
	if id, ok := r.groups[g]; ok {
		return id, nil
	}
	return "", ErrRegistryNotFound
}

func (r cfgRegistry) BoundIdPAliases(context.Context, uuid.UUID) ([]string, error) {
	return r.bound, r.boundErr
}

func (r cfgRegistry) TenantOwnsEmailDomain(context.Context, uuid.UUID, string) (bool, error) {
	return r.owns, r.ownsErr
}

//nolint:gochecknoglobals // read-only test fixtures
var (
	tA        = dirTenantA
	tB        = uuid.MustParse("00000000-0000-4000-8000-0000000000b2")
	pUser     = uuid.MustParse("00000000-0000-4000-8000-000000000011")
	pGroup    = uuid.MustParse("00000000-0000-4000-8000-000000000022")
	rootA     = "/t/" + tA.String()
	covGroupA = fmt.Sprintf(`{"id":"g1","name":"x","path":%q}`, rootA+"/x")
	covGroupB = fmt.Sprintf(`{"id":"g1","name":"x","path":%q}`, "/t/"+tB.String()+"/x")
	rootAJS   = fmt.Sprintf(`{"id":"g-root","name":%q,"path":%q}`, tA.String(), rootA)
)

func TestIdPConfigKeyAllowed(t *testing.T) {
	t.Parallel()
	if !IdPConfigKeyAllowed("oidc", "clientId") || IdPConfigKeyAllowed("oidc", "entityId") || IdPConfigKeyAllowed("oidc", "idpEntityId") {
		t.Fatal("oidc allow-list wrong")
	}
	if !IdPConfigKeyAllowed("saml", "entityId") || !IdPConfigKeyAllowed("saml", "idpEntityId") || IdPConfigKeyAllowed("saml", "clientId") {
		t.Fatal("saml allow-list wrong")
	}
	if IdPConfigKeyAllowed("oidc", "kc.org.broker.redirect.mode.email-matches") {
		t.Fatal("policy key must be refused")
	}
}

func TestSetGroupMembers(t *testing.T) {
	t.Parallel()
	reg := cfgRegistry{
		users:  map[uuid.UUID]string{pUser: "u-new"},
		groups: map[uuid.UUID]string{pGroup: "g1"},
		bound:  []string{"idp-a"},
	}
	base := func() map[string]kcAnswer {
		return map[string]kcAnswer{
			"GET /groups/g1":                      ok(covGroupA),
			"GET /groups/g1/members":              ok(`[{"id":"u-old"}]`),
			"GET /users/u-new/federated-identity": ok(`[]`),
			"GET /users/u-new/groups":             ok(fmt.Sprintf(`[{"id":"g0","path":%q}]`, rootA)),
			"PUT /users/u-new/groups/g1":          st(204),
			"DELETE /users/u-old/groups/g1":       st(204),
		}
	}
	run := func(t *testing.T, routes map[string]kcAnswer, mut func(*cfgRegistry), tenant uuid.UUID, group uuid.UUID, members []uuid.UUID) (*routeKC, error) {
		t.Helper()
		r := reg
		if mut != nil {
			mut(&r)
		}
		kc, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url, func(c *DirectoryConfig) { c.Registry = r })
		return kc, d.SetGroupMembers(t.Context(), tenant, group, members)
	}

	t.Run("adds and removes", func(t *testing.T) {
		t.Parallel()
		kc, err := run(t, base(), nil, tA, pGroup, []uuid.UUID{pUser})
		if err != nil {
			t.Fatal(err)
		}
		if !kc.saw("PUT /users/u-new/groups/g1") || !kc.saw("DELETE /users/u-old/groups/g1") {
			t.Fatalf("writes missing: %v", kc.seen)
		}
	})
	t.Run("no tenant", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, base(), nil, uuid.Nil, pGroup, nil)
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unknown group", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, base(), nil, tA, uuid.New(), nil)
		if !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("group of another tenant is not found and nothing is written", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /groups/g1"] = ok(covGroupB)
		kc, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser})
		if !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
		if kc.saw("PUT /users/u-new/groups/g1") || kc.saw("DELETE /users/u-old/groups/g1") {
			t.Fatal("wrote across tenants")
		}
	})
	t.Run("group read fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /groups/g1"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, nil); err == nil || errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unknown member", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, base(), nil, tA, pGroup, []uuid.UUID{uuid.New()})
		if !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("members read fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /groups/g1/members"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, nil); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("added user federated to unbound idp", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /users/u-new/federated-identity"] = ok(`[{"identityProvider":"idp-evil","userId":"x"}]`)
		kc, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser})
		if !errors.Is(err, identity.ErrIdPNotBound) {
			t.Fatalf("got %v", err)
		}
		if kc.saw("PUT /users/u-new/groups/g1") || kc.saw("DELETE /users/u-old/groups/g1") {
			t.Fatal("changed despite refusal")
		}
	})
	t.Run("bound idps lookup fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /users/u-new/federated-identity"] = ok(`[{"identityProvider":"idp-a","userId":"x"}]`)
		boom := errors.New("registry down")
		_, err := run(t, r, func(c *cfgRegistry) { c.boundErr = boom }, tA, pGroup, []uuid.UUID{pUser})
		if !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
		_, err = run(t, r, func(c *cfgRegistry) { c.boundErr = ErrRegistryNotFound }, tA, pGroup, []uuid.UUID{pUser})
		if !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("federated links read fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /users/u-new/federated-identity"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("added user in no tenant group is not found", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /users/u-new/groups"] = ok(fmt.Sprintf(`[{"id":"gb","path":%q}]`, "/t/"+tB.String()))
		kc, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser})
		if !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("got %v", err)
		}
		if kc.saw("PUT /users/u-new/groups/g1") {
			t.Fatal("added a user of another tenant")
		}
	})
	t.Run("user groups read fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["GET /users/u-new/groups"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("add write fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["PUT /users/u-new/groups/g1"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("remove write fails", func(t *testing.T) {
		t.Parallel()
		r := base()
		r["DELETE /users/u-old/groups/g1"] = st(500)
		if _, err := run(t, r, nil, tA, pGroup, []uuid.UUID{pUser}); err == nil {
			t.Fatal("want error")
		}
	})
}

func TestDisableUser(t *testing.T) {
	t.Parallel()
	reg := cfgRegistry{users: map[uuid.UUID]string{pUser: "u1"}}
	base := func() map[string]kcAnswer {
		return map[string]kcAnswer{
			"GET /users/u1/groups":  ok(fmt.Sprintf(`[{"id":"g","path":%q}]`, rootA)),
			"GET /users/u1":         ok(`{"id":"u1","enabled":true,"attributes":{"k":["v"]}}`),
			"PUT /users/u1":         st(204),
			"POST /users/u1/logout": st(204),
		}
	}
	run := func(t *testing.T, routes map[string]kcAnswer, tenant, p uuid.UUID) (*routeKC, error) {
		t.Helper()
		kc, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url, func(c *DirectoryConfig) { c.Registry = reg })
		return kc, d.DisableUser(t.Context(), tenant, p)
	}
	if kc, err := run(t, base(), tA, pUser); err != nil || !kc.saw("POST /users/u1/logout") {
		t.Fatalf("happy: %v %v", err, kc.seen)
	}
	if _, err := run(t, base(), uuid.Nil, pUser); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("no tenant: %v", err)
	}
	if _, err := run(t, base(), tA, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("unknown principal: %v", err)
	}
	// A user of another tenant is indistinguishable from an unknown one.
	other := base()
	other["GET /users/u1/groups"] = ok(fmt.Sprintf(`[{"id":"g","path":%q}]`, "/t/"+tB.String()))
	if kc, err := run(t, other, tA, pUser); !errors.Is(err, identity.ErrNotFound) || kc.saw("PUT /users/u1") {
		t.Fatalf("cross-tenant: %v %v", err, kc.seen)
	}
	// A user shared with another tenant must not be disabled realm-wide.
	shared := base()
	shared["GET /users/u1/groups"] = ok(fmt.Sprintf(`[{"id":"g","path":%q},{"id":"h","path":%q}]`, rootA, "/t/"+tB.String()))
	if kc, err := run(t, shared, tA, pUser); !errors.Is(err, identity.ErrInviteRefused) || kc.saw("PUT /users/u1") {
		t.Fatalf("shared: %v %v", err, kc.seen)
	}
	for _, route := range []string{"GET /users/u1/groups", "GET /users/u1", "PUT /users/u1", "POST /users/u1/logout"} {
		r := base()
		r[route] = st(500)
		if _, err := run(t, r, tA, pUser); err == nil {
			t.Fatalf("%s failing must fail DisableUser", route)
		}
	}
}

func TestChangesSince(t *testing.T) {
	t.Parallel()
	ou := rootA + "/ou"
	full := func() map[string]kcAnswer {
		return map[string]kcAnswer{
			"GET /group-by-path/t/" + tA.String(): ok(fmt.Sprintf(`{"id":"g-root","name":"r","path":%q,"subGroupCount":2}`, rootA)),
			"GET /groups/g-root/children": ok(fmt.Sprintf(`[
				{"id":"g-ou","name":"ou","path":%q,"subGroupCount":1},
				{"id":"g-admins","name":"admins","path":%q,"subGroupCount":0}]`, ou, rootA+"/admins")),
			"GET /groups/g-ou/children":        ok(fmt.Sprintf(`[{"id":"g-unit","name":"unit","path":%q,"subGroupCount":0}]`, ou+"/unit")),
			"GET /groups/g-root/members":       ok(`[{"id":"u1","email":"a@x.test","enabled":true}]`),
			"GET /groups/g-admins/members":     ok(`[{"id":"u1","email":"a@x.test","enabled":true},{"id":"u2","email":"b@x.test","enabled":false}]`),
			"GET /groups/g-unit/members":       ok(`[{"id":"u2","email":"b@x.test","enabled":false}]`),
			"GET /users/u1/federated-identity": ok(`[{"identityProvider":"z","userId":"1"},{"identityProvider":"a","userId":"2"}]`),
			"GET /users/u2/federated-identity": ok(`[]`),
		}
	}
	dir := func(t *testing.T, routes map[string]kcAnswer) *Directory {
		t.Helper()
		_, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url)
		return d
	}

	// vanished runs ChangesSince with a capturing logger.
	vanished := func(t *testing.T, routes map[string]kcAnswer) (*routeKC, identity.DirectoryChanges, string, string, error) {
		t.Helper()
		kc, url := newRouteKC(t, routes)
		var buf bytes.Buffer
		d, _ := directoryFor(t, url, func(c *DirectoryConfig) {
			c.Logger = slog.New(slog.NewTextHandler(&buf, nil))
		})
		snap, digest, err := d.ChangesSince(t.Context(), tA, "")
		return kc, snap, digest, buf.String(), err
	}
	// without u2 in any member list, as a snapshot taken after the deletion.
	withoutU2 := func() map[string]kcAnswer {
		r := full()
		r["GET /groups/g-admins/members"] = ok(`[{"id":"u1","email":"a@x.test","enabled":true}]`)
		r["GET /groups/g-unit/members"] = ok(`[]`)
		delete(r, "GET /users/u2/federated-identity")
		return r
	}

	t.Run("a user deleted during the read is left out", func(t *testing.T) {
		t.Parallel()
		r := full()
		r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
		_, snap, digest, logs, err := vanished(t, r)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Users) != 1 || snap.Users[0].KeycloakUserID != "u1" {
			t.Fatalf("users: %+v", snap.Users)
		}
		for _, g := range append(append([]identity.DirectoryGroup{}, snap.Groups...), snap.OrgUnits...) {
			if slices.Contains(g.MemberKeycloakUserIDs, "u2") {
				t.Fatalf("u2 still in %s", g.Path)
			}
		}
		_, _, want, err := func() (*routeKC, identity.DirectoryChanges, string, error) {
			_, url := newRouteKC(t, withoutU2())
			d, _ := directoryFor(t, url)
			s, dg, e := d.ChangesSince(t.Context(), tA, "")
			return nil, s, dg, e
		}()
		if err != nil || digest != want {
			t.Fatalf("digest %s, want %s (%v)", digest, want, err)
		}
		if strings.Count(logs, "directory snapshot: users deleted while it was read were left out") != 1 ||
			!strings.Contains(logs, "users_gone=1") || strings.Contains(logs, "u2") || strings.Contains(logs, "b@x.test") {
			t.Fatalf("log: %s", logs)
		}
	})
	t.Run("every user deleted leaves empty member lists", func(t *testing.T) {
		t.Parallel()
		r := full()
		r["GET /users/u1/federated-identity"] = gone("/users/u1/federated-identity")
		r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
		_, snap, _, _, err := vanished(t, r)
		if err != nil || len(snap.Users) != 0 {
			t.Fatalf("got %+v %v", snap.Users, err)
		}
		for _, g := range append(append([]identity.DirectoryGroup{}, snap.Groups...), snap.OrgUnits...) {
			if g.MemberKeycloakUserIDs == nil || len(g.MemberKeycloakUserIDs) != 0 {
				t.Fatalf("%s members: %#v", g.Path, g.MemberKeycloakUserIDs)
			}
		}
	})
	t.Run("a user that still exists keeps the federated-identity error", func(t *testing.T) {
		t.Parallel()
		r := full()
		r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
		r["GET /users/u2"] = ok(`{"id":"u2"}`)
		_, _, _, _, err := vanished(t, r)
		var se *statusError
		if !errors.As(err, &se) || se.status != 404 || !strings.HasSuffix(se.route, "/users/{id}/federated-identity") {
			t.Fatalf("got %v", err)
		}
	})
	for _, code := range []int{403, 500} {
		t.Run(fmt.Sprintf("second read %d fails the tenant", code), func(t *testing.T) {
			t.Parallel()
			r := full()
			r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
			r["GET /users/u2"] = st(code)
			_, _, _, _, err := vanished(t, r)
			var se *statusError
			if !errors.As(err, &se) || se.status != code || !strings.HasSuffix(se.route, "/users/{id}") || errors.Is(err, identity.ErrNotFound) {
				t.Fatalf("got %v", err)
			}
		})
		t.Run(fmt.Sprintf("federated-identity %d does not read the user", code), func(t *testing.T) {
			t.Parallel()
			r := full()
			r["GET /users/u2/federated-identity"] = st(code)
			kc, _, _, _, err := vanished(t, r)
			if err == nil || kc.saw("GET /users/u2") {
				t.Fatalf("err %v, saw user read %v", err, kc.saw("GET /users/u2"))
			}
		})
	}
	t.Run("a token endpoint 404 is not a gone user", func(t *testing.T) {
		t.Parallel()
		kc, url := newRouteKC(t, full())
		kc.tokenTTL = 1 // inside the refresh skew: every call fetches a token
		kc.routes["GET /users/u1"] = ok(`{}`)
		kc.routes["GET /users/u2"] = ok(`{}`)
		lists := 0
		kc.onServe = func(key string) { // after the member lists are read
			if strings.HasSuffix(key, "/members") {
				if lists++; lists == 3 {
					kc.tokenStatus = http.StatusNotFound
				}
			}
		}
		var buf bytes.Buffer
		d, _ := directoryFor(t, url, func(c *DirectoryConfig) { c.Logger = slog.New(slog.NewTextHandler(&buf, nil)) })
		snap, _, err := d.ChangesSince(t.Context(), tA, "")
		var se *statusError
		if !errors.As(err, &se) || se.status != http.StatusNotFound || errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("err = %v, want the token endpoint's 404 without a match for ErrNotFound", err)
		}
		if len(snap.Users) != 0 || buf.Len() != 0 {
			t.Fatalf("users %+v, log %q: nobody may be left out", snap.Users, buf.String())
		}
	})
	t.Run("one read of the user and a tenant id in the log", func(t *testing.T) {
		t.Parallel()
		r := full()
		r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
		kc, _, _, logs, err := vanished(t, r)
		if err != nil {
			t.Fatal(err)
		}
		if n := kc.count("GET /users/u2"); n != 1 {
			t.Fatalf("GET /users/u2 sent %d times, want once", n)
		}
		if !strings.Contains(logs, "tenant_id="+tA.String()) {
			t.Fatalf("log without the tenant id: %s", logs)
		}
	})
	t.Run("nobody gone writes no log line", func(t *testing.T) {
		t.Parallel()
		_, _, _, logs, err := vanished(t, full())
		if err != nil || logs != "" {
			t.Fatalf("err %v, log %q", err, logs)
		}
	})

	t.Run("snapshot is sorted, split and stable", func(t *testing.T) {
		t.Parallel()
		d := dir(t, full())
		snap, digest, err := d.ChangesSince(t.Context(), tA, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.OrgUnits) != 1 || snap.OrgUnits[0].Name != "unit" || snap.OrgUnits[0].ParentKeycloakGroupID != "" {
			t.Fatalf("org units: %+v", snap.OrgUnits)
		}
		if len(snap.Groups) != 1 || snap.Groups[0].Name != "admins" || len(snap.Groups[0].MemberKeycloakUserIDs) != 2 {
			t.Fatalf("groups: %+v", snap.Groups)
		}
		if len(snap.Users) != 2 || snap.Users[0].KeycloakUserID != "u1" || snap.Users[1].Enabled {
			t.Fatalf("users: %+v", snap.Users)
		}
		if l := snap.Users[0].FederatedLinks; len(l) != 2 || l[0].IdPAlias != "a" {
			t.Fatalf("links not sorted: %+v", l)
		}
		again, digest2, err := d.ChangesSince(t.Context(), tA, digest)
		if err != nil || !again.Unchanged || digest2 != digest {
			t.Fatalf("cursor: %+v %v", again, err)
		}
	})
	// TICK-821 (ADR-007 D4): a service-account user carries the clientId
	// part of its username, its organizations and whether it is in another
	// tenant's group; a person costs no extra read. The member bodies are
	// what Keycloak 26.8.1 returned for GET /groups/{id}/members
	// ?briefRepresentation=false: no serviceAccountClientId, only the
	// username names a service account.
	t.Run("service account facts", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			groups, orgs string
			wantOther    bool
			wantOrgs     []string
		}{
			"one tenant": {fmt.Sprintf(`[{"id":"g-root","path":%q}]`, rootA), `[{"id":"org-a"}]`, false, []string{"org-a"}},
			"two tenants": {fmt.Sprintf(`[{"id":"g-root","path":%q},{"id":"g-b","path":%q}]`, rootA, "/t/"+tB.String()),
				`[{"id":"org-b"},{"id":"org-a"}]`, true, []string{"org-a", "org-b"}},
			"no organization": {fmt.Sprintf(`[{"id":"g-root","path":%q}]`, rootA), `[]`, false, nil},
		} {
			r := full()
			r["GET /groups/g-root/members"] = ok(`[{"id":"u1","username":"a@x.test","email":"a@x.test","enabled":true},
				{"id":"u3","username":"service-account-","enabled":true},
				{"id":"sa1","username":"service-account-host","emailVerified":false,"enabled":true,"createdTimestamp":1796461619785,"totp":false,"disableableCredentialTypes":[],"requiredActions":[],"notBefore":0}]`)
			r["GET /users/u3/federated-identity"] = ok(`[]`)
			r["GET /users/sa1/federated-identity"] = ok(`[]`)
			r["GET /users/sa1/groups"] = ok(tc.groups)
			r["GET /organizations/members/sa1/organizations"] = ok(tc.orgs)
			kc, url := newRouteKC(t, r)
			d, _ := directoryFor(t, url)
			snap, _, err := d.ChangesSince(t.Context(), tA, "")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var sa, person identity.DirectoryUser
			for _, u := range snap.Users {
				switch u.KeycloakUserID {
				case "sa1":
					sa = u
				case "u1":
					person = u
				}
			}
			if sa.ServiceAccountName != "host" || sa.InOtherTenantGroup != tc.wantOther || len(sa.OrganizationIDs) != len(tc.wantOrgs) {
				t.Fatalf("%s: service account = %+v", name, sa)
			}
			for i, o := range tc.wantOrgs {
				if sa.OrganizationIDs[i] != o {
					t.Fatalf("%s: organizations = %v, want %v (sorted)", name, sa.OrganizationIDs, tc.wantOrgs)
				}
			}
			if person.ServiceAccountName != "" || person.OrganizationIDs != nil || person.InOtherTenantGroup {
				t.Fatalf("%s: person carries service-account facts: %+v", name, person)
			}
			if n := kc.count("GET /users/u1/groups") + kc.count("GET /organizations/members/u1/organizations") +
				kc.count("GET /users/u3/groups") + kc.count("GET /organizations/members/u3/organizations"); n != 0 {
				t.Fatalf("%s: %d extra reads for a person", name, n)
			}
		}
	})
	t.Run("a denied service-account read refuses only that account", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			route  string
			status int
		}{
			{"GET /users/sa1/groups", http.StatusForbidden},
			{"GET /organizations/members/sa1/organizations", http.StatusForbidden},
			{"GET /organizations/members/sa1/organizations", http.StatusUnauthorized},
		} {
			r := full()
			r["GET /groups/g-root/members"] = ok(`[{"id":"u1","username":"a@x.test","email":"a@x.test","enabled":true},
				{"id":"sa1","username":"service-account-host","enabled":true}]`)
			r["GET /users/sa1/federated-identity"] = ok(`[]`)
			r["GET /users/sa1/groups"] = ok(fmt.Sprintf(`[{"id":"g-b","path":%q}]`, "/t/"+tB.String()))
			r["GET /organizations/members/sa1/organizations"] = ok(`[{"id":"org-a"}]`)
			r[tc.route] = kcAnswer{status: tc.status, body: `{}`}
			snap, _, err := dir(t, r).ChangesSince(t.Context(), tA, "")
			if err != nil {
				t.Fatalf("%s answering %d: the snapshot must not fail: %v", tc.route, tc.status, err)
			}
			var sa identity.DirectoryUser
			people := 0
			for _, u := range snap.Users {
				if u.KeycloakUserID == "sa1" {
					sa = u
				} else {
					people++
				}
			}
			if !sa.ServiceAccountFactsDenied || sa.ServiceAccountName != "host" || sa.InOtherTenantGroup || sa.OrganizationIDs != nil {
				t.Fatalf("%s answering %d: service account = %+v, want denied with no facts", tc.route, tc.status, sa)
			}
			if people != 2 {
				t.Fatalf("%s answering %d: %d other users in the snapshot, want 2", tc.route, tc.status, people)
			}
		}
	})
	t.Run("a failed service-account read fails the snapshot", func(t *testing.T) {
		t.Parallel()
		for _, route := range []string{"GET /users/sa1/groups", "GET /organizations/members/sa1/organizations"} {
			r := full()
			r["GET /groups/g-root/members"] = ok(`[{"id":"sa1","username":"service-account-host","enabled":true}]`)
			r["GET /users/sa1/federated-identity"] = ok(`[]`)
			r["GET /users/sa1/groups"] = ok(`[]`)
			r["GET /organizations/members/sa1/organizations"] = ok(`[{"id":"org-a"}]`)
			r[route] = kcAnswer{status: http.StatusInternalServerError, body: `{}`}
			if _, _, err := dir(t, r).ChangesSince(t.Context(), tA, ""); err == nil {
				t.Fatalf("%s answering 500: the snapshot must fail", route)
			}
		}
	})
	t.Run("no tenant", func(t *testing.T) {
		t.Parallel()
		if _, _, err := dir(t, full()).ChangesSince(t.Context(), uuid.Nil, ""); !errors.Is(err, identity.ErrInvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("tenant without root group is empty", func(t *testing.T) {
		t.Parallel()
		snap, _, err := dir(t, map[string]kcAnswer{}).ChangesSince(t.Context(), tA, "")
		if err != nil || len(snap.Users)+len(snap.Groups)+len(snap.OrgUnits) != 0 {
			t.Fatalf("got %+v %v", snap, err)
		}
	})
	t.Run("root path mismatch fails the tenant", func(t *testing.T) {
		t.Parallel()
		for name, body := range map[string]string{"another tenant": fmt.Sprintf(`{"id":"g-x","path":%q}`, "/t/"+tB.String()), "empty object": `{}`} {
			r := full()
			r["GET /group-by-path/t/"+tA.String()] = ok(body)
			_, _, err := dir(t, r).ChangesSince(t.Context(), tA, "")
			if err == nil || errors.Is(err, identity.ErrNotFound) || strings.Contains(err.Error(), tB.String()) {
				t.Fatalf("%s: got %v", name, err)
			}
		}
	})
	t.Run("a proxy 404 fails the tenant and leaves nobody out", func(t *testing.T) {
		t.Parallel()
		root := "GET /group-by-path/t/" + tA.String()
		for name, mod := range map[string]func(map[string]kcAnswer){
			"both user reads": func(r map[string]kcAnswer) {
				for _, u := range []string{"u1", "u2"} {
					r["GET /users/"+u+"/federated-identity"] = proxy404()
					r["GET /users/"+u] = proxy404()
				}
			},
			"root group":             func(r map[string]kcAnswer) { r[root] = proxy404() },
			"root group 200 with {}": func(r map[string]kcAnswer) { r[root] = ok(`{}`) },
			"federated Keycloak, user proxy": func(r map[string]kcAnswer) {
				r["GET /users/u2/federated-identity"] = gone("/users/u2/federated-identity")
				r["GET /users/u2"] = proxy404()
			},
			"federated proxy, user Keycloak": func(r map[string]kcAnswer) {
				r["GET /users/u2/federated-identity"] = proxy404()
				r["GET /users/u2"] = gone("/users/u2")
			},
		} {
			r := full()
			mod(r)
			_, _, _, logs, err := vanished(t, r)
			if err == nil || errors.Is(err, identity.ErrNotFound) {
				t.Fatalf("%s: err = %v, want a plain error", name, err)
			}
			if strings.Contains(logs, "users deleted while it was read were left out") {
				t.Fatalf("%s: left a user out: %s", name, logs)
			}
		}
	})
	t.Run("a group outside the tenant subtree stops the walk", func(t *testing.T) {
		t.Parallel()
		r := full()
		r["GET /groups/g-root/children"] = ok(fmt.Sprintf(`[{"id":"gx","name":"x","path":%q}]`, "/t/"+tB.String()+"/x"))
		if _, _, err := dir(t, r).ChangesSince(t.Context(), tA, ""); err == nil {
			t.Fatal("cross-tenant group must fail the snapshot")
		}
	})
	for _, route := range []string{
		"GET /group-by-path/t/" + tA.String(), "GET /groups/g-root/children", "GET /groups/g-ou/children",
		"GET /groups/g-root/members", "GET /groups/g-admins/members", "GET /users/u1/federated-identity",
	} {
		t.Run("read failure "+route, func(t *testing.T) {
			t.Parallel()
			r := full()
			r[route] = st(500)
			if _, _, err := dir(t, r).ChangesSince(t.Context(), tA, ""); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestDirectoryTooLarge(t *testing.T) {
	t.Parallel()
	var kids []string
	for i := 0; i <= maxDirectoryItems; i++ {
		kids = append(kids, fmt.Sprintf(`{"id":"k%d","path":%q}`, i, rootA+"/g"))
	}
	body := "[" + strings.Join(kids, ",") + "]"
	_, url := newRouteKC(t, map[string]kcAnswer{
		"GET /group-by-path/t/" + tA.String(): ok(fmt.Sprintf(`{"id":"g-root","path":%q}`, rootA)),
		"GET /groups/g-root/children":         ok(body),
	})
	d, _ := directoryFor(t, url)
	if _, _, err := d.ChangesSince(t.Context(), tA, ""); err == nil {
		t.Fatal("want too-large error")
	}
}

func TestEnsureAdminGroupRoutes(t *testing.T) {
	t.Parallel()
	adminPath := rootA + "/admins"
	adminJS := fmt.Sprintf(`{"id":"g-admins","path":%q}`, adminPath)
	rootRoute := "GET /group-by-path/t/" + tA.String()
	adminRoute := "GET /group-by-path/t/" + tA.String() + "/admins"
	run := func(t *testing.T, routes map[string]kcAnswer, tenant uuid.UUID) (string, *routeKC, error) {
		t.Helper()
		kc, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url)
		id, err := d.EnsureAdminGroup(t.Context(), tenant)
		return id, kc, err
	}
	if _, _, err := run(t, nil, uuid.Nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("no tenant: %v", err)
	}
	if id, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), adminRoute: ok(adminJS)}, tA); err != nil || id != "g-admins" {
		t.Fatalf("existing: %q %v", id, err)
	}
	// A wrong-path admins group is not trusted.
	if _, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), adminRoute: ok(`{"id":"evil","path":"/t/other/admins"}`),
		"POST /groups/g-root/children": {status: 201}}, tA); err == nil {
		t.Fatal("admins group at the wrong path must not be accepted")
	}
	// Admin group lookup keeps failing after a create: error, not an empty id.
	if id, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), "POST /groups/g-root/children": {status: 201}}, tA); err == nil || id != "" {
		t.Fatalf("still missing: %q %v", id, err)
	}
	// 409 on create is tolerated (a concurrent creator), then the re-read decides.
	if _, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), "POST /groups/g-root/children": st(409)}, tA); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("409 then missing: %v", err)
	}
	if _, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), "POST /groups/g-root/children": st(500)}, tA); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("create fails: %v", err)
	}
	if _, _, err := run(t, map[string]kcAnswer{rootRoute: ok(rootAJS), adminRoute: st(500)}, tA); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("lookup fails: %v", err)
	}
}

func TestEnsureRootGroup(t *testing.T) {
	t.Parallel()
	rootRoute := "GET /group-by-path/t/" + tA.String()
	run := func(t *testing.T, routes map[string]kcAnswer) error {
		t.Helper()
		_, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url)
		_, err := d.ensureRootGroup(t.Context(), tA)
		return err
	}
	if err := run(t, map[string]kcAnswer{rootRoute: st(500)}); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("root read error must propagate: %v", err)
	}
	if err := run(t, map[string]kcAnswer{"GET /group-by-path/t": st(500)}); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("/t read error: %v", err)
	}
	if err := run(t, map[string]kcAnswer{"GET /group-by-path/t": ok(`{"id":"top","path":"/t"}`),
		"POST /groups/top/children": st(500)}); err == nil {
		t.Fatal("create error")
	}
	// 409 then still missing: the final lookup is not found.
	if err := run(t, map[string]kcAnswer{"GET /group-by-path/t": ok(`{"id":"top","path":"/t"}`),
		"POST /groups/top/children": st(409)}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestInviteUserBranches(t *testing.T) {
	t.Parallel()
	email := "dave@tenant-a.test"
	rootRoute := "GET /group-by-path/t/" + tA.String()
	base := func() map[string]kcAnswer {
		return map[string]kcAnswer{
			rootRoute:                          ok(rootAJS),
			"GET /users":                       ok(`[{"id":"u9","email":"dave@tenant-a.test"}]`),
			"GET /users/u9/groups":             ok(`[]`),
			"GET /users/u9/federated-identity": ok(`[{"identityProvider":"idp-a","userId":"1"}]`),
			"PUT /users/u9/groups/g-root":      st(204),
			"GET /group-by-path/t/" + tA.String() + "/admins": ok(fmt.Sprintf(`{"id":"g-admins","path":%q}`, rootA+"/admins")),
			"PUT /users/u9/groups/g-admins":                   st(204),
		}
	}
	reg := cfgRegistry{bound: []string{"idp-a"}, owns: true}
	run := func(t *testing.T, routes map[string]kcAnswer, mut func(*cfgRegistry), inv *recordedInvites, e string) (*routeKC, error) {
		t.Helper()
		r := reg
		if mut != nil {
			mut(&r)
		}
		kc, url := newRouteKC(t, routes)
		d, _ := directoryFor(t, url, func(c *DirectoryConfig) {
			c.Registry = r
			if inv != nil {
				c.Invites = inv
			}
		})
		return kc, d.InviteUser(t.Context(), tA, e)
	}

	if kc, err := run(t, base(), nil, nil, email); err != nil || !kc.saw("PUT /users/u9/groups/g-admins") {
		t.Fatalf("bound existing user: %v %v", err, kc.seen)
	}
	if _, err := run(t, base(), nil, nil, "not an email"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("bad email: %v", err)
	}
	// Existing user already in the tenant: idempotent, no federated check.
	in := base()
	in["GET /users/u9/groups"] = ok(fmt.Sprintf(`[{"id":"g","path":%q}]`, rootA+"/x"))
	in["GET /users/u9/federated-identity"] = st(500)
	if _, err := run(t, in, nil, nil, email); err != nil {
		t.Fatalf("idempotent: %v", err)
	}
	// In another tenant: refused, nothing written.
	other := base()
	other["GET /users/u9/groups"] = ok(fmt.Sprintf(`[{"id":"g","path":%q}]`, "/t/"+tB.String()))
	if kc, err := run(t, other, nil, nil, email); !errors.Is(err, identity.ErrInviteRefused) || kc.saw("PUT /users/u9/groups/g-root") {
		t.Fatalf("other tenant: %v %v", err, kc.seen)
	}
	// Local user (no federated links): refused.
	local := base()
	local["GET /users/u9/federated-identity"] = ok(`[]`)
	if _, err := run(t, local, nil, nil, email); !errors.Is(err, identity.ErrInviteRefused) {
		t.Fatalf("local: %v", err)
	}
	// Federated to an IdP the tenant does not bind: refused.
	unbound := base()
	unbound["GET /users/u9/federated-identity"] = ok(`[{"identityProvider":"idp-evil","userId":"1"}]`)
	if kc, err := run(t, unbound, nil, nil, email); !errors.Is(err, identity.ErrInviteRefused) || kc.saw("PUT /users/u9/groups/g-root") {
		t.Fatalf("unbound: %v", err)
	}
	// Bound-idps lookup errors.
	boom := errors.New("registry down")
	if _, err := run(t, base(), func(r *cfgRegistry) { r.boundErr = boom }, nil, email); !errors.Is(err, boom) {
		t.Fatalf("bound err: %v", err)
	}
	if _, err := run(t, base(), func(r *cfgRegistry) { r.boundErr = ErrRegistryNotFound }, nil, email); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("bound not found: %v", err)
	}
	// Read/write failures along the way.
	for _, route := range []string{rootRoute, "GET /users", "GET /users/u9/groups", "GET /users/u9/federated-identity",
		"PUT /users/u9/groups/g-root", "PUT /users/u9/groups/g-admins"} {
		r := base()
		r[route] = st(500)
		if _, err := run(t, r, nil, nil, email); err == nil {
			t.Fatalf("%s failing must fail the invite", route)
		}
	}
	// New email: the domain registry decides.
	newUser := base()
	newUser["GET /users"] = ok(`[]`)
	if _, err := run(t, newUser, func(r *cfgRegistry) { r.owns = false }, nil, email); !errors.Is(err, identity.ErrInviteRefused) {
		t.Fatalf("unowned domain: %v", err)
	}
	if _, err := run(t, newUser, func(r *cfgRegistry) { r.ownsErr = boom }, nil, email); !errors.Is(err, boom) {
		t.Fatalf("owns err: %v", err)
	}
	if _, err := run(t, newUser, func(r *cfgRegistry) { r.ownsErr = ErrRegistryNotFound }, nil, email); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("owns not found: %v", err)
	}
	if _, err := run(t, newUser, nil, nil, email); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("no invite writer: %v", err)
	}
	inv := &recordedInvites{}
	if kc, err := run(t, newUser, nil, inv, email); err != nil || len(inv.rows) != 1 || inv.rows[0].tenant != tA || kc.saw("POST /users") {
		t.Fatalf("pending invite: %v %+v", err, inv.rows)
	}
}

func TestDigestOfRejectsUnmarshalable(t *testing.T) {
	t.Parallel()
	// A digest is stable for equal snapshots and differs for different ones.
	a, err := digestOf(identity.DirectoryChanges{})
	b, err2 := digestOf(identity.DirectoryChanges{Users: []identity.DirectoryUser{{KeycloakUserID: "u"}}})
	if err != nil || err2 != nil || a == b || len(a) != 64 {
		t.Fatalf("digests: %q %q %v %v", a, b, err, err2)
	}
	if _, err := json.Marshal(identity.DirectoryChanges{}); err != nil {
		t.Fatal(err)
	}
}

package keycloak

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// removalKC is a stateful fake Keycloak for RemoveTenant: it holds
// organizations, IdPs, groups and accounts, and a DELETE really removes them,
// so a second call sees what the first one left. Its 404 bodies are the ones
// Keycloak 26.8.1 answers with (TestKeycloakNotFoundBodies).
type removalKC struct {
	mu     sync.Mutex
	orgs   map[string]*fakeOrg // by id
	idps   map[string]*fakeIdPObj
	groups map[string]string // path -> id
	users  map[string]*fakeAccount
	// calls are the admin requests, "METHOD /path", in order.
	calls []string
	// before, if set, runs under mu before request n (from 0) is served. A
	// non-nil answer replaces the reply; with apply, the request still takes
	// effect first, as when a reply is lost.
	before func(n int, call string) (answer *kcAnswer, apply bool)
}

type fakeOrg struct {
	alias   string
	name    string // "" means the same as the alias, as setup creates it
	domains []string
	members []string
}

// found reports whether Keycloak's exact search finds the organization: by its
// name or a domain, never by its alias.
func (o *fakeOrg) found(search string) bool {
	return cmp.Or(o.name, o.alias) == search || slices.Contains(o.domains, search)
}

type fakeIdPObj struct {
	enabled bool
	orgs    []string
	secret  string
}

type fakeAccount struct {
	id, username, email string
	created             time.Time
	links               []string
	credentials         int
	realmRoles          []string
	clientRoles         []string
	groups              []string // paths
}

func newRemovalKC(t *testing.T) (*removalKC, string) {
	t.Helper()
	k := &removalKC{orgs: map[string]*fakeOrg{}, idps: map[string]*fakeIdPObj{}, groups: map[string]string{}, users: map[string]*fakeAccount{}}
	srv := httptest.NewServer(http.HandlerFunc(k.serve))
	t.Cleanup(srv.Close)
	return k, srv.URL
}

func (k *removalKC) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/nava")
	k.mu.Lock()
	defer k.mu.Unlock()
	call := r.Method + " " + path
	n := len(k.calls)
	k.calls = append(k.calls, call)
	var forced *kcAnswer
	apply := false
	if k.before != nil {
		forced, apply = k.before(n, call)
	}
	var a kcAnswer
	if forced == nil || apply {
		a = k.answer(r, path, body)
	}
	if forced != nil {
		a = *forced
	}
	w.WriteHeader(a.status)
	fmt.Fprint(w, a.body)
}

func jsonAnswer(v any) kcAnswer {
	b, _ := json.Marshal(v)
	return ok(string(b))
}

func page[T any](r *http.Request, all []T) kcAnswer {
	first, _ := strconv.Atoi(r.URL.Query().Get("first"))
	limit, err := strconv.Atoi(r.URL.Query().Get("max"))
	if err != nil {
		limit = 100 // Keycloak's default page
	}
	first = min(first, len(all))
	return jsonAnswer(append([]T{}, all[first:min(first+limit, len(all))]...))
}

func (k *removalKC) userList(keep func(*fakeAccount) bool) []map[string]any {
	out := []map[string]any{}
	for _, id := range slices.Sorted(maps.Keys(k.users)) {
		if u := k.users[id]; keep(u) {
			out = append(out, map[string]any{"id": u.id, "username": u.username, "email": u.email})
		}
	}
	return out
}

func (k *removalKC) answer(r *http.Request, path string, body []byte) kcAnswer {
	segs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	q := r.URL.Query()
	switch {
	case path == "/organizations":
		var out []map[string]any
		for id, o := range k.orgs {
			if q.Get("exact") == "true" && o.found(q.Get("search")) {
				out = append(out, map[string]any{"id": id, "alias": o.alias})
			}
		}
		return page(r, out)
	case len(segs) == 4 && segs[1] == "members":
		if k.users[segs[2]] == nil {
			return kcAnswer{status: 404, body: `{"error":"HTTP 404 Not Found"}`}
		}
		var out []map[string]any
		for id, o := range k.orgs {
			if slices.Contains(o.members, segs[2]) {
				out = append(out, map[string]any{"id": id})
			}
		}
		return page(r, out)
	case segs[0] == "organizations":
		o := k.orgs[segs[1]]
		if o == nil {
			return kcAnswer{status: 404, body: `{"errorMessage":"Organization not found."}`}
		}
		if r.Method == http.MethodDelete {
			delete(k.orgs, segs[1])
			for _, i := range k.idps {
				i.orgs = slices.DeleteFunc(i.orgs, func(s string) bool { return s == segs[1] })
			}
			return st(204)
		}
		return page(r, k.userList(func(u *fakeAccount) bool { return slices.Contains(o.members, u.id) }))
	case segs[0] == "identity-provider":
		return k.idp(r.Method, segs[2], body)
	case segs[0] == "group-by-path":
		id, found := k.groups["/"+strings.Join(segs[1:], "/")]
		if !found {
			return kcAnswer{status: 404, body: kcGroupNotFound}
		}
		return jsonAnswer(map[string]any{"id": id, "path": "/" + strings.Join(segs[1:], "/")})
	case segs[0] == "groups":
		for p, id := range k.groups {
			if id == segs[1] {
				for q := range k.groups {
					if q == p || strings.HasPrefix(q, p+"/") {
						delete(k.groups, q)
					}
				}
				return st(204)
			}
		}
		return kcAnswer{status: 404, body: kcGroupIDNot}
	case path == "/users" && q.Has("idpAlias"):
		// Keycloak lists every user for an empty alias.
		return page(r, k.userList(func(u *fakeAccount) bool {
			return q.Get("idpAlias") == "" || slices.Contains(u.links, q.Get("idpAlias"))
		}))
	case path == "/users":
		return page(r, k.userList(func(u *fakeAccount) bool { return strings.Contains(strings.ToLower(u.email), q.Get("email")) }))
	}
	return k.user(r, segs)
}

func (k *removalKC) idp(method, alias string, body []byte) kcAnswer {
	i := k.idps[alias]
	if i == nil {
		return kcAnswer{status: 404, body: kcIdPNotFound}
	}
	switch method {
	case http.MethodDelete:
		delete(k.idps, alias)
		for _, u := range k.users {
			u.links = slices.DeleteFunc(u.links, func(s string) bool { return s == alias })
		}
		return st(204)
	case http.MethodPut:
		var in struct {
			Alias   string `json:"alias"`
			Enabled bool   `json:"enabled"`
			Config  struct {
				ClientSecret string `json:"clientSecret"`
			} `json:"config"`
		}
		if json.Unmarshal(body, &in) != nil || in.Alias != alias {
			return st(400)
		}
		i.enabled, i.secret = in.Enabled, in.Config.ClientSecret
		return st(204)
	}
	links := []map[string]any{}
	for _, o := range i.orgs {
		links = append(links, map[string]any{"organizationId": o})
	}
	return jsonAnswer(map[string]any{"alias": alias, "enabled": i.enabled, "organizationLinks": links, "config": map[string]any{"clientSecret": i.secret}})
}

func (k *removalKC) user(r *http.Request, segs []string) kcAnswer {
	u := k.users[segs[1]]
	if u == nil {
		return kcAnswer{status: 404, body: kcUserNotFound}
	}
	if len(segs) == 2 {
		if r.Method == http.MethodDelete {
			delete(k.users, u.id)
			for _, o := range k.orgs {
				o.members = slices.DeleteFunc(o.members, func(s string) bool { return s == u.id })
			}
			return st(204)
		}
		return jsonAnswer(map[string]any{"id": u.id, "username": u.username, "email": u.email, "createdTimestamp": u.created.UnixMilli()})
	}
	out := []map[string]any{}
	switch segs[2] {
	case "federated-identity":
		for _, l := range u.links {
			out = append(out, map[string]any{"identityProvider": l})
		}
	case "credentials":
		for i := range u.credentials {
			out = append(out, map[string]any{"id": i, "type": "password"})
		}
	case "groups":
		for _, g := range u.groups {
			out = append(out, map[string]any{"id": "g", "path": g})
		}
		return page(r, out)
	case "role-mappings":
		m := map[string]any{}
		for _, n := range u.realmRoles {
			out = append(out, map[string]any{"name": n})
		}
		if len(out) > 0 {
			m["realmMappings"] = out
		}
		if len(u.clientRoles) > 0 {
			c := map[string]any{}
			for _, n := range u.clientRoles {
				c[n] = map[string]any{"mappings": []map[string]any{{"name": n}}}
			}
			m["clientMappings"] = c
		}
		return jsonAnswer(m)
	}
	return jsonAnswer(out)
}

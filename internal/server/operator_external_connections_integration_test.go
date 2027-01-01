//go:build integration

// TICK-1639 (S71 P17-14a; ADR-017 D11, E2-2, E3-2, E3-5, E3-6, E3-8): the
// operator connects a company's sign-in system to a tenant's support page, as
// nava_onboard, in the tenant's own transaction; the tenant's administrator
// sees the list.

package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	connectionsPath = "/api/v1/operator/external-connections"
	personalIssuer  = "https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"
)

type connectionBody struct {
	ID              string  `json:"id"`
	TenantID        string  `json:"tenant_id"`
	Label           string  `json:"label"`
	CustomerID      *string `json:"customer_id"`
	Issuer          string  `json:"issuer"`
	ClientID        string  `json:"client_id"`
	ClientSecretRef *string `json:"client_secret_ref"`
	Listed          bool    `json:"listed"`
	Enabled         bool    `json:"enabled"`
	SSOOnly         bool    `json:"sso_only"`
	AdmitsNewPeople *bool   `json:"admits_new_people"`
	CallbackURL     *string `json:"callback_url"`
	Version         int64   `json:"version"`
	CreatedAt       string  `json:"created_at"`
}

// hostTable is a Resolver that knows its hosts only, and counts lookups.
type hostTable struct {
	mu    sync.Mutex
	hosts map[string]string
	asked int
}

func (r *hostTable) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	a, ok := r.hosts[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	return []netip.Addr{netip.MustParseAddr(a)}, nil
}

type connectionEnv struct {
	*idEnv
	h        http.Handler
	dns      *hostTable
	op       string
	customer uuid.UUID // tenant A's
	foreign  uuid.UUID // tenant B's customer
}

func newConnectionEnv(t *testing.T) *connectionEnv {
	t.Helper()
	v := newIDEnv(t, nil)
	c := &connectionEnv{idEnv: v, customer: uuid.New(), foreign: uuid.New(), dns: &hostTable{hosts: map[string]string{
		"login.example.test": "93.184.216.34", "other.example.test": "93.184.216.35", "accounts.google.com": "93.184.216.36",
		"login.microsoftonline.com": "93.184.216.37", "inside.example.test": "10.0.0.5",
	}}}
	c.h = limitsHandler(t, v, server.WithOperatorExternalConnections(roleLoginPool(t, "nava_onboard", 4), c.dns, []string{"keycloak:8080"}))
	c.op = v.operatorToken(t)
	v.e.noTriggers(t, func() {
		v.e.superExec(t, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Customer'), ($3, $4, 'Foreign')", v.e.a.id, c.customer, v.e.b.id, c.foreign)
	})
	return c
}

// doc is a valid body for tenant A's own sign-in, with changes. A nil value
// takes the member out.
func (c *connectionEnv) doc(changes map[string]any) map[string]any {
	d := map[string]any{"tenant_id": c.e.a.id.String(), "label": "Sign in with Example", "issuer": "https://login.example.test/tenant", "client_id": "nava", "admits_new_people": false}
	for k, v := range changes {
		if v == nil {
			delete(d, k)
			continue
		}
		d[k] = v
	}
	return d
}

// customerDoc is doc for the customer company's own sign-in.
func (c *connectionEnv) customerDoc(changes map[string]any) map[string]any {
	d := c.doc(map[string]any{"admits_new_people": nil, "customer_id": c.customer.String()})
	maps.Copy(d, changes)
	return d
}

func (c *connectionEnv) send(t *testing.T, method, path, token, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

func (c *connectionEnv) post(t *testing.T, doc map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return c.send(t, http.MethodPost, connectionsPath, c.op, "", string(b))
}

func (c *connectionEnv) add(t *testing.T, doc map[string]any) connectionBody {
	t.Helper()
	return oaDecode[connectionBody](t, c.post(t, doc), http.StatusCreated)
}

func versionTag(n int64) string { return fmt.Sprintf(`W/"%d"`, n) }

func (c *connectionEnv) put(t *testing.T, id string, version int64, doc map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return c.send(t, http.MethodPut, connectionsPath+"/"+id, c.op, versionTag(version), string(b))
}

func (c *connectionEnv) list(t *testing.T, tenant uuid.UUID) []connectionBody {
	t.Helper()
	return oaDecode[struct{ Items []connectionBody }](t, c.send(t, http.MethodGet, connectionsPath+"?tenant_id="+tenant.String(), c.op, "", ""), http.StatusOK).Items
}

// state is tenant A's connections and their audit entries, to compare before
// and after a refusal.
func (c *connectionEnv) state(t *testing.T) string {
	t.Helper()
	var s string
	if err := c.e.super.QueryRow(t.Context(), `SELECT coalesce((SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM external_connection e), '[]')::text
		|| (SELECT count(*) FROM audit_log)::text`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// wantRefused checks one refusal: the answer, its pointer, and that nothing
// was written.
func (c *connectionEnv) wantRefused(t *testing.T, what string, send func() *httptest.ResponseRecorder, status int, code problem.Code, pointer string) {
	t.Helper()
	before := c.state(t)
	rec := send()
	var p etProblem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("%s: %v: %s", what, err, rec.Body)
	}
	if rec.Code != status || p.Code != code {
		t.Errorf("%s = %d %s, want %d %s", what, rec.Code, rec.Body, status, code)
	} else if pointer != "-" && !slices.Contains(pointers(p), pointer) {
		t.Errorf("%s: pointers %v, want %q", what, pointers(p), pointer)
	}
	if after := c.state(t); after != before {
		t.Errorf("%s wrote:\nbefore %s\nafter  %s", what, before, after)
	}
}

// entries are the audit entries of one connection, oldest first.
func (c *connectionEnv) entries(t *testing.T, id string) []string {
	t.Helper()
	rows, err := c.e.super.Query(t.Context(), `SELECT concat_ws(' ', action, actor_system, source, version_before::text, version_after::text, diff::text)
		FROM audit_log WHERE subject_type = 'external_connection' AND subject_id::text = $1 ORDER BY version_after`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// covers: createExternalConnection 200 201
// covers: putExternalConnection 200
// covers: listOperatorExternalConnections 200
func TestExternalConnectionLifeCycle(t *testing.T) {
	c := newConnectionEnv(t)
	a, b := c.e.a.id, c.e.b.id
	const issuer = "https://Login.example.test:443/Tenant/" // stored byte for byte
	doc := c.doc(map[string]any{"label": "  Example Ltd ", "issuer": issuer, "client_secret_ref": "example-secret", "listed": true, "admits_new_people": true})
	c.dns.hosts["Login.example.test"] = "93.184.216.34"
	rec := c.post(t, doc)
	made := oaDecode[connectionBody](t, rec, http.StatusCreated)
	if made.TenantID != a.String() || made.Label != "Example Ltd" || made.Issuer != issuer || made.ClientID != "nava" || made.CustomerID != nil ||
		made.ClientSecretRef == nil || *made.ClientSecretRef != "example-secret" || !made.Listed || !made.Enabled || made.SSOOnly ||
		made.AdmitsNewPeople == nil || !*made.AdmitsNewPeople || made.Version != 1 || made.CreatedAt == "" || made.CallbackURL != nil {
		t.Errorf("created = %+v", made)
	}
	if tag := rec.Header().Get("ETag"); tag != versionTag(1) {
		t.Errorf("ETag = %q", tag)
	}

	// The same call again writes nothing.
	before := c.state(t)
	again := c.post(t, doc)
	if got := oaDecode[connectionBody](t, again, http.StatusOK); got.ID != made.ID || again.Header().Get("ETag") != versionTag(1) {
		t.Errorf("repeated = %+v, want %s", got, made.ID)
	}
	if after := c.state(t); after != before {
		t.Error("a repeated create wrote")
	}

	// With a live support address the callback is known.
	c.e.noTriggers(t, func() {
		c.e.superExec(t, "INSERT INTO portal_address (host, tenant_id, retired_at) VALUES ('old.portal.example', $1, now()), ('acme.portal.example', $1, NULL), ('beta.portal.example', $2, NULL)", a, b)
	})
	doc["label"] = "Example"
	delete(doc, "listed")
	set := c.put(t, made.ID, 1, doc)
	got := oaDecode[connectionBody](t, set, http.StatusOK)
	if got.Label != "Example" || got.Listed || !got.Enabled || got.Version != 2 || got.CreatedAt != made.CreatedAt || set.Header().Get("ETag") != versionTag(2) ||
		got.CallbackURL == nil || *got.CallbackURL != "https://acme.portal.example/portal/sso/callback/"+made.ID {
		t.Errorf("set = %+v", got)
	}

	// An unchanged document writes nothing, and asks for no other version.
	before = c.state(t)
	if got := oaDecode[connectionBody](t, c.put(t, made.ID, 2, doc), http.StatusOK); got.Version != 2 {
		t.Errorf("unchanged = %+v", got)
	}
	if after := c.state(t); after != before {
		t.Error("an unchanged PUT wrote")
	}

	// Only the secret's name changes; then it goes.
	doc["client_secret_ref"] = "example-secret-2"
	oaDecode[connectionBody](t, c.put(t, made.ID, 2, doc), http.StatusOK)
	delete(doc, "client_secret_ref")
	doc["enabled"] = false
	if got := oaDecode[connectionBody](t, c.put(t, made.ID, 3, doc), http.StatusOK); got.ClientSecretRef != nil || got.Enabled {
		t.Errorf("without a secret = %+v", got)
	}

	// One entry for each change, by the operator, never the secret's name.
	log := c.entries(t, made.ID)
	if len(log) != 4 {
		t.Fatalf("%d entries, want 4: %q", len(log), log)
	}
	for i, e := range log {
		if strings.Contains(e, "example-secret") || strings.Contains(e, "client_secret_ref") {
			t.Errorf("entry %d holds the secret's name: %s", i, e)
		}
		if !strings.Contains(e, "operator:"+operatorSub+" system") {
			t.Errorf("entry %d is not by the operator: %s", i, e)
		}
		if want := i != 1; strings.Contains(e, "client_secret_changed") != want {
			t.Errorf("entry %d says the secret changed: %v, want %v: %s", i, !want, want, e)
		}
	}

	// All of the tenant's, the oldest first; none of another's.
	second := c.add(t, c.customerDoc(nil))
	var ids []string
	for _, it := range c.list(t, a) {
		ids = append(ids, it.ID)
	}
	if !slices.Equal(ids, []string{made.ID, second.ID}) {
		t.Errorf("list = %v, want %s, %s", ids, made.ID, second.ID)
	}
	if l := c.list(t, b); len(l) != 0 {
		t.Errorf("tenant B's list = %+v", l)
	}
}

// Every documented refusal of a value, by POST and by a PUT that brings it.
//
// covers: createExternalConnection 422
// covers: putExternalConnection 422
func TestExternalConnectionInvalid(t *testing.T) {
	c := newConnectionEnv(t)
	own := c.add(t, c.doc(map[string]any{"client_id": "own"}))
	theirs := c.add(t, c.customerDoc(map[string]any{"client_id": "theirs"}))
	long := func(n int) string { return strings.Repeat("a", n) }
	// Varied, so that PostgreSQL cannot compress them: too long together for
	// external_connection_same_key.
	chinese := func(n int) string {
		r := make([]rune, n)
		for i := range r {
			r[i] = rune(0x4e00 + i*7919%20000)
		}
		return string(r)
	}
	const base = "https://login.example.test/"
	for _, x := range []struct {
		name, pointer string
		changes       map[string]any
	}{
		{"unknown member", "", map[string]any{"secret": "x"}},
		{"no label", "/label", map[string]any{"label": nil}},
		{"blank label", "/label", map[string]any{"label": "  "}},
		{"long label", "/label", map[string]any{"label": long(61)}},
		{"label with a hidden character", "/label", map[string]any{"label": "a\u202eb"}},
		{"no client id", "/client_id", map[string]any{"client_id": nil}},
		{"empty client id", "/client_id", map[string]any{"client_id": ""}},
		{"long client id", "/client_id", map[string]any{"client_id": long(501)}},
		{"client id with a NUL", "/client_id", map[string]any{"client_id": "a\x00b"}},
		{"client id is a number", "/client_id", map[string]any{"client_id": 1}},
		{"secret's name is not one", "/client_secret_ref", map[string]any{"client_secret_ref": "Not A Name"}},
		{"secret's name is an object", "/client_secret_ref", map[string]any{"client_secret_ref": map[string]any{}}},
		{"listed is text", "/listed", map[string]any{"listed": "yes"}},
		{"company sign-in only, without a company", "/sso_only", map[string]any{"sso_only": true}},
		{"new people not answered", "/admits_new_people", map[string]any{"admits_new_people": nil}},
		{"customer is not an id", "/customer_id", map[string]any{"customer_id": "x"}},
		{"another tenant's customer", "/customer_id", map[string]any{"customer_id": c.foreign.String(), "admits_new_people": nil}},
		{"no such customer", "/customer_id", map[string]any{"customer_id": uuid.NewString(), "admits_new_people": nil}},
		{"no issuer", "/issuer", map[string]any{"issuer": nil}},
		{"empty issuer", "/issuer", map[string]any{"issuer": ""}},
		{"long issuer", "/issuer", map[string]any{"issuer": "https://login.example.test/" + long(500)}},
		{"issuer http", "/issuer", map[string]any{"issuer": "http://login.example.test/tenant"}},
		{"issuer relative", "/issuer", map[string]any{"issuer": "login.example.test"}},
		{"issuer with a query", "/issuer", map[string]any{"issuer": "https://login.example.test/tenant?x=1"}},
		{"issuer with an empty query", "/issuer", map[string]any{"issuer": "https://login.example.test/tenant?"}},
		{"issuer with a fragment", "/issuer", map[string]any{"issuer": "https://login.example.test/tenant#x"}},
		{"issuer with an empty fragment", "/issuer", map[string]any{"issuer": "https://login.example.test/tenant#"}},
		{"issuer with a user", "/issuer", map[string]any{"issuer": "https://u:p@login.example.test/tenant"}},
		{"issuer with a space", "/issuer", map[string]any{"issuer": " https://login.example.test/tenant"}},
		{"issuer not ASCII", "/issuer", map[string]any{"issuer": base + "\u00e9"}},
		{"long issuer not ASCII, long client id", "/issuer", map[string]any{"issuer": base + chinese(495-len(base)), "client_id": chinese(480)}},
		{"issuer private address", "/issuer", map[string]any{"issuer": "https://10.0.0.5/tenant"}},
		{"issuer loopback", "/issuer", map[string]any{"issuer": "https://[::1]/tenant"}},
		{"issuer resolves to a private address", "/issuer", map[string]any{"issuer": "https://inside.example.test/tenant"}},
		{"issuer does not resolve", "/issuer", map[string]any{"issuer": "https://nowhere.example.test/tenant"}},
		{"issuer is another realm of the development host", "/issuer", map[string]any{"issuer": "http://keycloak:8080/realms/master"}},
	} {
		c.wantRefused(t, "POST "+x.name, func() *httptest.ResponseRecorder { return c.post(t, c.doc(x.changes)) }, 422, problem.InvalidExternalConnection, x.pointer)
		put := c.doc(map[string]any{"client_id": "own"})
		for k, v := range x.changes {
			if put[k] = v; v == nil {
				delete(put, k)
			}
		}
		c.wantRefused(t, "PUT "+x.name, func() *httptest.ResponseRecorder { return c.put(t, own.ID, 1, put) }, 422, problem.InvalidExternalConnection, x.pointer)
	}
	for _, x := range []struct {
		name, pointer string
		changes       map[string]any
	}{
		{"listed with a customer company", "/listed", map[string]any{"listed": true}},
		{"new people with a customer company", "/admits_new_people", map[string]any{"admits_new_people": false}},
		{"another customer company", "/customer_id", map[string]any{"customer_id": uuid.NewString()}},
	} {
		doc := c.customerDoc(map[string]any{"client_id": "theirs"})
		maps.Copy(doc, x.changes)
		c.wantRefused(t, "PUT "+x.name, func() *httptest.ResponseRecorder { return c.put(t, theirs.ID, 1, doc) }, 422, problem.InvalidExternalConnection, x.pointer)
		doc["client_id"] = "new"
		c.wantRefused(t, "POST "+x.name, func() *httptest.ResponseRecorder { return c.post(t, doc) }, 422, problem.InvalidExternalConnection, x.pointer)
	}
	// Nor does a connection gain or lose its company.
	c.wantRefused(t, "PUT a company on the tenant's own", func() *httptest.ResponseRecorder {
		return c.put(t, own.ID, 1, c.customerDoc(map[string]any{"client_id": "own"}))
	}, 422, problem.InvalidExternalConnection, "/customer_id")
	c.wantRefused(t, "PUT no company", func() *httptest.ResponseRecorder {
		return c.put(t, theirs.ID, 1, c.doc(map[string]any{"client_id": "theirs"}))
	}, 422, problem.InvalidExternalConnection, "/customer_id")
	for name, body := range map[string]string{"not an object": `[]`, "null": `null`, "a member twice": `{"label": "a", "label": "b"}`, "no tenant": `{"label": "a"}`, "tenant not an id": `{"tenant_id": "x"}`} {
		c.wantRefused(t, "POST "+name, func() *httptest.ResponseRecorder { return c.send(t, http.MethodPost, connectionsPath, c.op, "", body) }, 422, problem.InvalidExternalConnection, "-")
		c.wantRefused(t, "PUT "+name, func() *httptest.ResponseRecorder {
			return c.send(t, http.MethodPut, connectionsPath+"/"+own.ID, c.op, versionTag(1), body)
		}, 422, problem.InvalidExternalConnection, "-")
	}
	// A value that looks like a secret must not reach the audit log.
	c.wantRefused(t, "POST a secret as the client id", func() *httptest.ResponseRecorder {
		return c.post(t, c.doc(map[string]any{"client_id": "ghp_" + long(36)}))
	}, 422, problem.InvalidExternalConnection, "/client_id")
	// The stand-in company of the development stack is allowed by name.
	c.add(t, c.doc(map[string]any{"issuer": "http://keycloak:8080/realms/standin-company"}))
}

// CI-X28: an issuer that serves many organisations.
func TestExternalConnectionSharedIssuer(t *testing.T) {
	c := newConnectionEnv(t)
	const google = "https://accounts.google.com"
	yes := map[string]any{"issuer": google, "admits_new_people": true}
	c.wantRefused(t, "anyone new from Google", func() *httptest.ResponseRecorder { return c.post(t, c.doc(yes)) }, 422, problem.SharedIssuer, "-")
	c.wantRefused(t, "Google with a slash", func() *httptest.ResponseRecorder {
		return c.post(t, c.doc(map[string]any{"issuer": google + "/", "admits_new_people": true}))
	}, 422, problem.SharedIssuer, "-")
	c.wantRefused(t, "a company's personal accounts", func() *httptest.ResponseRecorder {
		return c.post(t, c.customerDoc(map[string]any{"issuer": personalIssuer}))
	}, 422, problem.SharedIssuer, "-")
	// A customer that is not this tenant's comes first.
	c.wantRefused(t, "another tenant's company with personal accounts", func() *httptest.ResponseRecorder {
		return c.post(t, c.customerDoc(map[string]any{"issuer": personalIssuer, "customer_id": c.foreign.String()}))
	}, 422, problem.InvalidExternalConnection, "/customer_id")

	company := c.add(t, c.customerDoc(map[string]any{"issuer": google}))
	c.wantRefused(t, "PUT personal accounts on a company", func() *httptest.ResponseRecorder {
		return c.put(t, company.ID, 1, c.customerDoc(map[string]any{"issuer": personalIssuer}))
	}, 422, problem.SharedIssuer, "-")
	c.wantRefused(t, "a second for the company with personal accounts", func() *httptest.ResponseRecorder {
		return c.post(t, c.customerDoc(map[string]any{"issuer": personalIssuer}))
	}, 422, problem.SharedIssuer, "-")

	known := c.add(t, c.doc(map[string]any{"issuer": google}))
	c.wantRefused(t, "PUT that only admits new people", func() *httptest.ResponseRecorder { return c.put(t, known.ID, 1, c.doc(yes)) }, 422, problem.SharedIssuer, "-")
	open := c.add(t, c.doc(map[string]any{"admits_new_people": true}))
	c.wantRefused(t, "PUT that only changes the issuer", func() *httptest.ResponseRecorder { return c.put(t, open.ID, 1, c.doc(yes)) }, 422, problem.SharedIssuer, "-")
	c.wantRefused(t, "stale, with a shared issuer", func() *httptest.ResponseRecorder { return c.put(t, open.ID, 9, c.doc(yes)) }, 412, problem.VersionConflict, "-")
}

// CI-X28 (ADR-017-E5 E5-4): an issuer that joins the shared list after the
// connection was made. Switching the connection off always works; leaving it
// on, or switching it on again, does not.
func TestExternalConnectionIssuerListedLater(t *testing.T) {
	for name, row := range map[string]struct {
		issuer   string
		customer bool
	}{
		"a customer company": {personalIssuer, true},
		"the tenant's own":   {"https://accounts.google.com", false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newConnectionEnv(t)
			id, doc := uuid.New(), c.doc(map[string]any{"issuer": row.issuer, "admits_new_people": true})
			var customer *uuid.UUID
			admits := new(bool)
			*admits = true
			if row.customer {
				customer, admits, doc = &c.customer, nil, c.customerDoc(map[string]any{"issuer": row.issuer})
			}
			c.e.noTriggers(t, func() {
				c.e.superExec(t, `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id, admits_new_people)
					VALUES ($1, $2, $3, $4, $5, $6, $7)`, c.e.a.id, id, customer, doc["label"], row.issuer, doc["client_id"], admits)
			})
			with := func(changes map[string]any) map[string]any {
				d := maps.Clone(doc)
				maps.Copy(d, changes)
				return d
			}
			off := with(map[string]any{"enabled": false})

			c.wantRefused(t, "a new label, left on", func() *httptest.ResponseRecorder {
				return c.put(t, id.String(), 1, with(map[string]any{"label": "Renamed"}))
			}, 422, problem.SharedIssuer, "-")
			if got := oaDecode[connectionBody](t, c.put(t, id.String(), 1, off), http.StatusOK); got.Enabled || got.Version != 2 {
				t.Errorf("switched off: %+v", got)
			}
			// Asking again for what is there already writes nothing.
			if got := oaDecode[connectionBody](t, c.put(t, id.String(), 2, off), http.StatusOK); got.Enabled || got.Version != 2 {
				t.Errorf("switched off again: %+v", got)
			}
			if got := c.entries(t, id.String()); len(got) != 1 {
				t.Errorf("audit entries of one switch: %q", got)
			}
			if got := oaDecode[connectionBody](t, c.put(t, id.String(), 2, with(map[string]any{"enabled": false, "label": "Renamed"})), http.StatusOK); got.Enabled || got.Label != "Renamed" || got.Version != 3 {
				t.Errorf("renamed while off: %+v", got)
			}
			c.wantRefused(t, "switched on again", func() *httptest.ResponseRecorder { return c.put(t, id.String(), 3, doc) }, 422, problem.SharedIssuer, "-")
			// Adding one is always checked, also a disabled one.
			c.wantRefused(t, "a new one, disabled", func() *httptest.ResponseRecorder { return c.post(t, off) }, 422, problem.SharedIssuer, "-")
		})
	}
}

// covers: createExternalConnection 409
// covers: putExternalConnection 409 412
func TestExternalConnectionConflicts(t *testing.T) {
	c := newConnectionEnv(t)
	own := c.add(t, c.doc(nil))
	first := c.add(t, c.customerDoc(nil))
	c.wantRefused(t, "POST the same with another label", func() *httptest.ResponseRecorder { return c.post(t, c.doc(map[string]any{"label": "Other"})) }, 409, problem.ConnectionExists, "-")
	c.wantRefused(t, "POST the same with a secret", func() *httptest.ResponseRecorder {
		return c.post(t, c.doc(map[string]any{"client_secret_ref": "x"}))
	}, 409, problem.ConnectionExists, "-")
	other := c.add(t, c.doc(map[string]any{"client_id": "other"}))
	c.wantRefused(t, "PUT equal to another", func() *httptest.ResponseRecorder { return c.put(t, other.ID, 1, c.doc(nil)) }, 409, problem.ConnectionExists, "-")

	// CI-X25: one enabled connection for each customer company.
	c.wantRefused(t, "POST a second enabled one", func() *httptest.ResponseRecorder {
		return c.post(t, c.customerDoc(map[string]any{"client_id": "second"}))
	}, 409, problem.ConnectionAlreadyEnabled, "-")
	off := map[string]any{"client_id": "second", "enabled": false}
	second := c.add(t, c.customerDoc(off))
	c.wantRefused(t, "PUT that enables a second", func() *httptest.ResponseRecorder {
		return c.put(t, second.ID, 1, c.customerDoc(map[string]any{"client_id": "second"}))
	}, 409, problem.ConnectionAlreadyEnabled, "-")
	oaDecode[connectionBody](t, c.put(t, first.ID, 1, c.customerDoc(map[string]any{"enabled": false})), http.StatusOK)
	oaDecode[connectionBody](t, c.put(t, second.ID, 1, c.customerDoc(map[string]any{"client_id": "second", "sso_only": true})), http.StatusOK)

	// Fixed after use.
	principal := uuid.New()
	c.e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, 'o@example.test', true, now())`, c.e.a.id, principal)
	c.e.superExec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, connection_id, subject, state) VALUES ($1, $2, $3, 'oidc', $4, 'sub', 'active')`, c.e.a.id, uuid.New(), principal, own.ID)
	c.wantRefused(t, "PUT another issuer after a sign-in", func() *httptest.ResponseRecorder {
		return c.put(t, own.ID, 1, c.doc(map[string]any{"issuer": "https://other.example.test"}))
	}, 409, problem.ConnectionInUse, "-")
	c.wantRefused(t, "PUT another client id after a sign-in", func() *httptest.ResponseRecorder {
		return c.put(t, own.ID, 1, c.doc(map[string]any{"client_id": "other"}))
	}, 409, problem.ConnectionInUse, "-") // before connection_exists
	oaDecode[connectionBody](t, c.put(t, own.ID, 1, c.doc(map[string]any{"label": "Renamed"})), http.StatusOK)
	oaDecode[connectionBody](t, c.put(t, other.ID, 1, c.doc(map[string]any{"client_id": "nobody-yet", "issuer": "https://other.example.test"})), http.StatusOK)

	stale := c.put(t, own.ID, 1, c.doc(map[string]any{"label": "Late"}))
	wantStatus(t, stale, http.StatusPreconditionFailed, problem.VersionConflict)
	if tag := stale.Header().Get("ETag"); tag != versionTag(2) {
		t.Errorf("a stale PUT's ETag = %q, want the current %q", tag, versionTag(2))
	}
}

// Two requests at once: the outside-access lock puts one after the other.
func TestExternalConnectionConcurrent(t *testing.T) {
	c := newConnectionEnv(t)
	both := func(send ...func() *httptest.ResponseRecorder) []int {
		codes := make([]int, len(send))
		var wg sync.WaitGroup
		for i, f := range send {
			wg.Go(func() { codes[i] = f().Code })
		}
		wg.Wait()
		slices.Sort(codes)
		return codes
	}
	made := c.add(t, c.doc(nil))
	label := func(l string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return c.put(t, made.ID, 1, c.doc(map[string]any{"label": l})) }
	}
	if got := both(label("One"), label("Two")); !slices.Equal(got, []int{200, 412}) {
		t.Errorf("two PUTs with one If-Match = %v, want 200 and 412", got)
	}
	company := func(id string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return c.post(t, c.customerDoc(map[string]any{"client_id": id})) }
	}
	if got := both(company("one"), company("two")); !slices.Equal(got, []int{201, 409}) {
		t.Errorf("two enabled connections for one company = %v, want 201 and 409", got)
	}
	if got := both(company("one"), company("one"), company("two"), company("two")); !slices.Equal(got, []int{200, 200, 409, 409}) {
		t.Errorf("the same again = %v, want 200 twice for the one made", got)
	}
}

// Who may call, what must exist, and what comes first.
//
// covers: listOperatorExternalConnections 400 401 403 404
// covers: createExternalConnection 400 401 403 404
// covers: putExternalConnection 400 401 403 404 428
func TestExternalConnectionRefusals(t *testing.T) {
	c := newConnectionEnv(t)
	tenantToken := c.tenantToken(t, "a-admin", "tenant-a", "org-a")
	made := c.add(t, c.doc(nil))
	theirs := c.add(t, map[string]any{"tenant_id": c.e.b.id.String(), "label": "B", "issuer": "https://login.example.test", "client_id": "b", "admits_new_people": false})
	abandoned := uuid.New()
	execTenant(t, c.e.super, platformtest.Create, abandoned, "INSERT INTO tenants (id, state) VALUES ($1, 'abandoned')", abandoned)
	body := func(changes map[string]any) string {
		b, _ := json.Marshal(c.doc(changes))
		return string(b)
	}
	list, one := connectionsPath+"?tenant_id="+c.e.a.id.String(), connectionsPath+"/"+made.ID
	bad := map[string]any{"issuer": "http://login.example.test"}
	for _, x := range []struct {
		method, path, token, ifMatch, body string
		status                             int
		code                               problem.Code
	}{
		{http.MethodGet, list, "", "", "", 401, problem.InvalidToken},
		{http.MethodPost, connectionsPath, "", "", body(nil), 401, problem.InvalidToken},
		{http.MethodPut, one, "", versionTag(1), body(nil), 401, problem.InvalidToken},
		{http.MethodGet, list, tenantToken, "", "", 403, problem.Forbidden},
		{http.MethodPost, connectionsPath, tenantToken, "", body(bad), 403, problem.Forbidden},
		{http.MethodPut, one, tenantToken, "", body(bad), 403, problem.Forbidden},
		{http.MethodGet, connectionsPath, c.op, "", "", 400, problem.ValidationFailed},
		{http.MethodPost, connectionsPath, c.op, "", "", 400, problem.ValidationFailed},
		{http.MethodPut, one, c.op, versionTag(1), "", 400, problem.ValidationFailed},
		{http.MethodPut, connectionsPath + "/x", c.op, versionTag(1), body(nil), 400, problem.ValidationFailed},
		{http.MethodPut, one, c.op, "", body(bad), 428, problem.IfMatchRequired},
		{http.MethodPut, one, c.op, "*", body(nil), 428, problem.IfMatchRequired},
		{http.MethodPut, connectionsPath + "/" + uuid.NewString(), c.op, versionTag(1), body(bad), 422, problem.InvalidExternalConnection},
		{http.MethodPut, one, c.op, versionTag(9), body(bad), 422, problem.InvalidExternalConnection},
		{http.MethodPut, connectionsPath + "/" + uuid.NewString(), c.op, versionTag(1), body(nil), 404, problem.NotFound},
		{http.MethodPut, connectionsPath + "/" + theirs.ID, c.op, versionTag(1), body(nil), 404, problem.NotFound},
		{http.MethodPut, one, c.op, versionTag(1), body(map[string]any{"tenant_id": c.e.b.id.String()}), 404, problem.NotFound},
		{http.MethodPut, one, c.op, versionTag(1), body(map[string]any{"tenant_id": uuid.NewString()}), 404, problem.NotFound},
		{http.MethodGet, connectionsPath + "?tenant_id=" + uuid.NewString(), c.op, "", "", 404, problem.NotFound},
		{http.MethodPost, connectionsPath, c.op, "", body(map[string]any{"tenant_id": uuid.NewString()}), 404, problem.NotFound},
		{http.MethodPost, connectionsPath, c.op, "", body(map[string]any{"tenant_id": abandoned.String()}), 404, problem.NotFound},
	} {
		c.wantRefused(t, x.method+" "+x.path+" "+x.body, func() *httptest.ResponseRecorder { return c.send(t, x.method, x.path, x.token, x.ifMatch, x.body) }, x.status, x.code, "-")
	}
}

// The issuer's host is looked up while no database connection is held.
func TestExternalConnectionLooksUpOutsideTheTransaction(t *testing.T) {
	v := newIDEnv(t, nil)
	pool := roleLoginPool(t, "nava_onboard", 2)
	var held []int32
	c := &connectionEnv{idEnv: v, op: v.operatorToken(t)}
	c.h = limitsHandler(t, v, server.WithOperatorExternalConnections(pool, lookupFunc(func() {
		held = append(held, pool.Stat().AcquiredConns())
	}), nil))
	made := c.add(t, c.doc(nil))
	oaDecode[connectionBody](t, c.put(t, made.ID, 1, c.doc(map[string]any{"issuer": "https://other.example.test"})), http.StatusOK)
	if !slices.Equal(held, []int32{0, 0}) {
		t.Errorf("connections held during the lookups = %v, want 0 for each of the two", held)
	}
}

type lookupFunc func()

func (f lookupFunc) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	f()
	return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
}

// Every process but nava-onboard answers 501; a database failure is 500.
//
// covers: listOperatorExternalConnections 500 501
// covers: createExternalConnection 500 501
// covers: putExternalConnection 500 501
func TestExternalConnectionsOffAndBroken(t *testing.T) {
	c := newConnectionEnv(t)
	on := c.h
	send := func(h http.Handler, status int, code problem.Code) {
		t.Helper()
		c.h = h
		wantStatus(t, c.send(t, http.MethodGet, connectionsPath+"?tenant_id="+c.e.a.id.String(), c.op, "", ""), status, code)
		wantStatus(t, c.post(t, c.doc(nil)), status, code)
		wantStatus(t, c.put(t, uuid.NewString(), 1, c.doc(nil)), status, code)
	}
	send(limitsHandler(t, c.idEnv), http.StatusNotImplemented, problem.NotImplemented)
	if _, err := c.e.super.Exec(t.Context(), "ALTER TABLE external_connection RENAME TO broken"); err != nil {
		t.Fatal(err)
	}
	send(on, http.StatusInternalServerError, problem.InternalError)
}

// The administrator's list: which companies are connected, not how.
//
// covers: listExternalConnections 200 401 403 500
func TestAdministratorSeesConnections(t *testing.T) {
	const path = "/api/v1/external-connections"
	e := newSessionEnv(t)
	own, theirs := e.addConnection(t, e.a.id, nil, true, false), e.addConnection(t, e.a.id, &e.customer, false, true)
	foreign := e.addConnection(t, e.b.id, nil, true, false)
	e.setConnection(t, theirs, "client_secret_ref = 'the-secret'")
	rec := e.do(t, http.MethodGet, path, "admin-a", "", "")
	got := oaDecode[struct{ Items []map[string]any }](t, rec, http.StatusOK).Items
	want := []map[string]any{
		{"id": own.String(), "label": "Company", "customer_id": nil, "listed": false, "enabled": true, "sso_only": false, "admits_new_people": false},
		{"id": theirs.String(), "label": "Company", "customer_id": e.customer.String(), "listed": false, "enabled": false, "sso_only": true, "admits_new_people": nil},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("list = %v\nwant %v", got, want)
	}
	for _, hidden := range []string{"login.example.test", "the-secret", foreign.String()} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Errorf("the list holds %q", hidden)
		}
	}
	if b := oaDecode[struct{ Items []connectionBody }](t, e.do(t, http.MethodGet, path, "admin-b", "", ""), http.StatusOK).Items; len(b) != 1 || b[0].ID != foreign.String() {
		t.Errorf("tenant B's list = %+v", b)
	}
	wantProblem(t, e.do(t, http.MethodGet, path, "", "", ""), http.StatusUnauthorized, problem.InvalidToken)
	wantProblem(t, e.do(t, http.MethodGet, path, "user-a", "", ""), http.StatusForbidden, problem.Forbidden)
	wantProblem(t, e.send(t, portalReq{path: path, cookie: e.sa.cookie}), http.StatusForbidden, problem.ExternalNotAllowed)
	if _, err := e.super.Exec(t.Context(), "ALTER TABLE external_connection RENAME COLUMN label TO broken"); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.do(t, http.MethodGet, path, "admin-a", "", ""), http.StatusInternalServerError, problem.InternalError)
}

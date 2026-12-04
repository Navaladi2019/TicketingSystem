//go:build integration

package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// S23 P8-09 (TICK-814; ADR-007 D1, D13; contract C3): the operator registers a
// host app. The real handler runs over a migrated Postgres as nava_onboard;
// the IdP port is fakeHostAdmin, which answers like the Keycloak adapter
// (create, 409, adopt a marked client of the same configuration). The adapter
// itself is tested against Keycloak in internal/identitystack.

type fakeClient struct {
	spec   identity.HostClientSpec
	marked bool
}

// fakeHostAdmin keeps one client per clientId.
type fakeHostAdmin struct {
	mu      sync.Mutex
	clients map[string]fakeClient
	creates int
	// loseReplyOnce makes the next create succeed in the IdP and return an
	// error, as a process that died right after the Keycloak create would.
	loseReplyOnce bool
}

func newFakeHostAdmin() *fakeHostAdmin { return &fakeHostAdmin{clients: map[string]fakeClient{}} }

func (f *fakeHostAdmin) EnsureHostClient(_ context.Context, spec identity.HostClientSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if have, ok := f.clients[spec.ClientID]; ok {
		if !have.marked || !slices.Equal(have.spec.RedirectURIs, spec.RedirectURIs) || !slices.Equal(have.spec.WebOrigins, spec.WebOrigins) {
			return identity.ErrClientConflict
		}
		return nil
	}
	f.clients[spec.ClientID] = fakeClient{spec: spec, marked: true}
	f.creates++
	if f.loseReplyOnce {
		f.loseReplyOnce = false
		return errors.New("connection lost after create")
	}
	return nil
}

func (f *fakeHostAdmin) snapshot() (clients, creates int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.clients), f.creates
}

const embeddingClientsPath = "/api/v1/operator/embedding-clients"

func registerBody(clientID, displayName string) string {
	return `{"client_id":"` + clientID + `","display_name":"` + displayName + `","kind":"browser",` +
		`"redirect_uris":["https://host.example/cb"],"web_origins":["https://host.example"]}`
}

func (v *idEnv) registryRows(t *testing.T, clientID string) int {
	t.Helper()
	return v.count(t, `SELECT count(*) FROM embedding_client_registry WHERE client_id = $1`, clientID)
}

// covers: registerEmbeddingClient 201
// 201 with the body; one client in the IdP; one registry row, created by the
// operator, active, with the kind and display name sent.
func TestRegisterEmbeddingClientCreatesClientAndRow(t *testing.T) {
	v := newIDEnv(t, nil)
	rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "k1", registerBody("host-new", "Sample host app"))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"client_id":"host-new"`) || !strings.Contains(rec.Body.String(), `"state":"active"`) {
		t.Fatalf("= %d %s, want 201 with the registration", rec.Code, rec.Body)
	}
	if clients, _ := v.hosts.snapshot(); clients != 1 {
		t.Errorf("IdP clients = %d, want 1", clients)
	}
	var name, kind, state, by string
	if err := v.e.super.QueryRow(t.Context(), `SELECT display_name, kind, state, created_by FROM embedding_client_registry WHERE client_id = 'host-new'`).
		Scan(&name, &kind, &state, &by); err != nil {
		t.Fatal(err)
	}
	if name != "Sample host app" || kind != "browser" || state != "active" || by != operatorSub {
		t.Errorf("row = %q %s %s by %q", name, kind, state, by)
	}
}

// covers: registerEmbeddingClient 400
// A body the schema or the handler refuses writes nothing: no IdP client, no row.
func TestRegisterEmbeddingClientRefusesInvalidBodyAndWritesNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	before := v.count(t, `SELECT count(*) FROM embedding_client_registry`)
	for name, body := range map[string]string{
		"missing client_id": `{"display_name":"x","kind":"browser","redirect_uris":["https://h.example/cb"],"web_origins":[]}`,
		"bad redirect uri":  strings.Replace(registerBody("host-bad", "x"), "https://host.example/cb", "not a uri", 1),
	} {
		rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "bad-"+name, body)
		wantStatus(t, rec, http.StatusBadRequest, problem.ValidationFailed)
	}
	if clients, _ := v.hosts.snapshot(); clients != 0 {
		t.Errorf("IdP clients = %d, want 0", clients)
	}
	if after := v.count(t, `SELECT count(*) FROM embedding_client_registry`); after != before {
		t.Errorf("registry rows %d, want %d", after, before)
	}
}

// covers: registerEmbeddingClient 422
// display_name is readable by every tenant: a tenant's derived alias or id in
// it is 422 invalid_embedding_client and nothing is written. So is kind
// integration, which is not served yet.
func TestRegisterEmbeddingClientRefusesTenantNamesInDisplayName(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	for _, name := range []string{"t-" + v.e.a.id.String(), "Portal idp-" + v.e.b.id.String(), strings.ToUpper(v.e.a.id.String())} {
		rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "name-"+name, registerBody("host-named", name))
		wantStatus(t, rec, http.StatusUnprocessableEntity, problem.InvalidEmbeddingClient)
	}
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "kind-integration",
		strings.Replace(registerBody("host-named", "x"), `"browser"`, `"integration"`, 1))
	wantStatus(t, rec, http.StatusUnprocessableEntity, problem.InvalidEmbeddingClient)
	if clients, _ := v.hosts.snapshot(); clients != 0 || v.registryRows(t, "host-named") != 0 {
		t.Errorf("a refused display_name wrote an IdP client (%d) or a row", clients)
	}
}

// covers: registerEmbeddingClient 401
// covers: registerEmbeddingClient 403
// No token: 401. A tenant token: refused as every operator route refuses it.
// Nothing is written.
func TestRegisterEmbeddingClientRefusesNonOperators(t *testing.T) {
	v := newIDEnv(t, nil)
	rec := v.call(t, http.MethodPost, embeddingClientsPath, "", "k", registerBody("host-x", "x"))
	wantStatus(t, rec, http.StatusUnauthorized, problem.InvalidToken)
	tenant := v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	rec = v.call(t, http.MethodPost, embeddingClientsPath, tenant, "k", registerBody("host-x", "x"))
	wantStatus(t, rec, http.StatusForbidden, problem.Forbidden)
	if clients, _ := v.hosts.snapshot(); clients != 0 || v.registryRows(t, "host-x") != 0 {
		t.Error("a refused caller wrote something")
	}
}

// covers: registerEmbeddingClient 409
// A second request for a registered client_id with another Idempotency-Key is
// 409 embedding_client_exists; the first row is unchanged.
func TestRegisterEmbeddingClientDuplicateIs409(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "first", registerBody("host-dup", "First")); rec.Code != http.StatusCreated {
		t.Fatalf("first = %d %s", rec.Code, rec.Body)
	}
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "second", registerBody("host-dup", "Second"))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	var name string
	if err := v.e.super.QueryRow(t.Context(), `SELECT display_name FROM embedding_client_registry WHERE client_id = 'host-dup'`).Scan(&name); err != nil || name != "First" {
		t.Errorf("display_name = %q, %v, want First", name, err)
	}
	if clients, _ := v.hosts.snapshot(); clients != 1 {
		t.Errorf("IdP clients = %d, want 1", clients)
	}
}

// covers: registerEmbeddingClient 201
// The same Idempotency-Key and body again: 201 and the same response, one IdP
// client and one row.
func TestRegisterEmbeddingClientReplayIsIdempotent(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	var first string
	for i := range 2 {
		rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "same-key", registerBody("host-replay", "Sample host app"))
		if rec.Code != http.StatusCreated {
			t.Fatalf("call %d = %d %s", i, rec.Code, rec.Body)
		}
		if i == 0 {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("replay body %s, want %s", rec.Body, first)
		}
	}
	if clients, creates := v.hosts.snapshot(); clients != 1 || creates != 1 || v.registryRows(t, "host-replay") != 1 {
		t.Errorf("clients %d creates %d rows %d, want 1, 1, 1", clients, creates, v.registryRows(t, "host-replay"))
	}
}

// covers: registerEmbeddingClient 201
// covers: registerEmbeddingClient 500
// The process dies after the IdP create and before the row: the retry adopts
// the client and writes the row. One client, one row, and nothing deleted.
func TestRegisterEmbeddingClientCrashBetweenTheWritesThenReplay(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	v.hosts.loseReplyOnce = true
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "crash", registerBody("host-crash", "Sample host app"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("crashed call = %d %s, want 500", rec.Code, rec.Body)
	}
	if clients, _ := v.hosts.snapshot(); clients != 1 || v.registryRows(t, "host-crash") != 0 {
		t.Fatalf("after the crash: clients %d rows %d, want 1 and 0", clients, v.registryRows(t, "host-crash"))
	}
	rec = v.call(t, http.MethodPost, embeddingClientsPath, op, "crash", registerBody("host-crash", "Sample host app"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("replay = %d %s, want 201", rec.Code, rec.Body)
	}
	if clients, creates := v.hosts.snapshot(); clients != 1 || creates != 1 || v.registryRows(t, "host-crash") != 1 {
		t.Errorf("clients %d creates %d rows %d, want 1, 1, 1", clients, creates, v.registryRows(t, "host-crash"))
	}
}

// covers: registerEmbeddingClient 409
// A client the platform did not register (no marker) is never adopted: 409,
// the client is untouched and no row is written.
func TestRegisterEmbeddingClientNeverAdoptsAnUnmarkedClient(t *testing.T) {
	v := newIDEnv(t, nil)
	v.hosts.clients["not-ours"] = fakeClient{spec: identity.HostClientSpec{ClientID: "not-ours", RedirectURIs: []string{"https://host.example/cb"}, WebOrigins: []string{"https://host.example"}}}
	rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "k", registerBody("not-ours", "x"))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if have := v.hosts.clients["not-ours"]; have.marked {
		t.Errorf("the existing client was changed: %+v", have)
	}
	if v.registryRows(t, "not-ours") != 0 {
		t.Error("a row was written for a client the platform did not register")
	}
}

// covers: registerEmbeddingClient 201
// No route this task adds lists the registry to a tenant: a tenant token on the
// operator path (any method) and on a tenant path gets no registry content.
func TestRegisterEmbeddingClientNoTenantRouteListsTheRegistry(t *testing.T) {
	v := newIDEnv(t, nil)
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "k", registerBody("host-visible", "Visible label")); rec.Code != http.StatusCreated {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	tenant := v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	for _, path := range []string{embeddingClientsPath, "/api/v1/embedding-clients", "/api/v1/embedding-client-registry"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := v.call(t, method, path, tenant, "k-"+method, "")
			body := rec.Body.String()
			if rec.Code < 400 || strings.Contains(body, "Visible label") || strings.Contains(body, "host-visible") {
				t.Errorf("%s %s with a tenant token = %d %s, want an error with no registry content", method, path, rec.Code, body)
			}
		}
	}
}

// covers: registerEmbeddingClient 422
// A body that is not strict JSON (a duplicate member name) is 422
// invalid_embedding_client and writes nothing.
func TestRegisterEmbeddingClientRefusesNonStrictJSON(t *testing.T) {
	v := newIDEnv(t, nil)
	body := `{"client_id":"host-a","client_id":"host-b","display_name":"x","kind":"browser","redirect_uris":["https://h.example/cb"],"web_origins":[]}`
	rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "dup", body)
	wantStatus(t, rec, http.StatusUnprocessableEntity, problem.InvalidEmbeddingClient)
	if clients, _ := v.hosts.snapshot(); clients != 0 || v.registryRows(t, "host-a")+v.registryRows(t, "host-b") != 0 {
		t.Error("a refused body wrote something")
	}
}

func (v *idEnv) registryRow(t *testing.T, clientID string) (displayName, hash string) {
	t.Helper()
	if err := v.e.super.QueryRow(t.Context(), `SELECT display_name, registration_hash FROM embedding_client_registry WHERE client_id = $1`, clientID).
		Scan(&displayName, &hash); err != nil {
		t.Fatal(err)
	}
	return displayName, hash
}

// covers: registerEmbeddingClient 201
// covers: registerEmbeddingClient 409
// R2 trace 1: A creates the client and dies before the row; B adopts it with
// another key and another display_name and writes the row. B's replay is 201.
// A's replay is 409: the row is B's, and A's 201 would name a display_name the
// row does not have.
func TestRegisterEmbeddingClientAdoptionByAnotherKeyOwnsTheRow(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	v.hosts.loseReplyOnce = true
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "kA", registerBody("host-trace1", "Portal"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("A = %d %s, want 500 (died after the IdP create)", rec.Code, rec.Body)
	}
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "kB", registerBody("host-trace1", "Helpdesk")); rec.Code != http.StatusCreated {
		t.Fatalf("B = %d %s, want 201", rec.Code, rec.Body)
	}
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "kB", registerBody("host-trace1", "Helpdesk")); rec.Code != http.StatusCreated {
		t.Errorf("B's replay = %d %s, want 201", rec.Code, rec.Body)
	}
	rec = v.call(t, http.MethodPost, embeddingClientsPath, op, "kA", registerBody("host-trace1", "Portal"))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if name, _ := v.registryRow(t, "host-trace1"); name != "Helpdesk" || v.registryRows(t, "host-trace1") != 1 {
		t.Errorf("row = %q (%d rows), want Helpdesk, 1", name, v.registryRows(t, "host-trace1"))
	}
	if clients, creates := v.hosts.snapshot(); clients != 1 || creates != 1 {
		t.Errorf("IdP clients %d creates %d, want 1 and 1", clients, creates)
	}
}

// covers: registerEmbeddingClient 201
// covers: registerEmbeddingClient 409
// R2 trace 2: a client exists in the IdP with no row. Two requests with
// different keys follow: the first writes the row and gets 201; the second
// finds the row and gets 409, though it adopted the same client.
func TestRegisterEmbeddingClientTwoKeysAfterAClientWithoutARow(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	v.hosts.loseReplyOnce = true
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k0", registerBody("host-trace2", "First")); rec.Code != http.StatusInternalServerError {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", registerBody("host-trace2", "Second")); rec.Code != http.StatusCreated {
		t.Fatalf("first adopter = %d %s, want 201", rec.Code, rec.Body)
	}
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k2", registerBody("host-trace2", "Third"))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if name, hash := v.registryRow(t, "host-trace2"); name != "Second" || len(hash) != 64 || v.registryRows(t, "host-trace2") != 1 {
		t.Errorf("row = %q hash %q, want Second with a 64-character hash", name, hash)
	}
}

func (v *idEnv) platformEntries(t *testing.T, clientID string) (n int, actor, source, action string) {
	t.Helper()
	n = v.count(t, `SELECT count(*) FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = $1`, clientID)
	if n > 0 {
		if err := v.e.super.QueryRow(t.Context(), `SELECT actor_system, source, action FROM platform_audit_log
			WHERE subject_type = 'embedding_client_registry' AND subject_key = $1`, clientID).Scan(&actor, &source, &action); err != nil {
			t.Fatal(err)
		}
	}
	return n, actor, source, action
}

// covers: registerEmbeddingClient 201
// PA-5: the POST writes exactly one platform entry (create, the client_id as
// key, source system, the validated operator) and leaves every tenant's
// audit_log unchanged. A replay writes no second entry.
func TestRegisterEmbeddingClientWritesOnePlatformEntryAndNoTenantEntry(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	before := v.count(t, `SELECT count(*) FROM audit_log`)
	for i := range 2 {
		if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "pa5", registerBody("host-pa5", "Sample host app")); rec.Code != http.StatusCreated {
			t.Fatalf("call %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	n, actor, source, action := v.platformEntries(t, "host-pa5")
	if n != 1 || actor != "operator:"+operatorSub || source != "system" || action != "create" {
		t.Errorf("platform entries = %d (%s, %s, %s), want 1 (operator:%s, system, create)", n, actor, source, action, operatorSub)
	}
	if after := v.count(t, `SELECT count(*) FROM audit_log`); after != before {
		t.Errorf("audit_log has %d rows, want %d (a tenant never sees a platform entry)", after, before)
	}
	var detail string
	if err := v.e.super.QueryRow(t.Context(), `SELECT detail::text FROM platform_audit_log WHERE subject_key = 'host-pa5'`).Scan(&detail); err != nil ||
		!strings.Contains(detail, "host-pa5") || !strings.Contains(detail, "Sample host app") {
		t.Errorf("detail = %s, %v, want the client_id and display_name", detail, err)
	}
}

// covers: registerEmbeddingClient 400
// covers: registerEmbeddingClient 409
// PA-8: a body that names an operator is refused, and the stored actor of a
// valid registration is the validated sub, whatever the body or a header says.
func TestRegisterEmbeddingClientActorIsTheValidatedOperator(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	spoof := strings.Replace(registerBody("host-pa8", "Sample host app"), `"kind"`, `"operator":"operator:mallory","created_by":"mallory","kind"`, 1)
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "pa8-spoof", spoof)
	wantStatus(t, rec, http.StatusBadRequest, problem.ValidationFailed)
	if n, _, _, _ := v.platformEntries(t, "host-pa8"); n != 0 || v.registryRows(t, "host-pa8") != 0 {
		t.Fatal("a refused body wrote a row or an entry")
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, embeddingClientsPath, strings.NewReader(registerBody("host-pa8", "Sample host app")))
	req.Header.Set("Authorization", "Bearer "+op)
	req.Header.Set("Idempotency-Key", "pa8")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Operator", "operator:mallory")
	req.Header.Set("X-Forwarded-User", "mallory")
	out := httptest.NewRecorder()
	v.h.ServeHTTP(out, req)
	if out.Code != http.StatusCreated {
		t.Fatalf("valid registration = %d %s", out.Code, out.Body)
	}
	_, actor, _, _ := v.platformEntries(t, "host-pa8")
	var by string
	if err := v.e.super.QueryRow(t.Context(), `SELECT created_by FROM embedding_client_registry WHERE client_id = 'host-pa8'`).Scan(&by); err != nil {
		t.Fatal(err)
	}
	if actor != "operator:"+operatorSub || by != operatorSub {
		t.Errorf("actor %q created_by %q, want operator:%s and %s", actor, by, operatorSub, operatorSub)
	}
}

// covers: registerEmbeddingClient 409
// A row with a NULL registration_hash (registered before the column, or a
// seed row) never equals a request's hash: the same client_id is 409, and
// nothing is written.
func TestRegisterEmbeddingClientNullHashRowIs409(t *testing.T) {
	v := newIDEnv(t, nil)
	if _, err := platformtest.Exec(t.Context(), v.e.super, subjects.PlatformEmbeddingClientRegistry, "host-null", platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('host-null', 'Old', 'browser', 'seed')`); err != nil {
		t.Fatal(err)
	}
	entries := v.count(t, `SELECT count(*) FROM platform_audit_log`)
	rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "null", registerBody("host-null", "Sample host app"))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if name, _ := v.registryRowName(t, "host-null"); name != "Old" {
		t.Errorf("display_name = %q, want Old", name)
	}
	if after := v.count(t, `SELECT count(*) FROM platform_audit_log`); after != entries {
		t.Errorf("platform entries %d, want %d", after, entries)
	}
}

func (v *idEnv) registryRowName(t *testing.T, clientID string) (string, error) {
	t.Helper()
	var name string
	err := v.e.super.QueryRow(t.Context(), `SELECT display_name FROM embedding_client_registry WHERE client_id = $1`, clientID).Scan(&name)
	return name, err
}

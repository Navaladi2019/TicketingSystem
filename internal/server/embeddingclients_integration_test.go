//go:build integration

// TICK-815 (S23 P8-10): PUT and GET /api/v1/embedding-clients/{client_id}
// against a real PostgreSQL, through the real handler. Helpers are in
// entitytypes_integration_test.go and numberformats_integration_test.go.

package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	ecPath       = "/api/v1/embedding-clients/"
	ecClient     = "kit-host"
	ecRetired    = "kit-retired"
	ecOnlyThere  = "kit-other" // registered, no tenant opts in
	ecPutCreate  = `{"state":"enabled","allowed_origins":["https://host.example.test"]}`
	ecPutChanged = `{"state":"disabled","allowed_origins":["https://host.example.test","https://other.example.test:8443"],"rate_limit_share":0.25}`
)

// ecRegister registers the host apps the scenarios use, each with its
// platform_audit_log entry (ADR-004-A3 A3-9, TICK-1266).
func ecRegister(t *testing.T, e *etEnv) {
	t.Helper()
	for _, c := range []struct{ id, state string }{{ecClient, "active"}, {ecRetired, "retired"}, {ecOnlyThere, "active"}} {
		if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, c.id, platformtest.Create,
			`INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by)
			VALUES ($1, $1, 'browser', $2, 'operator-sub')`, c.id, c.state); err != nil {
			t.Fatal(err)
		}
	}
}

func ecCount(t *testing.T, e *etEnv, query string, args ...any) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ecRows counts embedding_client rows of every tenant; ecAudits counts
// audit entries of the embedding_client subject, optionally of one action.
func ecRows(t *testing.T, e *etEnv) int {
	return ecCount(t, e, "SELECT count(*) FROM embedding_client")
}

func ecAudits(t *testing.T, e *etEnv, action string) int {
	t.Helper()
	return ecCount(t, e, "SELECT count(*) FROM audit_log WHERE subject_type = 'embedding_client' AND ($1 = '' OR action = $1)", action)
}

func (e *etEnv) ecPut(t *testing.T, token, client, idem, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.doIf(t, http.MethodPut, ecPath+client, token, idem, ifMatch, body)
}

type ecBody struct {
	ClientID          string   `json:"client_id"`
	State             string   `json:"state"`
	AllowedOrigins    []string `json:"allowed_origins"`
	RateLimitShare    float64  `json:"rate_limit_share"`
	Version           int64    `json:"version"`
	OrganizationAlias string   `json:"organization_alias"`
	IdPHint           string   `json:"idp_hint"`
}

func ecDecode(t *testing.T, rec *httptest.ResponseRecorder) ecBody {
	t.Helper()
	var b ecBody
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
		t.Fatalf("got %d %s, want a 200 EmbeddingClient", rec.Code, rec.Body)
	}
	return b
}

// covers: putEmbeddingClient 200
// covers: getEmbeddingClient 200
func TestEmbeddingClientCreateUpdateGet(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)

	rec := e.ecPut(t, "admin-a", ecClient, "k1", "", ecPutCreate)
	b := ecDecode(t, rec)
	if rec.Header().Get("ETag") != `W/"1"` || b.Version != 1 || b.State != "enabled" || b.RateLimitShare != 0.5 || len(b.AllowedOrigins) != 1 {
		t.Fatalf("create = %s %s", rec.Header().Get("ETag"), rec.Body)
	}
	// The pair is computed from the caller's tenant id (D1-A1.3).
	if b.OrganizationAlias != onboard.Alias(e.a.id) || b.IdPHint != keycloak.TenantIdPAlias(e.a.id) {
		t.Errorf("pair = %q %q, want %q %q", b.OrganizationAlias, b.IdPHint, onboard.Alias(e.a.id), keycloak.TenantIdPAlias(e.a.id))
	}
	// created_by is the token's principal; one create entry by the same actor.
	var createdBy, actor string
	var action string
	if err := e.super.QueryRow(t.Context(), `SELECT c.created_by::text, a.actor_principal_id::text, a.action
		FROM embedding_client c JOIN audit_log a ON a.subject_id = c.id AND a.subject_type = 'embedding_client'
		WHERE c.tenant_id = $1`, e.a.id).Scan(&createdBy, &actor, &action); err != nil {
		t.Fatal(err)
	}
	if createdBy != e.a.admin.PrincipalID.String() || actor != createdBy || action != "create" {
		t.Errorf("created_by = %s, actor = %s, action = %s; want the admin %s and create", createdBy, actor, action, e.a.admin.PrincipalID)
	}

	// An update with a fresh If-Match moves the version and audits an update.
	rec = e.ecPut(t, "admin-a", ecClient, "k2", `W/"1"`, ecPutChanged)
	b = ecDecode(t, rec)
	if rec.Header().Get("ETag") != `W/"2"` || b.Version != 2 || b.State != "disabled" || b.RateLimitShare != 0.25 || len(b.AllowedOrigins) != 2 {
		t.Fatalf("update = %s %s", rec.Header().Get("ETag"), rec.Body)
	}
	if n := ecAudits(t, e, "update"); n != 1 {
		t.Errorf("update entries = %d, want 1", n)
	}
	// An update without a share keeps the current one.
	b = ecDecode(t, e.ecPut(t, "admin-a", ecClient, "k3", `W/"2"`, `{"state":"enabled","allowed_origins":[]}`))
	if b.RateLimitShare != 0.25 || b.Version != 3 || len(b.AllowedOrigins) != 0 {
		t.Errorf("update without a share = %+v", b)
	}

	// GET: 200, the same pair, and one read entry naming the version read.
	got := e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", "")
	g := ecDecode(t, got)
	if got.Header().Get("ETag") != `W/"3"` || g.Version != 3 || g.OrganizationAlias != onboard.Alias(e.a.id) || g.IdPHint != keycloak.TenantIdPAlias(e.a.id) {
		t.Errorf("get = %s %s", got.Header().Get("ETag"), got.Body)
	}
	var vb, va int64
	var hashLen int
	if err := e.super.QueryRow(t.Context(), `SELECT version_before, version_after, octet_length(content_sha256) FROM audit_log
		WHERE tenant_id = $1 AND subject_type = 'embedding_client' AND action = 'read'`, e.a.id).Scan(&vb, &va, &hashLen); err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if vb != 3 || va != 3 || hashLen != 32 {
		t.Errorf("read entry = %d %d %d, want version 3 before and after and a 32-byte hash", vb, va, hashLen)
	}
	// Every GET is audited; the audit is the only thing a GET writes.
	rows := ecRows(t, e)
	e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", "")
	if n := ecAudits(t, e, "read"); n != 2 || ecRows(t, e) != rows {
		t.Errorf("after a second GET: read entries = %d, rows = %d (was %d)", n, ecRows(t, e), rows)
	}
}

// covers: putEmbeddingClient 400
func TestEmbeddingClientPutRefusesBadBodiesAndWritesNothing(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	for name, body := range map[string]string{
		"wildcard":       `{"state":"enabled","allowed_origins":["https://ok.example.test","*"]}`,
		"subdomain star": `{"state":"enabled","allowed_origins":["https://*.example.test"]}`,
		"path":           `{"state":"enabled","allowed_origins":["https://a.example/path"]}`,
		"trailing slash": `{"state":"enabled","allowed_origins":["https://a.example/"]}`,
		"query":          `{"state":"enabled","allowed_origins":["https://a.example?x=1"]}`,
		"fragment":       `{"state":"enabled","allowed_origins":["https://a.example#x"]}`,
		"http":           `{"state":"enabled","allowed_origins":["http://a.example"]}`,
		"http localhost": `{"state":"enabled","allowed_origins":["http://localhost:3000"]}`,
		"uppercase":      `{"state":"enabled","allowed_origins":["https://A.example"]}`,
		"userinfo":       `{"state":"enabled","allowed_origins":["https://u@a.example"]}`,
		"bad port":       `{"state":"enabled","allowed_origins":["https://a.example:99999"]}`,
		"not a string":   `{"state":"enabled","allowed_origins":[7]}`,
		"duplicate":      `{"state":"enabled","allowed_origins":["https://a.example","https://a.example"]}`,
		"no origins":     `{"state":"enabled"}`,
		"no state":       `{"allowed_origins":[]}`,
		"bad state":      `{"state":"paused","allowed_origins":[]}`,
		"share zero":     `{"state":"enabled","allowed_origins":[],"rate_limit_share":0}`,
		"share above 1":  `{"state":"enabled","allowed_origins":[],"rate_limit_share":1.01}`,
		"share 3 digits": `{"state":"enabled","allowed_origins":[],"rate_limit_share":0.333}`,
		"not an object":  `[]`,
	} {
		rec := e.ecPut(t, "admin-a", ecClient, "bad-"+name, "", body)
		nfProblem(t, rec, http.StatusBadRequest, "validation_failed")
	}
	// The failing entry's index is the pointer; the input is not echoed.
	rec := e.ecPut(t, "admin-a", ecClient, "bad-index", "", `{"state":"enabled","allowed_origins":["https://ok.example.test","https://a.example/path"]}`)
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"/allowed_origins/1"`)) || bytes.Contains(rec.Body.Bytes(), []byte("a.example/path")) {
		t.Errorf("pointer or echo: %s", rec.Body)
	}
	if ecRows(t, e) != 0 || ecAudits(t, e, "") != 0 {
		t.Errorf("rows = %d, audit entries = %d, want 0 and 0", ecRows(t, e), ecAudits(t, e, ""))
	}
}

// covers: putEmbeddingClient 400
func TestEmbeddingClientDevOriginsOnlyWhenDev(t *testing.T) {
	e := newETEnvWith(t, server.WithDevOrigins(true))
	ecRegister(t, e)
	rec := e.ecPut(t, "admin-a", ecClient, "dev1", "", `{"state":"enabled","allowed_origins":["http://localhost:5173","https://a.example"]}`)
	if b := ecDecode(t, rec); len(b.AllowedOrigins) != 2 {
		t.Errorf("dev origins = %v", b.AllowedOrigins)
	}
	// Dev admits localhost only, not any http host.
	nfProblem(t, e.ecPut(t, "admin-a", ecClient, "dev2", `W/"1"`, `{"state":"enabled","allowed_origins":["http://a.example"]}`), http.StatusBadRequest, "validation_failed")
}

// covers: putEmbeddingClient 400
func TestEmbeddingClientPutRefusesTheReadOnlyPairAndCreatedBy(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	ok := `"state":"enabled","allowed_origins":["https://a.example"]`
	for name, body := range map[string]string{
		"organization_alias": `{` + ok + `,"organization_alias":"t-` + e.a.id.String() + `"}`,
		"idp_hint":           `{` + ok + `,"idp_hint":"idp-` + e.a.id.String() + `"}`,
		"both":               `{` + ok + `,"organization_alias":"x","idp_hint":"y"}`,
		"created_by":         `{` + ok + `,"created_by":"` + e.b.admin.PrincipalID.String() + `"}`,
		"tenant_id":          `{` + ok + `,"tenant_id":"` + e.b.id.String() + `"}`,
	} {
		rec := e.ecPut(t, "admin-a", ecClient, "pair-"+name, "", body)
		nfProblem(t, rec, http.StatusBadRequest, "unknown_field")
		for _, leak := range []string{e.a.id.String(), e.b.id.String(), e.b.admin.PrincipalID.String()} {
			if bytes.Contains(rec.Body.Bytes(), []byte(leak)) {
				t.Errorf("%s: the body echoes %s: %s", name, leak, rec.Body)
			}
		}
	}
	if ecRows(t, e) != 0 || ecAudits(t, e, "") != 0 {
		t.Errorf("rows = %d, audit entries = %d, want 0 and 0", ecRows(t, e), ecAudits(t, e, ""))
	}
}

// covers: putEmbeddingClient 401
// covers: putEmbeddingClient 403
// covers: getEmbeddingClient 401
// covers: getEmbeddingClient 403
func TestEmbeddingClientNeedsATenantAdmin(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	nfProblem(t, e.ecPut(t, "", ecClient, "n1", "", ecPutCreate), http.StatusUnauthorized, "invalid_token")
	nfProblem(t, e.do(t, http.MethodGet, ecPath+ecClient, "", "", ""), http.StatusUnauthorized, "invalid_token")
	for _, tok := range []string{"user-a", "lookalike-a"} {
		nfProblem(t, e.ecPut(t, tok, ecClient, "n2-"+tok, "", ecPutCreate), http.StatusForbidden, "forbidden")
		// A known and an unknown client_id answer the same 403: the role
		// gate runs before any lookup (D1-A1.7 (1)).
		known := e.do(t, http.MethodGet, ecPath+ecClient, tok, "", "")
		unknown := e.do(t, http.MethodGet, ecPath+"never-registered", tok, "", "")
		nfProblem(t, known, http.StatusForbidden, "forbidden")
		if stripInstance(known.Body.Bytes()) != stripInstance(unknown.Body.Bytes()) {
			t.Errorf("403 differs: %s vs %s", known.Body, unknown.Body)
		}
	}
	if ecRows(t, e) != 0 || ecAudits(t, e, "") != 0 {
		t.Errorf("rows = %d, audit entries = %d, want 0 and 0", ecRows(t, e), ecAudits(t, e, ""))
	}
}

// stripInstance drops the per-request instance from a problem body.
func stripInstance(b []byte) string {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return string(b)
	}
	delete(m, "instance")
	out, _ := json.Marshal(m)
	return string(out)
}

// covers: putEmbeddingClient 404
func TestEmbeddingClientPutNotRegistered(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	for _, id := range []string{"never-registered", ecRetired} {
		nfProblem(t, e.ecPut(t, "admin-a", id, "nr-"+id, "", ecPutCreate), http.StatusNotFound, "embedding_client_not_registered")
	}
	if ecRows(t, e) != 0 || ecAudits(t, e, "") != 0 {
		t.Errorf("rows = %d, audit entries = %d, want 0 and 0", ecRows(t, e), ecAudits(t, e, ""))
	}
}

// covers: putEmbeddingClient 412
// covers: putEmbeddingClient 428
func TestEmbeddingClientPutIfMatch(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	// First create needs none.
	ecDecode(t, e.ecPut(t, "admin-a", ecClient, "m1", "", ecPutCreate))
	for i, im := range []string{"", "*", "  "} {
		nfProblem(t, e.ecPut(t, "admin-a", ecClient, "m2-"+strconv.Itoa(i), im, ecPutChanged), http.StatusPreconditionRequired, "if_match_required")
	}
	stale := e.ecPut(t, "admin-a", ecClient, "m3", `W/"9"`, ecPutChanged)
	nfProblem(t, stale, http.StatusPreconditionFailed, "version_conflict")
	if stale.Header().Get("ETag") != `W/"1"` {
		t.Errorf("412 ETag = %q, want W/\"1\"", stale.Header().Get("ETag"))
	}
	if b := ecDecode(t, e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", "")); b.Version != 1 || b.State != "enabled" {
		t.Errorf("row after refused updates = %+v", b)
	}
	if n := ecAudits(t, e, "update"); n != 0 {
		t.Errorf("update entries after refused updates = %d, want 0", n)
	}
}

// covers: putEmbeddingClient 200
func TestEmbeddingClientPutReplayWritesOnce(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	first := e.ecPut(t, "admin-a", ecClient, "same-key", "", ecPutCreate)
	replay := e.ecPut(t, "admin-a", ecClient, "same-key", "", ecPutCreate)
	if first.Code != http.StatusOK || replay.Code != http.StatusOK || first.Body.String() != replay.Body.String() {
		t.Fatalf("first = %d %s, replay = %d %s", first.Code, first.Body, replay.Code, replay.Body)
	}
	if ecRows(t, e) != 1 || ecAudits(t, e, "create") != 1 {
		t.Errorf("rows = %d, create entries = %d, want 1 and 1", ecRows(t, e), ecAudits(t, e, "create"))
	}
	if b := ecDecode(t, e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", "")); b.Version != 1 {
		t.Errorf("version after a replay = %d, want 1", b.Version)
	}
}

// covers: putEmbeddingClient 200
// covers: getEmbeddingClient 404
func TestEmbeddingClientTenantsAreIndependent(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	ecDecode(t, e.ecPut(t, "admin-a", ecClient, "a1", "", ecPutCreate))
	// B's PUT of the same client_id creates B's own row, without an If-Match.
	b := ecDecode(t, e.ecPut(t, "admin-b", ecClient, "b1", "", `{"state":"disabled","allowed_origins":["https://b.example.test"],"rate_limit_share":0.75}`))
	if b.Version != 1 || b.OrganizationAlias != onboard.Alias(e.b.id) || b.IdPHint != keycloak.TenantIdPAlias(e.b.id) {
		t.Errorf("B's row = %+v", b)
	}
	a := ecDecode(t, e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", ""))
	if a.State != "enabled" || a.RateLimitShare != 0.5 || a.Version != 1 || a.AllowedOrigins[0] != "https://host.example.test" {
		t.Errorf("A's row after B's PUT = %+v", a)
	}
	if ecRows(t, e) != 2 {
		t.Errorf("rows = %d, want 2", ecRows(t, e))
	}
	// B updates its own row; A's version does not move.
	ecDecode(t, e.ecPut(t, "admin-b", ecClient, "b2", `W/"1"`, ecPutCreate))
	if a := ecDecode(t, e.do(t, http.MethodGet, ecPath+ecClient, "admin-a", "", "")); a.Version != 1 {
		t.Errorf("A's version after B's update = %d, want 1", a.Version)
	}
}

// covers: getEmbeddingClient 404
func TestEmbeddingClientGet404IsOneBody(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	// Only tenant A opted in to ecClient; ecRetired has a row, then retires.
	ecDecode(t, e.ecPut(t, "admin-a", ecClient, "g1", "", ecPutCreate))
	if err := platformtest.RegisterClient(t.Context(), e.super, "kit-late", "kit-late", "browser", "op"); err != nil {
		t.Fatal(err)
	}
	ecDecode(t, e.ecPut(t, "admin-a", "kit-late", "g2", "", ecPutCreate))
	if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, "kit-late", platformtest.StateChange,
		`UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'kit-late'`); err != nil {
		t.Fatal(err)
	}
	reads := ecAudits(t, e, "read")
	unknown := e.do(t, http.MethodGet, ecPath+"never-registered", "admin-b", "", "")
	retired := e.do(t, http.MethodGet, ecPath+"kit-late", "admin-a", "", "")    // a row, retired client
	noRow := e.do(t, http.MethodGet, ecPath+ecClient, "admin-b", "", "")        // registered, B never opted in
	unusedOne := e.do(t, http.MethodGet, ecPath+ecOnlyThere, "admin-a", "", "") // registered, nobody opted in
	nfProblem(t, unknown, http.StatusNotFound, "not_found")
	for name, rec := range map[string]*httptest.ResponseRecorder{"retired": retired, "no row": noRow, "unused": unusedOne} {
		if !bytes.Equal(rec.Body.Bytes(), unknown.Body.Bytes()) || rec.Code != unknown.Code || rec.Header().Get("Content-Type") != unknown.Header().Get("Content-Type") {
			t.Errorf("%s 404 differs from the unknown client's:\n%d %s\n%d %s", name, rec.Code, rec.Body, unknown.Code, unknown.Body)
		}
	}
	for _, f := range []string{e.a.id.String(), e.b.id.String(), "organization_alias", "idp_hint", "instance"} {
		if bytes.Contains(unknown.Body.Bytes(), []byte(f)) {
			t.Errorf("404 body carries %q: %s", f, unknown.Body)
		}
	}
	// A 404 or a 403 GET writes no entry.
	if n := ecAudits(t, e, "read"); n != reads {
		t.Errorf("read entries after four 404 GETs = %d, want %d", n, reads)
	}
}

// covers: putEmbeddingClient 428
func TestEmbeddingClientConcurrentFirstPutGivesOne200AndOne428(t *testing.T) {
	e := newETEnv(t)
	ecRegister(t, e)
	start := make(chan struct{})
	// One send per request, so a status is never paired with the other's body.
	type result struct {
		code int
		body string
	}
	results := make(chan result, 2)
	for _, key := range []string{"race-1", "race-2"} {
		go func() {
			<-start
			rec := e.ecPut(t, "admin-a", ecClient, key, "", ecPutCreate)
			results <- result{code: rec.Code, body: rec.Body.String()}
		}()
	}
	close(start)
	got := map[int]int{}
	var lost string
	for range 2 {
		r := <-results
		got[r.code]++
		if r.code != http.StatusOK {
			lost = r.body
		}
	}
	if got[http.StatusOK] != 1 || got[http.StatusPreconditionRequired] != 1 {
		t.Fatalf("status codes = %v, want one 200 and one 428", got)
	}
	if !bytes.Contains([]byte(lost), []byte("if_match_required")) {
		t.Errorf("the loser's body = %s, want if_match_required", lost)
	}
	if n := ecRows(t, e); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if n := ecAudits(t, e, "create"); n != 1 {
		t.Errorf("create entries = %d, want 1", n)
	}
}

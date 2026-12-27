//go:build integration

// TICK-1667 (S85, ADR-023 D16): GET /api/v1/adapters and
// PUT /api/v1/adapters/{key} against a real PostgreSQL, through the real
// handler. Helpers are in entitytypes_integration_test.go and
// numberformats_integration_test.go.

package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

const (
	adPath = "/api/v1/adapters"
	adHook = adPath + "/webhook.generic"
	adOn   = `{"enabled":true,"adapter_version":1,"config":{}}`
	adOff  = `{"enabled":false,"adapter_version":1,"config":{}}`
)

type adItem struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Port        string `json:"port"`
	Versions    []struct {
		Version      int            `json:"version"`
		Features     []string       `json:"features"`
		ConfigSchema map[string]any `json:"config_schema"`
		Deprecated   bool           `json:"deprecated"`
	} `json:"versions"`
	Enabled        bool            `json:"enabled"`
	AdapterVersion int             `json:"adapter_version"`
	Config         json.RawMessage `json:"config"`
	Version        int64           `json:"version"`
}

func (e *etEnv) adPut(t *testing.T, token, idem, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.doIf(t, http.MethodPut, adHook, token, idem, ifMatch, body)
}

func adDecode(t *testing.T, rec *httptest.ResponseRecorder) adItem {
	t.Helper()
	var it adItem
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &it) != nil {
		t.Fatalf("got %d %s, want a 200 Adapter", rec.Code, rec.Body)
	}
	return it
}

// adHookOf lists as token and returns webhook.generic.
func (e *etEnv) adHookOf(t *testing.T, token string) adItem {
	t.Helper()
	rec := e.do(t, http.MethodGet, adPath, token, "", "")
	var l struct {
		Items []adItem `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &l) != nil {
		t.Fatalf("got %d %s, want a 200 AdapterList", rec.Code, rec.Body)
	}
	for _, it := range l.Items {
		if it.Key == "webhook.generic" {
			return it
		}
	}
	t.Fatalf("no webhook.generic in %s", rec.Body)
	return adItem{}
}

// adWrites counts tenant_adapter rows and their audit entries, of every tenant.
func adWrites(t *testing.T, e *etEnv) (rows, entries int) {
	t.Helper()
	return ecCount(t, e, "SELECT count(*) FROM tenant_adapter"),
		ecCount(t, e, "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_adapter'")
}

func adWantWrites(t *testing.T, e *etEnv, rows, entries int) {
	t.Helper()
	if r, n := adWrites(t, e); r != rows || n != entries {
		t.Errorf("rows = %d, audit entries = %d, want %d and %d", r, n, rows, entries)
	}
}

// adStrangers adds to tenant A's admin group callers that are not people: an
// app's service account, and an AI and a system principal, for which no token
// exists yet. It returns every token that must get 403.
func (e *etEnv) adStrangers() []string {
	out := []string{"user-a", "lookalike-a"}
	for _, kind := range []string{identity.PrincipalKindIntegration, "ai", identity.PrincipalKindSystem, ""} {
		p := e.a.admin
		p.PrincipalID, p.Kind = uuid.New(), kind
		e.tokens["admin-kind-"+kind] = p
		out = append(out, "admin-kind-"+kind)
	}
	return out
}

// covers: listAdapters 200
func TestAdaptersListDefaults(t *testing.T) {
	e := newETEnv(t)
	it := e.adHookOf(t, "admin-a")
	if it.Name != "Webhook" || it.Description != "Receives signed messages from another system." || it.Port != "inbound.webhook" ||
		it.Enabled || it.AdapterVersion != 1 || string(it.Config) != "{}" || it.Version != 0 {
		t.Errorf("default = %+v", it)
	}
	if len(it.Versions) != 1 || it.Versions[0].Version != 1 || it.Versions[0].Features == nil || it.Versions[0].Deprecated ||
		it.Versions[0].ConfigSchema["additionalProperties"] != false {
		t.Errorf("versions = %+v", it.Versions)
	}
	adWantWrites(t, e, 0, 0)
}

// covers: listAdapters 401 403
// covers: putAdapter 401 403
func TestAdaptersNeedAPersonWhoIsAdmin(t *testing.T) {
	e := newETEnv(t)
	nfProblem(t, e.do(t, http.MethodGet, adPath, "", "", ""), http.StatusUnauthorized, "invalid_token")
	nfProblem(t, e.adPut(t, "", "n0", `W/"0"`, adOn), http.StatusUnauthorized, "invalid_token")
	for _, tok := range e.adStrangers() {
		nfProblem(t, e.do(t, http.MethodGet, adPath, tok, "", ""), http.StatusForbidden, "forbidden")
		nfProblem(t, e.adPut(t, tok, "n1", `W/"0"`, adOn), http.StatusForbidden, "forbidden")
		// The caller is checked before the body and the key.
		nfProblem(t, e.doIf(t, http.MethodPut, adPath+"/no.such", tok, "n2", "", `{"x":1}`), http.StatusForbidden, "forbidden")
	}
	adWantWrites(t, e, 0, 0)
}

// covers: putAdapter 200
func TestAdapterPutCreatesAndUpdates(t *testing.T) {
	e := newETEnv(t)
	for i, step := range []struct {
		body, action string
		enabled      bool
	}{
		{adOn, "enable", true},
		{adOn, "update", true}, // unchanged: still a new version
		{adOff, "disable", false},
		{adOff, "update", false},
		{adOn, "enable", true},
	} {
		v := int64(i + 1)
		rec := e.adPut(t, "admin-a", "s"+strconv.Itoa(i), etag1(v-1), step.body)
		it := adDecode(t, rec)
		if rec.Header().Get("ETag") != etag1(v) || it.Version != v || it.Enabled != step.enabled || it.AdapterVersion != 1 ||
			string(it.Config) != "{}" || it.Name != "Webhook" || it.Description == "" || len(it.Versions) != 1 {
			t.Fatalf("step %d = %s %s", i, rec.Header().Get("ETag"), rec.Body)
		}
		if got := e.adHookOf(t, "admin-a"); got.Version != v || got.Enabled != step.enabled {
			t.Errorf("step %d: list = %+v", i, got)
		}
		var action, actor string
		var before *int64
		var hashLen int
		if err := e.super.QueryRow(t.Context(), `SELECT l.action, l.actor_principal_id::text, l.version_before, octet_length(l.content_sha256)
			FROM audit_log l JOIN tenant_adapter a ON a.tenant_id = l.tenant_id AND a.id = l.subject_id
			WHERE l.subject_type = 'tenant_adapter' AND l.version_after = $1`, v).Scan(&action, &actor, &before, &hashLen); err != nil {
			t.Fatalf("step %d: audit entry: %v", i, err)
		}
		if action != step.action || actor != e.a.admin.PrincipalID.String() || hashLen != 32 || (before == nil) != (i == 0) || (before != nil && *before != v-1) {
			t.Errorf("step %d: entry = %s by %s, version before %v; want %s by the admin", i, action, actor, before, step.action)
		}
	}
	// The first entry holds what was set.
	var diff string
	if err := e.super.QueryRow(t.Context(), "SELECT diff::text FROM audit_log WHERE subject_type = 'tenant_adapter' AND version_after = 1").Scan(&diff); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"enabled", "adapter_version", "config"} {
		if !strings.Contains(diff, name) {
			t.Errorf("diff %s lacks %s", diff, name)
		}
	}
	adWantWrites(t, e, 1, 5)
}

// A connector that stays off is no "disable".
// covers: putAdapter 200
func TestAdapterPutCreatesSwitchedOff(t *testing.T) {
	e := newETEnv(t)
	if it := adDecode(t, e.adPut(t, "admin-a", "o1", `W/"0"`, adOff)); it.Enabled || it.Version != 1 {
		t.Errorf("item = %+v", it)
	}
	if n := ecCount(t, e, "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_adapter' AND action = 'update' AND version_before IS NULL"); n != 1 {
		t.Errorf("update entries = %d, want 1", n)
	}
}

// covers: putAdapter 400 404 422
func TestAdapterPutRefusedWritesNothing(t *testing.T) {
	e := newETEnv(t)
	// The contract validator answers a wrong type, with a pointer below /body.
	for i, tc := range []struct {
		name, path, body string
		status           int
		code, pointer    string
	}{
		{"not an object", adHook, `[]`, 400, "validation_failed", ""},
		{"no enabled", adHook, `{"adapter_version":1,"config":{}}`, 400, "validation_failed", "/enabled"},
		{"no version", adHook, `{"enabled":true,"config":{}}`, 400, "validation_failed", "/adapter_version"},
		{"no config", adHook, `{"enabled":true,"adapter_version":1}`, 400, "validation_failed", "/config"},
		{"enabled null", adHook, `{"enabled":null,"adapter_version":1,"config":{}}`, 400, "validation_failed", "/body/enabled"},
		{"enabled text", adHook, `{"enabled":"yes","adapter_version":1,"config":{}}`, 400, "validation_failed", "/body/enabled"},
		{"version null", adHook, `{"enabled":true,"adapter_version":null,"config":{}}`, 400, "validation_failed", "/body/adapter_version"},
		{"version fraction", adHook, `{"enabled":true,"adapter_version":1.5,"config":{}}`, 400, "validation_failed", "/body/adapter_version"},
		{"config null", adHook, `{"enabled":true,"adapter_version":1,"config":null}`, 400, "validation_failed", "/body/config"},
		{"config list", adHook, `{"enabled":true,"adapter_version":1,"config":[]}`, 400, "validation_failed", "/body/config"},
		{"unknown member", adHook, `{"enabled":true,"adapter_version":1,"config":{},"tenant_id":"x"}`, 400, "unknown_field", ""},
		{"name", adHook, `{"enabled":true,"adapter_version":1,"config":{},"name":"Mine"}`, 400, "unknown_field", ""},
		{"description", adHook, `{"enabled":true,"adapter_version":1,"config":{},"description":"Mine"}`, 400, "unknown_field", ""},
		{"unknown connector", adPath + "/webhook.nope", adOn, 404, "not_found", ""},
		{"impossible key", adPath + "/a%00b", adOn, 404, "not_found", ""},
		{"version not in the catalogue", adHook, `{"enabled":true,"adapter_version":2,"config":{}}`, 422, "adapter_version_unsupported", ""},
		{"version 0", adHook, `{"enabled":true,"adapter_version":0,"config":{}}`, 422, "adapter_version_unsupported", ""},
		{"unknown config member", adHook, `{"enabled":true,"adapter_version":1,"config":{"a/b":"s3cret"}}`, 422, "adapter_config_invalid", "/config/a~1b"},
		{"duplicate member", adHook, `{"enabled":true,"enabled":false,"adapter_version":1,"config":{}}`, 422, "adapter_config_invalid", "/body/enabled"},
	} {
		rec := e.doIf(t, http.MethodPut, tc.path, "admin-a", "r"+strconv.Itoa(i), `W/"0"`, tc.body)
		var p struct {
			Code   string `json:"code"`
			Errors []struct {
				Pointer string `json:"pointer"`
			} `json:"errors"`
		}
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Code != tc.code {
			t.Errorf("%s: got %d %s, want %d %s", tc.name, rec.Code, rec.Body, tc.status, tc.code)
			continue
		}
		if tc.pointer != "" && (len(p.Errors) != 1 || p.Errors[0].Pointer != tc.pointer) {
			t.Errorf("%s: errors = %+v, want one at %s", tc.name, p.Errors, tc.pointer)
		}
		if strings.Contains(rec.Body.String(), "s3cret") {
			t.Errorf("%s: the answer repeats a value: %s", tc.name, rec.Body)
		}
	}
	adWantWrites(t, e, 0, 0)
}

// covers: putAdapter 412 428
func TestAdapterPutIfMatch(t *testing.T) {
	e := newETEnv(t)
	refused := func(key, ifMatch string, status int, code, current string) {
		t.Helper()
		rec := e.adPut(t, "admin-a", key, ifMatch, adOff)
		nfProblem(t, rec, status, code)
		if got := rec.Header().Get("ETag"); got != current {
			t.Errorf("If-Match %q: ETag = %q, want %q", ifMatch, got, current)
		}
	}
	// Creating needs W/"0": no header is 428, and an unreadable one is not 0.
	refused("m1", "", http.StatusPreconditionRequired, "if_match_required", "")
	refused("m2", "*", http.StatusPreconditionRequired, "if_match_required", "")
	refused("m3", `W/"1"`, http.StatusPreconditionFailed, "version_conflict", `W/"0"`)
	refused("m4", `"abc"`, http.StatusPreconditionFailed, "version_conflict", `W/"0"`)
	adWantWrites(t, e, 0, 0)
	adDecode(t, e.adPut(t, "admin-a", "m5", `W/"0"`, adOn))
	refused("m6", "", http.StatusPreconditionRequired, "if_match_required", "")
	refused("m7", `W/"0"`, http.StatusPreconditionFailed, "version_conflict", `W/"1"`)
	refused("m8", `W/"2"`, http.StatusPreconditionFailed, "version_conflict", `W/"1"`)
	if it := e.adHookOf(t, "admin-a"); !it.Enabled || it.Version != 1 {
		t.Errorf("after refused changes = %+v", it)
	}
	adWantWrites(t, e, 1, 1)
}

// covers: putAdapter 200 412
func TestAdapterConcurrentCreates(t *testing.T) {
	e := newETEnv(t)
	const n = 6
	recs := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { recs[i] = e.adPut(t, "admin-a", "c"+strconv.Itoa(i), `W/"0"`, adOn) })
	}
	wg.Wait()
	created := 0
	for _, rec := range recs {
		if rec.Code == http.StatusOK {
			created++
			continue
		}
		nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
		if rec.Header().Get("ETag") != `W/"1"` {
			t.Errorf("412 ETag = %q", rec.Header().Get("ETag"))
		}
	}
	if created != 1 {
		t.Errorf("%d creates succeeded, want 1", created)
	}
	adWantWrites(t, e, 1, 1)
}

// covers: putAdapter 200
func TestAdapterPutReplayWritesOnce(t *testing.T) {
	e := newETEnv(t)
	first := e.adPut(t, "admin-a", "same", `W/"0"`, adOn)
	replay := e.adPut(t, "admin-a", "same", `W/"0"`, adOn)
	adDecode(t, first)
	if replay.Code != http.StatusOK || first.Body.String() != replay.Body.String() || replay.Header().Get("ETag") != `W/"1"` {
		t.Errorf("replay = %d %s, want the first answer %s", replay.Code, replay.Body, first.Body)
	}
	adWantWrites(t, e, 1, 1)
}

// covers: listAdapters 200
// covers: putAdapter 200
func TestAdaptersTenantsAreIndependent(t *testing.T) {
	e := newETEnv(t)
	adDecode(t, e.adPut(t, "admin-b", "b1", `W/"0"`, adOn))
	if it := e.adHookOf(t, "admin-a"); it.Enabled || it.Version != 0 {
		t.Errorf("A sees B's change: %+v", it)
	}
	adDecode(t, e.adPut(t, "admin-a", "a1", `W/"0"`, adOn))
	adDecode(t, e.adPut(t, "admin-a", "a2", `W/"1"`, adOff))
	if it := e.adHookOf(t, "admin-b"); !it.Enabled || it.Version != 1 {
		t.Errorf("A's writes changed B's connector: %+v", it)
	}
	if n := ecCount(t, e, "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_adapter' AND tenant_id = $1", e.b.id); n != 1 {
		t.Errorf("B's audit entries = %d, want 1", n)
	}
}

// A version that this release lacks is shown as stored, and a PUT moves off it.
// covers: listAdapters 200
func TestAdaptersListShowsAStoredVersionTheReleaseLacks(t *testing.T) {
	e := newETEnv(t)
	adDecode(t, e.adPut(t, "admin-a", "v1", `W/"0"`, adOn))
	tx, err := e.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, q := range []string{"SET LOCAL session_replication_role = replica", "UPDATE tenant_adapter SET adapter_version = 9"} {
		if _, err := tx.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if it := e.adHookOf(t, "admin-a"); it.AdapterVersion != 9 || !it.Enabled || len(it.Versions) != 1 {
		t.Errorf("item = %+v", it)
	}
	if it := adDecode(t, e.adPut(t, "admin-a", "v2", `W/"1"`, adOff)); it.AdapterVersion != 1 {
		t.Errorf("after the PUT = %+v", it)
	}
}

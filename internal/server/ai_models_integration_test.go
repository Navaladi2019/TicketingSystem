//go:build integration

// TICK-1350 (S37, ADR-012 D7, D-13-21, D-13-22): /api/v1/ai against a real
// PostgreSQL, through the real handler. Helpers are in
// entitytypes_integration_test.go and numberformats_integration_test.go.

package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	aiModels   = "/api/v1/ai/models"
	aiOptions  = "/api/v1/ai/model-options"
	aiSettings = "/api/v1/ai/settings"

	// aiConfig marks everything a tenant must not see with SECRETMARK.
	aiConfig = `
currency: EUR
regions: [eu-central, us-east]
installation_models:
  - {name: standard, region: eu-central, address: "https://SECRETMARK.internal/v1", model: SECRETMARK-32b, price_input_micros: 777001, price_output_micros: 777002}
  - {name: plain, address: "http://10.9.9.9/SECRETMARK", model: SECRETMARK}
`
	aiOwn          = `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-x"}`
	aiInstallation = `{"role":"triage","installation_model":"standard"}`
	aiOn           = `{"opt_in":true,"residency":"eu-central","turn_text_retention_days":7}`
	aiOff          = `{"opt_in":false,"residency":null,"turn_text_retention_days":30}`
)

func aiInstallationOf(t *testing.T, yaml string) *settings.Installation {
	t.Helper()
	in, err := settings.ParseInstallation([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func newAIEnv(t *testing.T) *etEnv {
	t.Helper()
	return newETEnvWith(t, server.WithAI(aiInstallationOf(t, aiConfig)))
}

type aiModel struct {
	ID                string  `json:"id"`
	Version           int64   `json:"version"`
	Role              string  `json:"role"`
	Adapter           string  `json:"adapter"`
	BaseURL           *string `json:"base_url"`
	Model             *string `json:"model"`
	InstallationModel *string `json:"installation_model"`
	Region            *string `json:"region"`
	PriceInput        *int64  `json:"price_input_micros"`
	PriceOutput       *int64  `json:"price_output_micros"`
	State             string  `json:"state"`
	CreatedBy         struct {
		ID          string  `json:"id"`
		DisplayName *string `json:"display_name"`
	} `json:"created_by"`
	Versions []aiModel `json:"versions"`
}

func aiDecode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var v T
	if rec.Code != status || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, status)
	}
	return v
}

func (e *etEnv) aiPost(t *testing.T, token, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, aiModels, token, key, body)
}

func (e *etEnv) aiPut(t *testing.T, id string, version int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.doIf(t, http.MethodPut, aiModels+"/"+id, "admin-a", uuid.NewString(), etag1(version), body)
}

// aiCreate posts body as tenant A's admin.
func (e *etEnv) aiCreate(t *testing.T, body string) aiModel {
	t.Helper()
	return aiDecode[aiModel](t, e.aiPost(t, "admin-a", uuid.NewString(), body), http.StatusCreated)
}

func (e *etEnv) aiGet(t *testing.T, id string) aiModel {
	t.Helper()
	return aiDecode[aiModel](t, e.do(t, http.MethodGet, aiModels+"/"+id, "admin-a", "", ""), http.StatusOK)
}

// aiWantWrites compares the rows of both tables and their audit entries, of
// every tenant.
func aiWantWrites(t *testing.T, e *etEnv, models, tenants, entries int) {
	t.Helper()
	m, s := ecCount(t, e, "SELECT count(*) FROM ai_model_config"), ecCount(t, e, "SELECT count(*) FROM tenant_ai_settings")
	n := ecCount(t, e, "SELECT count(*) FROM audit_log WHERE subject_type IN ('ai_model_config', 'tenant_ai_settings')")
	if m != models || s != tenants || n != entries {
		t.Errorf("model versions = %d, settings = %d, audit entries = %d; want %d, %d and %d", m, s, n, models, tenants, entries)
	}
}

// aiProblem checks the answer's status, code and one pointer, if given.
func aiProblem(t *testing.T, name string, rec *httptest.ResponseRecorder, status int, code, pointer string) {
	t.Helper()
	var p struct {
		Code   string `json:"code"`
		Errors []struct {
			Pointer string `json:"pointer"`
		} `json:"errors"`
	}
	if rec.Code != status || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Code != code {
		t.Errorf("%s: got %d %s, want %d %s", name, rec.Code, rec.Body, status, code)
		return
	}
	if pointer != "" && (len(p.Errors) != 1 || p.Errors[0].Pointer != pointer) {
		t.Errorf("%s: errors = %+v, want one at %s", name, p.Errors, pointer)
	}
}

// aiSeedJob gives tenant A another model whose job is role. Only triage
// exists in code, so the row is a fixture.
func (e *etEnv) aiSeedJob(t *testing.T, role string) string {
	t.Helper()
	id := uuid.NewString()
	tx, err := e.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by)
		VALUES ($1, $2, 1, $3, 'ai.openai_compatible', 'https://203.0.113.10/v1', 'm', $4)`, e.a.id, id, role, e.a.admin.PrincipalID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return id
}

// covers: createAIModel 201
// covers: putAIModel 200
// covers: getAIModel 200
// covers: listAIModels 200
func TestAIModelVersions(t *testing.T) {
	e := newAIEnv(t)
	if _, err := e.super.Exec(t.Context(), "UPDATE principals SET display_name = 'Ada A.' WHERE id = $1", e.a.admin.PrincipalID); err != nil {
		t.Fatal(err)
	}
	rec := e.aiPost(t, "admin-a", "v1", `{"role":"triage","adapter":"ai.openai_compatible","base_url":"https://203.0.113.10/v1","model":"gpt-x","region":"eu-central","price_input_micros":400000,"price_output_micros":0,"credential":null}`)
	m := aiDecode[aiModel](t, rec, http.StatusCreated)
	if rec.Header().Get("ETag") != `W/"1"` || m.Version != 1 || m.Role != "triage" || m.Adapter != "ai.openai_compatible" || m.State != "active" ||
		*m.BaseURL != "https://203.0.113.10/v1" || *m.Model != "gpt-x" || m.InstallationModel != nil || *m.Region != "eu-central" ||
		*m.PriceInput != 400_000 || m.PriceOutput == nil || *m.PriceOutput != 0 ||
		m.CreatedBy.ID != e.a.admin.PrincipalID.String() || *m.CreatedBy.DisplayName != "Ada A." {
		t.Fatalf("created %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "@") {
		t.Errorf("the answer has an email address: %s", rec.Body)
	}

	// A new address with no region and no price stores none.
	rec = e.aiPut(t, m.ID, 1, `{"role":"triage","base_url":"https://203.0.113.11/v1","model":"gpt-y"}`)
	v2 := aiDecode[aiModel](t, rec, http.StatusOK)
	if rec.Header().Get("ETag") != `W/"2"` || v2.ID != m.ID || v2.Version != 2 || *v2.Model != "gpt-y" || v2.Region != nil || v2.PriceInput != nil || v2.PriceOutput != nil {
		t.Errorf("version 2 = %s", rec.Body)
	}
	got := e.aiGet(t, m.ID)
	if got.Version != 2 || len(got.Versions) != 2 || got.Versions[0].Version != 2 || got.Versions[0].State != "active" ||
		got.Versions[1].State != "superseded" || *got.Versions[1].BaseURL != "https://203.0.113.10/v1" || *got.Versions[1].Region != "eu-central" || *got.Versions[1].PriceInput != 400_000 {
		t.Errorf("model = %+v", got)
	}
	// Unchanged is still a new version.
	aiDecode[aiModel](t, e.aiPut(t, m.ID, 2, `{"role":"triage","base_url":"https://203.0.113.11/v1","model":"gpt-y"}`), http.StatusOK)
	list := aiDecode[struct{ Items []aiModel }](t, e.do(t, http.MethodGet, aiModels, "admin-a", "", ""), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].ID != m.ID || list.Items[0].Version != 3 {
		t.Errorf("list = %+v", list)
	}
	var actions string
	if err := e.super.QueryRow(t.Context(), `SELECT string_agg(action || ' ' || coalesce(version_before::text, '-') || ' ' || version_after || ' ' || (actor_principal_id = $2)::text, ', ' ORDER BY version_after)
		FROM audit_log WHERE subject_type = 'ai_model_config' AND subject_id = $1`, m.ID, e.a.admin.PrincipalID).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != "create - 1 true, update 1 2 true, update 2 3 true" {
		t.Errorf("audit entries = %s", actions)
	}
	aiWantWrites(t, e, 3, 0, 3)
}

// covers: createAIModel 201
// covers: putAIModel 200
func TestAIModelOfTheInstallation(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiInstallation)
	if *m.InstallationModel != "standard" || *m.Region != "eu-central" || m.BaseURL != nil || m.Model != nil || m.PriceInput != nil || m.CreatedBy.DisplayName != nil {
		t.Errorf("model = %+v", m)
	}
	v2 := aiDecode[aiModel](t, e.aiPut(t, m.ID, 1, `{"role":"triage","installation_model":"plain"}`), http.StatusOK)
	if *v2.InstallationModel != "plain" || v2.Region != nil {
		t.Errorf("version 2 = %+v, want no region", v2)
	}
}

// covers: createAIModel 400 422
// covers: putAIModel 400 422
func TestAIModelRefusedWritesNothing(t *testing.T) {
	e := newAIEnv(t)
	own := func(rest string) string {
		return `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"m"` + rest + `}`
	}
	at := func(u string) string { return `{"role":"triage","base_url":"` + u + `","model":"m"}` }
	refused := []struct {
		name, body    string
		status        int
		code, pointer string
	}{
		{"not an object", `[]`, 400, "validation_failed", ""},
		{"no role", `{"installation_model":"standard"}`, 400, "validation_failed", "/role"},
		{"role null", `{"role":null,"installation_model":"standard"}`, 400, "validation_failed", ""},
		{"empty region", own(`,"region":""`), 400, "validation_failed", ""},
		{"price text", own(`,"price_input_micros":"1","price_output_micros":1`), 400, "validation_failed", ""},
		{"price over int64", own(`,"price_input_micros":99999999999999999999,"price_output_micros":1`), 400, "validation_failed", ""},
		{"other adapter", own(`,"adapter":"ai.other"`), 400, "validation_failed", ""},
		{"unknown member", own(`,"tenant_id":"x"`), 400, "unknown_field", ""},
		{"duplicate member", own(`,"model":"n"`), 422, "ai_model_invalid", "/body/model"},
		{"unknown role", `{"role":"other","installation_model":"standard"}`, 422, "unknown_ai_role", "/role"},
		{"both targets", own(`,"installation_model":"standard"`), 422, "ai_model_invalid", "/installation_model"},
		{"no target", `{"role":"triage"}`, 422, "ai_model_invalid", "/base_url"},
		{"no model", `{"role":"triage","base_url":"https://203.0.113.10/v1"}`, 422, "ai_model_invalid", "/model"},
		{"model with installation model", `{"role":"triage","installation_model":"standard","model":"m"}`, 422, "ai_model_invalid", "/model"},
		{"model too long", `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"` + strings.Repeat("é", 257) + `"}`, 422, "ai_model_invalid", "/model"},
		{"model with U+0000", `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"a\u0000"}`, 422, "ai_model_invalid", "/model"},
		{"unknown region", own(`,"region":"mars"`), 422, "unknown_region", "/region"},
		{"region with installation model", `{"role":"triage","installation_model":"standard","region":"eu-central"}`, 422, "region_not_allowed", "/region"},
		{"unknown installation model", `{"role":"triage","installation_model":"gone"}`, 422, "unknown_installation_model", "/installation_model"},
		{"only the input price", own(`,"price_input_micros":1`), 422, "ai_model_invalid", "/price_output_micros"},
		{"only the output price", own(`,"price_output_micros":1`), 422, "ai_model_invalid", "/price_input_micros"},
		{"negative price", own(`,"price_input_micros":-1,"price_output_micros":1`), 422, "ai_model_invalid", "/price_input_micros"},
		{"price over the highest", own(`,"price_input_micros":1,"price_output_micros":1000000001`), 422, "ai_model_invalid", "/price_output_micros"},
		{"price with installation model", `{"role":"triage","installation_model":"standard","price_input_micros":1,"price_output_micros":1}`, 422, "price_not_allowed", "/price_input_micros"},
		{"key", own(`,"credential":"K3Y-VALUE"`), 422, "secret_store_not_available", ""},
		{"key object", own(`,"credential":{"api_key":"K3Y-VALUE"}`), 422, "secret_store_not_available", ""},
		{"address with credentials", at("https://user:K3Y-VALUE@203.0.113.10/v1"), 422, "ai_model_invalid", "/base_url"},
		{"address with a query", at("https://203.0.113.10/v1?key=K3Y-VALUE"), 422, "ai_model_invalid", "/base_url"},
		{"address too long", at("https://203.0.113.10/" + strings.Repeat("a", 2048)), 422, "ai_model_invalid", "/base_url"},
		{"private address", at("https://10.0.0.5/v1"), 422, "ai_model_url_refused", "/base_url"},
		{"metadata address", at("https://169.254.169.254/latest"), 422, "ai_model_url_refused", "/base_url"},
		{"loopback name", at("https://localhost/v1"), 422, "ai_model_url_refused", "/base_url"},
		{"plain http", at("http://203.0.113.10/v1"), 422, "ai_model_url_refused", "/base_url"},
		{"other port", at("https://203.0.113.10:5432/v1"), 422, "ai_model_url_refused", "/base_url"},
		{"name that does not exist", at("https://nothing-here.invalid/v1"), 422, "ai_model_url_refused", "/base_url"},
	}
	check := func(verb string, send func(body string) *httptest.ResponseRecorder) {
		for _, tc := range refused {
			rec := send(tc.body)
			aiProblem(t, verb+" "+tc.name, rec, tc.status, tc.code, tc.pointer)
			if strings.Contains(rec.Body.String(), "K3Y-VALUE") {
				t.Errorf("%s %s: the answer repeats a value: %s", verb, tc.name, rec.Body)
			}
		}
	}
	check("POST", func(body string) *httptest.ResponseRecorder { return e.aiPost(t, "admin-a", uuid.NewString(), body) })
	aiWantWrites(t, e, 0, 0, 0)
	m := e.aiCreate(t, aiInstallation)
	check("PUT", func(body string) *httptest.ResponseRecorder { return e.aiPut(t, m.ID, 1, body) })
	aiWantWrites(t, e, 1, 0, 1)
	if logs := e.logs.String(); strings.Contains(logs, "K3Y-VALUE") {
		t.Errorf("a key is in the log: %s", logs)
	}
}

// A private address and a name that is not found must look the same, or the
// answer would tell which names our own network has.
// covers: createAIModel 422
// covers: putAIModel 422
func TestAIModelRefusedAddressesLookTheSame(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiInstallation)
	for verb, send := range map[string]func(string) *httptest.ResponseRecorder{
		"POST": func(b string) *httptest.ResponseRecorder { return e.aiPost(t, "admin-a", uuid.NewString(), b) },
		"PUT":  func(b string) *httptest.ResponseRecorder { return e.aiPut(t, m.ID, 1, b) },
	} {
		var bodies []string
		for _, host := range []string{"10.0.0.5", "localhost", "nothing-here.invalid"} {
			rec := send(`{"role":"triage","base_url":"https://` + host + `/v1","model":"m"}`)
			body := aiDecode[map[string]any](t, rec, http.StatusUnprocessableEntity)
			delete(body, "instance") // the request's id
			b, _ := json.Marshal(body)
			bodies = append(bodies, string(b))
		}
		if len(slices.Compact(bodies)) != 1 {
			t.Errorf("%s: the answers differ: %q", verb, bodies)
		}
	}
}

// covers: createAIModel 422
func TestAIModelPriceNeedsACurrency(t *testing.T) {
	e := newETEnvWith(t, server.WithAI(aiInstallationOf(t, "regions: [eu]")))
	aiProblem(t, "price", e.aiPost(t, "admin-a", "p", `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"m","price_input_micros":1,"price_output_micros":1}`),
		422, "price_not_allowed", "/price_input_micros")
	aiWantWrites(t, e, 0, 0, 0)
	if m := e.aiCreate(t, aiOwn); m.PriceInput != nil || m.PriceOutput != nil {
		t.Errorf("a missing price = %v, %v, want null", m.PriceInput, m.PriceOutput)
	}
}

// covers: createAIModel 409
// covers: putAIModel 409
func TestAIModelJobTaken(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiOwn)
	nfProblem(t, e.aiPost(t, "admin-a", "again", aiInstallation), http.StatusConflict, "ai_role_taken")
	other := e.aiSeedJob(t, "drafts")
	nfProblem(t, e.aiPut(t, other, 1, aiOwn), http.StatusConflict, "ai_role_taken")
	if got := e.aiGet(t, other); got.Version != 1 || got.State != "active" || got.Role != "drafts" {
		t.Errorf("the other model changed: %+v", got)
	}
	if got := e.aiGet(t, m.ID); got.Version != 1 {
		t.Errorf("the first model changed: %+v", got)
	}
	aiWantWrites(t, e, 2, 0, 1)
	// Another tenant's job is its own.
	aiDecode[aiModel](t, e.aiPost(t, "admin-b", "b", aiOwn), http.StatusCreated)
}

// covers: createAIModel 201 409
func TestAIModelConcurrentCreates(t *testing.T) {
	e := newAIEnv(t)
	recs := make([]*httptest.ResponseRecorder, 6)
	var wg sync.WaitGroup
	for i := range recs {
		wg.Go(func() { recs[i] = e.aiPost(t, "admin-a", "c"+strconv.Itoa(i), aiInstallation) })
	}
	wg.Wait()
	created := 0
	for _, rec := range recs {
		if rec.Code == http.StatusCreated {
			created++
			continue
		}
		nfProblem(t, rec, http.StatusConflict, "ai_role_taken")
	}
	if created != 1 {
		t.Errorf("%d creates succeeded, want 1", created)
	}
	aiWantWrites(t, e, 1, 0, 1)
}

// covers: putAIModel 200 412
func TestAIModelConcurrentChanges(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiInstallation)
	recs := make([]*httptest.ResponseRecorder, 6)
	var wg sync.WaitGroup
	for i := range recs {
		wg.Go(func() { recs[i] = e.aiPut(t, m.ID, 1, aiOwn) })
	}
	wg.Wait()
	changed := 0
	for _, rec := range recs {
		if rec.Code == http.StatusOK {
			changed++
			continue
		}
		nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
		if rec.Header().Get("ETag") != `W/"2"` {
			t.Errorf("412 ETag = %q", rec.Header().Get("ETag"))
		}
	}
	if changed != 1 {
		t.Errorf("%d changes succeeded, want 1", changed)
	}
	aiWantWrites(t, e, 2, 0, 2)
}

// covers: putAIModel 412 428
func TestAIModelIfMatch(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiInstallation)
	put := func(ifMatch string) *httptest.ResponseRecorder {
		return e.doIf(t, http.MethodPut, aiModels+"/"+m.ID, "admin-a", uuid.NewString(), ifMatch, aiOwn)
	}
	nfProblem(t, put(""), http.StatusPreconditionRequired, "if_match_required")
	for _, tag := range []string{`W/"2"`, `W/"0"`, `"abc"`} {
		rec := put(tag)
		nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
		if rec.Header().Get("ETag") != `W/"1"` {
			t.Errorf("If-Match %s: ETag = %q", tag, rec.Header().Get("ETag"))
		}
	}
	aiWantWrites(t, e, 1, 0, 1)
}

// covers: createAIModel 201
// covers: putAIModel 200
// covers: putAISettings 200
func TestAIReplayWritesOnce(t *testing.T) {
	e := newAIEnv(t)
	same := func(name string, send func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		first, replay := send(), send()
		if first.Code >= 300 || replay.Code != first.Code || replay.Body.String() != first.Body.String() || replay.Header().Get("ETag") != first.Header().Get("ETag") {
			t.Fatalf("%s: replay = %d %s, want %d %s", name, replay.Code, replay.Body, first.Code, first.Body)
		}
		return first
	}
	m := aiDecode[aiModel](t, same("POST", func() *httptest.ResponseRecorder { return e.aiPost(t, "admin-a", "r1", aiOwn) }), http.StatusCreated)
	same("PUT model", func() *httptest.ResponseRecorder {
		return e.doIf(t, http.MethodPut, aiModels+"/"+m.ID, "admin-a", "r2", `W/"1"`, aiInstallation)
	})
	same("PUT settings", func() *httptest.ResponseRecorder {
		return e.doIf(t, http.MethodPut, aiSettings, "admin-a", "r3", `W/"0"`, aiOn)
	})
	aiWantWrites(t, e, 2, 1, 3)
}

// covers: getAIModel 404
// covers: putAIModel 404
// covers: listAIModels 200
// covers: getAISettings 200
func TestAITenantsAreIndependent(t *testing.T) {
	e := newAIEnv(t)
	b := aiDecode[aiModel](t, e.aiPost(t, "admin-b", "b", aiOwn), http.StatusCreated)
	aiDecode[map[string]any](t, e.doIf(t, http.MethodPut, aiSettings, "admin-b", "bs", `W/"0"`, aiOn), http.StatusOK)
	foreign := e.do(t, http.MethodGet, aiModels+"/"+b.ID, "admin-a", "", "")
	unknown := e.do(t, http.MethodGet, aiModels+"/"+uuid.NewString(), "admin-a", "", "")
	nfProblem(t, foreign, http.StatusNotFound, "not_found")
	if foreign.Body.String() != unknown.Body.String() {
		t.Errorf("a foreign model answers %s, an unknown one %s", foreign.Body, unknown.Body)
	}
	nfProblem(t, e.aiPut(t, b.ID, 1, aiInstallation), http.StatusNotFound, "not_found")
	nfProblem(t, e.do(t, http.MethodGet, aiModels+"/not-an-id", "admin-a", "", ""), http.StatusNotFound, "not_found")
	nfProblem(t, e.aiPut(t, "not-an-id", 1, aiInstallation), http.StatusNotFound, "not_found")
	if rec := e.do(t, http.MethodGet, aiModels, "admin-a", "", ""); strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
		t.Errorf("A's list = %s", rec.Body)
	}
	if rec := e.do(t, http.MethodGet, aiSettings, "admin-a", "", ""); !strings.Contains(rec.Body.String(), `"opt_in":false`) || rec.Header().Get("ETag") != `W/"0"` {
		t.Errorf("A's settings = %s", rec.Body)
	}
	aiWantWrites(t, e, 1, 1, 2)
}

// covers: listAIModels 401 403
// covers: getAIModel 401 403
// covers: createAIModel 401 403
// covers: putAIModel 401 403
// covers: getAIModelOptions 401 403
// covers: getAISettings 401 403
// covers: putAISettings 401 403
func TestAINeedsAPersonWhoIsAdmin(t *testing.T) {
	e := newAIEnv(t)
	m := e.aiCreate(t, aiInstallation)
	for _, tok := range append(e.adStrangers(), "") {
		status, code := http.StatusForbidden, "forbidden"
		if tok == "" {
			status, code = http.StatusUnauthorized, "invalid_token"
		}
		for _, path := range []string{aiModels, aiModels + "/" + m.ID, aiOptions, aiSettings} {
			nfProblem(t, e.do(t, http.MethodGet, path, tok, "", ""), status, code)
		}
		// The caller is checked before the body.
		for i, body := range []string{aiOwn, `{"role":"triage","x":1}`} {
			nfProblem(t, e.aiPost(t, tok, "p"+strconv.Itoa(i), body), status, code)
			nfProblem(t, e.doIf(t, http.MethodPut, aiModels+"/"+m.ID, tok, "q"+strconv.Itoa(i), `W/"1"`, body), status, code)
		}
		nfProblem(t, e.doIf(t, http.MethodPut, aiSettings, tok, "s", `W/"0"`, aiOn), status, code)
	}
	aiWantWrites(t, e, 1, 0, 1)
}

// covers: getAIModelOptions 200
func TestAIModelOptions(t *testing.T) {
	rec := newAIEnv(t).do(t, http.MethodGet, aiOptions, "admin-a", "", "")
	const want = `{"currency":"EUR","installation_models":[{"name":"standard","region":"eu-central"},{"name":"plain","region":null}],"max_price_micros":1000000000,"regions":["eu-central","us-east"],"roles":["triage"]}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("got %d %s, want %s", rec.Code, rec.Body, want)
	}
	for _, hidden := range []string{"SECRETMARK", "10.9.9.9", "777001", "777002"} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Errorf("the options show %s: %s", hidden, rec.Body)
		}
	}
}

// covers: getAIModelOptions 200
func TestAIModelOptionsOfAnEmptyInstallation(t *testing.T) {
	rec := newETEnv(t).do(t, http.MethodGet, aiOptions, "admin-a", "", "")
	const want = `{"currency":null,"installation_models":[],"max_price_micros":1000000000,"regions":[],"roles":["triage"]}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("got %d %s, want %s", rec.Code, rec.Body, want)
	}
}

// covers: getAISettings 200
// covers: putAISettings 200
func TestAISettingsPut(t *testing.T) {
	e := newAIEnv(t)
	read := func() (string, string) {
		rec := e.do(t, http.MethodGet, aiSettings, "admin-a", "", "")
		return strings.TrimSpace(rec.Body.String()), rec.Header().Get("ETag")
	}
	if body, tag := read(); body != `{"opt_in":false,"residency":null,"turn_text_retention_days":30,"version":0}` || tag != `W/"0"` {
		t.Errorf("never changed = %s %s", tag, body)
	}
	for i, step := range []struct{ body, action, want string }{
		{aiOn, "enable", `{"opt_in":true,"residency":"eu-central","turn_text_retention_days":7,"version":1}`},
		{`{"opt_in":true,"residency":null,"turn_text_retention_days":0}`, "update", `{"opt_in":true,"residency":null,"turn_text_retention_days":0,"version":2}`},
		{aiOff, "disable", `{"opt_in":false,"residency":null,"turn_text_retention_days":30,"version":3}`},
	} {
		v := int64(i + 1)
		rec := e.doIf(t, http.MethodPut, aiSettings, "admin-a", "s"+strconv.Itoa(i), etag1(v-1), step.body)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != step.want || rec.Header().Get("ETag") != etag1(v) {
			t.Fatalf("step %d = %d %s %s, want %s", i, rec.Code, rec.Header().Get("ETag"), rec.Body, step.want)
		}
		if body, tag := read(); body != step.want || tag != etag1(v) {
			t.Errorf("step %d: read back %s %s", i, tag, body)
		}
		if n := ecCount(t, e, `SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_ai_settings' AND subject_id = $1 AND tenant_id = $1
			AND action = $2 AND version_after = $3 AND actor_principal_id = $4`, e.a.id, step.action, v, e.a.admin.PrincipalID); n != 1 {
			t.Errorf("step %d: %d audit entries %s, want 1", i, n, step.action)
		}
	}
	aiWantWrites(t, e, 0, 1, 3)
}

// covers: putAISettings 400 412 422 428
func TestAISettingsRefusedWritesNothing(t *testing.T) {
	e := newAIEnv(t)
	for i, tc := range []struct {
		name, ifMatch, body string
		status              int
		code, pointer       string
	}{
		{"no opt_in", `W/"0"`, `{"residency":null,"turn_text_retention_days":1}`, 400, "validation_failed", "/opt_in"},
		{"no residency", `W/"0"`, `{"opt_in":true,"turn_text_retention_days":1}`, 400, "validation_failed", "/residency"},
		{"no days", `W/"0"`, `{"opt_in":true,"residency":null}`, 400, "validation_failed", "/turn_text_retention_days"},
		{"opt_in null", `W/"0"`, `{"opt_in":null,"residency":null,"turn_text_retention_days":1}`, 400, "validation_failed", ""},
		{"unknown member", `W/"0"`, `{"opt_in":true,"residency":null,"turn_text_retention_days":1,"monthly_cost_cap_micros":1}`, 400, "unknown_field", ""},
		{"duplicate member", `W/"0"`, `{"opt_in":true,"opt_in":true,"residency":null,"turn_text_retention_days":1}`, 422, "ai_settings_invalid", "/body/opt_in"},
		{"negative days", `W/"0"`, `{"opt_in":true,"residency":null,"turn_text_retention_days":-1}`, 422, "ai_settings_invalid", "/turn_text_retention_days"},
		{"too many days", `W/"0"`, `{"opt_in":true,"residency":null,"turn_text_retention_days":36501}`, 422, "ai_settings_invalid", "/turn_text_retention_days"},
		{"unknown region", `W/"0"`, `{"opt_in":true,"residency":"mars","turn_text_retention_days":1}`, 422, "unknown_region", "/residency"},
		{"unknown region while off", `W/"0"`, `{"opt_in":false,"residency":"mars","turn_text_retention_days":1}`, 422, "unknown_region", "/residency"},
		{"no If-Match", "", aiOn, 428, "if_match_required", ""},
		{"stale", `W/"1"`, aiOn, 412, "version_conflict", ""},
	} {
		aiProblem(t, tc.name, e.doIf(t, http.MethodPut, aiSettings, "admin-a", "r"+strconv.Itoa(i), tc.ifMatch, tc.body), tc.status, tc.code, tc.pointer)
	}
	aiWantWrites(t, e, 0, 0, 0)
}

// covers: putAISettings 200 412
func TestAISettingsConcurrentFirstChange(t *testing.T) {
	e := newAIEnv(t)
	recs := make([]*httptest.ResponseRecorder, 6)
	var wg sync.WaitGroup
	for i := range recs {
		wg.Go(func() { recs[i] = e.doIf(t, http.MethodPut, aiSettings, "admin-a", "c"+strconv.Itoa(i), `W/"0"`, aiOn) })
	}
	wg.Wait()
	ok := 0
	for _, rec := range recs {
		if rec.Code == http.StatusOK {
			ok++
			continue
		}
		nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
	}
	if ok != 1 {
		t.Errorf("%d changes succeeded, want 1", ok)
	}
	aiWantWrites(t, e, 0, 1, 1)
}

// A region that the operator dropped must not keep a tenant from switching off.
// covers: putAISettings 200 422
func TestAISettingsWithADroppedRegion(t *testing.T) {
	e := newAIEnv(t)
	if _, err := e.super.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "INSERT INTO tenant_ai_settings (tenant_id, opt_in, residency) VALUES ($1, true, 'dropped')", e.a.id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "SET session_replication_role = origin"); err != nil {
		t.Fatal(err)
	}
	put := func(body string) *httptest.ResponseRecorder {
		return e.doIf(t, http.MethodPut, aiSettings, "admin-a", uuid.NewString(), `W/"1"`, body)
	}
	nfProblem(t, put(`{"opt_in":true,"residency":"dropped","turn_text_retention_days":1}`), http.StatusUnprocessableEntity, "unknown_region")
	aiDecode[map[string]any](t, put(`{"opt_in":false,"residency":"dropped","turn_text_retention_days":1}`), http.StatusOK)
}

// A script on a host app's page can read the signed-in admin's token
// (ADR-012-E7), so where data goes is decided in our own console only.
// covers: createAIModel 403
// covers: putAIModel 200 403
// covers: putAISettings 200 403
func TestAIThroughAHostApplication(t *testing.T) {
	for _, c := range []struct{ name, client, origin string }{
		{"browser", hostBrowser, gateOrigin},
		{"no origin", hostNoOrigin, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newAIEnv(t)
			if err := platformtest.RegisterClient(t.Context(), e.super, c.client, c.client, embedding.KindBrowser, "test"); err != nil {
				t.Fatal(err)
			}
			origins := []string{}
			if c.origin != "" {
				origins = append(origins, c.origin)
			}
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{"SET session_replication_role = replica", nil}, // a fixture with no audit entry
				{`INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by) VALUES ($1, $2, $3, 'enabled', $4)`, []any{e.a.id, c.client, origins, e.a.admin.PrincipalID}},
				{"SET session_replication_role = origin", nil},
			} {
				if _, err := e.super.Exec(t.Context(), q.sql, q.args...); err != nil {
					t.Fatal(err)
				}
			}
			p := e.tokens["admin-a"]
			p.ClientID = c.client
			e.tokens["admin-host"] = p
			call := func(method, path string, version int64, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer admin-host")
				if c.origin != "" {
					req.Header.Set("Origin", c.origin)
				}
				if method != http.MethodGet {
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Idempotency-Key", uuid.NewString())
					req.Header.Set("If-Match", etag1(version))
				}
				rec := httptest.NewRecorder()
				e.h.ServeHTTP(rec, req)
				return rec
			}
			nfProblem(t, call(http.MethodPost, aiModels, 0, aiOwn), http.StatusForbidden, "forbidden")
			nfProblem(t, call(http.MethodPost, aiModels, 0, `{"x":1}`), http.StatusForbidden, "forbidden") // before the body
			nfProblem(t, call(http.MethodPut, aiSettings, 0, aiOn), http.StatusForbidden, "forbidden")
			aiWantWrites(t, e, 0, 0, 0)

			m := e.aiCreate(t, aiOwn)
			for _, path := range []string{aiModels, aiModels + "/" + m.ID, aiOptions, aiSettings} { // reading stays open
				if rec := call(http.MethodGet, path, 0, ""); rec.Code != http.StatusOK {
					t.Errorf("GET %s = %d %s, want 200", path, rec.Code, rec.Body)
				}
			}
			nfProblem(t, call(http.MethodPut, aiModels+"/"+m.ID, 1, `{"role":"triage","base_url":"https://203.0.113.99/v1","model":"gpt-x"}`), http.StatusForbidden, "forbidden")
			nfProblem(t, call(http.MethodPut, aiModels+"/"+m.ID, 1, aiInstallation), http.StatusForbidden, "forbidden")
			aiWantWrites(t, e, 1, 0, 1)
			nfProblem(t, call(http.MethodPut, aiModels+"/"+m.ID, 1, `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-y"}`), http.StatusForbidden, "forbidden")
			aiWantWrites(t, e, 1, 0, 1)
			aiDecode[aiModel](t, call(http.MethodPut, aiModels+"/"+m.ID, 1, aiOwn), http.StatusOK) // the same again moves nothing

			aiDecode[map[string]any](t, e.doIf(t, http.MethodPut, aiSettings, "admin-a", uuid.NewString(), `W/"0"`, aiOn), http.StatusOK)
			nfProblem(t, call(http.MethodPut, aiSettings, 1, `{"opt_in":true,"residency":"us-east","turn_text_retention_days":7}`), http.StatusForbidden, "forbidden")
			nfProblem(t, call(http.MethodPut, aiSettings, 1, `{"opt_in":false,"residency":null,"turn_text_retention_days":7}`), http.StatusForbidden, "forbidden")
			aiWantWrites(t, e, 2, 1, 3)
			aiDecode[map[string]any](t, call(http.MethodPut, aiSettings, 1, `{"opt_in":false,"residency":"eu-central","turn_text_retention_days":7}`), http.StatusOK)
			nfProblem(t, call(http.MethodPut, aiSettings, 2, aiOn), http.StatusForbidden, "forbidden")
		})
	}
}

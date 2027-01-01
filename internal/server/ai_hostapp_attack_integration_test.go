//go:build integration

// What a script on a host app's page must not change with a signed-in admin's
// token (TICK-1350, ADR-012-E7, AR-TICK-792-01).

package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// aiHostCall enables a browser host app for tenant A and returns a sender of
// PUTs with its admin's token from that app.
func aiHostCall(t *testing.T, e *etEnv) func(path string, version int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	if err := platformtest.RegisterClient(t.Context(), e.super, hostBrowser, hostBrowser, embedding.KindBrowser, "test"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"SET session_replication_role = replica", nil}, // a fixture with no audit entry
		{`INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by) VALUES ($1, $2, $3, 'enabled', $4)`, []any{e.a.id, hostBrowser, []string{gateOrigin}, e.a.admin.PrincipalID}},
		{"SET session_replication_role = origin", nil},
	} {
		if _, err := e.super.Exec(t.Context(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	p := e.tokens["admin-a"]
	p.ClientID = hostBrowser
	e.tokens["admin-host"] = p
	return func(path string, version int64, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin-host")
		req.Header.Set("Origin", gateOrigin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		req.Header.Set("If-Match", etag1(version))
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
}

// covers: putAIModel 403
func TestAIHostAppCannotChangeRegionOrPrice(t *testing.T) {
	const own = `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-x"`
	for name, tc := range map[string]struct{ before, after string }{
		"sets the region":       {own + `}`, own + `,"region":"eu-central"}`},
		"changes the region":    {own + `,"region":"us-east"}`, own + `,"region":"eu-central"}`},
		"leaves the region out": {own + `,"region":"us-east"}`, own + `}`},
		"makes it free":         {own + `,"price_input_micros":5,"price_output_micros":5}`, own + `,"price_input_micros":0,"price_output_micros":0}`},
		// At the same provider, but max_cost would count with the old price.
		"picks another model":  {`{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-x"}`, `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-y"}`},
		"leaves the price out": {own + `,"price_input_micros":0,"price_output_micros":0}`, own + `}`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAIEnv(t)
			call := aiHostCall(t, e)
			m := e.aiCreate(t, tc.before)
			nfProblem(t, call(aiModels+"/"+m.ID, 1, tc.after), http.StatusForbidden, "forbidden")
			aiWantWrites(t, e, 1, 0, 1)
		})
	}
}

// A job's data goes to its model, so a host app must not give a model a job.
// covers: putAIModel 403
func TestAIHostAppCannotChangeTheJob(t *testing.T) {
	e := newAIEnv(t)
	call := aiHostCall(t, e)
	id := e.aiSeedJob(t, "drafts")
	nfProblem(t, call(aiModels+"/"+id, 1, `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"m"}`), http.StatusForbidden, "forbidden")
	aiWantWrites(t, e, 1, 0, 0)
}

// covers: putAIModel 200
func TestAIHostAppMaySaveWhatMovesNoData(t *testing.T) {
	const own = `{"role":"triage","base_url":"https://203.0.113.10/v1","region":"eu-central","price_input_micros":5,"price_output_micros":0,"model":`
	for name, tc := range map[string]struct{ before, after string }{
		"the same model":                 {own + `"gpt-x"}`, own + `"gpt-x"}`},
		"the same installation model":    {aiInstallation, aiInstallation},
		"one without a region, the same": {`{"role":"triage","installation_model":"plain"}`, `{"role":"triage","installation_model":"plain"}`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAIEnv(t)
			call := aiHostCall(t, e)
			m := e.aiCreate(t, tc.before)
			if got := aiDecode[aiModel](t, call(aiModels+"/"+m.ID, 1, tc.after), http.StatusOK); got.Version != 2 {
				t.Errorf("version = %d, want 2", got.Version)
			}
			aiWantWrites(t, e, 2, 0, 2)
		})
	}
}

// The operator moved the installation model to another region: runs are refused
// until the customer saves again. A host app must not do that for them.
// covers: putAIModel 403
func TestAIHostAppCannotAcceptAMovedInstallationModel(t *testing.T) {
	const moved = `
regions: [eu-central, us-east]
installation_models:
  - {name: standard, region: us-east, address: "https://m.internal/v1", model: m}
`
	e := newETEnvWith(t, server.WithAI(aiInstallationOf(t, moved)))
	call := aiHostCall(t, e)
	id := uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"SET session_replication_role = replica", nil},
		{`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, installation_model, region, created_by)
			VALUES ($1, $2, 1, 'triage', 'ai.openai_compatible', 'standard', 'eu-central', $3)`, []any{e.a.id, id, e.a.admin.PrincipalID}},
		{"SET session_replication_role = origin", nil},
	} {
		if _, err := e.super.Exec(t.Context(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	nfProblem(t, call(aiModels+"/"+id, 1, aiInstallation), http.StatusForbidden, "forbidden")
	aiWantWrites(t, e, 1, 0, 0)
}

// 0 days deletes the text of every closed AI run at the next purge, for good.
// covers: putAISettings 403
func TestAIHostAppCannotChangeTheRetention(t *testing.T) {
	e := newAIEnv(t)
	call := aiHostCall(t, e)
	aiDecode[map[string]any](t, e.doIf(t, http.MethodPut, aiSettings, "admin-a", uuid.NewString(), `W/"0"`, aiOn), http.StatusOK)
	for _, days := range []string{"0", "36500"} {
		nfProblem(t, call(aiSettings, 1, `{"opt_in":true,"residency":"eu-central","turn_text_retention_days":`+days+`}`), http.StatusForbidden, "forbidden")
	}
	aiWantWrites(t, e, 0, 1, 1)
	// Switching off, with the rest unchanged, always works.
	aiDecode[map[string]any](t, call(aiSettings, 1, `{"opt_in":false,"residency":"eu-central","turn_text_retention_days":7}`), http.StatusOK)
}

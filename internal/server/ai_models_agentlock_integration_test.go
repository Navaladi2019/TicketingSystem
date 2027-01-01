//go:build integration

// TICK-1980 (ADR-007-E4 E4-6, E4-T7): while an AI agent is installed and the
// two-person rule is on, one administrator can't change which AI service gets
// the ticket text. The agent is a fixture: no route installs one yet.

package server_test

import (
	"crypto/sha256"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/appinstall"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// aiPriced is aiOwn with a region and a price.
const aiPriced = `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"gpt-x","region":"eu-central","price_input_micros":5,"price_output_micros":6}`

// newAgentEnv is newETEnvWith with the two-person rule on, as the product has it
// by default; the harness switches it off.
func newAgentEnv(t *testing.T, config string) *etEnv {
	t.Helper()
	e := newETEnvWith(t, server.WithAI(aiInstallationOf(t, config)))
	e.aiFixture(t, "UPDATE tenants SET access_two_person = true")
	return e
}

// aiFixture runs sql without the product's audit entries and guards.
func (e *etEnv) aiFixture(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *etEnv) setInstallationState(t *testing.T, id uuid.UUID, state string) {
	t.Helper()
	e.aiFixture(t, "UPDATE app_installation SET state = $2 WHERE id = $1", id, state)
}

// fakeModel is an AI service that counts what it gets, connections included.
func fakeModel(t *testing.T) (address string, hits *atomic.Int64) {
	t.Helper()
	hits = new(atomic.Int64)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	s.Config.ConnState = func(_ net.Conn, _ http.ConnState) { hits.Add(1) }
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.URL + "/v1", hits
}

// covers: createAIModel 409
// covers: putAIModel 409
func TestTick1980AnAgentLocksTheModel(t *testing.T) {
	e := newAgentEnv(t, aiConfig)
	m := e.aiCreate(t, aiPriced)
	other := e.aiSeedJob(t, "drafts")
	agent := e.install(t, e.a, "agent")
	address, hits := fakeModel(t)
	with := func(old, replacement string) string {
		t.Helper()
		if !strings.Contains(aiPriced, old) {
			t.Fatalf("%s is not in the model", old)
		}
		return strings.Replace(aiPriced, old, replacement, 1)
	}
	for _, state := range []string{"enabled", "disabled"} {
		e.setInstallationState(t, agent, state)
		for name, body := range map[string]string{
			"the address":                  with("203.0.113.10", "203.0.113.66"),
			"the address's path":           with("/v1", "/v2"),
			"the address, to a fake model": with("https://203.0.113.10/v1", address),
			// Looked up, it would be 422 ai_model_url_refused.
			"the address, to a name nobody has": with("203.0.113.10", "nothing-here.invalid"),
			"the model name":                    with("gpt-x", "gpt-y"),
			"the region":                        with("eu-central", "us-east"),
			"the region, left out":              with(`"region":"eu-central",`, ""),
			"to an installation model":          aiInstallation,
			"the model name and the price":      with(`"gpt-x","region":"eu-central","price_input_micros":5`, `"gpt-y","region":"eu-central","price_input_micros":7`),
		} {
			aiProblem(t, state+": change "+name, e.aiPut(t, m.ID, 1, body), http.StatusConflict, "agent_installed", "")
		}
		aiProblem(t, state+": change the job", e.aiPut(t, other, 1, `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"m"}`), http.StatusConflict, "agent_installed", "")
		for name, body := range map[string]string{"own": aiOwn, "installation model": aiInstallation, "fake model": with("https://203.0.113.10/v1", address)} {
			aiProblem(t, state+": create, "+name, e.aiPost(t, "admin-a", uuid.NewString(), body), http.StatusConflict, "agent_installed", "")
		}
	}
	aiWantWrites(t, e, 2, 0, 1)
	if n := hits.Load(); n != 0 {
		t.Errorf("the fake model got %d connections or requests, want none", n)
	}
}

// The operator moved an installation model to another region: saving it again
// would store the new region.
// covers: putAIModel 409
func TestTick1980AnAgentLocksAMovedInstallationModel(t *testing.T) {
	e := newAgentEnv(t, `
regions: [eu-central, us-east]
installation_models:
  - {name: standard, region: us-east, address: "https://m.internal/v1", model: m}
  - {name: other, region: us-east, address: "https://m.internal/v1", model: m}
`)
	e.install(t, e.a, "agent")
	id := uuid.NewString()
	e.aiFixture(t, `INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, installation_model, region, created_by)
		VALUES ($1, $2, 1, 'triage', 'ai.openai_compatible', 'standard', 'eu-central', $3)`, e.a.id, id, e.a.admin.PrincipalID)
	nfProblem(t, e.aiPut(t, id, 1, aiInstallation), http.StatusConflict, "agent_installed")
	e.aiFixture(t, "UPDATE ai_model_config SET region = 'us-east' WHERE id = $1", id)
	nfProblem(t, e.aiPut(t, id, 1, `{"role":"triage","installation_model":"other"}`), http.StatusConflict, "agent_installed")
	aiWantWrites(t, e, 1, 0, 0)
	aiDecode[aiModel](t, e.aiPut(t, id, 1, aiInstallation), http.StatusOK)
}

// covers: createAIModel 201
// covers: putAIModel 200
// covers: putAISettings 200
func TestTick1980WhatAnAgentDoesNotLock(t *testing.T) {
	const moved = `{"role":"triage","base_url":"https://203.0.113.66/v1","model":"gpt-y"}`
	t.Run("the price, and switching AI off", func(t *testing.T) {
		e := newAgentEnv(t, aiConfig)
		aiDecode[map[string]any](t, e.doIf(t, http.MethodPut, aiSettings, "admin-a", uuid.NewString(), `W/"0"`, aiOn), http.StatusOK)
		m := e.aiCreate(t, aiPriced)
		e.install(t, e.a, "agent")
		for i, body := range []string{
			strings.Replace(aiPriced, `"price_input_micros":5`, `"price_input_micros":7`, 1),
			strings.Replace(aiPriced, `,"price_input_micros":5,"price_output_micros":6`, "", 1),
			aiPriced,
			aiPriced, // nothing changes
		} {
			if got := aiDecode[aiModel](t, e.aiPut(t, m.ID, int64(i+1), body), http.StatusOK); got.Version != int64(i+2) {
				t.Errorf("change %d made version %d", i, got.Version)
			}
		}
		aiDecode[map[string]any](t, e.doIf(t, http.MethodPut, aiSettings, "admin-a", uuid.NewString(), `W/"1"`, aiOff), http.StatusOK)
	})
	for name, prepare := range map[string]func(t *testing.T, e *etEnv){
		"uninstalled": func(t *testing.T, e *etEnv) {
			e.setInstallationState(t, e.install(t, e.a, "agent"), "uninstalled")
		},
		"two-person rule off": func(t *testing.T, e *etEnv) {
			e.install(t, e.a, "agent")
			e.aiFixture(t, "UPDATE tenants SET access_two_person = false WHERE id = $1", e.a.id)
		},
		"an ordinary app":           func(t *testing.T, e *etEnv) { e.install(t, e.a, "app") },
		"an agent of tenant B only": func(t *testing.T, e *etEnv) { e.install(t, e.b, "agent") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newAgentEnv(t, aiConfig)
			prepare(t, e)
			m := e.aiCreate(t, aiOwn)
			aiDecode[aiModel](t, e.aiPut(t, m.ID, 1, moved), http.StatusOK)
			aiWantWrites(t, e, 2, 0, 2)
		})
	}
}

// The checks before the lock answer as they do without an agent.
// covers: createAIModel 403 422
// covers: putAIModel 403 404 412 422 428
func TestTick1980OrderOfChecks(t *testing.T) {
	e := newAgentEnv(t, aiConfig)
	m := e.aiCreate(t, aiOwn)
	b := aiDecode[aiModel](t, e.aiPost(t, "admin-b", "b", aiOwn), http.StatusCreated)
	e.install(t, e.a, "agent")
	path := aiModels + "/" + m.ID
	rec := e.aiPut(t, m.ID, 7, aiInstallation)
	nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
	if got := rec.Header().Get("ETag"); got != `W/"1"` {
		t.Errorf("412 ETag = %q", got)
	}
	nfProblem(t, e.doIf(t, http.MethodPut, path, "admin-a", uuid.NewString(), "", aiInstallation), http.StatusPreconditionRequired, "if_match_required")
	nfProblem(t, e.aiPut(t, b.ID, 1, aiInstallation), http.StatusNotFound, "not_found")
	const badRegion = `{"role":"triage","base_url":"https://203.0.113.10/v1","model":"m","region":"mars"}`
	nfProblem(t, e.aiPut(t, m.ID, 1, badRegion), http.StatusUnprocessableEntity, "unknown_region")
	nfProblem(t, e.aiPost(t, "admin-a", uuid.NewString(), badRegion), http.StatusUnprocessableEntity, "unknown_region")
	nfProblem(t, e.aiPost(t, "user-a", uuid.NewString(), aiOwn), http.StatusForbidden, "forbidden")
	nfProblem(t, e.doIf(t, http.MethodPut, path, "user-a", uuid.NewString(), `W/"1"`, aiInstallation), http.StatusForbidden, "forbidden")
	nfProblem(t, aiHostCall(t, e)(path, 1, aiInstallation), http.StatusForbidden, "forbidden")
	aiWantWrites(t, e, 2, 0, 2)
}

// E4-6, "Race": a write of a model waits for the transaction that holds the
// tenant's installation lock, and then sees the agent which that one installed.
// covers: createAIModel 409
// covers: putAIModel 409
func TestTick1980AModelWriteWaitsForAnInstall(t *testing.T) {
	for _, verb := range []string{http.MethodPut, http.MethodPost} {
		t.Run(verb, func(t *testing.T) {
			e := newAgentEnv(t, aiConfig)
			send, models := func() *httptest.ResponseRecorder { return e.aiPost(t, "admin-a", uuid.NewString(), aiOwn) }, 0
			if verb == http.MethodPut {
				m := e.aiCreate(t, aiOwn)
				send, models = func() *httptest.ResponseRecorder { return e.aiPut(t, m.ID, 1, aiInstallation) }, 1
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			// As an install will do it: nava_app, the lock first, one audit entry.
			if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
				if err := appinstall.Lock(t.Context(), tx); err != nil {
					return err
				}
				go func() { done <- send() }()
				e.waitForInstallationLock(t, done)
				id, version, sum := uuid.New(), int64(1), sha256.Sum256([]byte("{}"))
				if _, err := tx.Exec(t.Context(), "INSERT INTO principals (tenant_id, id, kind, enabled, display_name, synced_at) VALUES ($1, $2, 'app', true, 'Agent', now())", e.a.id, id); err != nil {
					return err
				}
				if _, err := tx.Exec(t.Context(), `INSERT INTO app_installation (tenant_id, id, principal_id, kind, agent_key, display_name, scopes, installed_by)
					VALUES ($1, $2, $2, 'agent', 'triage', 'Agent', '{entity_type:read,records:read}', $3)`, e.a.id, id, e.a.admin.PrincipalID); err != nil {
					return err
				}
				_, err := audit.Append(t.Context(), tx, audit.Entry{
					Domain: audit.DomainConfig, Action: audit.ActionCreate, SubjectType: "app_installation", SubjectID: id,
					VersionAfter: &version, ContentSHA256: &sum, Actor: audit.Actor{PrincipalID: &e.a.admin.PrincipalID}, Source: audit.SourceUser,
				})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			select {
			case rec := <-done:
				nfProblem(t, rec, http.StatusConflict, "agent_installed")
			case <-time.After(20 * time.Second):
				t.Fatal("the write did not finish after the install")
			}
			aiWantWrites(t, e, models, 0, models)
		})
	}
}

// The installation lock is per tenant: tenant A changes its model while tenant
// B's install holds B's lock.
// covers: putAIModel 200
func TestTick1980AnInstallOfTenantBDoesNotDelayTenantA(t *testing.T) {
	e := newAgentEnv(t, aiConfig)
	m := e.aiCreate(t, aiOwn)
	done := make(chan *httptest.ResponseRecorder, 1)
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.b.id, func(tx pgx.Tx) error {
		if err := appinstall.Lock(t.Context(), tx); err != nil {
			return err
		}
		go func() { done <- e.aiPut(t, m.ID, 1, aiInstallation) }()
		for deadline := time.Now().Add(20 * time.Second); len(done) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Error("tenant A's write waited for tenant B's installation lock")
				break
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	aiDecode[aiModel](t, <-done, http.StatusOK)
	aiWantWrites(t, e, 2, 0, 2)
}

// waitForInstallationLock returns once a transaction waits for an advisory
// lock. An answer on done before that is a write that did not wait.
func (e *etEnv) waitForInstallationLock(t *testing.T, done chan *httptest.ResponseRecorder) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ecCount(t, e, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) > 0 {
			return
		}
		if len(done) > 0 {
			break
		}
	}
	t.Error("the write did not wait for the installation lock")
}

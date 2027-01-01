//go:build integration

// TICK-487: every tenant write route of the contract completes its idempotency
// key inside its own transaction (idempotency.CompleteInTx). The write-chain
// tripwire has no database and never reaches a handler, so this test, against
// real PostgreSQL, is what catches a route that skips the call and leaves the
// response to the after-commit fallback.

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// idempotencyResult reads nava.idempotency.requests{result=<result>}.
func idempotencyResult(t *testing.T, tel *telemetry.Telemetry, result string) float64 {
	t.Helper()
	fams, err := tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var n float64
	for _, f := range fams {
		if !strings.HasPrefix(f.GetName(), "nava_idempotency_requests") {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "result" && l.GetValue() == result {
					n += m.GetCounter().GetValue()
				}
			}
		}
	}
	return n
}

// TestEveryTenantWriteRouteCompletesItsKeyInTheWrite sends one successful
// request to each tenant write route of the contract and checks that the key is
// completed the moment the handler returns and the fallback did not run.
// A route of the contract with no driver below fails the test, so a new write
// route must be added here, and so must be proven to call CompleteInTx.
func TestEveryTenantWriteRouteCompletesItsKeyInTheWrite(t *testing.T) {
	e := newPatchEnvWith(t, server.WithPortal(portalConfig(t)))
	etCreateIncident(t, e)
	rec := e.mustCreateRec(t, "user-a", "job", "seed-rec", `{"short_description": "one"}`)

	// TICK-1422: the two-person routes need a second admin, and the setting on
	// only for their own request: the other drivers publish alone.
	tp := apiEnv{&tpEnv{etEnv: e}}
	tp.bob = tp.addAdmin(t, e.a, "bob")
	e.tokens["bob-a"] = identity.Principal{TenantID: e.a.id, PrincipalID: tp.bob, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{e.a.adminGroup}}
	withTwoPerson := func(send func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		tp.setTwoPerson(t, e.a.id, true)
		defer tp.setTwoPerson(t, e.a.id, false)
		return send()
	}
	// decide files a request to turn the setting off, then sends the verb on it.
	decide := func(verb, token, key string) *httptest.ResponseRecorder {
		return withTwoPerson(func() *httptest.ResponseRecorder {
			filed := e.do(t, http.MethodPost, crPath, "admin-a", key+"-seed", `{"kind": "setting", "setting_value": false}`)
			r := decodeInto[crBody](t, filed, http.StatusCreated)
			return e.do(t, http.MethodPost, crPath+"/"+r.ID.String()+":"+verb, token, key, "")
		})
	}

	// TICK-1726: a guest's code. Guests are on only for these requests, because
	// the settings driver below writes the first version itself.
	outside := &sessionEnv{etEnv: e, key: portalConfig(t).Key, clock: &stepClock{t: time.Unix(1_800_000_000, 0)}}
	codes := portalConfig(t).CodeKey
	if w := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k487-portal", portalTypeBody()); w.Code != http.StatusCreated {
		t.Fatalf("portal type = %d: %s", w.Code, w.Body)
	}
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.user.PrincipalID))
	e.noTriggers(t, func() {
		e.superExec(t, "INSERT INTO portal_address (host, tenant_id) VALUES ($1, $2)", portalHostA, e.a.id)
	})
	withGuestTicket := func(key string, send func(ticket, code string) *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		ticket := e.mustCreateRec(t, "user-a", "portal", key+"-ticket", `{"short_description": "a guest's"}`)
		who, code := uuid.New(), guestcode.New()
		set := func(doc *string) {
			e.noTriggers(t, func() {
				e.superExec(t, "DELETE FROM external_access_settings WHERE tenant_id = $1", e.a.id)
				if doc != nil {
					e.superExec(t, "INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, $2::text::jsonb)", e.a.id, *doc)
				}
			})
		}
		var before *string
		if err := e.super.QueryRow(t.Context(), "SELECT (SELECT doc::text FROM external_access_settings WHERE tenant_id = $1)", e.a.id).Scan(&before); err != nil {
			t.Fatal(err)
		}
		on := `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {"portal": {"read": ["short_description"], "write": []}}}`
		set(&on)
		defer set(before)
		e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'external', true, now())`, e.a.id, who)
		e.superExec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, state) VALUES ($1, $2, $2, 'guest', $3, 'active')`,
			e.a.id, who, codes.Subject(e.a.id, code))
		e.noTriggers(t, func() {
			e.superExec(t, "UPDATE records SET created_by = $2, requester_id = $2 WHERE id = $1", ticket.ID, who)
		})
		return send(ticket.ID, code)
	}

	drivers := map[string]func(key string) *httptest.ResponseRecorder{
		"POST /api/v1/records/{entity}/{id}/guest-code": func(key string) *httptest.ResponseRecorder {
			return withGuestTicket(key, func(ticket, _ string) *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, "/api/v1/records/portal/"+ticket+"/guest-code", "user-a", key, "")
			})
		},
		"POST /api/v1/records/{entity}/{id}/guest-code/revoke": func(key string) *httptest.ResponseRecorder {
			return withGuestTicket(key, func(ticket, _ string) *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, "/api/v1/records/portal/"+ticket+"/guest-code/revoke", "user-a", key, "")
			})
		},
		"POST /api/v1/guest-tickets:claim": func(key string) *httptest.ResponseRecorder {
			return withGuestTicket(key, func(_, code string) *httptest.ResponseRecorder {
				who := uuid.New()
				e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, $2, 'external', 'k487@customer.test', true, now())`, e.a.id, who)
				s := outside.signIn(t, e.a.id, who, nil)
				return outside.send(t, portalReq{method: http.MethodPost, path: "/api/v1/guest-tickets:claim", cookie: s.cookie, idemKey: key, body: `{"code": "` + code + `"}`})
			})
		},
		"POST /api/v1/access-change-requests": func(key string) *httptest.ResponseRecorder {
			return withTwoPerson(func() *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, crPath, "admin-a", key, `{"kind": "setting", "setting_value": false}`)
			})
		},
		"POST /api/v1/access-change-requests/{id}:approve": func(key string) *httptest.ResponseRecorder {
			return decide("approve", "bob-a", key)
		},
		"POST /api/v1/access-change-requests/{id}:reject": func(key string) *httptest.ResponseRecorder {
			return decide("reject", "bob-a", key)
		},
		"POST /api/v1/access-change-requests/{id}:withdraw": func(key string) *httptest.ResponseRecorder {
			return decide("withdraw", "admin-a", key)
		},
		"POST /api/v1/entity-types/{key}/access-change-requests": func(key string) *httptest.ResponseRecorder {
			return withTwoPerson(func() *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, crFilePath, "admin-a", key, tp.widening())
			})
		},
		"PUT /api/v1/tenant/settings/access-two-person": func(key string) *httptest.ResponseRecorder {
			tp.setTwoPerson(t, e.a.id, false)
			defer tp.setTwoPerson(t, e.a.id, false)
			etag := e.do(t, http.MethodGet, settingPath, "admin-a", "", "").Header().Get("ETag")
			return e.doIfMatch(t, http.MethodPut, settingPath, "admin-a", key, etag, `{"enabled": true}`)
		},
		"POST /api/v1/entity-types": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", key, etBody("widget", "WGT"))
		},
		"POST /api/v1/entity-types/{key}/versions": func(key string) *httptest.ResponseRecorder {
			body := etPublishBody(t, `"description": "a <b>&amp; tag"`, `"description": "changed"`)
			return e.do(t, http.MethodPost, etVersionsPath, "admin-a", key, body)
		},
		"POST /api/v1/workflow-definitions/{key}/versions": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, "/api/v1/workflow-definitions/k487_flow/versions", "admin-a", key, wfBody("incident", "short_description"))
		},
		"PUT /api/v1/workflow-definitions/{key}/draft": func(key string) *httptest.ResponseRecorder {
			return e.hdr(t, http.MethodPut, "/api/v1/workflow-definitions/k487_draft/draft", "admin-a", key, draftOf(`{}`, 0), map[string]string{"If-None-Match": "*"})
		},
		"DELETE /api/v1/workflow-definitions/{key}/draft": func(key string) *httptest.ResponseRecorder {
			etag := e.mustDraft(t, "admin-a", "k487_discard", draftOf(`{}`, 0))
			return e.hdr(t, http.MethodDelete, "/api/v1/workflow-definitions/k487_discard/draft", "admin-a", key, "", map[string]string{"If-Match": etag})
		},
		"POST /api/v1/workflow-definitions/{key}/draft:publish": func(key string) *httptest.ResponseRecorder {
			etag := e.mustDraft(t, "admin-a", "k487_publish", draftOf(wfBody("incident", "short_description"), 0))
			return e.publishDraft(t, "admin-a", "k487_publish", key, etag, `{}`)
		},
		"PUT /api/v1/workflow-definitions/{key}/state": func(key string) *httptest.ResponseRecorder {
			mustPublishID(t, e, "admin-a", "k487_state", wfBody("incident", "short_description"))
			return e.putState(t, "admin-a", "k487_state", key, `{"enabled": false}`)
		},
		"POST /api/v1/workflow-runs/{id}:stop": func(key string) *httptest.ResponseRecorder {
			version, run := mustPublishID(t, e, "admin-a", "k487_run", wfBody("job", "short_description")), uuid.NewString()
			if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, definition_version_id, starter_version_ids, starter_step_ids)
SELECT tenant_id, $2, $3, 'nava.interpreter', definition_id, id, '{}', '{}' FROM workflow_definition_versions WHERE id = $1`, version, run, rec.ID); err != nil {
				t.Fatal(err)
			}
			return e.do(t, http.MethodPost, "/api/v1/workflow-runs/"+run+":stop", "admin-a", key, "")
		},
		"POST /api/v1/workflow-runs/{id}:retry": func(key string) *httptest.ResponseRecorder {
			version, run := mustPublishID(t, e, "admin-a", "k487_retry", wfBody("job", "short_description")), uuid.NewString()
			if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, definition_version_id,
    closed_at, outcome, failure_code, failed_step_id, starter_version_ids, starter_step_ids)
SELECT tenant_id, $2, $3, 'nava.interpreter', definition_id, id, now(), 'failed', 'validation', (step_ids->>'wait')::uuid, '{}', '{}'
FROM workflow_definition_versions WHERE id = $1`, version, run, rec.ID); err != nil {
				t.Fatal(err)
			}
			return e.do(t, http.MethodPost, "/api/v1/workflow-runs/"+run+":retry", "admin-a", key, "")
		},
		"POST /api/v1/records/{entity}": func(key string) *httptest.ResponseRecorder {
			return e.createRec(t, "user-a", "job", key, `{"short_description": "two"}`)
		},
		"PATCH /api/v1/records/{entity}/{id}": func(key string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/records/job/"+rec.ID, strings.NewReader(`{"data": {"note": "n"}}`))
			req.Header.Set("Authorization", "Bearer user-a")
			req.Header.Set("Content-Type", "application/merge-patch+json")
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("If-Match", `W/"1"`)
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, req)
			return w
		},
		"POST /api/v1/records/{entity}/{id}/comments": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, "/api/v1/records/job/"+rec.ID+"/comments", "user-a", key, `{"visibility": "public", "body": "k487"}`)
		},
		"POST /api/v1/records/{entity}/{id}/links": func(key string) *httptest.ResponseRecorder {
			tgt := e.mustCreateRec(t, "user-a", "job", key+"-target", `{"short_description": "link target"}`)
			return e.do(t, http.MethodPost, "/api/v1/records/job/"+rec.ID+"/links", "user-a", key,
				`{"target_entity": "job", "target_id": "`+tgt.ID+`", "link_type": "relates_to"}`)
		},
		"POST /api/v1/records/{entity}/{id}/transitions": func(key string) *httptest.ResponseRecorder {
			// A record of its own: the shared one moves version when the PATCH driver runs.
			fresh := e.mustCreateRec(t, "user-a", "job", key+"-fresh", `{"short_description": "to move"}`)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/records/job/"+fresh.ID+"/transitions", strings.NewReader(`{"to": "closed"}`))
			req.Header.Set("Authorization", "Bearer user-a")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("If-Match", `W/"1"`)
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, req)
			return w
		},
		"POST /api/v1/records/{entity}/{id}/actions/{key}": func(key string) *httptest.ResponseRecorder {
			(&arEnv{etEnv: e}).actions(t, e.a.id, "job", `{"format": "nava.actions/v1", "actions": {"mark": `+arMark(`{"all": [{"field": {"path": "/note", "op": "ne", "value": "ran"}}]}`)+`}}`)
			fresh := e.mustCreateRec(t, "user-a", "job", key+"-fresh", `{"short_description": "to mark"}`)
			return e.doIf(t, http.MethodPost, "/api/v1/records/job/"+fresh.ID+"/actions/mark", "user-a", key, `W/"1"`, "")
		},
		"PUT /api/v1/entity-types/{key}/access": func(key string) *httptest.ResponseRecorder {
			// Keeps the seeded principals able to use the types, as the test ACL did.
			body := `{"rules": [{"id": "k487", "ops": ["read", "write"], "who": {"users": ["` + e.a.admin.PrincipalID.String() + `", "` + e.a.user.PrincipalID.String() + `"]}}]}`
			return e.access(t, http.MethodPut, "/api/v1/entity-types/incident/access", "admin-a", key, `W/"1"`, body)
		},
		"PUT /api/v1/entity-types/{key}/actions": func(key string) *httptest.ResponseRecorder {
			return e.access(t, http.MethodPut, "/api/v1/entity-types/incident/actions", "admin-a", key, `W/"0"`, emptyDoc)
		},
		"POST /api/v1/number-formats": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, nfPath, "admin-a", key, nfMonthly)
		},
		"PUT /api/v1/number-formats/{id}": func(key string) *httptest.ResponseRecorder {
			seed := e.do(t, http.MethodPost, nfPath, "admin-a", key+"-seed", nfDefault)
			if seed.Code != http.StatusCreated {
				t.Fatalf("seed format = %d: %s", seed.Code, seed.Body)
			}
			return e.doIf(t, http.MethodPut, nfPath+"/"+nfID(t, seed.Body.Bytes()), "admin-a", key, `W/"1"`, nfDefault)
		},
		"POST /api/v1/number-formats/{id}/republish-linked": func(key string) *httptest.ResponseRecorder {
			// Its own format key: the PUT driver seeds nfDefault in the same tenant.
			seed := e.do(t, http.MethodPost, nfPath, "admin-a", key+"-seed", strings.Replace(nfDefault, `"plain"`, `"republish_seed"`, 1))
			if seed.Code != http.StatusCreated {
				t.Fatalf("seed format = %d: %s", seed.Code, seed.Body)
			}
			return e.do(t, http.MethodPost, nfPath+"/"+nfID(t, seed.Body.Bytes())+"/republish-linked", "admin-a", key, `{"version":1}`)
		},
		"PUT /api/v1/tenant/settings/time-zone": func(key string) *httptest.ResponseRecorder {
			return e.putTZ(t, "admin-a", key, `{"time_zone":"Asia/Tokyo"}`)
		},
		"PUT /api/v1/me/time-zone": func(key string) *httptest.ResponseRecorder {
			return e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", key, mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`)
		},
		"PUT /api/v1/tenant/settings/display-name": func(key string) *httptest.ResponseRecorder {
			return e.putDN(t, "admin-a", key, `{"display_name":"Acme Corp"}`)
		},
		"PUT /api/v1/tenant/settings/theme": func(key string) *httptest.ResponseRecorder {
			return e.putTheme(t, "admin-a", key, `{"light":{"color-accent":"#0b5cad"}}`)
		},
		"PUT /api/v1/embedding-clients/{client_id}": func(key string) *httptest.ResponseRecorder {
			if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, "k487-host", platformtest.Create,
				`INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by)
				VALUES ('k487-host', 'k487-host', 'browser', 'operator-sub') ON CONFLICT DO NOTHING`); err != nil {
				t.Fatal(err)
			}
			return e.doIf(t, http.MethodPut, "/api/v1/embedding-clients/k487-host", "admin-a", key, "", ecPutCreate)
		},
		"POST /api/v1/ai/models": func(key string) *httptest.ResponseRecorder {
			return e.aiPost(t, "admin-a", key, aiOwn)
		},
		"PUT /api/v1/ai/models/{id}": func(key string) *httptest.ResponseRecorder {
			m := aiDecode[aiModel](t, e.aiPost(t, "admin-b", "k1350-before", aiOwn), http.StatusCreated)
			return e.doIf(t, http.MethodPut, aiModels+"/"+m.ID, "admin-b", key, `W/"1"`, aiOwn)
		},
		"PUT /api/v1/ai/settings": func(key string) *httptest.ResponseRecorder {
			return e.doIf(t, http.MethodPut, aiSettings, "admin-a", key, `W/"0"`, aiOff)
		},
		"PUT /api/v1/adapters/{key}": func(key string) *httptest.ResponseRecorder {
			return e.adPut(t, "admin-a", key, `W/"0"`, adOn)
		},
		"PUT /api/v1/tenant/settings/external-access": func(key string) *httptest.ResponseRecorder {
			return e.doIf(t, http.MethodPut, oaSettings, "admin-a", key, `W/"0"`, `{"enabled":true}`)
		},
		"POST /api/v1/external-customers": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, oaCustomers, "admin-a", key, `{"name":"Acme"}`)
		},
		"PUT /api/v1/external-customers/{id}": func(key string) *httptest.ResponseRecorder {
			c := e.oaAddCustomer(t, "Before")
			return e.doIf(t, http.MethodPut, oaCustomers+"/"+c.ID, "admin-a", key, `W/"1"`, `{"name":"After"}`)
		},
		"POST /api/v1/external-invitations": func(key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, oaInvitations, "admin-a", key, `{"email":"k487@acme.example"}`)
		},
		"DELETE /api/v1/external-invitations/{id}": func(key string) *httptest.ResponseRecorder {
			v := e.oaInvite(t, "k487-withdrawn@acme.example")
			return e.do(t, http.MethodDelete, oaInvitations+"/"+v.ID, "admin-a", key, "")
		},
		"POST /api/v1/external-users/{id}:approve": func(key string) *httptest.ResponseRecorder {
			p := e.oaSeedPerson(t, e.a.id, "k487-approve@acme.example", "pending")
			return e.do(t, http.MethodPost, oaUsers+"/"+p.String()+":approve", "admin-a", key, "")
		},
		"POST /api/v1/external-users/{id}:disable": func(key string) *httptest.ResponseRecorder {
			p := e.oaSeedPerson(t, e.a.id, "k487-disable@acme.example", "active")
			return e.do(t, http.MethodPost, oaUsers+"/"+p.String()+":disable", "admin-a", key, "")
		},
		"POST /api/v1/external-users/{id}:enable": func(key string) *httptest.ResponseRecorder {
			p := e.oaSeedPerson(t, e.a.id, "k487-enable@acme.example", "active")
			return e.do(t, http.MethodPost, oaUsers+"/"+p.String()+":enable", "admin-a", key, "")
		},
		"POST /api/v1/audit/chain:reseed": func(key string) *httptest.ResponseRecorder {
			// A tenant with a dead chain head (R17: next_seal_at over 10 minutes late).
			ctx := t.Context()
			if _, err := e.super.Exec(ctx, "INSERT INTO audit_chain_head (tenant_id, id) VALUES ($1, $2) ON CONFLICT DO NOTHING", e.a.id, uuid.New()); err != nil {
				t.Fatal(err)
			}
			o := uuid.Must(uuid.NewV7())
			if _, err := e.super.Exec(ctx, `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
				causation_id, causation_depth, payload) VALUES ($1::uuid, $2::uuid, 'audit.seal', 1, 'audit.seal:' || $3::text, 'audit.seal:' || $3::text,
				(SELECT version FROM audit_chain_head WHERE tenant_id = $2::uuid), $1::uuid, 0, '{}')`, o, e.a.id, o.String()); err != nil {
				t.Fatal(err)
			}
			if _, err := e.super.Exec(ctx, "UPDATE audit_chain_head SET next_seal_outbox_id = $2, next_seal_at = now() - interval '11 minutes' WHERE tenant_id = $1", e.a.id, o); err != nil {
				t.Fatal(err)
			}
			return e.do(t, http.MethodPost, "/api/v1/audit/chain:reseed", "admin-a", key, "")
		},
		"POST /api/v1/workflows/date-sweep:restart": func(key string) *httptest.ResponseRecorder {
			// A tenant with a dead date sweep chain (next_at over 10 minutes late).
			ctx := t.Context()
			if _, err := e.super.Exec(ctx, "INSERT INTO date_sweep_head (tenant_id, version) VALUES ($1, 1) ON CONFLICT DO NOTHING", e.a.id); err != nil {
				t.Fatal(err)
			}
			o := uuid.Must(uuid.NewV7())
			if _, err := e.super.Exec(ctx, `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
				causation_id, causation_depth, payload) VALUES ($1::uuid, $2::uuid, 'date.sweep', 1, 'date.sweep:1', 'date.sweep:' || $1::text,
				1, $1::uuid, 0, '{}')`, o, e.a.id); err != nil {
				t.Fatal(err)
			}
			if _, err := e.super.Exec(ctx, "UPDATE date_sweep_head SET next_outbox_id = $2, next_at = now() - interval '11 minutes' WHERE tenant_id = $1", e.a.id, o); err != nil {
				t.Fatal(err)
			}
			return e.do(t, http.MethodPost, "/api/v1/workflows/date-sweep:restart", "admin-a", key, "")
		},
	}

	_, tenant := contractWriteOps(t)
	var routes []string
	for _, op := range tenant {
		if slices.Contains(readOnlyPosts, op) {
			continue // no write, no key
		}
		routes = append(routes, op.String())
		drive, ok := drivers[op.String()]
		if !ok {
			t.Errorf("%s: no driver in this test; add one that sends a successful request and proves the route calls idempotency.CompleteInTx", op)
			continue
		}
		t.Run(op.String(), func(t *testing.T) {
			key := fmt.Sprintf("k-487-%s-%s", op.Method, strings.NewReplacer("/", "-", "{", "", "}", "").Replace(op.Path))
			before := idempotencyResult(t, e.tel, "stored_after_commit")
			resp := drive(key)
			if resp.Code < 200 || resp.Code > 299 {
				t.Fatalf("%s = %d, want 2xx: %s", op, resp.Code, resp.Body)
			}
			var state string
			var status int
			if err := e.super.QueryRow(t.Context(),
				"SELECT state, response_status FROM idempotency_keys WHERE key = $1", key).Scan(&state, &status); err != nil {
				t.Fatal(err)
			}
			want := resp.Code
			if op.String() == "POST /api/v1/records/{entity}/{id}/guest-code" {
				want = http.StatusConflict // the new code is never stored: a replay is 409 code_already_issued
			}
			if state != "completed" || status != want {
				t.Errorf("key = %s/%d after the handler returned, want completed/%d (the route does not call CompleteInTx)", state, status, want)
			}
			if got := idempotencyResult(t, e.tel, "stored_after_commit"); got != before {
				t.Errorf("stored_after_commit moved by %v, want 0: the response was stored by the fallback", got-before)
			}
		})
	}
	for name := range drivers {
		if !slices.Contains(routes, name) {
			t.Errorf("driver %q matches no tenant write route of the contract", name)
		}
	}
}

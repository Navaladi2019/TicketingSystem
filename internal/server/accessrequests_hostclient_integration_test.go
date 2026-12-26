//go:build integration

// TICK-1730 (ADR-012-A1 A1-8, AR-TICK-792-01): a change request is approved
// only through a first-party client. A script on a host application's page can
// read the signed-in person's token, so an approval that came through a host
// application does not show that a second person agreed.

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const (
	hostBrowser     = "host-app"
	hostIntegration = "host-backend"
)

// newHostAPIEnv is newAPIEnv with a browser and an integration host
// application enabled for tenant A, and a token of bob's from each.
func newHostAPIEnv(t *testing.T) apiEnv {
	t.Helper()
	e := newAPIEnv(t)
	// As in newGateEnv: the rows are fixtures with no audit entry.
	e.sql(t, `ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check`)
	t.Cleanup(func() {
		_, _ = e.super.Exec(context.Background(), `ALTER TABLE embedding_client ENABLE TRIGGER embedding_client_audit_commit_check`)
	})
	for _, c := range []struct {
		id, kind string
		origins  []string
	}{{hostBrowser, embedding.KindBrowser, []string{gateOrigin}}, {hostIntegration, embedding.KindIntegration, []string{}}} {
		if err := platformtest.RegisterClient(t.Context(), e.super, c.id, c.id, c.kind, "test"); err != nil {
			t.Fatalf("register %s: %v", c.id, err)
		}
		e.sql(t, `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
			VALUES ($1, $2, $3, 'enabled', $4)`, e.a.id, c.id, c.origins, e.a.admin.PrincipalID)
		p := e.tokens["bob-a"]
		p.ClientID = c.id
		e.tokens["bob-"+c.id] = p
	}
	return e
}

// decideFrom is decide with the caller's idempotency key and Origin header.
func (e apiEnv) decideFrom(t *testing.T, id uuid.UUID, verb, token, key, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, crPath+"/"+id.String()+":"+verb, strings.NewReader(""))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", key)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e apiEnv) twoPersonOn(t *testing.T) bool {
	t.Helper()
	return e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND access_two_person", e.a.id) == 1
}

// covers: approveAccessChangeRequest 200 403
func TestTick1730ApprovalThroughAHostApplicationIsRefused(t *testing.T) {
	fileACL := func(t *testing.T, e apiEnv) crBody { return e.filed(t) }
	fileSetting := func(t *testing.T, e apiEnv) crBody {
		return decodeInto[crBody](t, e.post(t, crPath, "admin-a", `{"kind": "setting", "setting_value": false}`), http.StatusCreated)
	}
	for _, c := range []struct {
		name, client, origin string
		file                 func(*testing.T, apiEnv) crBody
		versions             int  // what bob's first-party approval publishes
		onAfter              bool // the two-person rule after it
	}{
		{"access rules, browser", hostBrowser, gateOrigin, fileACL, 1, true},
		{"rule off, browser", hostBrowser, gateOrigin, fileSetting, 0, false},
		{"access rules, integration", hostIntegration, "", fileACL, 1, true},
		{"rule off, integration", hostIntegration, "", fileSetting, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newHostAPIEnv(t)
			r := c.file(t, e)
			key := uuid.NewString()
			for _, attempt := range []string{"first", "same key again"} {
				e.refused(t, func() *httptest.ResponseRecorder {
					return e.decideFrom(t, r.ID, "approve", "bob-"+c.client, key, c.origin)
				}, http.StatusForbidden, problem.Forbidden)
				if s := e.state(t, r.ID); s != "pending" {
					t.Errorf("%s: state = %s, want pending", attempt, s)
				}
				if !e.twoPersonOn(t) {
					t.Errorf("%s: the two-person rule is off", attempt)
				}
			}

			const versions = "SELECT count(*) FROM acl_versions"
			before := e.count(t, versions)
			if rec := e.decide(t, r.ID, "approve", "bob-a"); rec.Code != http.StatusOK {
				t.Fatalf("first-party approval = %d: %s", rec.Code, rec.Body)
			}
			if got := e.count(t, versions) - before; got != c.versions {
				t.Errorf("first-party approval published %d versions, want %d", got, c.versions)
			}
			if on := e.twoPersonOn(t); on != c.onAfter {
				t.Errorf("two-person rule on = %t, want %t", on, c.onAfter)
			}
		})
	}
}

// A first-party client does not widen what a tenant's admin reaches.
//
// covers: approveAccessChangeRequest 404
func TestTick1730FirstPartyApprovalOfAnotherTenantsRequest(t *testing.T) {
	e := newHostAPIEnv(t)
	body := "{" + readWrite(e.b.admin.PrincipalID, e.b.user.PrincipalID, e.b.lookalike.PrincipalID, e.bobB) + `, "base_acl_version": 1}`
	r := decodeInto[crBody](t, e.post(t, crFilePath, "admin-b", body), http.StatusCreated)
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, http.StatusNotFound, problem.NotFound)
	if s := e.state(t, r.ID); s != "pending" {
		t.Errorf("state = %s, want pending", s)
	}
}

// Rejecting widens nothing, so a host application may still do it.
//
// covers: rejectAccessChangeRequest 200
func TestTick1730RejectThroughAHostApplication(t *testing.T) {
	e := newHostAPIEnv(t)
	r := e.filed(t)
	const versions = "SELECT count(*) FROM acl_versions"
	before := e.count(t, versions)
	got := decodeInto[crBody](t, e.decideFrom(t, r.ID, "reject", "bob-"+hostBrowser, uuid.NewString(), gateOrigin), http.StatusOK)
	if got.State != "rejected" {
		t.Errorf("state = %s, want rejected", got.State)
	}
	if after := e.count(t, versions); after != before {
		t.Errorf("a rejection published: %d versions, then %d", before, after)
	}
}

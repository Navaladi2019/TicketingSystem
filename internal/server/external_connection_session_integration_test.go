//go:build integration

// TICK-1639 (S71 P17-14a; ADR-017 E3-6, CI-X9): the company sign-in switches
// end live sessions. The connection's rows are written directly: the operator
// routes have their own tests.

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// addConnection writes a connection for one customer company, or the tenant's
// own when customer is nil.
func (e *sessionEnv) addConnection(t *testing.T, tenant uuid.UUID, customer *uuid.UUID, enabled, ssoOnly bool) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7()) // as the operator's route makes them
	var admits *bool
	if customer == nil {
		admits = new(bool)
	}
	e.noTriggers(t, func() {
		e.superExec(t, `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id, enabled, sso_only, admits_new_people)
			VALUES ($1, $2, $3, 'Company', 'https://login.example.test', $4, $5, $6, $7)`, tenant, id, customer, id.String(), enabled, ssoOnly, admits)
	})
	return id
}

func (e *sessionEnv) setConnection(t *testing.T, id uuid.UUID, set string) {
	t.Helper()
	e.noTriggers(t, func() { e.superExec(t, "UPDATE external_connection SET "+set+" WHERE id = $1", id) })
}

func (e *sessionEnv) wantSession(t *testing.T, s outsideSession, what string, status int) {
	t.Helper()
	w := e.send(t, portalReq{path: "/api/v1/me", cookie: s.cookie})
	if w.Code != status {
		t.Errorf("%s = %d %s, want %d", what, w.Code, w.Body, status)
		return
	}
	if status == http.StatusUnauthorized {
		wantProblem(t, w, status, problem.InvalidToken)
	}
}

// Disabling the connection ends the sessions made through it, and no others.
func TestDisabledConnectionEndsItsSessions(t *testing.T) {
	e := newSessionEnv(t)
	e.setExternalAccess(t, strings.Replace(portalOn, `"email": true`, `"email": true, "oidc": true`, 1))
	own := e.addConnection(t, e.a.id, nil, true, false)
	other := e.addConnection(t, e.a.id, nil, true, false)
	p := uuid.New()
	e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, 'o@customer.test', true, now())`, e.a.id, p)
	company := e.signIn(t, e.a.id, p, nil)
	e.superExec(t, "UPDATE external_identity SET method = 'oidc', connection_id = $2, email_domain = NULL WHERE id = $1", company.identity, own)

	e.wantSession(t, company, "a company session", http.StatusOK)
	e.setConnection(t, other, "enabled = false")
	e.wantSession(t, company, "with another connection disabled", http.StatusOK)
	e.setConnection(t, own, "enabled = false")
	e.wantSession(t, company, "with its connection disabled", http.StatusUnauthorized)
	e.wantSession(t, e.sa, "an emailed-code session with that connection disabled", http.StatusOK)
	e.setConnection(t, own, "enabled = true")
	e.wantSession(t, company, "with its connection enabled again", http.StatusOK)
}

// Turning on sso_only ends the emailed-code sessions at that company's
// domains, whichever company the identity is stored under.
func TestCompanySignInOnlyEndsEmailedCodeSessions(t *testing.T) {
	e := newSessionEnv(t)
	e.setExternalAccess(t, strings.Replace(portalOn, `"email": true`, `"email": true, "oidc": true`, 1))
	customer, elsewhere := uuid.New(), uuid.New()
	e.noTriggers(t, func() {
		e.superExec(t, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Company X'), ($1, $3, 'Company Y')", e.a.id, customer, elsewhere)
		e.superExec(t, "INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, 'customer.test', $2), ($1, 'elsewhere.test', $3)", e.a.id, customer, elsewhere)
	})
	// e.sa is at customer.test and stored under a third company.
	id := e.addConnection(t, e.a.id, &customer, true, false)
	e.wantSession(t, e.sa, "an emailed-code session with codes allowed", http.StatusOK)

	e.setConnection(t, id, "sso_only = true")
	e.wantSession(t, e.sa, "with company sign-in only", http.StatusUnauthorized)
	if w := e.send(t, portalReq{path: "/api/v1/me", host: portalHostB, cookie: e.sb.cookie}); w.Code != http.StatusOK {
		t.Errorf("another tenant's session at that domain = %d %s, want 200", w.Code, w.Body)
	}

	e.setConnection(t, id, "enabled = false")
	e.wantSession(t, e.sa, "with that connection disabled", http.StatusOK)
	e.setConnection(t, id, "enabled = true")

	e.superExec(t, "UPDATE external_identity SET email_domain = 'elsewhere.test' WHERE id = $1", e.sa.identity)
	e.wantSession(t, e.sa, "at another company's domain", http.StatusOK)
	e.superExec(t, "UPDATE external_identity SET email_domain = 'customer.test', method = 'oidc', connection_id = $2 WHERE id = $1", e.sa.identity, id)
	e.wantSession(t, e.sa, "a company session at that domain", http.StatusOK)
}

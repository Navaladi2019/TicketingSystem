//go:build integration

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// A session made through a company's own sign-in ends when the company is
// switched off, also after a domain removal cleared the person's company
// (TICK-1918).
func TestCompanyOffEndsItsSignInSessionsAfterADomainRemoval(t *testing.T) {
	e := newSessionEnv(t)
	e.setExternalAccess(t, strings.Replace(portalOn, `"email": true`, `"email": true, "oidc": true`, 1))
	customer := uuid.New()
	e.noTriggers(t, func() {
		e.superExec(t, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Company X')", e.a.id, customer)
	})
	id := e.addConnection(t, e.a.id, &customer, true, false)
	for _, cleared := range []bool{false, true} {
		name := "company kept"
		if cleared {
			name = "company cleared"
		}
		e.superExec(t, `UPDATE external_identity SET method = 'oidc', connection_id = $2, email_domain = 'gone.test',
			customer_id = CASE WHEN $3::boolean THEN NULL ELSE $4::uuid END WHERE id = $1`, e.sa.identity, id, cleared, customer)
		e.wantSession(t, e.sa, name+": company on", http.StatusOK)
		e.noTriggers(t, func() { e.superExec(t, "UPDATE external_customer SET enabled = false WHERE id = $1", customer) })
		e.wantSession(t, e.sa, name+": company off", http.StatusUnauthorized)
		e.noTriggers(t, func() { e.superExec(t, "UPDATE external_customer SET enabled = true WHERE id = $1", customer) })
	}
}

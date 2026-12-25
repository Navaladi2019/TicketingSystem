//go:build integration

// TICK-1505 (S70) whole-story security review: a customer company's off switch
// must cut off everyone at its accepted domains (ADR-017 D13; RFC-039 D13, S7),
// also those who signed in before the domain was accepted for it.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func (e *sessionEnv) switchCustomerOff(t *testing.T, c oaCustomer) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"name": c.Name, "domains": c.Domains, "enabled": false})
	off := oaDecode[oaCustomer](t, e.oaWrite(t, http.MethodPut, oaCustomers+"/"+c.ID, fmt.Sprintf(`W/"%d"`, c.Version), string(b)), http.StatusOK)
	if off.Enabled {
		t.Fatal("the customer is still on")
	}
}

func TestCustomerOffCutsOffEveryoneAtItsDomains(t *testing.T) {
	const after, before, invited = "signed in after the domain was accepted", "signed in before the domain was accepted", "invited under another company"
	for _, name := range []string{after, before, invited} {
		t.Run(name, func(t *testing.T) {
			e := newSessionEnv(t)
			p := uuid.New()
			e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, 'p@customer.test', true, now())`, e.a.id, p)
			var (
				s outsideSession
				c oaCustomer
			)
			switch name {
			case before: // registered under open registration or approval: no customer yet
				s = e.signIn(t, e.a.id, p, nil)
				c = e.oaAddCustomer(t, "Customer Ltd", "customer.test")
			case invited: // stored under a company that stays on
				c = e.oaAddCustomer(t, "Customer Ltd", "customer.test")
				other := uuid.MustParse(e.oaAddCustomer(t, "Other Ltd", "other.test").ID)
				s = e.signIn(t, e.a.id, p, &other)
			default:
				c = e.oaAddCustomer(t, "Customer Ltd", "customer.test")
				id := uuid.MustParse(c.ID)
				s = e.signIn(t, e.a.id, p, &id)
			}
			me := func() int { return e.send(t, portalReq{path: "/api/v1/me", cookie: s.cookie}).Code }
			if got := me(); got != http.StatusOK {
				t.Fatalf("before = %d, want 200", got)
			}
			e.switchCustomerOff(t, c)
			if got := me(); got != http.StatusUnauthorized {
				t.Errorf("a person at a switched-off customer's domain = %d, want 401", got)
			}
		})
	}
}

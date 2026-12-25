//go:build integration

package portal

import (
	"net/http"
	"testing"
)

// TICK-1505 (S70) whole-story security review: with a customer company switched
// off, nobody at its accepted domains gets a new session, also not someone who
// first signed in before the domain was accepted for it (ADR-017 D13).
func TestCustomerOffStopsEverySignInAtItsDomains(t *testing.T) {
	e := newEnv(t)
	const early, fresh = "early@customer.example", "fresh@customer.example"
	e.signIn(t, &browser{}, hostA, early) // open registration, no customer yet
	c := e.customer(t, e.a, "customer.example")
	e.seed(t, func() { e.exec(t, "UPDATE external_customer SET enabled = false WHERE id = $1", c) })
	e.later(t, "2 minutes")
	for _, who := range []string{fresh, early} {
		e.mail.take()
		b := &browser{}
		if w := e.ask(t, b, hostA, who); w.Code != http.StatusAccepted {
			t.Fatalf("ask for %s = %d %s", who, w.Code, w.Body)
		}
		if n := len(e.mail.take()); n != 0 {
			t.Errorf("%s got a code while the customer is off", who)
		}
	}
}

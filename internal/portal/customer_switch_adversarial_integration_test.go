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
	// Invited under a company that is on, with an address at the one that is off.
	const invited, stored = "invited@customer.example", "stored@customer.example"
	other := e.customer(t, e.a, "other.example")
	e.invite(t, e.a, invited, &other)
	e.person(t, e.a, stored, stateActive, &other)
	e.later(t, "2 minutes")
	for _, who := range []string{fresh, early, invited, stored} {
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

// The rule holds for people stored under a switched-off company too, whatever
// their address, and for a code sent before the switch. Nobody at another
// company is touched.
func TestCustomerOffAlsoRefusesACodeAlreadySent(t *testing.T) {
	e := newEnv(t)
	const invited, elsewhere = "invited@customer.example", "p@other.example"
	off, on := e.customer(t, e.a, "customer.example"), e.customer(t, e.a, "other.example")
	e.invite(t, e.a, invited, &on)
	b := &browser{}
	code := e.code(t, b, hostA, invited)
	e.seed(t, func() { e.exec(t, "UPDATE external_customer SET enabled = false WHERE id = $1", off) })
	wantProblem(t, "a code sent before the switch", e.verify(t, b, hostA, invited, code), http.StatusUnauthorized, "code_refused")
	if n := e.count(t, "external_identity", e.a) + e.count(t, "external_session", e.a); n != 0 {
		t.Errorf("a refused code wrote %d identities and sessions", n)
	}
	e.signIn(t, &browser{}, hostA, elsewhere)

	const underOff = "contractor@elsewhere.example"
	e.person(t, e.a, underOff, stateActive, &off)
	e.mail.take()
	if w := e.ask(t, &browser{}, hostA, underOff); w.Code != http.StatusAccepted || len(e.mail.take()) != 0 {
		t.Errorf("a person stored under the switched-off company got a code (%d)", w.Code)
	}
}

//go:build integration

package portal

import (
	"net/http"
	"testing"
)

// Attack (CI-X7, ADR-017 D10): a visitor with no account asks for a code for
// someone else's address and then sends wrong codes. At an invite-only tenant
// the answers are alike, but if only an admitted address's try is committed,
// that one waits for the disk and the others do not, and the time tells who is
// a customer. So a wrong code must leave the same trace for every address.
func TestWrongCodeCostsATryForEveryAddress(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, `{"enabled": true, "methods": {"email": true}, "registration": "invite_only", "blocked_domains": ["blocked.example"]}`)
	e.person(t, e.a, "known@else.example", "active", nil)
	disabled, _ := e.person(t, e.a, "disabled@else.example", "active", nil)
	e.exec(t, "UPDATE principals SET enabled = false WHERE id = $1", disabled)
	e.invite(t, e.a, "invited@else.example", nil)
	for _, address := range []string{
		"known@else.example", "invited@else.example",
		"unknown@else.example", "x@blocked.example", "disabled@else.example",
	} {
		b := &browser{}
		if w := e.ask(t, b, hostA, address); w.Code != http.StatusAccepted {
			t.Fatalf("ask for %s = %d %s", address, w.Code, w.Body)
		}
		for want := 1; want <= 6; want++ {
			wantProblem(t, address, e.verify(t, b, hostA, address, "00000000"), http.StatusUnauthorized, "code_refused")
			got := scalar[int](t, e, "SELECT attempts FROM external_challenge WHERE tenant_id = $1 AND address_key = $2", e.a, address)
			if got != min(want, 5) {
				t.Errorf("%s: %d tries counted after %d wrong codes, want %d", address, got, want, min(want, 5))
				break
			}
		}
	}
	if n := e.count(t, "external_session", e.a) + e.count(t, "external_consent", e.a); n != 0 {
		t.Errorf("%d sessions and consents from wrong codes", n)
	}
}

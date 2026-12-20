package kittenants

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// operatorSub is operator@nava.test's fixed id in realm-nava-operators.json.
const operatorSub = "00000000-0000-4000-8000-00000000f101"

// The pair is the D1-A1.3 derivation of the onboarded tenant id: t-<uuid>
// and idp-<uuid>, the names onboarding gives the org and the IdP.
func TestDeriveIsTheD1A13Pair(t *testing.T) {
	for _, s := range Specs() {
		got := Derive(operatorSub, s)
		id := onboard.TenantID(operatorSub, s.Key)
		if got.TenantID != id.String() {
			t.Errorf("%s: tenant_id = %s, want onboard.TenantID = %s", s.Name, got.TenantID, id)
		}
		if want := "t-" + id.String(); got.OrganizationAlias != want {
			t.Errorf("%s: organization_alias = %q, want %q", s.Name, got.OrganizationAlias, want)
		}
		if want := "idp-" + id.String(); got.IdPHint != want {
			t.Errorf("%s: idp_hint = %q, want %q", s.Name, got.IdPHint, want)
		}
		if got.AdminUser != "admin@"+s.Domain || got.AgentUser != "agent@"+s.Domain || got.Password != "dev-only-"+strings.TrimSuffix(s.Domain, ".test") {
			t.Errorf("%s: users %q %q password %q, want admin@ and agent@%s with %q",
				s.Name, got.AdminUser, got.AgentUser, got.Password, s.Domain, "dev-only-"+strings.TrimSuffix(s.Domain, ".test"))
		}
	}
}

// A second run, or another fresh stack, prints the same tenants: the output
// depends only on the operator and the fixed specs.
func TestDeriveIsStable(t *testing.T) {
	for _, s := range Specs() {
		if a, b := Derive(operatorSub, s), Derive(operatorSub, s); a != b {
			t.Errorf("%s: two derivations differ: %+v and %+v", s.Name, a, b)
		}
	}
	// Pinned, so a change to the key or the namespace shows up in review
	// rather than as kits whose recorded tenant ids no longer match.
	// The values follow the operator id of realm nava-operators (S67, TICK-1493); the first fresh-stack run (TICK-853) printed the ones from the old id.
	for i, want := range []string{"e63632c3-d559-54ad-b3cc-bab76962c51e", "f04a26cc-3ad8-5883-bb89-f0f328220c6d"} {
		got := Derive(operatorSub, Specs()[i]).TenantID
		if got != want || uuid.MustParse(got).Version() != 5 {
			t.Errorf("%s tenant id = %s, want the UUIDv5 %s", Specs()[i].Name, got, want)
		}
	}
}

// The two tenants share nothing a kit could confuse: id, domain, IdP realm,
// password, and they are not the seed tenants' names (RR-A1-6).
func TestSpecsAreDistinct(t *testing.T) {
	ss := Specs()
	if len(ss) != 2 {
		t.Fatalf("%d specs, want 2 (Kit A, Kit B)", len(ss))
	}
	a, b := ss[0], ss[1]
	if a.Name != "Kit A" || b.Name != "Kit B" || a.Realm != "kit-idp-a" || b.Realm != "kit-idp-b" {
		t.Errorf("specs = %+v, want Kit A on kit-idp-a then Kit B on kit-idp-b", ss)
	}
	if a.Key == b.Key || a.Domain == b.Domain || a.Password() == b.Password() {
		t.Errorf("Kit A and Kit B share a key, domain or password: %+v %+v", a, b)
	}
	for _, s := range ss {
		if s.Domain == "tenant-a.test" || s.Domain == "tenant-b.test" {
			t.Errorf("%s uses a seed tenant's domain %s", s.Name, s.Domain)
		}
	}
}

// The output line has exactly the six members the kits read, in this order.
func TestTenantJSON(t *testing.T) {
	b, err := json.Marshal(Tenant{TenantID: "i", AdminUser: "a", AgentUser: "g", Password: "p", OrganizationAlias: "o", IdPHint: "h"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"tenant_id":"i","admin_user":"a","agent_user":"g","password":"p","organization_alias":"o","idp_hint":"h"}`
	if string(b) != want {
		t.Errorf("JSON = %s, want %s", b, want)
	}
}

// Kit P is its own tenant: not an embedding kit tenant, not a seed tenant.
func TestPlatformAuditSpec(t *testing.T) {
	p := PlatformAuditSpec()
	for _, s := range Specs() {
		if p.Key == s.Key || p.Domain == s.Domain || p.Realm == s.Realm || p.Password() == s.Password() {
			t.Errorf("Kit P shares a key, domain, realm or password with %s: %+v %+v", s.Name, p, s)
		}
	}
	if p.Name != "Kit P" || p.AuditorUser() != "auditor@kit-p.test" || p.Password() != "dev-only-kit-p" {
		t.Errorf("Kit P = %+v, auditor %q", p, p.AuditorUser())
	}
	id := Derive(operatorSub, p).TenantID
	// Pinned: the kit's recorded transcript names this id.
	if want := "4213b9f0-86c0-569b-b686-cc5285d99a18"; id != want || uuid.MustParse(id).Version() != 5 {
		t.Errorf("Kit P tenant id = %s, want the UUIDv5 %s", id, want)
	}
}

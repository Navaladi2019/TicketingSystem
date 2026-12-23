//go:build identitystack && acceptance

package identitystack

// Story S75 acceptance, step 4 (TICK-1525): the admin of the tenant that was
// set up again after the cancel signs in. scripts/acceptance/s75.sh made the
// tenant with nava-operator and names it in S75_TENANT, with its admin in
// S75_ADMIN. Not a CI test: the kit runs it once on a fresh stack and requires
// "--- PASS: TestS75Acceptance" in the output (a skip is not a pass).

import (
	"net/http"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

func TestS75Acceptance(t *testing.T) {
	admin := os.Getenv("S75_ADMIN")
	tenant, err := uuid.Parse(os.Getenv("S75_TENANT"))
	if err != nil || admin == "" {
		t.Skip("S75_TENANT and S75_ADMIN are not set (scripts/acceptance/s75.sh)")
	}
	stopGroupsync(t)
	realm, pass, idp := "s75-"+tenant.String()[:8], "dev-only-"+uuid.NewString()[:8], keycloak.TenantIdPAlias(tenant)
	createIdPRealm(t, realm, admin, pass)
	// The API accepts only public https IdP hosts, so the IdP is repointed at a
	// test realm after the setup, as the S4 and S62 harnesses do.
	pointIdPAt(t, idp, realm)
	tok := brokeredSignIn(t, idp, admin, pass)
	orgClaim(t, claims(t, tok), onboard.Alias(tenant))
	groupsyncOnce(t)
	code, me, raw := getMe(t, tok, "", nil)
	if code != http.StatusOK || me.TenantID != tenant || me.IdPAlias != idp {
		t.Fatalf("/me = %d %s, want 200 in tenant %s through %s", code, raw, tenant, idp)
	}
}

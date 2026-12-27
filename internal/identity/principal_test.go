package identity_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TestPrincipalFieldSet pins what an authorization decision may see (ADR-002
// AC7). Group paths and names are display data and stay out of Principal.
// ClientID (the verified azp) was added by ADR-007 D2 (TICK-811). Kind
// was added by ADR-017 D1 (TICK-1513): the planner floors an external caller.
// ExternalIdentityID and ExternalMethod were added by ADR-017-E1 E1-5
// (TICK-1535), for audit entries; no authorization decision reads them. GuestTicket was added
// by S72 (TICK-1725) for GET /me; no authorization decision reads it either.
func TestPrincipalFieldSet(t *testing.T) {
	t.Parallel()
	want := []string{"TenantID", "PrincipalID", "Kind", "Groups", "IdPAlias", "ClientID", "ExternalIdentityID", "ExternalMethod", "GuestTicket"}
	typ := reflect.TypeFor[identity.Principal]()
	got := make([]string, 0, typ.NumField())
	for f := range typ.Fields() {
		got = append(got, f.Name)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("identity.Principal fields = %v, want %v: changing the authorization context requires Security & Multi-Tenancy review (ADR-002 section 5)", got, want)
	}
}

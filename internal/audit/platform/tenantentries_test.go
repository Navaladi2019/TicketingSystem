package platform

import (
	"encoding/json"
	"testing"
)

// ADR-016 D10: an entry's detail is the RFC 6902 patch from the state before
// to the state after, so the view reads the new state from /state and the old
// one from the change's meaning.
func TestViewTenantEntryDetail(t *testing.T) {
	suspend, err := Change{Before: TenantDetail{State: "active"}, After: TenantDetail{State: "suspended", ReasonCode: "nonpayment", Reference: "TICK-9"}}.patch("tenant")
	if err != nil {
		t.Fatal(err)
	}
	react, err := Change{Before: TenantDetail{State: "suspended"}, After: TenantDetail{State: "active", ReasonCode: "payment_received"}}.patch("tenant")
	if err != nil {
		t.Fatal(err)
	}
	activate, err := Change{Before: TenantDetail{State: "provisioning"}, After: TenantDetail{State: "active"}}.patch("tenant")
	if err != nil {
		t.Fatal(err)
	}
	create, err := Change{After: TenantDetail{State: "provisioning", DisplayName: "Acme"}}.patch("tenant")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, action string
		detail       []byte
		want         TenantEntry
	}{
		{"suspend", "state_change", suspend, TenantEntry{BeforeState: "active", AfterState: "suspended", ReasonCode: "nonpayment", Reference: "TICK-9"}},
		{"reactivate", "state_change", react, TenantEntry{BeforeState: "suspended", AfterState: "active", ReasonCode: "payment_received"}},
		{"onboarding activation", "state_change", activate, TenantEntry{BeforeState: "provisioning", AfterState: "active"}},
		{"create", "create", create, TenantEntry{AfterState: "provisioning"}},
		{"no detail", "update", nil, TenantEntry{}},
		{"not json", "state_change", []byte("nope"), TenantEntry{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := TenantEntry{Action: Action(c.action)}
			got.applyDetail(c.detail)
			c.want.Action = Action(c.action)
			if got != c.want {
				t.Errorf("view = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestTenantDetailJSONCarriesReasonAndReference(t *testing.T) {
	b, err := json.Marshal(TenantDetail{State: "suspended", ReasonCode: "security", Reference: "INC-1/a"})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"state":"suspended","reason_code":"security","reference":"INC-1/a"}` {
		t.Errorf("json = %s", b)
	}
}

package subjects

import (
	"slices"
	"testing"
)

func TestAll(t *testing.T) {
	t.Parallel()
	got := All()
	if !slices.IsSorted(got) {
		t.Errorf("All() = %v, not sorted", got)
	}
	if len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("All() = %v, has a duplicate", got)
	}
	for _, s := range got {
		if s == "" || !s.Valid() {
			t.Errorf("registered subject type %q is not Valid", s)
		}
	}
	got[0] = "mutated"
	if All()[0] == "mutated" {
		t.Error("All() returns the registry itself")
	}
	if !slices.Contains(got, TenantSetting) || TenantSetting != "tenant_setting" {
		t.Errorf("All() = %v, want tenant_setting registered (TICK-854)", got)
	}
	if !slices.Contains(got, Comment) || Comment != "comment" || !slices.Contains(got, RecordLink) || RecordLink != "record_link" {
		t.Errorf("All() = %v, want comment and record_link registered (TICK-902)", got)
	}
	for _, s := range []Type{"external_customer", "external_user", "external_invitation"} {
		if !s.Valid() {
			t.Errorf("%q is not registered (TICK-1534, ADR-017-E2 E2-2)", s)
		}
	}
	if !Type("external_connection").Valid() {
		t.Error("external_connection is not registered (TICK-1639, ADR-017-E2 E2-2)")
	}
	for _, s := range []Type{"entity_actions", "action_run"} {
		if !s.Valid() {
			t.Errorf("%q is not registered (TICK-1644, ADR-019-A3, ADR-019 D12)", s)
		}
	}
	if !Type("workflow_run").Valid() {
		t.Error("workflow_run is not registered (TICK-1958, ADR-024 D11)")
	}
	for _, s := range []Type{"tenant_ai_settings", "ai_model_config", "agent_version"} {
		if !s.Valid() {
			t.Errorf("%q is not registered (TICK-1348, ADR-012 D7, D10)", s)
		}
	}
	if !Type("app_installation").Valid() {
		t.Error("app_installation is not registered (TICK-1684, ADR-025 D15)")
	}
	for _, s := range []Type{"tenant_secret", "tenant_adapter"} {
		if !s.Valid() {
			t.Errorf("%q is not registered (TICK-1664, ADR-023 D8)", s)
		}
	}
	for _, s := range []Type{"", "Record", "record ", "tenant", "tenant_settings", "comments", "link", "record_links"} {
		if s.Valid() {
			t.Errorf("%q is Valid", s)
		}
	}
}

func TestPlatform(t *testing.T) {
	t.Parallel()
	got := Platform()
	want := []PlatformType{"embedding_client_registry", "tenant"}
	if !slices.Equal(got, want) {
		t.Errorf("Platform() = %v, want %v (ADR-004-A3 A3-4)", got, want)
	}
	got[0] = "mutated"
	if Platform()[0] == "mutated" {
		t.Error("Platform() returns the registry itself")
	}
	for _, s := range []PlatformType{"", "record", "tenants", "embedding_client", "Tenant"} {
		if s.Valid() {
			t.Errorf("%q is a Valid platform subject type", s)
		}
	}
}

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
	for _, s := range []Type{"", "Record", "record ", "tenant", "tenant_settings", "comments", "link", "record_links"} {
		if s.Valid() {
			t.Errorf("%q is Valid", s)
		}
	}
}

package platform

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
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

// The state before is derived, not stored (applyDetail), so it is right only
// for the changes ADR-016 D3 and ADR-018 D1 allow. This reads the legal pairs
// from the migration that defines tenants_state_transition last and fails if
// the set gains, loses or changes one: the derivation must then be revisited.
func TestBeforeStateCoversEveryLegalTransition(t *testing.T) {
	files, err := filepath.Glob("../../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v (%d files)", err, len(files))
	}
	sort.Strings(files)
	var body string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); strings.Contains(s, "FUNCTION tenants_state_transition()") {
			body = s // the last definition wins
		}
	}
	if body == "" {
		t.Fatal("no migration defines tenants_state_transition")
	}
	fn := body[strings.Index(body, "FUNCTION tenants_state_transition()"):]
	fn = fn[:strings.Index(fn, "RAISE EXCEPTION")]
	pairs := regexp.MustCompile(`OLD\.state = '(\w+)' AND NEW\.state = '(\w+)'`).FindAllStringSubmatch(fn, -1)
	got := map[string]bool{}
	for _, p := range pairs {
		got[p[1]+">"+p[2]] = true
	}
	want := map[string]bool{"provisioning>active": true, "active>suspended": true, "suspended>active": true, "provisioning>abandoned": true}
	if !maps.Equal(got, want) {
		t.Fatalf("the legal changes are %v, want %v: update applyDetail's derivation and this test together", got, want)
	}

	// Every legal pair, as the writers record it: an operator's change, a
	// cancel included (ADR-018 D8), carries a reason; the onboarding
	// activation does not.
	for pair := range got {
		from, to, _ := strings.Cut(pair, ">")
		after := TenantDetail{State: to}
		if pair != "provisioning>active" {
			after.ReasonCode = "other"
		}
		patch, err := Change{Before: TenantDetail{State: from}, After: after}.patch("tenant")
		if err != nil {
			t.Fatal(err)
		}
		e := TenantEntry{Action: ActionStateChange}
		e.applyDetail(patch)
		if e.BeforeState != from || e.AfterState != to {
			t.Errorf("%s: view says %s > %s", pair, e.BeforeState, e.AfterState)
		}
	}
}

// Only the three members of the view are read from a patch, and only when they
// are set; any other path or operation is left out, whatever it holds.
func TestViewTenantEntryIgnoresOtherPaths(t *testing.T) {
	e := TenantEntry{Action: ActionStateChange}
	e.applyDetail([]byte(`[{"op":"remove","path":"/reference"},{"op":"replace","path":"/access_two_person","value":"x"},{"op":"replace","path":"/state","value":"suspended"}]`))
	if want := (TenantEntry{Action: ActionStateChange, BeforeState: "active", AfterState: "suspended"}); e != want {
		t.Errorf("got %+v, want %+v", e, want)
	}
}

// A limit outside the page bounds is refused before the database is asked.
func TestListTenantEntriesLimit(t *testing.T) {
	for _, limit := range []int{-1, 0, MaxTenantEntriesPage + 1} {
		if _, _, err := ListTenantEntries(t.Context(), nil, uuid.New(), limit, nil); err == nil {
			t.Errorf("limit %d is accepted", limit)
		}
	}
}

// ADR-018: a tenant is abandoned from provisioning only.
func TestViewTenantEntryAbandoned(t *testing.T) {
	e := TenantEntry{Action: ActionStateChange}
	e.applyDetail([]byte(`[{"op":"replace","path":"/state","value":"abandoned"}]`))
	if e.BeforeState != "provisioning" || e.AfterState != "abandoned" {
		t.Errorf("got %q -> %q", e.BeforeState, e.AfterState)
	}
}

// A pointer to a detail is recorded as its value; a nil one is refused, not
// recorded as an empty state.
func TestTenantDetailPointers(t *testing.T) {
	want, err := Change{Before: TenantDetail{State: "active"}, After: TenantDetail{State: "suspended"}}.patch("tenant")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Change{Before: &TenantDetail{State: "active"}, After: &TenantDetail{State: "suspended"}}.patch("tenant")
	if err != nil || string(got) != string(want) {
		t.Errorf("pointers: %s, %v; want %s", got, err, want)
	}
	var none *TenantDetail
	if _, err := (Change{Before: TenantDetail{State: "active"}, After: none}).patch("tenant"); err == nil {
		t.Error("a nil detail pointer is accepted")
	}
}

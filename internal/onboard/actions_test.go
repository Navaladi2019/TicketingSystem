package onboard

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// fakeActions answers for each "tenant/type", ActionsUnchanged by default.
type fakeActions struct {
	calls   []string
	results map[string]ActionsResult
	errs    map[string]error
	unknown map[uuid.UUID]bool
	readErr map[uuid.UUID]error
	hook    func(tenant uuid.UUID)
}

func (f *fakeActions) PublishDefaultActions(_ context.Context, tenant uuid.UUID, key string) (ActionsResult, error) {
	at := tenant.String() + "/" + key
	f.calls = append(f.calls, at)
	if f.hook != nil {
		f.hook(tenant)
	}
	if err := f.errs[at]; err != nil {
		return ActionsFailed, err
	}
	if r, ok := f.results[at]; ok {
		return r, nil
	}
	return ActionsUnchanged, nil
}

func (f *fakeActions) TenantExists(_ context.Context, tenant uuid.UUID) (bool, error) {
	return !f.unknown[tenant], f.readErr[tenant]
}

func threeTypes(tenant uuid.UUID) []string {
	return []string{tenant.String() + "/change", tenant.String() + "/incident", tenant.String() + "/request"}
}

// The counts are of types. A failure is logged with its tenant and type, and
// neither it nor an unknown tenant stops the rest.
func TestReconcileDefaultActionsGoesOnAfterAFailure(t *testing.T) {
	t.Parallel()
	first, unknown, unreadable, last := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pub := &fakeActions{
		results: map[string]ActionsResult{first.String() + "/incident": ActionsPublished, last.String() + "/request": ActionsSkipped},
		errs:    map[string]error{first.String() + "/change": errors.New("refused")},
		unknown: map[uuid.UUID]bool{unknown: true},
		readErr: map[uuid.UUID]error{unreadable: errors.New("no connection")},
	}
	var logs bytes.Buffer
	sum, err := ReconcileDefaultActions(t.Context(), pub, slog.New(slog.NewJSONHandler(&logs, nil)), []uuid.UUID{first, unknown, unreadable, last})
	if err == nil || !strings.Contains(err.Error(), "7 of 12 types") {
		t.Errorf("error = %v, want one that counts 7 of 12 types", err)
	}
	if want := (ActionsReconcileSummary{Published: 1, Unchanged: 3, Skipped: 1, Failed: 7}); sum != want {
		t.Errorf("summary = %+v, want %+v", sum, want)
	}
	if want := append(threeTypes(first), threeTypes(last)...); !slices.Equal(pub.calls, want) {
		t.Errorf("calls = %v, want %v", pub.calls, want)
	}
	for _, line := range []string{
		`"tenant_id":"` + first.String() + `","entity_type":"change","error":"refused"`,
		`"tenant_id":"` + unknown.String() + `","error":"onboard: unknown tenant"`,
		`"tenant_id":"` + unreadable.String() + `","error":"no connection"`,
	} {
		if !strings.Contains(logs.String(), line) {
			t.Errorf("the log lacks %s:\n%s", line, logs.String())
		}
	}
}

func TestReconcileDefaultActionsWithoutAFailure(t *testing.T) {
	t.Parallel()
	sum, err := ReconcileDefaultActions(t.Context(), &fakeActions{}, slog.New(slog.DiscardHandler), []uuid.UUID{uuid.New()})
	if want := (ActionsReconcileSummary{Unchanged: 3}); err != nil || sum != want {
		t.Fatalf("summary = %+v, %v, want %+v", sum, err, want)
	}
}

func newSvcWithActions(t *testing.T, acl ACLPublisher, actions ActionsPublisher) (*Service, *fakeStore) {
	t.Helper()
	st := newStore()
	specs := NewSpecs()
	dir := &fakeDir{orgs: map[uuid.UUID]string{}, specs: specs}
	svc, err := New(Options{Store: st, Directory: dir, Finder: dir, Domains: st, ACL: acl, Actions: actions, Index: noIndex{}, Specs: specs, Resolver: okResolver,
		Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return svc, st
}

// After the access rules, before the tenant is active.
func TestOnboardPublishesTheDefaultActionsBeforeActivation(t *testing.T) {
	acl := &fakeACL{}
	var st *fakeStore
	var early, active bool
	actions := &fakeActions{hook: func(tenant uuid.UUID) {
		early = early || len(acl.calls) == 0
		active = active || st.active[tenant]
	}}
	svc, st2 := newSvcWithActions(t, acl, actions)
	st = st2
	res, err := svc.Onboard(t.Context(), op1, "key-actions", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	if want := threeTypes(res.TenantID); !slices.Equal(actions.calls, want) {
		t.Fatalf("calls = %v, want %v", actions.calls, want)
	}
	if early || active {
		t.Errorf("called before the access rules: %v; with the tenant active: %v", early, active)
	}
}

// One type's failure fails the step after the others were tried, and the
// setup can be repeated.
func TestOnboardStopsBeforeActivationWhenTheDefaultActionsFail(t *testing.T) {
	tenant := TenantID("op-1", "key-actions-fail")
	refused := errors.New("refused")
	actions := &fakeActions{errs: map[string]error{tenant.String() + "/change": refused}}
	svc, st := newSvcWithActions(t, &fakeACL{}, actions)
	if _, err := svc.Onboard(t.Context(), op1, "key-actions-fail", []byte("h"), validReq()); !errors.Is(err, refused) {
		t.Fatalf("onboard = %v, want the refusal", err)
	}
	if st.active[tenant] || !slices.Equal(actions.calls, threeTypes(tenant)) {
		t.Fatalf("active = %v, calls = %v, want inactive and every type tried", st.active[tenant], actions.calls)
	}
	delete(actions.errs, tenant.String()+"/change")
	if _, err := svc.Onboard(t.Context(), op1, "key-actions-fail", []byte("h"), validReq()); err != nil || !st.active[tenant] {
		t.Fatalf("the repeated setup = %v, active = %v", err, st.active[tenant])
	}
}

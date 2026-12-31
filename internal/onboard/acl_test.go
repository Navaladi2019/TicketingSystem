package onboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// fakeACL records the tenants it was asked to publish for, and to upgrade.
type fakeACL struct {
	limited   []uuid.UUID
	upgraded  map[uuid.UUID]bool
	limitErr  map[uuid.UUID]error
	mu        sync.Mutex
	calls     []uuid.UUID
	err       map[uuid.UUID]error
	published map[uuid.UUID]bool
	hook      func(uuid.UUID)
}

func (f *fakeACL) PublishDefaultIncident(_ context.Context, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if f.hook != nil {
		f.hook(id)
	}
	if err := f.err[id]; err != nil {
		return false, err
	}
	return f.published[id], nil
}

func (f *fakeACL) LimitRequesterFields(_ context.Context, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limited = append(f.limited, id)
	return f.upgraded[id], f.limitErr[id]
}

func TestDefaultIncidentRulesAreTheContractsDefault(t *testing.T) {
	t.Parallel()
	admins, desk := uuid.New(), uuid.New()
	rules := DefaultIncidentRules(admins, []uuid.UUID{desk})
	want := []authz.Rule{
		{ID: "default-admins", Ops: []string{"read", "write", "internal"}, Who: authz.Subject{Groups: []uuid.UUID{admins}}},
		{ID: "default-service-desk", Ops: []string{"read", "write", "internal"}, Who: authz.Subject{Groups: []uuid.UUID{desk}},
			Where: []authz.Cond{{Column: "assignment_group_id", Op: "in", Caller: "my_groups"}}},
		{ID: "default-requester", Ops: []string{"read"}, Who: authz.Subject{Requester: true}},
		{ID: "default-requester-new", Ops: []string{"read", "write"}, Fields: []string{"short_description", "description"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: "state", Op: "eq", Values: []string{"new"}}}},
		{ID: "default-requester-reopen", Ops: []string{"transition"}, To: []string{"in_progress"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: "state", Op: "in", Values: []string{"resolved"}}}},
		{ID: "default-requester-cancel", Ops: []string{"transition"}, To: []string{"cancelled"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: "state", Op: "in", Values: []string{"new", "in_progress"}}}},
	}
	got, _ := json.Marshal(rules)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Fatalf("rules = %s\nwant    %s", got, exp)
	}
}

func TestDefaultIncidentRulesWithoutAServiceDeskGroupHaveNoDeadRule(t *testing.T) {
	t.Parallel()
	rules := DefaultIncidentRules(uuid.New(), nil)
	ids := make([]string, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	if want := []string{"default-admins", "default-requester", "default-requester-new", "default-requester-reopen", "default-requester-cancel"}; !slices.Equal(ids, want) {
		t.Fatalf("rule ids = %v, want %v", ids, want)
	}
}

// The default is a policy the publish validation accepts, so an admin can
// download it with GET, edit it and PUT it back.
func TestDefaultIncidentRulesPassPublishValidation(t *testing.T) {
	t.Parallel()
	body, err := json.Marshal(map[string]any{"rules": DefaultIncidentRules(uuid.New(), []uuid.UUID{uuid.New()}), "masks": []authz.Mask{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, ps := authz.ParsePolicy(body); len(ps) > 0 {
		t.Fatalf("the default ACL is refused by the publish validation: %v", ps)
	}
}

// The default goes through the route's own check (authz.Prepare, the one check
// function PublishIfNone runs) and is far under the lowest allowed byte limit,
// so it passes at every setting of NAVA_ACL_MAX_DOCUMENT_BYTES (A1-2c).
func TestDefaultIncidentRulesAreUnderTheLowestByteLimit(t *testing.T) {
	t.Parallel()
	for name, desk := range map[string][]uuid.UUID{"with a service desk": {uuid.New()}, "without": nil} {
		body, err := json.Marshal(map[string]any{"rules": DefaultIncidentRules(uuid.New(), desk), "masks": []authz.Mask{}})
		if err != nil {
			t.Fatal(err)
		}
		p, ps := authz.Prepare(body, authz.DefaultMaxDocumentBytes)
		if len(ps) > 0 {
			t.Fatalf("%s: Prepare refuses the default: %v", name, ps)
		}
		if len(p.Rules) >= 16384 || len(p.Masks) >= 16384 {
			t.Errorf("%s: the default is %d bytes of rules, want under 16,384", name, len(p.Rules))
		}
		if p.Format != 1 || len(p.Document.Policies) == 0 {
			t.Errorf("%s: format %d, %d policies", name, p.Format, len(p.Document.Policies))
		}
	}
}

// The default decides as the contract says: admins everything, the service
// desk the incidents of its own groups, a requester its own (read always,
// write while new),
// everyone else nothing.
func TestDefaultIncidentRulesDecide(t *testing.T) {
	t.Parallel()
	adminsG, deskG, otherG := uuid.New(), uuid.New(), uuid.New()
	pol := &authz.Policy{Version: 1, Document: authz.ConvertFormat1(DefaultIncidentRules(adminsG, []uuid.UUID{deskG}))}
	admin := identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{adminsG}}
	agent := identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{deskG}}
	user := identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	rowOf := func(requester *uuid.UUID, group *uuid.UUID) authz.Row {
		return authz.Row{ID: uuid.New(), State: "new", RequesterID: requester, AssignmentGroupID: group}
	}
	mine, theirs := rowOf(&user.PrincipalID, &deskG), rowOf(nil, &otherG)
	raised := rowOf(&user.PrincipalID, nil) // the requester's own, not assigned yet
	closed := raised
	closed.State = "closed"
	for _, tc := range []struct {
		name  string
		p     identity.Principal
		op    string
		row   authz.Row
		allow bool
	}{
		{"admin reads", admin, authz.OpRead, theirs, true},
		{"admin writes", admin, authz.OpWrite, theirs, true},
		{"agent reads its group's", agent, authz.OpRead, mine, true},
		{"agent writes its group's", agent, authz.OpWrite, mine, true},
		{"agent reads another group's", agent, authz.OpRead, theirs, false},
		{"agent reads an unassigned one", agent, authz.OpRead, rowOf(nil, nil), false},
		{"requester reads its own", user, authz.OpRead, mine, true},
		{"requester writes its own while new", user, authz.OpWrite, mine, true},
		{"requester raises an unassigned incident", user, authz.OpWrite, raised, true},
		{"requester reads its own once closed", user, authz.OpRead, closed, true},
		{"requester does not write its own once closed", user, authz.OpWrite, closed, false},
		{"requester does not write another's", user, authz.OpWrite, theirs, false},
		{"agent does not write an unassigned one", agent, authz.OpWrite, raised, false},
		{"admin triages an unassigned one", admin, authz.OpWrite, raised, true},
		{"stranger reads nothing", user, authz.OpRead, theirs, false},
		// S12 D-3-22: work notes for the admins and the service desk only.
		{"admin sees work notes", admin, authz.OpInternal, theirs, true},
		{"admin sees an unassigned one's work notes", admin, authz.OpInternal, raised, true},
		{"agent sees its group's work notes", agent, authz.OpInternal, mine, true},
		{"agent does not see another group's work notes", agent, authz.OpInternal, theirs, false},
		{"requester does not see its own work notes", user, authz.OpInternal, mine, false},
		{"requester does not see work notes while new", user, authz.OpInternal, raised, false},
	} {
		if _, _, ok := authz.Allows(pol, tc.p, tc.op, tc.row); ok != tc.allow {
			t.Errorf("%s: allowed = %v, want %v", tc.name, ok, tc.allow)
		}
	}
}

// ADR-010-A6 A6-3, test 11: every target of the default rules is a state of
// the published incident state model, and each edge the rules grant is on it.
// A to naming a missing state would void the rule and, with it, the tenant's
// whole incident ACL (fail closed).
func TestDefaultIncidentRulesPassPolicycheckAgainstTheIncidentTemplate(t *testing.T) {
	t.Parallel()
	d, err := metadata.Template("incident")
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"rules": DefaultIncidentRules(uuid.New(), []uuid.UUID{uuid.New()}), "masks": []authz.Mask{}})
	if err != nil {
		t.Fatal(err)
	}
	p, ps := authz.Prepare(body, authz.DefaultMaxDocumentBytes)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if ps := p.CheckTargets(d.States.States); len(ps) > 0 {
		t.Fatalf("the default rules name a state the incident model lacks: %v", ps)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(d.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	if ps := p.CheckFields(slices.Collect(maps.Keys(schema.Properties))); len(ps) > 0 {
		t.Fatalf("the default rules name a field the incident schema lacks: %v", ps)
	}
	c, err := metadata.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string][]string{"resolved": {"in_progress"}, "new": {"cancelled"}, "in_progress": {"cancelled"}} {
		for _, st := range to {
			if !c.AllowsTransition(from, st) {
				t.Errorf("the model has no edge %s -> %s", from, st)
			}
		}
	}
}

// The default's requester can reopen their resolved incident and cancel one
// that is new or in progress, and take no other edge (ADR-007-A2 test 2).
func TestDefaultIncidentRulesLetARequesterReopenAndCancelOnly(t *testing.T) {
	t.Parallel()
	pol := &authz.Policy{Version: 1, Document: authz.ConvertFormat1(DefaultIncidentRules(uuid.New(), nil))}
	me, other := uuid.New(), uuid.New()
	user := identity.Principal{PrincipalID: me, Kind: identity.PrincipalKindUser}
	at := func(state string, requester uuid.UUID) authz.Row {
		return authz.Row{ID: uuid.New(), State: state, RequesterID: &requester}
	}
	for _, tc := range []struct {
		name  string
		row   authz.Row
		to    string
		allow bool
	}{
		{"reopen own resolved", at("resolved", me), "in_progress", true},
		{"reopen own closed", at("closed", me), "in_progress", false},
		{"reopen another's resolved", at("resolved", other), "in_progress", false},
		{"cancel own new", at("new", me), "cancelled", true},
		{"cancel own in progress", at("in_progress", me), "cancelled", true},
		{"cancel own resolved", at("resolved", me), "cancelled", false},
		{"cancel another's", at("new", other), "cancelled", false},
		{"resolve own in progress", at("in_progress", me), "resolved", false},
		{"close own resolved", at("resolved", me), "closed", false},
	} {
		if _, _, ok := authz.AllowsTo(pol, user, tc.row, tc.to); ok != tc.allow {
			t.Errorf("%s: AllowsTo = %v, want %v", tc.name, ok, tc.allow)
		}
	}
	// A transition grant is not a write grant.
	if _, _, ok := authz.Allows(pol, user, authz.OpWrite, at("resolved", me)); ok {
		t.Error("the requester may write their own resolved incident")
	}
}

func TestReconcileDefaultACLsCountsEachOutcomeAndKeepsGoing(t *testing.T) {
	t.Parallel()
	pub, same, bad, after := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f := &fakeACL{
		published: map[uuid.UUID]bool{pub: true, after: true},
		err:       map[uuid.UUID]error{bad: errors.New("boom")},
	}
	sum, err := ReconcileDefaultACLs(t.Context(), f, slog.New(slog.DiscardHandler), []uuid.UUID{pub, same, bad, after})
	if err == nil {
		t.Fatal("a failed tenant must make the job fail")
	}
	if want := (ACLReconcileSummary{Published: 2, Unchanged: 1, Failed: 1}); sum != want {
		t.Fatalf("summary = %+v, want %+v", sum, want)
	}
	if want := []uuid.UUID{pub, same, bad, after}; !slices.Equal(f.calls, want) {
		t.Fatalf("calls = %v, want every tenant in order, a failure not stopping the rest", f.calls)
	}
	if want := []uuid.UUID{same}; !slices.Equal(f.limited, want) {
		t.Fatalf("upgrade calls = %v, want only the tenant that already had a version", f.limited)
	}
}

// ADR-010-A7 A7-8: an upgrade is counted; another publish that came first and a
// schema with none of the fields leave the tenant unchanged and the job green;
// any other failure is counted and does not stop the rest.
func TestReconcileDefaultACLsCountsTheUpgrade(t *testing.T) {
	t.Parallel()
	up, raced, noField, last := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f := &fakeACL{
		upgraded: map[uuid.UUID]bool{up: true, last: true},
		limitErr: map[uuid.UUID]error{
			raced:   fmt.Errorf("onboard: %w", &authz.ConflictError{Current: 2}),
			noField: fmt.Errorf("onboard: %w", authz.ErrNoListedField),
		},
	}
	sum, err := ReconcileDefaultACLs(t.Context(), f, slog.New(slog.DiscardHandler), []uuid.UUID{up, raced, noField, last})
	if want := (ACLReconcileSummary{Upgraded: 2, Unchanged: 2}); err != nil || sum != want {
		t.Fatalf("summary = %+v, %v, want %+v and no error", sum, err, want)
	}
	f.limitErr[raced] = errors.New("boom")
	sum, err = ReconcileDefaultACLs(t.Context(), f, slog.New(slog.DiscardHandler), []uuid.UUID{up, raced, noField, last})
	if want := (ACLReconcileSummary{Upgraded: 2, Unchanged: 1, Failed: 1}); err == nil || sum != want {
		t.Fatalf("summary = %+v, %v, want %+v and an error", sum, err, want)
	}
}

// A field the tenant's schema lacks is left out of the list; a rule left with
// none is dropped, never kept without its list.
func TestWithoutUnknownFields(t *testing.T) {
	t.Parallel()
	rules := DefaultIncidentRules(uuid.New(), nil)
	find := func(rs []authz.Rule) *authz.Rule {
		if i := slices.IndexFunc(rs, func(r authz.Rule) bool { return r.ID == RuleRequesterNew }); i >= 0 {
			return &rs[i]
		}
		return nil
	}
	if got := WithoutUnknownFields(rules, []string{"description", "short_description", "priority"}); len(got) != len(rules) || !slices.Equal(find(got).Fields, RequesterFields()) {
		t.Errorf("the full schema: %+v", got)
	}
	if got := WithoutUnknownFields(rules, []string{"short_description"}); len(got) != len(rules) || !slices.Equal(find(got).Fields, []string{"short_description"}) {
		t.Errorf("a schema with one of them: %+v", got)
	}
	if got := WithoutUnknownFields(rules, []string{"title"}); len(got) != len(rules)-1 || find(got) != nil {
		t.Errorf("a schema with none of them: %+v, want the rule dropped", got)
	}
	// The input is not changed.
	if !slices.Equal(find(rules).Fields, RequesterFields()) {
		t.Errorf("rules changed: %+v", rules)
	}
}

func TestReconcileDefaultACLsSucceedsWhenNothingFails(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	sum, err := ReconcileDefaultACLs(t.Context(), &fakeACL{}, slog.New(slog.DiscardHandler), []uuid.UUID{id})
	if err != nil || sum.Unchanged != 1 {
		t.Fatalf("summary %+v, error %v, want one unchanged and no error", sum, err)
	}
}

func newSvcWithACL(t *testing.T, acl ACLPublisher) (*Service, *fakeStore) {
	t.Helper()
	st := newStore()
	specs := NewSpecs()
	dir := &fakeDir{orgs: map[uuid.UUID]string{}, specs: specs}
	svc, err := New(Options{Store: st, Directory: dir, Finder: dir, Domains: st, ACL: acl, Actions: &fakeActions{}, Index: noIndex{}, Specs: specs, Resolver: okResolver,
		Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return svc, st
}

// Onboarding publishes the default ACL once, for the new tenant, after the
// admins group is recorded (the default names it) and before the tenant is
// active (a tenant never serves a request with no ACL).
func TestOnboardPublishesTheDefaultACLBeforeActivation(t *testing.T) {
	var st *fakeStore
	var activeAtCall, adminAtCall = true, false
	acl := &fakeACL{hook: func(id uuid.UUID) {
		activeAtCall = st.active[id]
		_, adminAtCall = st.adminGroups[id]
	}}
	var svc *Service
	svc, st = newSvcWithACL(t, acl)
	res, err := svc.Onboard(t.Context(), op1, "key-acl", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	if want := []uuid.UUID{res.TenantID}; !slices.Equal(acl.calls, want) {
		t.Fatalf("publish calls = %v, want one for %v", acl.calls, res.TenantID)
	}
	if activeAtCall || !adminAtCall {
		t.Errorf("at the call: active = %v, admin group recorded = %v, want inactive and recorded", activeAtCall, adminAtCall)
	}
}

// A failed publish stops onboarding before the tenant is activated, and a
// retry publishes again (the publish itself is idempotent).
func TestOnboardStopsBeforeActivationWhenTheDefaultACLFails(t *testing.T) {
	tenant := TenantID("op-1", "key-acl-fail")
	acl := &fakeACL{err: map[uuid.UUID]error{tenant: errors.New("boom")}}
	svc, st := newSvcWithACL(t, acl)
	if _, err := svc.Onboard(t.Context(), op1, "key-acl-fail", []byte("h"), validReq()); err == nil {
		t.Fatal("onboarding succeeded though the default ACL failed")
	}
	if st.active[tenant] {
		t.Fatal("the tenant was activated with no ACL")
	}
	delete(acl.err, tenant)
	if _, err := svc.Onboard(t.Context(), op1, "key-acl-fail", []byte("h"), validReq()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if !st.active[tenant] || len(acl.calls) != 2 {
		t.Fatalf("after the retry: active = %v, publish calls = %d, want active and 2", st.active[tenant], len(acl.calls))
	}
}

// A tenant on the four-state incident model gets the default without the
// Cancel rule, whose target "cancelled" the model lacks (scenario 12b); a
// tenant on the current model gets every rule.
func TestWithoutUnreachableTransitions(t *testing.T) {
	t.Parallel()
	rules := DefaultIncidentRules(uuid.New(), nil)
	ids := func(rs []authz.Rule) []string {
		out := make([]string, len(rs))
		for i, r := range rs {
			out[i] = r.ID
		}
		return out
	}
	old := WithoutUnreachableTransitions(rules, []string{"new", "in_progress", "resolved", "closed"})
	if want := []string{"default-admins", "default-requester", "default-requester-new", "default-requester-reopen"}; !slices.Equal(ids(old), want) {
		t.Errorf("old model: %v, want %v", ids(old), want)
	}
	if got := WithoutUnreachableTransitions(rules, []string{"new", "in_progress", "resolved", "closed", "cancelled"}); !slices.Equal(ids(got), ids(rules)) {
		t.Errorf("current model: %v", ids(got))
	}
	if got := WithoutUnreachableTransitions(rules, nil); slices.Contains(ids(got), "default-requester-reopen") || !slices.Contains(ids(got), "default-requester") {
		t.Errorf("no model: %v", ids(got))
	}
	// The input is not changed.
	if len(rules) != 5 {
		t.Errorf("rules changed: %d", len(rules))
	}
}

//go:build integration

// TICK-1420 (ADR-012-A1 A1-7, A1-8, A1-12): the two-person gate in
// authz.publishRaw and the change requests that pass it, as nava_app against
// real PostgreSQL with the database guard of Part 1 in place. The routes over
// these functions are TICK-1422's.

package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// tpEnv is newPatchEnv with the two-person setting on for both tenants and a
// second admin in each, bob, who became one a day ago. The type `job` has
// version 1 of access: every seeded principal reads and writes.
type tpEnv struct {
	*etEnv
	bob, bobB uuid.UUID
}

func newTPEnv(t *testing.T) *tpEnv {
	t.Helper()
	e := &tpEnv{etEnv: newPatchEnv(t)}
	e.setTwoPerson(t, e.a.id, true)
	e.setTwoPerson(t, e.b.id, true)
	e.bob, e.bobB = e.addAdmin(t, e.a, "bob"), e.addAdmin(t, e.b, "bob")
	return e
}

func (e *tpEnv) sql(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *tpEnv) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// setTwoPerson sets the setting as the superuser, whom the guard does not
// check.
func (e *tpEnv) setTwoPerson(t *testing.T, tenant uuid.UUID, on bool) {
	t.Helper()
	e.sql(t, "UPDATE tenants SET access_two_person = $2 WHERE id = $1", tenant, on)
}

func (e *tpEnv) addAdmin(t *testing.T, tn etTenant, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	e.sql(t, "INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at) VALUES ($1, $2, $3, $4, true, '[]', now())",
		tn.id, id, "kc-"+id.String(), name+"@second.test")
	e.sql(t, "INSERT INTO group_members (tenant_id, group_id, principal_id, added_at) VALUES ($1, $2, $3, now() - interval '1 day')", tn.id, tn.adminGroup, id)
	return id
}

func as(id uuid.UUID) authz.Publisher {
	return authz.Publisher{Principal: &id, Source: audit.SourceUser}
}

func (e *tpEnv) inTx(t *testing.T, tenant uuid.UUID, fn func(context.Context, pgx.Tx) error) error {
	t.Helper()
	return tenancy.InTenantTx(t.Context(), e.pool, tenant, func(tx pgx.Tx) error { return fn(t.Context(), tx) })
}

// policy is a checked format-2 policy that lets the users read, and write when
// write is set.
func policy(t *testing.T, write bool, who string) *authz.Prepared {
	t.Helper()
	ops := `"read"`
	if write {
		ops += `, "write"`
	}
	p, problems := authz.Prepare(fmt.Appendf(nil, `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "test_allow_users", "ops": [%s], "when": %s}]}, "masks": []}`, ops, who), authz.DefaultMaxDocumentBytes)
	if len(problems) > 0 {
		t.Fatalf("policy: %v", problems)
	}
	return p
}

func users(ids ...uuid.UUID) string { return `{"member_of": {"users": [` + uuidList(ids...) + `]}}` }
func group(id uuid.UUID) string     { return `{"member_of": {"groups": [` + uuidList(id) + `]}}` }

// wider adds bob to the readers of version 1.
func (e *tpEnv) wider(t *testing.T) *authz.Prepared {
	t.Helper()
	return policy(t, true, users(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob))
}

// narrower takes the write op and two of the three users away.
func (e *tpEnv) narrower(t *testing.T) *authz.Prepared {
	t.Helper()
	return policy(t, false, users(e.a.admin.PrincipalID))
}

func (e *tpEnv) publish(t *testing.T, expected int, by authz.Publisher, p *authz.Prepared) (*authz.Published, error) {
	t.Helper()
	var pub *authz.Published
	err := e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) (err error) {
		pub, err = authz.PublishPrepared(ctx, tx, "job", expected, by, p)
		return err
	})
	return pub, err
}

func (e *tpEnv) file(t *testing.T, in authz.ChangeRequestInput) (*authz.ChangeRequest, error) {
	t.Helper()
	var r *authz.ChangeRequest
	err := e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) (err error) {
		r, err = authz.CreateChangeRequest(ctx, tx, in)
		return err
	})
	return r, err
}

func (e *tpEnv) aclInput(p *authz.Prepared, base int) authz.ChangeRequestInput {
	return authz.ChangeRequestInput{Kind: authz.ChangeRequestACL, EntityKey: "job", BaseVersion: base, Policy: p, By: as(e.a.admin.PrincipalID)}
}

func (e *tpEnv) mustFile(t *testing.T, in authz.ChangeRequestInput) *authz.ChangeRequest {
	t.Helper()
	r, err := e.file(t, in)
	if err != nil {
		t.Fatalf("file a request: %v", err)
	}
	return r
}

func (e *tpEnv) approve(t *testing.T, tenant, id uuid.UUID, by authz.Publisher) (*authz.Published, error) {
	t.Helper()
	var pub *authz.Published
	err := e.inTx(t, tenant, func(ctx context.Context, tx pgx.Tx) (err error) {
		pub, err = authz.ApproveChangeRequest(ctx, tx, id, by)
		return err
	})
	return pub, err
}

func (e *tpEnv) state(t *testing.T, id uuid.UUID) (s string) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), "SELECT state FROM access_change_request WHERE id = $1", id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// entry is one audit entry of tenant A, as "subject_type action actor".
type entry struct {
	id, subject uuid.UUID
	cause       *uuid.UUID
	what        string
}

// entries are tenant A's entries about the subjects, oldest first.
func (e *tpEnv) entries(t *testing.T, subjects ...uuid.UUID) []entry {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT id, subject_id, causation_id, subject_type || ' ' || action || ' ' || coalesce(actor_principal_id::text, actor_system)
		FROM audit_log WHERE tenant_id = $1 AND subject_id = ANY($2::uuid[]) ORDER BY occurred_at, id`, e.a.id, authz.UUIDTexts(subjects))
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x entry, err error) {
		return x, r.Scan(&x.id, &x.subject, &x.cause, &x.what)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func whats(es []entry) []string {
	out := make([]string, len(es))
	for i, x := range es {
		out[i] = x.what
	}
	return out
}

// Acceptance 1: with the setting on, a widening version above 1 is refused
// with its reasons and writes nothing, on every publish path; narrowing and
// version 1 publish; with the setting off, widening publishes.
func TestTwoPersonGate(t *testing.T) {
	e := newTPEnv(t)
	versions, entries := e.aclCounts(t)
	unchanged := func(what string) {
		t.Helper()
		if v, n := e.aclCounts(t); v != versions || n != entries {
			t.Errorf("%s: acl versions %d -> %d, entries %d -> %d, want nothing written", what, versions, v, entries, n)
		}
	}

	_, err := e.publish(t, 1, as(e.a.admin.PrincipalID), e.wider(t))
	var second *authz.SecondApprovalError
	if !errors.Is(err, authz.ErrSecondApprovalRequired) || !errors.As(err, &second) {
		t.Fatalf("widening publish = %v, want ErrSecondApprovalRequired", err)
	}
	if len(second.Reasons) != 2 || second.Reasons[0].Code != authz.ReasonSubjectAdded || second.Reasons[0].Pointer != "/rules/policies/0/when" {
		t.Errorf("reasons = %+v, want subject_added at /rules/policies/0/when", second.Reasons)
	}
	unchanged("widening publish")

	// A system publisher and the format-1 seam get no exemption.
	_, err = e.publish(t, 1, authz.Publisher{System: "onboarding", Source: audit.SourceOnboarding}, e.wider(t))
	if !errors.Is(err, authz.ErrSecondApprovalRequired) {
		t.Errorf("widening publish by a system actor = %v, want ErrSecondApprovalRequired", err)
	}
	rule := authz.Rule{ID: "r", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{e.bob}}}
	err = e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error {
		_, err := authz.PolicyStore{}.Publish(ctx, tx, "job", 1, as(e.a.admin.PrincipalID), []authz.Rule{rule}, nil)
		return err
	})
	if !errors.As(err, &second) || second.Reasons[0].Pointer != "/rules/0" {
		t.Errorf("widening publish through the seam = %v (%+v), want ErrSecondApprovalRequired at /rules/0", err, second)
	}
	// PublishIfNone leaves a type that has a version alone.
	err = e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error {
		done, err := authz.PolicyStore{}.PublishIfNone(ctx, tx, "job", authz.Publisher{System: "onboarding", Source: audit.SourceOnboarding}, []authz.Rule{rule}, nil)
		if done {
			t.Error("PublishIfNone published over an existing version")
		}
		return err
	})
	if err != nil {
		t.Errorf("PublishIfNone: %v", err)
	}
	unchanged("the other publish paths")

	// Version 1 of another type publishes directly, through PublishIfNone too.
	e.noTestACL = true
	for key, prefix := range map[string]string{"widget": "WGT", "gadget": "GDG"} {
		if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "tp-"+key, etBody(key, prefix)); r.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", key, r.Code, r.Body)
		}
	}
	err = e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := authz.PublishPrepared(ctx, tx, "widget", 0, as(e.a.admin.PrincipalID), e.wider(t)); err != nil {
			return err
		}
		done, err := authz.PolicyStore{}.PublishIfNone(ctx, tx, "gadget", authz.Publisher{System: "onboarding", Source: audit.SourceOnboarding}, []authz.Rule{rule}, nil)
		if err == nil && !done {
			t.Error("PublishIfNone did not publish version 1")
		}
		return err
	})
	if err != nil {
		t.Errorf("version 1: %v", err)
	}

	if pub, err := e.publish(t, 1, as(e.a.admin.PrincipalID), e.narrower(t)); err != nil || pub.Version != 2 {
		t.Fatalf("narrowing publish = %+v, %v, want version 2", pub, err)
	}
	e.setTwoPerson(t, e.a.id, false)
	if pub, err := e.publish(t, 2, as(e.a.admin.PrincipalID), e.wider(t)); err != nil || pub.Version != 3 {
		t.Fatalf("widening publish with the setting off = %+v, %v, want version 3", pub, err)
	}
	// The setting is the tenant's own: B's is still on.
	err = e.inTx(t, e.b.id, func(ctx context.Context, tx pgx.Tx) error {
		_, err := authz.PublishPrepared(ctx, tx, "job", 1, as(e.b.admin.PrincipalID), policy(t, false, users(e.bobB)))
		return err
	})
	if !errors.Is(err, authz.ErrSecondApprovalRequired) {
		t.Errorf("B's widening publish with A's setting off = %v, want ErrSecondApprovalRequired", err)
	}
}

// Acceptance 1: the coupled publish (PUT access with a definition) has the
// same gate, and neither the access nor the definition version is written.
// The route answers 409 from TICK-1422 on; until then the refusal is unmapped.
func TestTwoPersonGateOnTheCoupledPublish(t *testing.T) {
	e := newTPEnv(t)
	body := func(who uuid.UUID) string {
		return `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "test_allow_users", "ops": ["read"], "when": ` + users(who) + `}]}, "masks": [], "definition": ` + tpDefinition(t) + `}`
	}
	counts := func() [2]int {
		v, _ := e.aclCounts(t)
		return [2]int{v, e.count(t, "SELECT count(*) FROM entity_definition_versions WHERE tenant_id = $1", e.a.id)}
	}
	before := counts()
	if rec := e.access(t, http.MethodPut, accessPath, "admin-a", "tp-wide", `W/"1"`, body(e.bob)); rec.Code < 400 {
		t.Errorf("widening coupled publish = %d: %s, want a refusal", rec.Code, rec.Body)
	}
	if got := counts(); got != before {
		t.Errorf("acl and definition versions %v -> %v, want nothing written", before, got)
	}
	if rec := e.access(t, http.MethodPut, accessPath, "admin-a", "tp-narrow", `W/"1"`, body(e.a.admin.PrincipalID)); rec.Code != http.StatusOK {
		t.Fatalf("narrowing coupled publish = %d: %s", rec.Code, rec.Body)
	}
	if got := counts(); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Errorf("acl and definition versions %v -> %v, want one of each", before, got)
	}
}

// tpDefinition is job's definition, as patchTypeBody creates it.
func tpDefinition(t *testing.T) string {
	t.Helper()
	_, def, ok := strings.Cut(patchTypeBody("job", "JOB"), `"definition":`)
	if !ok {
		t.Fatal("patchTypeBody has no definition")
	}
	return strings.TrimSuffix(strings.TrimSpace(def), "}")
}

// Acceptance 2: an approval publishes the stored policy as one version by the
// approver, linked to the request, with three audit entries.
func TestApproveChangeRequestPublishesTheStoredPolicy(t *testing.T) {
	e := newTPEnv(t)
	want := e.wider(t)
	versions, _ := e.aclCounts(t)
	r := e.mustFile(t, e.aclInput(want, 1))
	if r.State != authz.ChangeRequestPending || r.ExpiresAt.Sub(r.CreatedAt) != authz.DefaultChangeRequestTTL || len(r.Reasons) != 2 || r.Reasons[0].Code != authz.ReasonSubjectAdded {
		t.Errorf("filed = %+v, want a pending request for 7 days with its reason", r)
	}
	if v, _ := e.aclCounts(t); v != versions {
		t.Fatalf("filing wrote %d acl versions", v-versions)
	}

	pub, err := e.approve(t, e.a.id, r.ID, as(e.bob))
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if pub.Version != 2 || pub.PublishedBy == nil || *pub.PublishedBy != e.bob || string(pub.RulesJSON) != string(want.Rules) {
		t.Errorf("published = %+v, want version 2 by the approver with the filed rules", pub)
	}
	if v, _ := e.aclCounts(t); v != versions+1 {
		t.Errorf("approving wrote %d acl versions, want 1", v-versions)
	}
	if n := e.count(t, `SELECT count(*) FROM acl_versions v JOIN access_change_request r ON r.tenant_id = v.tenant_id AND r.id = v.change_request_id
		WHERE v.tenant_id = $1 AND v.version = 2 AND v.published_by = $2 AND v.entity_definition_id = r.definition_id AND r.id = $3
		  AND v.rules = r.rules AND v.masks = r.masks AND r.state = 'approved' AND r.decided_by = $2 AND r.applied_version = 2`, e.a.id, e.bob, r.ID); n != 1 {
		t.Errorf("%d versions cite the approved request, want 1", n)
	}
	// The entries about the request and the publish entry of version 2.
	es := e.entries(t, r.ID)
	alice, bob := e.a.admin.PrincipalID.String(), e.bob.String()
	if got := whats(es); !slices.Equal(got, []string{"access_change_request create " + alice, "access_change_request state_change " + bob}) {
		t.Fatalf("request entries = %q", got)
	}
	var publish []entry
	for _, x := range e.entries(t, *r.DefinitionID) {
		if x.what == "acl_policy publish "+bob {
			publish = append(publish, x)
		}
	}
	if len(publish) != 1 || publish[0].cause == nil || *publish[0].cause != es[0].id {
		t.Errorf("publish entries by the approver = %+v, want one caused by %s", publish, es[0].id)
	}
	// Single use.
	if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); !errors.Is(err, authz.ErrRequestDecided) {
		t.Errorf("second approval = %v, want ErrRequestDecided", err)
	}
}

// Acceptance 2: reject and withdraw decide the request once, with one entry
// each, and publish nothing.
func TestRejectAndWithdrawChangeRequest(t *testing.T) {
	e := newTPEnv(t)
	versions, _ := e.aclCounts(t)
	alice := e.a.admin.PrincipalID
	run := func(id uuid.UUID, by uuid.UUID, f func(context.Context, pgx.Tx, uuid.UUID, authz.Publisher) error) error {
		return e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error { return f(ctx, tx, id, as(by)) })
	}
	rejected, withdrawn := e.mustFile(t, e.aclInput(e.wider(t), 1)), e.mustFile(t, e.aclInput(e.wider(t), 1))
	if err := run(rejected.ID, e.a.user.PrincipalID, authz.RejectChangeRequest); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("reject by a non-admin = %v, want ErrForbidden", err)
	}
	if err := run(withdrawn.ID, e.bob, authz.WithdrawChangeRequest); !errors.Is(err, authz.ErrNotRequester) || !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("withdraw by another admin = %v, want ErrNotRequester", err)
	}
	if err := run(rejected.ID, e.bob, authz.RejectChangeRequest); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if err := run(withdrawn.ID, alice, authz.WithdrawChangeRequest); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	for _, c := range []struct {
		id    uuid.UUID
		state string
		by    uuid.UUID
	}{{rejected.ID, "rejected", e.bob}, {withdrawn.ID, "withdrawn", alice}} {
		if got := e.state(t, c.id); got != c.state {
			t.Errorf("state = %s, want %s", got, c.state)
		}
		if got := whats(e.entries(t, c.id)); !slices.Equal(got, []string{"access_change_request create " + alice.String(), "access_change_request state_change " + c.by.String()}) {
			t.Errorf("%s entries = %q", c.state, got)
		}
		if err := run(c.id, e.bob, authz.RejectChangeRequest); !errors.Is(err, authz.ErrRequestDecided) {
			t.Errorf("reject a %s request = %v, want ErrRequestDecided", c.state, err)
		}
		if err := run(c.id, alice, authz.WithdrawChangeRequest); !errors.Is(err, authz.ErrRequestDecided) {
			t.Errorf("withdraw a %s request = %v, want ErrRequestDecided", c.state, err)
		}
		if _, err := e.approve(t, e.a.id, c.id, as(e.bob)); !errors.Is(err, authz.ErrRequestDecided) {
			t.Errorf("approve a %s request = %v, want ErrRequestDecided", c.state, err)
		}
	}
	if v, _ := e.aclCounts(t); v != versions {
		t.Errorf("%d acl versions written, want none", v-versions)
	}
}

// Acceptance 2 and 8: approving a setting request turns the rule off through
// the real database guard, with its two entries; then widening publishes.
func TestApproveSettingRequest(t *testing.T) {
	e := newTPEnv(t)
	off := authz.ChangeRequestInput{Kind: authz.ChangeRequestSetting, By: as(e.a.admin.PrincipalID)}
	r := e.mustFile(t, off)
	other := e.mustFile(t, off)
	if _, err := e.approve(t, e.a.id, r.ID, as(e.a.admin.PrincipalID)); !errors.Is(err, authz.ErrApproverIsRequester) {
		t.Errorf("the requester approves = %v, want ErrApproverIsRequester", err)
	}
	if pub, err := e.approve(t, e.a.id, r.ID, as(e.bob)); err != nil || pub != nil {
		t.Fatalf("approve = %+v, %v, want nil, nil", pub, err)
	}
	if n := e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND NOT access_two_person", e.a.id); n != 1 {
		t.Error("the setting is still on")
	}
	if n := e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND access_two_person", e.b.id); n != 1 {
		t.Error("B's setting changed")
	}
	alice, bob := e.a.admin.PrincipalID.String(), e.bob.String()
	es := e.entries(t, r.ID, e.a.id)
	if got := whats(es); !slices.Equal(got, []string{"access_change_request create " + alice, "access_change_request state_change " + bob, "tenant_setting update " + bob}) {
		t.Errorf("entries = %q", got)
	}
	// The setting is off now: the other request has nothing left to change,
	// and a new one, or one to turn it on, is not needed.
	if _, err := e.approve(t, e.a.id, other.ID, as(e.bob)); !errors.Is(err, authz.ErrRequestStale) {
		t.Errorf("approve a request for the value it has = %v, want ErrRequestStale", err)
	}
	if _, err := e.file(t, off); !errors.Is(err, authz.ErrNotWidening) {
		t.Errorf("file off while off = %v, want ErrNotWidening", err)
	}
	on := off
	on.SettingValue = true
	if _, err := e.file(t, on); !errors.Is(err, authz.ErrNotWidening) {
		t.Errorf("file a request to turn it on = %v, want ErrNotWidening", err)
	}
	if _, err := e.publish(t, 1, as(e.a.admin.PrincipalID), e.wider(t)); err != nil {
		t.Errorf("widening publish with the setting off: %v", err)
	}
}

// What cannot be filed, and that nothing is written for it.
func TestCreateChangeRequestRefusals(t *testing.T) {
	e := newTPEnv(t)
	alice := as(e.a.admin.PrincipalID)
	run := uuid.New()
	for name, c := range map[string]struct {
		change func(*authz.ChangeRequestInput)
		want   func(error) bool
	}{
		"narrowing":  {func(in *authz.ChangeRequestInput) { in.Policy = e.narrower(t) }, is(authz.ErrNotWidening)},
		"stale base": {func(in *authz.ChangeRequestInput) { in.BaseVersion = 0 }, isConflict},
		"another tenant's group": {func(in *authz.ChangeRequestInput) { in.Policy = policy(t, false, group(e.b.adminGroup)) },
			isInvalidPolicy(authz.RuleForeignID)},
		"unknown type":      {func(in *authz.ChangeRequestInput) { in.EntityKey = "nope" }, is(authz.ErrNoEntityType)},
		"a non-admin":       {func(in *authz.ChangeRequestInput) { in.By = as(e.a.user.PrincipalID) }, is(authz.ErrForbidden)},
		"B's admin":         {func(in *authz.ChangeRequestInput) { in.By = as(e.b.admin.PrincipalID) }, is(authz.ErrForbidden)},
		"a system actor":    {func(in *authz.ChangeRequestInput) { in.By = authz.Publisher{System: "x", Source: audit.SourceSystem} }, is(authz.ErrForbidden)},
		"an AI run":         {func(in *authz.ChangeRequestInput) { in.By = alice; in.By.AIRunID = &run }, is(authz.ErrAIRunNotAccepted)},
		"a minute to live":  {func(in *authz.ChangeRequestInput) { in.TTL = time.Minute }, isAny},
		"a year to live":    {func(in *authz.ChangeRequestInput) { in.TTL = 365 * 24 * time.Hour }, isAny},
		"a type with no v1": {func(in *authz.ChangeRequestInput) { in.EntityKey, in.BaseVersion = "widget", 0 }, is(authz.ErrNotWidening)},
	} {
		if name == "a type with no v1" {
			e.noTestACL = true
			if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "tp-widget", etBody("widget", "WGT")); rec.Code != http.StatusCreated {
				t.Fatalf("create widget = %d: %s", rec.Code, rec.Body)
			}
		}
		in := e.aclInput(e.wider(t), 1)
		c.change(&in)
		if _, err := e.file(t, in); !c.want(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM access_change_request"); n != 0 {
		t.Errorf("%d requests stored, want none", n)
	}
	// A publish that names an AI run is refused as well.
	by := alice
	by.AIRunID = &run
	if _, err := e.publish(t, 1, by, e.narrower(t)); !errors.Is(err, authz.ErrAIRunNotAccepted) {
		t.Errorf("publish with an AI run = %v, want ErrAIRunNotAccepted", err)
	}
}

func is(want error) func(error) bool { return func(err error) bool { return errors.Is(err, want) } }
func isAny(err error) bool           { return err != nil }

func isConflict(err error) bool {
	_, ok := errors.AsType[*authz.ConflictError](err)
	return ok
}

func isInvalidPolicy(rule string) func(error) bool {
	return func(err error) bool {
		bad, ok := errors.AsType[*authz.InvalidPolicyError](err)
		return ok && len(bad.Problems) > 0 && bad.Problems[0].Rule == rule
	}
}

// Acceptance 3: each refusal of an approval. Every case has its own request
// and its own second admin, made unfit in one way; none publishes a version
// or decides its request.
func TestApproveChangeRequestRefusals(t *testing.T) {
	e := newTPEnv(t)
	alice := e.a.admin.PrincipalID
	e.sql(t, `UPDATE principals SET email = 'Alice@Example.test', federated_links = '[{"identityProvider": "okta", "userId": "u-1"}]' WHERE id = $1`, alice)
	doomed := uuid.New()
	e.sql(t, "INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, 'doomed', $3)", e.a.id, doomed, "/t/"+e.a.id.String()+"/doomed")

	set := func(sql string) func(*testing.T, uuid.UUID, *authz.ChangeRequest) {
		return func(t *testing.T, approver uuid.UUID, _ *authz.ChangeRequest) { t.Helper(); e.sql(t, sql, approver) }
	}
	request := func(sql string) func(*testing.T, uuid.UUID, *authz.ChangeRequest) {
		return func(t *testing.T, _ uuid.UUID, r *authz.ChangeRequest) { t.Helper(); e.sql(t, sql, r.ID) }
	}
	for _, c := range []struct {
		name  string
		spoil func(t *testing.T, approver uuid.UUID, r *authz.ChangeRequest)
		by    func(approver uuid.UUID) authz.Publisher // nil is the approver, as a user
		in    *authz.Prepared                          // nil is wider
		want  func(error) bool
	}{
		{name: "the requester", by: func(uuid.UUID) authz.Publisher { return as(alice) }, want: is(authz.ErrApproverIsRequester)},
		{name: "a non-admin", by: func(uuid.UUID) authz.Publisher { return as(e.a.user.PrincipalID) }, want: is(authz.ErrForbidden)},
		{name: "a group only called admins", by: func(uuid.UUID) authz.Publisher { return as(e.a.lookalike.PrincipalID) }, want: is(authz.ErrForbidden)},
		{name: "another tenant's admin", by: func(uuid.UUID) authz.Publisher { return as(e.bobB) }, want: is(authz.ErrForbidden)},
		{name: "a system actor", by: func(uuid.UUID) authz.Publisher { return authz.Publisher{System: "x", Source: audit.SourceSystem} }, want: is(authz.ErrApproverNotUser)},
		{name: "an AI acting for an admin", by: func(id uuid.UUID) authz.Publisher { return authz.Publisher{Principal: &id, Source: audit.SourceAI} }, want: is(authz.ErrApproverNotUser)},
		{name: "an AI run", by: func(id uuid.UUID) authz.Publisher { p, run := as(id), uuid.New(); p.AIRunID = &run; return p }, want: is(authz.ErrAIRunNotAccepted)},
		{name: "an integration", spoil: set("UPDATE principals SET kind = 'integration' WHERE id = $1"), want: is(authz.ErrApproverNotUser)},
		{name: "a removed user", spoil: set("UPDATE principals SET deleted_at = now(), enabled = false WHERE id = $1"), want: is(authz.ErrForbidden)},
		{name: "the same email in another case", spoil: set("UPDATE principals SET email = ' alice@example.TEST ' WHERE id = $1"), want: is(authz.ErrApproverNotSeparate)},
		{name: "a shared federated link", spoil: set(`UPDATE principals SET federated_links = '[{"identityProvider": "google", "userId": "g"}, {"identityProvider": "okta", "userId": "u-1"}]' WHERE id = $1`), want: is(authz.ErrApproverNotSeparate)},
		{name: "links never synced", spoil: set("UPDATE principals SET federated_links = NULL WHERE id = $1"), want: is(authz.ErrApproverNotSeparate)},
		{name: "an admin since after the request", spoil: set("UPDATE group_members SET added_at = now() WHERE principal_id = $1"), want: is(authz.ErrApproverNotSeparate)},
		{name: "an admin since an unknown time", spoil: set("UPDATE group_members SET added_at = NULL WHERE principal_id = $1"), want: is(authz.ErrApproverNotSeparate)},
		{name: "an expired request", spoil: request("UPDATE access_change_request SET created_at = now() - interval '8 hours', expires_at = now() - interval '1 second' WHERE id = $1"), want: is(authz.ErrRequestExpired)},
		{name: "a group deleted since", in: policy(t, false, group(doomed)), spoil: func(t *testing.T, _ uuid.UUID, _ *authz.ChangeRequest) {
			t.Helper()
			e.sql(t, "UPDATE groups SET deleted_at = now() WHERE id = $1", doomed)
		}, want: isInvalidPolicy(authz.RuleForeignID)},
		{name: "a stored policy this release stores in another form", spoil: request(`UPDATE access_change_request SET rules = '[{"id": "r", "ops": ["read", "internal"], "who": {"requester": true}}]' WHERE id = $1`), want: is(authz.ErrRequestStale)},
	} {
		t.Run(c.name, func(t *testing.T) {
			approver := e.addAdmin(t, e.a, strings.ReplaceAll(c.name, " ", "-"))
			e.sql(t, `UPDATE principals SET federated_links = '[{"identityProvider": "okta", "userId": "other"}]' WHERE id = $1`, approver)
			p := c.in
			if p == nil {
				p = e.wider(t)
			}
			r := e.mustFile(t, e.aclInput(p, 1))
			if c.spoil != nil {
				c.spoil(t, approver, r)
			}
			by := as(approver)
			if c.by != nil {
				by = c.by(approver)
			}
			versions, entries := e.aclCounts(t)
			if _, err := e.approve(t, e.a.id, r.ID, by); !c.want(err) {
				t.Errorf("approve = %v", err)
			}
			if v, n := e.aclCounts(t); v != versions || n != entries {
				t.Errorf("acl versions %d -> %d, entries %d -> %d, want nothing written", versions, v, entries, n)
			}
			if got := e.state(t, r.ID); got != "pending" {
				t.Errorf("state = %s, want pending", got)
			}
			if n := len(e.entries(t, r.ID)); n != 1 {
				t.Errorf("%d entries about the request, want only its filing", n)
			}
		})
	}

	t.Run("a request of another tenant", func(t *testing.T) {
		r := e.mustFile(t, e.aclInput(e.wider(t), 1))
		for name, f := range map[string]func(context.Context, pgx.Tx) error{
			"approve": func(ctx context.Context, tx pgx.Tx) error {
				_, err := authz.ApproveChangeRequest(ctx, tx, r.ID, as(e.bobB))
				return err
			},
			"reject": func(ctx context.Context, tx pgx.Tx) error {
				return authz.RejectChangeRequest(ctx, tx, r.ID, as(e.bobB))
			},
			"withdraw": func(ctx context.Context, tx pgx.Tx) error {
				return authz.WithdrawChangeRequest(ctx, tx, r.ID, as(e.bobB))
			},
		} {
			if err := e.inTx(t, e.b.id, f); !errors.Is(err, authz.ErrNoChangeRequest) {
				t.Errorf("%s from tenant B = %v, want ErrNoChangeRequest", name, err)
			}
		}
	})

	// Last: it moves the type to version 2, so every open request is stale.
	t.Run("another version published meanwhile", func(t *testing.T) {
		r := e.mustFile(t, e.aclInput(e.wider(t), 1))
		if _, err := e.publish(t, 1, as(alice), e.narrower(t)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); !errors.Is(err, authz.ErrRequestStale) {
			t.Errorf("approve = %v, want ErrRequestStale", err)
		}
		if got := e.state(t, r.ID); got != "pending" {
			t.Errorf("state = %s, want pending", got)
		}
	})
}

// Acceptance 4: an approve and a withdraw of one request on two connections.
// Whichever takes the request's lock first wins; the other waits for it, then
// finds the request decided.
func TestApproveAndWithdrawRace(t *testing.T) {
	e := newTPEnv(t)
	versions, _ := e.aclCounts(t)
	approve := func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		_, err := authz.ApproveChangeRequest(ctx, tx, id, as(e.bob))
		return err
	}
	withdraw := func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		return authz.WithdrawChangeRequest(ctx, tx, id, as(e.a.admin.PrincipalID))
	}
	// The withdrawal first: its request is of version 1, which the approval
	// that follows replaces.
	for _, c := range []struct {
		name, state   string
		first, second func(context.Context, pgx.Tx, uuid.UUID) error
		published     int
	}{
		{"withdraw holds the lock", "withdrawn", withdraw, approve, 0},
		{"approve holds the lock", "approved", approve, withdraw, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := e.mustFile(t, e.aclInput(e.wider(t), 1))
			second := make(chan error, 1)
			err := e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error {
				if err := c.first(ctx, tx, r.ID); err != nil {
					return err
				}
				go func() {
					second <- tenancy.InTenantTx(ctx, e.pool, e.a.id, func(tx pgx.Tx) error { return c.second(ctx, tx, r.ID) })
				}()
				e.waitForLockWait(t)
				return nil
			})
			if err != nil {
				t.Fatalf("first: %v", err)
			}
			if err := <-second; !errors.Is(err, authz.ErrRequestDecided) {
				t.Errorf("second = %v, want ErrRequestDecided", err)
			}
			if got := e.state(t, r.ID); got != c.state {
				t.Errorf("state = %s, want %s", got, c.state)
			}
			if v, _ := e.aclCounts(t); v != versions+c.published {
				t.Errorf("%d acl versions written, want %d", v-versions, c.published)
			}
		})
	}
}

// waitForLockWait returns once a nava_app connection waits for a lock.
func (e *tpEnv) waitForLockWait(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for e.count(t, "SELECT count(*) FROM pg_stat_activity WHERE usename = 'nava_app' AND wait_event_type = 'Lock'") == 0 {
		if time.Now().After(deadline) {
			t.Error("no connection waits for the request's lock")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The database refuses a caller that commits an approval's decision without
// its entry, and one that decides twice: the Go code is not the only guard.
func TestDecisionWithoutItsEntryDoesNotCommit(t *testing.T) {
	e := newTPEnv(t)
	r := e.mustFile(t, e.aclInput(e.wider(t), 1))
	err := e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE access_change_request SET state = 'approved', decided_by = $2, decided_at = now(), applied_version = 2 WHERE id = $1", r.ID, e.bob)
		return err
	})
	if pe, ok := errors.AsType[*pgconn.PgError](err); !ok || pe.Code != "23514" {
		t.Errorf("a bare approval = %v, want 23514 at COMMIT", err)
	}
	if got := e.state(t, r.ID); got != "pending" {
		t.Errorf("state = %s, want pending", got)
	}
}

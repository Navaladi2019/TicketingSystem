package authz_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// TICK-1514 (ADR-017 D9): for an outside user a field must be on the type's
// read (or write) list AND pass the tenant's masks. The fields mapped to
// assignee_id and assignment_group_id are never readable or writable, listed
// or not; the requester field is never writable.

// peopleDef maps requester, assignee and group to their fixed columns, beside
// title, state, cost and a category selector with categories.
func peopleDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	schema := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
  "required":["title","state"],"properties":{"title":{"type":"string"},"state":{"type":"string","enum":["open","closed"]},
  "cost":{"type":"number"},"requester":{"type":"string","format":"uuid"},"assignee":{"type":"string","format":"uuid"},
  "group":{"type":"string","format":"uuid"},"category":{"type":"string","enum":["hardware"]}}}`
	d := metadata.Definition{Key: "ticket", Schema: json.RawMessage(schema), NumberPrefix: "TKT",
		FixedColumns: map[string]string{"state": metadata.ColumnState, "requester": metadata.ColumnRequesterID,
			"assignee": metadata.ColumnAssigneeID, "group": metadata.ColumnAssignmentGroupID},
		States:     metadata.StateModel{Initial: "open", States: []string{"open", "closed"}, Transitions: []metadata.Transition{{From: "open", To: "closed"}}},
		Categories: json.RawMessage(`{"format":1,"field":"category","items":{"hardware":{"properties":{"model":{"type":"string"}}}}}`)}
	c, err := metadata.CompileNew(d)
	if err != nil {
		t.Fatalf("CompileNew: %v", err)
	}
	return c
}

func outsider() identity.Principal {
	return identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}
}

func TestExternalFieldsNeedTheListAndTheMasks(t *testing.T) {
	t.Parallel()
	x := outsider()
	every := []string{"title", "state", "cost", "requester", "assignee", "group", "category", "model"}
	base := maskedPol(authz.Mask{Field: "cost", Read: authz.Subject{Users: []uuid.UUID{x.PrincipalID}}, Write: deskOnly()})
	pol := authz.BindExternal(base, every, every, peopleDef(t))

	for f, want := range map[string]bool{"title": true, "state": true, "cost": true, "requester": true, "category": true, "model": true, "assignee": false, "group": false, "description": false} {
		if got := authz.Readable(pol, x, f); got != want {
			t.Errorf("Readable(%s) = %v, want %v", f, got, want)
		}
	}
	for f, want := range map[string]bool{"title": true, "state": true, "cost": false, "requester": false, "assignee": false, "group": false, "category": true, "model": true} {
		if got := authz.Writable(pol, x, f); got != want {
			t.Errorf("Writable(%s) = %v, want %v (cost: the mask; requester, assignee, group: never)", f, got, want)
		}
	}

	// Listed for read only: readable, not writable. Not listed: neither.
	pol = authz.BindExternal(base, []string{"title"}, nil, peopleDef(t))
	if !authz.Readable(pol, x, "title") || authz.Writable(pol, x, "title") || authz.Readable(pol, x, "state") {
		t.Error("the read list alone must open title for reading only, and nothing else")
	}
	// A category field listed without its selector stays hidden.
	pol = authz.BindExternal(base, []string{"title", "model"}, []string{"model"}, peopleDef(t))
	if authz.Readable(pol, x, "model") || authz.Writable(pol, x, "model") {
		t.Error("a category field is open without its selector")
	}
}

// An outside user whose lists were never bound reads and writes nothing, nil
// policy included (fail closed). A person on staff is unchanged by a bound
// policy.
func TestExternalUnboundSeesNothingAndStaffIsUnchanged(t *testing.T) {
	t.Parallel()
	x := outsider()
	for name, pol := range map[string]*authz.Policy{"nil": nil, "unbound": maskedPol()} {
		if authz.Readable(pol, x, "title") || authz.Writable(pol, x, "title") {
			t.Errorf("%s policy: an outside user may read or write title", name)
		}
	}
	bound := authz.BindExternal(maskedPol(), []string{"title"}, nil, peopleDef(t))
	if !authz.Readable(bound, me(), "assignee") || !authz.Writable(bound, me(), "cost") {
		t.Error("binding outside-user lists changed a staff caller's answer")
	}
	if authz.BindExternal(nil, []string{"title"}, nil, peopleDef(t)) != nil {
		t.Error("binding a nil policy must stay nil (it denies everything)")
	}
}

// Shape, CheckQueryFields and CheckWriteFields follow the lists: reads, filters,
// sorts and writes all refuse an unlisted field as a masked one.
func TestExternalShapeQueryAndWriteFollowTheLists(t *testing.T) {
	t.Parallel()
	x := outsider()
	pol := authz.BindExternal(maskedPol(), []string{"title", "state", "requester", "assignee"}, []string{"title"}, peopleDef(t))
	data := map[string]any{"title": "t", "state": "open", "cost": 3, "requester": x.PrincipalID.String(), "assignee": uuid.NewString(), "group": uuid.NewString()}
	got := authz.Shape(pol, x, data)
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"requester", "state", "title"}) {
		t.Errorf("Shape kept %v, want requester, state, title", keys)
	}
	var mf *authz.ErrMaskedField
	if err := authz.CheckQueryFields(pol, x, []string{"title", "cost"}); !errors.As(err, &mf) || mf.Field != "cost" {
		t.Errorf("query on an unlisted field = %v, want masked_field cost", err)
	}
	if err := authz.CheckQueryFields(pol, x, []string{"assignee"}); !errors.As(err, &mf) {
		t.Errorf("query on assignee = %v, want masked_field", err)
	}
	var nw *authz.ErrFieldNotWritable
	err := authz.CheckWriteFields(pol, x, nil, map[string]any{"title": "t", "requester": uuid.NewString(), "group": uuid.NewString()}, nil)
	if !errors.As(err, &nw) || !slices.Equal(nw.Fields, []string{"group", "requester"}) {
		t.Errorf("create naming a requester and a group = %v, want field_not_writable group, requester", err)
	}
	if err := authz.CheckWriteFields(pol, x, nil, map[string]any{"title": "t"}, nil); err != nil {
		t.Errorf("create with listed fields only = %v", err)
	}
}

// The record columns that name no person (created_at, updated_at, number) are
// readable by an outside user whatever the tenant listed, so the list can sort
// and page by them, and they are never writable. A mask on one still applies,
// and the person fields stay closed in a query.
func TestExternalSystemColumnsAreReadable(t *testing.T) {
	t.Parallel()
	x := outsider()
	pol := authz.BindExternal(maskedPol(), []string{"title"}, nil, peopleDef(t))
	for _, c := range authz.SystemColumns() {
		if !authz.Readable(pol, x, c) {
			t.Errorf("Readable(%s) = false: an outside user's list cannot sort by it", c)
		}
		if authz.Writable(pol, x, c) {
			t.Errorf("Writable(%s) = true", c)
		}
	}
	if err := authz.CheckQueryFields(pol, x, []string{"updated_at", "created_at"}); err != nil {
		t.Errorf("CheckQueryFields(updated_at, created_at) = %v, want nil", err)
	}
	for _, f := range []string{"assignee", "group", "cost"} {
		if err := authz.CheckQueryFields(pol, x, []string{"updated_at", f}); err == nil {
			t.Errorf("CheckQueryFields(updated_at, %s) = nil, want masked", f)
		}
	}
	masked := authz.BindExternal(maskedPol(authz.Mask{Field: "updated_at", Read: deskOnly(), Write: deskOnly()}), []string{"title"}, nil, peopleDef(t))
	if authz.Readable(masked, x, "updated_at") {
		t.Error("a mask on updated_at did not apply to an outside user")
	}
}

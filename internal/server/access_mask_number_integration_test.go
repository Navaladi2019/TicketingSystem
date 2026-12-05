//go:build integration

// TICK-681 (PLAN-006 P6-15; ADR-005 §3.4 "A mask added after a field is
// already in a format", I5, AR-TICK-653-01): no change to who can see a field
// leaves it rendered in new numbers for a role that cannot read it. Every
// trigger is one test through the real handler and a real PostgreSQL: a
// refusal answers 422 mask_conflicts_number_format and writes nothing; the
// same request with a coupled definition publish that drops the field from
// the format writes both, in one transaction, on a new epoch.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// maskFmtEnv is a linkEnv with the type "visa" pinned to a format whose number
// carries the branch of the record, and its ACL at some version.
type maskFmtEnv struct {
	*linkEnv
	path string
}

func newMaskFmtEnv(t *testing.T) *maskFmtEnv {
	t.Helper()
	e := &maskFmtEnv{linkEnv: newLinkEnv(t), path: "/api/v1/entity-types/visa/access"}
	schema := branchETSchema(true, true, branchEnum)
	body := fmt.Sprintf(`{"key": "visa", "name": "Visa", "number_prefix": "VISA", "definition": {"schema": %s, %s}}`, schema, etDefTail)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	f := e.createFormat(t, "admin-a", "by_branch", branchFormat)
	pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, schema, etDefTail, ref(f, 1))
	if rec := e.publish(t, "admin-a", "visa", "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("link = %d: %s", rec.Code, rec.Body)
	}
	return e
}

// etag is the ETag of the type's newest ACL version, W/"0" when none.
func (e *maskFmtEnv) etag(t *testing.T) string {
	t.Helper()
	rec := e.access(t, http.MethodGet, e.path, "admin-a", "", "", "")
	if rec.Code == http.StatusNotFound {
		return `W/"0"`
	}
	return rec.Header().Get("ETag")
}

func (e *maskFmtEnv) put(t *testing.T, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.access(t, http.MethodPut, e.path, token, linkKey("acl"), e.etag(t), body)
}

func (e *maskFmtEnv) readRule() string {
	return `{"id": "r1", "ops": ["read"], "who": {"groups": [` + uuidList(e.a.adminGroup) + `]}}`
}

func (e *maskFmtEnv) mask(field string) string {
	g := uuidList(e.a.adminGroup)
	return `{"field": "` + field + `", "read": {"groups": [` + g + `]}, "write": {"groups": [` + g + `]}}`
}

// state is what a refused request must leave unchanged.
type maskFmtState struct{ acl, entries, versions int }

func (e *maskFmtEnv) state(t *testing.T) maskFmtState {
	t.Helper()
	v, n := e.aclCounts(t)
	return maskFmtState{v, n, etVersionCount(t, e.etEnv)}
}

func (e *maskFmtEnv) wantConflict(t *testing.T, rec *httptest.ResponseRecorder, before maskFmtState) {
	t.Helper()
	p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.MaskConflictsNumberFormat)
	if len(p.Errors) == 0 || p.Errors[0].Pointer != "/masks" || !strings.Contains(p.Errors[0].Rule, "branch") {
		t.Errorf("errors = %+v, want /masks naming the field branch", p.Errors)
	}
	if !strings.Contains(rec.Body.String(), "{field:branch}") {
		t.Errorf("body does not name the format: %s", rec.Body)
	}
	if after := e.state(t); after != before {
		t.Errorf("a refused request wrote: %+v -> %+v", before, after)
	}
}

// coupled is a PUT body that also publishes a new definition version with
// the default numbering (the format drops the branch field).
func (e *maskFmtEnv) coupled(rules, masks string) string {
	return fmt.Sprintf(`{"rules": [%s], "masks": [%s], "definition": {"schema": %s, %s}, "number_format": null}`,
		rules, masks, branchETSchema(true, true, branchEnum), etDefTail)
}

// Trigger 1: a mask publish on a field the current format references.
// covers: putEntityTypeAccess 422
func TestMaskPublishOnAFormatFieldIsRefused(t *testing.T) {
	e := newMaskFmtEnv(t)
	before := e.state(t)
	body := `{"rules": [` + e.readRule() + `], "masks": [` + e.mask("branch") + `]}`
	e.wantConflict(t, e.put(t, "admin-a", body), before)
	// A mask on a field the format does not use is accepted.
	if rec := e.put(t, "admin-a", `{"rules": [`+e.readRule()+`], "masks": [`+e.mask("short_description")+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("mask on another field = %d: %s", rec.Code, rec.Body)
	}
}

// Trigger 1, coupled: the same publish carries a new version that drops the field.
// covers: putEntityTypeAccess 200
func TestMaskPublishCoupledWithADefinitionThatDropsTheFieldWritesBoth(t *testing.T) {
	e := newMaskFmtEnv(t)
	before := e.state(t)
	p0 := e.pinOf(t, "visa")
	rec := e.put(t, "admin-a", e.coupled(e.readRule(), e.mask("branch")))
	if rec.Code != http.StatusOK {
		t.Fatalf("coupled publish = %d: %s", rec.Code, rec.Body)
	}
	after := e.state(t)
	if after.acl != before.acl+1 || after.versions != before.versions+1 {
		t.Errorf("state %+v -> %+v, want one ACL version and one definition version", before, after)
	}
	p1 := e.pinOf(t, "visa")
	if p1.version != p0.version+1 || p1.formatID != nil {
		t.Errorf("pin %+v -> %+v, want the next version on the default numbering", p0, p1)
	}
	// Numbers already issued are not changed: the old epoch row stays.
	if heads := e.epochRows(t, "visa"); len(heads) != 1 {
		t.Errorf("epochs = %v, want the one taken by the link", heads)
	}
	// The mask is now on the type.
	if got := decodeAccess(t, e.access(t, http.MethodGet, e.path, "admin-a", "", "", "")); len(got.Masks) != 1 {
		t.Errorf("masks = %v", got.Masks)
	}
}

// A coupled definition that still references the field refuses both.
// covers: putEntityTypeAccess 422
func TestMaskPublishCoupledWithADefinitionThatKeepsTheFieldIsRefused(t *testing.T) {
	e := newMaskFmtEnv(t)
	before := e.state(t)
	body := fmt.Sprintf(`{"rules": [%s], "masks": [%s], "definition": {"schema": %s, %s}}`,
		e.readRule(), e.mask("branch"), branchETSchema(true, true, branchEnum), etDefTail)
	e.wantConflict(t, e.put(t, "admin-a", body), before)
}

// Trigger 2: an ACL publish gives a role read on the type while a mask on a
// format field exists (accepted earlier, while nobody could read).
// covers: putEntityTypeAccess 422
func TestACLPublishGivingReadOnAMaskedFormatFieldIsRefused(t *testing.T) {
	e := newMaskFmtEnv(t)
	if rec := e.put(t, "admin-a", `{"rules": [], "masks": [`+e.mask("branch")+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("mask while nobody can read = %d: %s", rec.Code, rec.Body)
	}
	before := e.state(t)
	e.wantConflict(t, e.put(t, "admin-a", `{"rules": [`+e.readRule()+`], "masks": [`+e.mask("branch")+`]}`), before)
	// With the coupled publish it goes through.
	if rec := e.put(t, "admin-a", e.coupled(e.readRule(), e.mask("branch"))); rec.Code != http.StatusOK {
		t.Fatalf("coupled = %d: %s", rec.Code, rec.Body)
	}
}

// Trigger 3: a new role (a second rule for another group) gains read.
// covers: putEntityTypeAccess 422
func TestNewRoleGainingReadOnAMaskedFormatFieldIsRefused(t *testing.T) {
	e := newMaskFmtEnv(t)
	other := `{"id": "r2", "ops": ["read"], "who": {"users": [` + uuidList(e.a.user.PrincipalID) + `]}}`
	writeOnly := `{"id": "r1", "ops": ["write"], "who": {"groups": [` + uuidList(e.a.adminGroup) + `]}}`
	if rec := e.put(t, "admin-a", `{"rules": [`+writeOnly+`], "masks": [`+e.mask("branch")+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("mask while nobody can read = %d: %s", rec.Code, rec.Body)
	}
	before := e.state(t)
	e.wantConflict(t, e.put(t, "admin-a", `{"rules": [`+writeOnly+`,`+other+`], "masks": [`+e.mask("branch")+`]}`), before)
	if rec := e.put(t, "admin-a", e.coupled(writeOnly+","+other, e.mask("branch"))); rec.Code != http.StatusOK {
		t.Fatalf("coupled = %d: %s", rec.Code, rec.Body)
	}
}

// Trigger 4: a role's mask edit. Rules are byte-identical between the setup
// and the request; only the masks change: the mask on short_description gets
// another subject and a mask on branch is added.
// covers: putEntityTypeAccess 200 422
func TestRoleMaskEditOnAFormatFieldIsRefused(t *testing.T) {
	e := newMaskFmtEnv(t)
	rules := e.readRule()
	if rec := e.put(t, "admin-a", `{"rules": [`+rules+`], "masks": [`+e.mask("short_description")+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d: %s", rec.Code, rec.Body)
	}
	before := e.state(t)
	u := uuidList(e.a.user.PrincipalID)
	edited := `{"field": "short_description", "read": {"users": [` + u + `]}, "write": {"users": [` + u + `]}}`
	masks := edited + `,` + e.mask("branch")
	e.wantConflict(t, e.put(t, "admin-a", `{"rules": [`+rules+`], "masks": [`+masks+`]}`), before)
	if rec := e.put(t, "admin-a", e.coupled(rules, masks)); rec.Code != http.StatusOK {
		t.Fatalf("coupled = %d: %s", rec.Code, rec.Body)
	}
	if got := decodeAccess(t, e.access(t, http.MethodGet, e.path, "admin-a", "", "", "")); len(got.Masks) != 2 {
		t.Errorf("masks = %v, want both", got.Masks)
	}
}

// rwRule lets the admin group read and write, so the test can create records.
func (e *maskFmtEnv) rwRule() string {
	return `{"id": "rw", "ops": ["read", "write"], "who": {"groups": [` + uuidList(e.a.adminGroup) + `]}}`
}

// Numbers already issued are not changed (AR-TICK-653-01): a record created
// before the coupled publish keeps its number byte for byte, and a record
// created after it no longer has the branch in its number.
// covers: putEntityTypeAccess 200
func TestCoupledPublishLeavesIssuedNumbersUnchanged(t *testing.T) {
	e := newMaskFmtEnv(t)
	if rec := e.put(t, "admin-a", `{"rules": [`+e.rwRule()+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("setup acl = %d: %s", rec.Code, rec.Body)
	}
	old := e.mustCreateRec(t, "admin-a", "visa", linkKey("rec"), `{"short_description": "a", "branch": "bangalore"}`)
	if !strings.Contains(old.Number, "BLR") {
		t.Fatalf("number %q does not carry the branch code", old.Number)
	}
	if rec := e.put(t, "admin-a", e.coupled(e.rwRule(), e.mask("branch"))); rec.Code != http.StatusOK {
		t.Fatalf("coupled = %d: %s", rec.Code, rec.Body)
	}
	rec := e.do(t, http.MethodGet, "/api/v1/records/visa/"+old.ID, "admin-a", "", "")
	var again recBody
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &again) != nil || again.Number != old.Number {
		t.Fatalf("issued number after the publish = %q (%d), want %q", again.Number, rec.Code, old.Number)
	}
	fresh := e.mustCreateRec(t, "admin-a", "visa", linkKey("rec"), `{"short_description": "b", "branch": "bangalore"}`)
	if strings.Contains(fresh.Number, "BLR") || fresh.Number == old.Number {
		t.Errorf("new number %q still carries the branch or repeats %q", fresh.Number, old.Number)
	}
}

// A coupled publish that links a different format, without the field, takes
// a new epoch; the earlier epoch row is unchanged.
// covers: putEntityTypeAccess 200
func TestCoupledPublishLinkingAnotherFormatTakesANewEpoch(t *testing.T) {
	e := newMaskFmtEnv(t)
	plain := e.createFormat(t, "admin-a", "plain", `{"template":"{prefix}-{yyyy}-{seq:3}","overflow":"refuse"}`)
	heads0 := e.epochRows(t, "visa")
	p0 := e.pinOf(t, "visa")
	before := e.state(t)
	body := fmt.Sprintf(`{"rules": [%s], "masks": [%s], "definition": {"schema": %s, %s}, "number_format": %s}`,
		e.readRule(), e.mask("branch"), branchETSchema(true, true, branchEnum), etDefTail, ref(plain, 1))
	if rec := e.put(t, "admin-a", body); rec.Code != http.StatusOK {
		t.Fatalf("coupled = %d: %s", rec.Code, rec.Body)
	}
	after := e.state(t)
	if after.acl != before.acl+1 || after.versions != before.versions+1 {
		t.Errorf("state %+v -> %+v, want one ACL version and one definition version", before, after)
	}
	heads := e.epochRows(t, "visa")
	if len(heads) != len(heads0)+1 || heads[0] != heads0[0] {
		t.Fatalf("epoch heads %v -> %v, want a new one after the unchanged old one", heads0, heads)
	}
	p1 := e.pinOf(t, "visa")
	if p1.epoch(t) != p0.epoch(t)+1 || p1.formatID == nil || p1.version != p0.version+1 {
		t.Errorf("pin %+v -> %+v, want the next version on the next epoch", p0, p1)
	}
}

// Invalid input writes nothing, a replay writes once, another tenant is refused.
// covers: putEntityTypeAccess 200 404 422
func TestMaskCouplingInvalidReplayAndCrossTenant(t *testing.T) {
	e := newMaskFmtEnv(t)
	before := e.state(t)

	// A coupled definition that is itself invalid writes no ACL version.
	bad := fmt.Sprintf(`{"rules": [%s], "masks": [%s], "definition": {"schema": 7}, "number_format": null}`, e.readRule(), e.mask("branch"))
	if rec := e.put(t, "admin-a", bad); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid definition = %d: %s", rec.Code, rec.Body)
	}
	// A format that is not in the tenant.
	nf := fmt.Sprintf(`{"rules": [%s], "masks": [%s], "definition": {"schema": %s, %s}, "number_format": %s}`,
		e.readRule(), e.mask("branch"), branchETSchema(true, true, branchEnum), etDefTail, ref("00000000-0000-4000-8000-000000000000", 1))
	wantProblem(t, e.put(t, "admin-a", nf), http.StatusUnprocessableEntity, problem.NumberFormatNotFound)
	// number_format without a definition.
	if rec := e.put(t, "admin-a", `{"rules": [], "number_format": null}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("number_format alone = %d: %s", rec.Code, rec.Body)
	}
	if after := e.state(t); after != before {
		t.Errorf("invalid input wrote: %+v -> %+v", before, after)
	}

	// An idempotent replay of a coupled publish writes once.
	body := e.coupled(e.readRule(), e.mask("branch"))
	im := e.etag(t)
	first := e.access(t, http.MethodPut, e.path, "admin-a", "same-key", im, body)
	second := e.access(t, http.MethodPut, e.path, "admin-a", "same-key", im, body)
	if first.Code != http.StatusOK || second.Code != http.StatusOK || first.Body.String() != second.Body.String() {
		t.Fatalf("replay = %d / %d: %s", first.Code, second.Code, second.Body)
	}
	if after := e.state(t); after.acl != before.acl+1 || after.versions != before.versions+1 {
		t.Errorf("replay: %+v -> %+v, want one of each", before, after)
	}

	// Another tenant's admin gets the 404 of an unknown type and writes nothing.
	mid := e.state(t)
	rec := e.access(t, http.MethodPut, e.path, "admin-b", linkKey("x"), `W/"0"`, body)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant = %d: %s", rec.Code, rec.Body)
	}
	if after := e.state(t); after != mid {
		t.Errorf("cross-tenant wrote: %+v -> %+v", mid, after)
	}
}

//go:build integration

// TICK-1514 PR 3 (S69 P17-05; ADR-017-E1 E1-6, E1-7): what an outside user
// sees of a type's definition and of a ticket's history, through the real
// handler and PostgreSQL.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
)

// getEntityType names no field the outside user may neither read nor write:
// assignee and group are gone from the schema and the fixed columns, while
// staff still see them.
//
// covers: getEntityType 200
func TestExternalEntityTypeNamesNoHiddenField(t *testing.T) {
	e, _ := newPortalEnv(t)
	outside := e.do(t, http.MethodGet, "/api/v1/entity-types/portal", "outside-a", "", "")
	if outside.Code != http.StatusOK {
		t.Fatalf("outside getEntityType = %d %s", outside.Code, outside.Body)
	}
	body := outside.Body.String()
	for _, hidden := range []string{`"assignee"`, `"group"`, `"assignee_id"`, `"assignment_group_id"`, `"backfill"`} {
		if strings.Contains(body, hidden) {
			t.Errorf("outside getEntityType names %s: %s", hidden, body)
		}
	}
	for _, shown := range []string{`"short_description"`, `"description"`, `"state"`, `"requester"`} {
		if !strings.Contains(body, shown) {
			t.Errorf("outside getEntityType lacks %s, which it may read or write", shown)
		}
	}
	staff := e.do(t, http.MethodGet, "/api/v1/entity-types/portal", "user-a", "", "")
	if !strings.Contains(staff.Body.String(), `"assignee"`) {
		t.Errorf("staff getEntityType lost the assignee: %s", staff.Body)
	}
}

type historyAnswer struct {
	Items []struct {
		ActorID    *string        `json:"actor_id"`
		ActorLabel *string        `json:"actor_label"`
		Changed    []string       `json:"changed"`
		Before     map[string]any `json:"before"`
		After      map[string]any `json:"after"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// E1-7: an outside user's history drops every entry with nothing visible
// (staff setting the assignee, or a field the caller may only write) before
// paging, so a full page is never short and has no cursor past the end; a
// staff change shows no actor id, the caller's own shows theirs; no assignee
// id appears anywhere.
//
// covers: getRecordHistory 200
func TestExternalHistoryDropsInvisibleEntriesBeforePaging(t *testing.T) {
	e, x := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xh2-own", `{"short_description": "mine"}`)
	staffID := e.a.user.PrincipalID.String()
	for i, data := range []string{
		fmt.Sprintf(`{"assignee": %q}`, staffID),
		`{"description": "staff only"}`,
		`{"short_description": "mine, edited"}`,
	} {
		if rec := e.patch(t, "user-a", "portal", own.ID, fmt.Sprintf(`W/"%d"`, i+1), `{"data": `+data+`}`); rec.Code != http.StatusOK {
			t.Fatalf("staff patch %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	read := func(q string) historyAnswer {
		t.Helper()
		rec := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID+"/history"+q, "outside-a", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("outside history %q = %d %s", q, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), staffID) {
			t.Errorf("outside history %q shows a staff id: %s", q, rec.Body)
		}
		var h historyAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	all := read("")
	if len(all.Items) != 2 {
		t.Fatalf("outside history has %d entries, want 2 (the edit and the create): %+v", len(all.Items), all.Items)
	}
	if all.Items[0].ActorID != nil {
		t.Errorf("staff edit shows actor %s, want none", *all.Items[0].ActorID)
	}
	if l := all.Items[0].ActorLabel; l == nil || *l != "Support" {
		t.Errorf("staff edit actor_label = %v, want the support name", l)
	}
	if a := all.Items[1].ActorID; a == nil || *a != x.String() {
		t.Errorf("own create actor = %v, want the caller %s", a, x)
	}
	if l := all.Items[1].ActorLabel; l != nil {
		t.Errorf("own create actor_label = %q, want null", *l)
	}
	page := read("?limit=2")
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Errorf("limit=2 gives %d entries, cursor %v: want both visible entries and no cursor", len(page.Items), page.NextCursor)
	}
	first := read("?limit=1")
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("limit=1 gives %d entries, cursor %v", len(first.Items), first.NextCursor)
	}
	if second := read("?limit=1&cursor=" + *first.NextCursor); len(second.Items) != 1 || second.NextCursor != nil {
		t.Errorf("second page gives %d entries, cursor %v: want the create and the end", len(second.Items), second.NextCursor)
	}
	staff := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID+"/history", "user-a", "", "")
	var sh historyAnswer
	_ = json.Unmarshal(staff.Body.Bytes(), &sh)
	if len(sh.Items) != 4 || !strings.Contains(staff.Body.String(), staffID) {
		t.Errorf("staff history = %d entries: staff must still see every entry and actor", len(sh.Items))
	}
}

// E1-7: an entry keeps the names of the version it was written under, so a
// field an old version mapped to the assignee stays hidden from an outside
// user after a later version renames it and reuses the name for an ordinary
// listed field (entitytypes.Store.PersonFields reads every version). A publish
// refuses that change as breaking, so version 2 is written as a stored row.
//
// covers: getRecordHistory 200
func TestExternalHistoryHidesAnOldVersionsAssignee(t *testing.T) {
	e, _ := newPortalEnv(t)
	// Version 1 of type "renamed" is "portal" with its assignee named owner.
	v1 := strings.NewReplacer(`"key": "portal"`, `"key": "renamed"`, `"PRT"`, `"RNM"`, `"assignee":`, `"owner":`).Replace(portalTypeBody())
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "xo-type", v1); rec.Code != http.StatusCreated {
		t.Fatalf("type = %d %s", rec.Code, rec.Body)
	}
	e.publishACL(t, e.a.id, "renamed", acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		authz.Rule{ID: "outside", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{e.tokens["outside-a"].PrincipalID}}})
	e.setExternalAccess(t, `{"enabled": true, "types": {"renamed": {"read": ["short_description", "state", "owner"], "write": ["short_description"]}}}`)
	own := e.mustCreateRec(t, "outside-a", "renamed", "xo-own", `{"short_description": "mine"}`)
	staffID := e.a.user.PrincipalID.String()
	if rec := e.patch(t, "user-a", "renamed", own.ID, `W/"1"`, fmt.Sprintf(`{"data": {"short_description": "taken", "owner": %q}}`, staffID)); rec.Code != http.StatusOK {
		t.Fatalf("staff patch = %d %s", rec.Code, rec.Body)
	}

	// Version 2: the assignee is "handler", and "owner" is an ordinary field.
	e.superExec(t, "SET session_replication_role = replica")
	e.superExec(t, `INSERT INTO entity_definition_versions
		SELECT (jsonb_populate_record(v, jsonb_build_object('id', gen_random_uuid(), 'version', 2, 'compat', 'compatible',
			'fixed_columns', v.fixed_columns - 'owner' || '{"handler": "assignee_id"}'::jsonb))).*
		FROM entity_definition_versions v JOIN entity_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
		WHERE d.tenant_id = $1 AND d.key = 'renamed'`, e.a.id)
	e.superExec(t, `UPDATE entity_definition_versions v SET
			schema = replace(v.schema::text, '"owner":', '"handler": {"type": "string", "format": "uuid"}, "owner":')::json,
			schema_sha256 = sha256(convert_to(replace(v.schema::text, '"owner":', '"handler": {"type": "string", "format": "uuid"}, "owner":'), 'UTF8'))
		FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = 'renamed' AND v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = 2`, e.a.id)
	e.superExec(t, "UPDATE entity_definitions SET current_version = 2 WHERE tenant_id = $1 AND key = 'renamed'", e.a.id)
	e.superExec(t, "RESET session_replication_role")

	path := "/api/v1/records/renamed/" + own.ID + "/history"
	if staff := e.do(t, http.MethodGet, path, "user-a", "", ""); staff.Code != http.StatusOK || !strings.Contains(staff.Body.String(), `"owner":"`+staffID) {
		t.Fatalf("staff history = %d %s: the old entry must hold the assignee as owner", staff.Code, staff.Body)
	}
	outside := e.do(t, http.MethodGet, path, "outside-a", "", "")
	if outside.Code != http.StatusOK || !strings.Contains(outside.Body.String(), `"taken"`) {
		t.Fatalf("outside history = %d %s: the staff edit must show its visible field", outside.Code, outside.Body)
	}
	if strings.Contains(outside.Body.String(), staffID) || strings.Contains(outside.Body.String(), `owner`) {
		t.Errorf("outside history shows the old version's assignee: %s", outside.Body)
	}
	// The type itself is version 2 now, where owner is a listed field.
	typ := e.do(t, http.MethodGet, "/api/v1/entity-types/renamed", "outside-a", "", "")
	if b := typ.Body.String(); typ.Code != http.StatusOK || !strings.Contains(b, `"owner"`) || strings.Contains(b, `"handler"`) {
		t.Errorf("outside getEntityType = %d %s, want version 2 with owner and without handler", typ.Code, b)
	}
}

type commentAnswer struct {
	AuthorID    *string `json:"author_id"`
	AuthorLabel *string `json:"author_label"`
	Body        string  `json:"body"`
}

// E1-7: an outside user sees a staff reply with no author id, labelled with
// the tenant's display name (or "Support" when it has none), and their own
// reply with their id and no label; staff see every id and no label.
//
// covers: listRecordComments 200
// covers: addRecordComment 201
func TestExternalCommentsHideStaffIdentity(t *testing.T) {
	e, x := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xc-own", `{"short_description": "mine"}`)
	staffID := e.a.user.PrincipalID.String()
	path := "/api/v1/records/portal/" + own.ID + "/comments"
	if rec := e.do(t, http.MethodPost, path, "user-a", "xc-staff", `{"visibility": "public", "body": "from support"}`); rec.Code != http.StatusCreated {
		t.Fatalf("staff comment = %d %s", rec.Code, rec.Body)
	}
	mine := e.do(t, http.MethodPost, path, "outside-a", "xc-mine", `{"visibility": "public", "body": "from me"}`)
	if mine.Code != http.StatusCreated {
		t.Fatalf("outside comment = %d %s", mine.Code, mine.Body)
	}
	var created commentAnswer
	if err := json.Unmarshal(mine.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.AuthorID == nil || *created.AuthorID != x.String() || created.AuthorLabel != nil {
		t.Errorf("own new comment = id %v label %v, want the caller and no label", created.AuthorID, created.AuthorLabel)
	}
	list := func(token string) (map[string]commentAnswer, string) {
		t.Helper()
		rec := e.do(t, http.MethodGet, path, token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s comments = %d %s", token, rec.Code, rec.Body)
		}
		var page struct {
			Items []commentAnswer `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		by := map[string]commentAnswer{}
		for _, c := range page.Items {
			by[c.Body] = c
		}
		return by, rec.Body.String()
	}
	name := "Acme Help"
	for _, tc := range []struct {
		display *string
		want    string
	}{{nil, "Support"}, {&name, name}} {
		execTenant(t, e.super, platformtest.Update, e.a.id, "UPDATE tenants SET display_name = $2 WHERE id = $1", e.a.id, tc.display)
		by, body := list("outside-a")
		if strings.Contains(body, staffID) {
			t.Errorf("outside comments show a staff id: %s", body)
		}
		if s := by["from support"]; s.AuthorID != nil || s.AuthorLabel == nil || *s.AuthorLabel != tc.want {
			t.Errorf("display %v: staff reply = id %v label %v, want no id and %q", tc.display, s.AuthorID, s.AuthorLabel, tc.want)
		}
		if m := by["from me"]; m.AuthorID == nil || *m.AuthorID != x.String() || m.AuthorLabel != nil {
			t.Errorf("own reply = id %v label %v, want the caller and no label", m.AuthorID, m.AuthorLabel)
		}
	}
	by, _ := list("user-a")
	if s := by["from support"]; s.AuthorID == nil || *s.AuthorID != staffID || s.AuthorLabel != nil {
		t.Errorf("staff view of its reply = id %v label %v, want the id and no label", s.AuthorID, s.AuthorLabel)
	}
}

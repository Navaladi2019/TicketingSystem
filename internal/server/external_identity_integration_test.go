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
		ActorID *string        `json:"actor_id"`
		Changed []string       `json:"changed"`
		Before  map[string]any `json:"before"`
		After   map[string]any `json:"after"`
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
	if a := all.Items[1].ActorID; a == nil || *a != x.String() {
		t.Errorf("own create actor = %v, want the caller %s", a, x)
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

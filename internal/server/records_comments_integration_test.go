//go:build integration

// S12 (TICK-905): the comment and link routes through the real handler. A
// requester sees public comments, never work notes, in the list and in the
// record history; every refusal on the record is the missing record's 404.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// commentEnv is the record world of the S12 tests: tenant A's admin is the
// agent (read, write, internal), user-a is the requester of the ticket and
// may only read it.
func newCommentEnv(t *testing.T) *etEnv { return newCommentEnvWith(t) }

// newCommentEnvWith is newCommentEnv with extra handler options.
func newCommentEnvWith(t *testing.T, extra ...server.Option) *etEnv {
	t.Helper()
	e := newRecEnvWith(t, extra...)
	e.publishACL(t, e.a.id, "ticket",
		authz.Rule{ID: "agent", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}},
		authz.Rule{ID: "requester", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}},
	)
	e.publishACL(t, e.a.id, "change", authz.Rule{ID: "agent", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}})
	return e
}

func (e *etEnv) addComment(t *testing.T, token, entity, id, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	if key == "" {
		key = "comment-" + uuid.NewString()
	}
	return e.do(t, http.MethodPost, "/api/v1/records/"+entity+"/"+id+"/comments", token, key, body)
}

func (e *etEnv) addLink(t *testing.T, token, entity, id, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	if key == "" {
		key = "link-" + uuid.NewString()
	}
	return e.do(t, http.MethodPost, "/api/v1/records/"+entity+"/"+id+"/links", token, key, body)
}

type commentPage struct {
	Items []struct {
		ID, Visibility, Body string
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (e *etEnv) comments(t *testing.T, token, id, query string) commentPage {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+id+"/comments"+query, token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list comments = %d: %s", rec.Code, rec.Body)
	}
	var p commentPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *etEnv) commentRows(t *testing.T, id string) int {
	t.Helper()
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2", e.a.id, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// covers: addRecordComment 201 403 404 422
func TestAddCommentVisibilityAndRefusals(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-1", `{"short_description": "s"}`)
	pub := `{"visibility": "public", "body": "hello"}`
	note := `{"visibility": "internal", "body": "work note"}`

	if rec := e.addComment(t, "admin-a", "ticket", r.ID, "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("public comment as agent = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.addComment(t, "user-a", "ticket", r.ID, "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("public comment as requester = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.addComment(t, "admin-a", "ticket", r.ID, "", note); rec.Code != http.StatusCreated {
		t.Fatalf("work note as agent = %d: %s", rec.Code, rec.Body)
	}
	rows := e.commentRows(t, r.ID)
	if rec := e.addComment(t, "user-a", "ticket", r.ID, "", note); rec.Code != http.StatusForbidden || patchProblemCode(t, rec) != "forbidden" {
		t.Errorf("work note as requester = %d: %s, want 403 forbidden", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{
		"empty body": `{"visibility": "public", "body": ""}`, "unknown visibility": `{"visibility": "secret", "body": "x"}`,
		"body too long": `{"visibility": "public", "body": "` + strings.Repeat("x", 65537) + `"}`,
	} {
		if rec := e.addComment(t, "admin-a", "ticket", r.ID, "", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d: %s, want 422", name, rec.Code, rec.Body)
		}
	}
	if got := e.commentRows(t, r.ID); got != rows {
		t.Errorf("comments = %d, want %d: a refused request wrote", got, rows)
	}

	// 404: unknown id, another tenant's id and an unreadable one: one body.
	other := e.mustCreateRec(t, "admin-b", "incident", "cm-b", `{"short_description": "b"}`)
	want := e.addComment(t, "admin-a", "ticket", uuid.Must(uuid.NewV7()).String(), "", pub)
	if want.Code != http.StatusNotFound {
		t.Fatalf("unknown id = %d: %s", want.Code, want.Body)
	}
	sameResponse(t, "another tenant's id", e.addComment(t, "admin-a", "ticket", other.ID, "", pub), want)
	sameResponse(t, "another tenant's id, own type", e.addComment(t, "admin-a", "incident", other.ID, "", pub), e.addComment(t, "admin-a", "nosuchtype", other.ID, "", pub))
	e.publishACL(t, e.a.id, "ticket", authz.Rule{ID: "agent", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}})
	sameResponse(t, "an unreadable id", e.addComment(t, "user-a", "ticket", r.ID, "", pub), want)
}

// covers: addRecordComment 201
func TestAddCommentReplayWritesOnce(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-r", `{"short_description": "s"}`)
	body := `{"visibility": "public", "body": "once"}`
	first := e.addComment(t, "admin-a", "ticket", r.ID, "same-key", body)
	second := e.addComment(t, "admin-a", "ticket", r.ID, "same-key", body)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated || first.Body.String() != second.Body.String() {
		t.Fatalf("replay = %d %s; first %d %s", second.Code, second.Body, first.Code, first.Body)
	}
	if got := e.commentRows(t, r.ID); got != 1 {
		t.Errorf("comments = %d, want 1", got)
	}
	var v int64
	if err := e.super.QueryRow(t.Context(), "SELECT version FROM records WHERE id = $1", r.ID).Scan(&v); err != nil || v != 1 {
		t.Errorf("record version = %d, %v; want 1 (a comment does not change the record)", v, err)
	}
}

// covers: listRecordComments 200 404
func TestListCommentsHidesWorkNotesFromTheRequester(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-l", `{"short_description": "s"}`)
	for i := range 5 {
		vis := "public"
		if i%2 == 1 {
			vis = "internal"
		}
		if rec := e.addComment(t, "admin-a", "ticket", r.ID, "", fmt.Sprintf(`{"visibility": %q, "body": "c%d"}`, vis, i)); rec.Code != http.StatusCreated {
			t.Fatalf("seed comment %d = %d: %s", i, rec.Code, rec.Body)
		}
	}
	req := e.comments(t, "user-a", r.ID, "")
	if len(req.Items) != 3 {
		t.Fatalf("requester's list = %+v, want the 3 public comments", req.Items)
	}
	for _, c := range req.Items {
		if c.Visibility != "public" {
			t.Errorf("requester sees a %s comment", c.Visibility)
		}
	}
	// The agent sees all five, oldest first, across cursor pages.
	var bodies []string
	query := "?limit=2"
	for range 5 {
		page := e.comments(t, "admin-a", r.ID, query)
		for _, c := range page.Items {
			bodies = append(bodies, c.Body)
		}
		if page.NextCursor == nil {
			break
		}
		query = "?limit=2&cursor=" + *page.NextCursor
	}
	if strings.Join(bodies, ",") != "c0,c1,c2,c3,c4" {
		t.Errorf("agent's pages = %v, want c0..c4 oldest first", bodies)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+uuid.Must(uuid.NewV7()).String()+"/comments", "admin-a", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown record = %d, want 404", rec.Code)
	}
}

// covers: getRecordHistory 200
func TestHistoryHidesWorkNoteEntriesFromTheRequester(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-h", `{"short_description": "s"}`)
	e.addComment(t, "admin-a", "ticket", r.ID, "", `{"visibility": "public", "body": "visible"}`)
	e.addComment(t, "admin-a", "ticket", r.ID, "", `{"visibility": "internal", "body": "secret note"}`)
	history := func(token string) (subjects []string, raw string) {
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+r.ID+"/history", token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("history as %s = %d: %s", token, rec.Code, rec.Body)
		}
		var page struct {
			Items []struct {
				Subject string `json:"subject"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			subjects = append(subjects, it.Subject)
		}
		return subjects, rec.Body.String()
	}
	subs, raw := history("user-a")
	if strings.Contains(raw, "secret note") || len(subs) != 2 {
		t.Errorf("requester's history = %v %s, want the record's create and the public comment only", subs, raw)
	}
	subs, raw = history("admin-a")
	if !strings.Contains(raw, "secret note") || len(subs) != 3 {
		t.Errorf("agent's history = %v %s, want the create and both comments", subs, raw)
	}
}

// covers: addRecordLink 201 403 404 409 422
// covers: listRecordLinks 200 404
func TestLinks(t *testing.T) {
	e := newCommentEnv(t)
	a := e.mustCreateRec(t, "admin-a", "ticket", "ln-a", `{"short_description": "a"}`)
	b := e.mustCreateRec(t, "admin-a", "ticket", "ln-b", `{"short_description": "b"}`)
	link := func(token, entity, id, targetEntity, target string) *httptest.ResponseRecorder {
		return e.addLink(t, token, entity, id, "", fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, targetEntity, target))
	}
	if rec := link("admin-a", "ticket", a.ID, "ticket", b.ID); rec.Code != http.StatusCreated {
		t.Fatalf("link = %d: %s", rec.Code, rec.Body)
	}
	if rec := link("admin-a", "ticket", b.ID, "ticket", a.ID); rec.Code != http.StatusConflict || patchProblemCode(t, rec) != "link_exists" {
		t.Errorf("reverse duplicate = %d: %s, want 409 link_exists", rec.Code, rec.Body)
	}
	if rec := link("admin-a", "ticket", a.ID, "ticket", a.ID); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("self link = %d: %s, want 422", rec.Code, rec.Body)
	}
	if rec := e.addLink(t, "admin-a", "ticket", a.ID, "", fmt.Sprintf(`{"target_entity": "ticket", "target_id": %q, "link_type": "blocks"}`, b.ID)); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown link type = %d: %s, want 422", rec.Code, rec.Body)
	}
	// Missing, another tenant's and unreadable targets: one body.
	other := e.mustCreateRec(t, "admin-b", "incident", "ln-o", `{"short_description": "o"}`)
	hidden := e.mustCreateRec(t, "admin-a", "change", "ln-h", `{"short_description": "h"}`)
	missing := link("admin-a", "ticket", a.ID, "ticket", uuid.Must(uuid.NewV7()).String())
	if missing.Code != http.StatusUnprocessableEntity || patchProblemCode(t, missing) != "link_target_not_found" {
		t.Fatalf("missing target = %d: %s, want 422 link_target_not_found", missing.Code, missing.Body)
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"another tenant's target": link("admin-a", "ticket", a.ID, "incident", other.ID),
		"an unreadable target":    link("user-a", "ticket", a.ID, "change", hidden.ID),
	} {
		if rec.Code == http.StatusCreated {
			t.Errorf("%s = 201", name)
		}
	}
	if rec := link("admin-a", "ticket", a.ID, "change", hidden.ID); rec.Code != http.StatusCreated {
		t.Fatalf("link to a change = %d: %s", rec.Code, rec.Body)
	}
	// Without write on the source: the requester only reads it.
	if rec := link("user-a", "ticket", a.ID, "ticket", b.ID); rec.Code != http.StatusForbidden {
		t.Errorf("link without write = %d: %s, want 403", rec.Code, rec.Body)
	}
	if rec := link("admin-a", "ticket", uuid.Must(uuid.NewV7()).String(), "ticket", b.ID); rec.Code != http.StatusNotFound {
		t.Errorf("unknown source = %d, want 404", rec.Code)
	}

	// Both ends show the link; the requester, who cannot read the change,
	// sees only the ticket link.
	list := func(token, id string) []string {
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+id+"/links", token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list links = %d: %s", rec.Code, rec.Body)
		}
		var p struct {
			Items []struct {
				Other struct{ ID string } `json:"other"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, it := range p.Items {
			ids = append(ids, it.Other.ID)
		}
		return ids
	}
	if got := list("admin-a", b.ID); len(got) != 1 || got[0] != a.ID {
		t.Errorf("links of B = %v, want [A]", got)
	}
	if got := list("admin-a", a.ID); len(got) != 2 {
		t.Errorf("links of A = %v, want B and the change", got)
	}
	if got := list("user-a", a.ID); len(got) != 1 || got[0] != b.ID {
		t.Errorf("requester's links of A = %v, want [B] only", got)
	}
}

// covers: addRecordComment 400 401 409
// covers: listRecordComments 400 401
// covers: addRecordLink 400 401
// covers: listRecordLinks 401
func TestCommentRoutesRefuseAnonymousAndMalformedCalls(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-x", `{"short_description": "s"}`)
	base := "/api/v1/records/ticket/" + r.ID
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, base + "/comments"}, {http.MethodGet, base + "/comments"},
		{http.MethodPost, base + "/links"}, {http.MethodGet, base + "/links"},
	} {
		if rec := e.do(t, c.method, c.path, "", "k", `{}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token = %d, want 401", c.method, c.path, rec.Code)
		}
	}
	// A body that misses the contract is the validator's 400, before any write.
	if rec := e.do(t, http.MethodPost, base+"/comments", "admin-a", "bad-1", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("comment with no members = %d: %s, want 400", rec.Code, rec.Body)
	}
	if rec := e.do(t, http.MethodPost, base+"/links", "admin-a", "bad-2", `{"link_type": "relates_to"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("link with no target = %d: %s, want 400", rec.Code, rec.Body)
	}
	if rec := e.do(t, http.MethodGet, base+"/comments?limit=0", "admin-a", "", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("limit 0 = %d: %s, want 400", rec.Code, rec.Body)
	}
	if rec := e.do(t, http.MethodGet, base+"/comments?cursor=garbage", "admin-a", "", ""); rec.Code != http.StatusBadRequest || patchProblemCode(t, rec) != "invalid_cursor" {
		t.Errorf("garbage cursor = %d: %s, want 400 invalid_cursor", rec.Code, rec.Body)
	}
	// The same key with another body is 409 idempotency_key_reuse, and writes nothing.
	if rec := e.addComment(t, "admin-a", "ticket", r.ID, "reuse", `{"visibility": "public", "body": "one"}`); rec.Code != http.StatusCreated {
		t.Fatalf("first = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.addComment(t, "admin-a", "ticket", r.ID, "reuse", `{"visibility": "public", "body": "two"}`); rec.Code != http.StatusConflict {
		t.Errorf("key reuse = %d: %s, want 409", rec.Code, rec.Body)
	}
	if got := e.commentRows(t, r.ID); got != 1 {
		t.Errorf("comments = %d, want 1", got)
	}
}

// covers: addRecordComment 404
// covers: listRecordComments 404
// covers: addRecordLink 422
// covers: getRecordHistory 200
func TestCommentRoutesRefuseIdsAndTypesThatCannotMatch(t *testing.T) {
	e := newCommentEnv(t)
	r := e.mustCreateRec(t, "admin-a", "ticket", "cm-y", `{"short_description": "s"}`)
	other := e.mustCreateRec(t, "admin-a", "change", "cm-y2", `{"short_description": "c"}`)
	want := e.addComment(t, "admin-a", "ticket", uuid.Must(uuid.NewV7()).String(), "", `{"visibility": "public", "body": "x"}`)
	// A malformed id, an id of another type and a type that cannot exist are the one 404.
	for name, path := range map[string]string{
		"comments, malformed id": "/api/v1/records/ticket/not-a-uuid/comments",
		"comments, wrong type":   "/api/v1/records/ticket/" + other.ID + "/comments",
		"links, malformed id":    "/api/v1/records/ticket/not-a-uuid/links",
		"links, wrong type":      "/api/v1/records/ticket/" + other.ID + "/links",
		"comments, impossible":   "/api/v1/records/" + strings.Repeat("x", 300) + "/" + r.ID + "/comments",
		"links, impossible":      "/api/v1/records/" + strings.Repeat("x", 300) + "/" + r.ID + "/links",
	} {
		if rec := e.do(t, http.MethodGet, path, "admin-a", "", ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", name, rec.Code)
		}
	}
	for name, path := range map[string]string{
		"comment, malformed id": "/api/v1/records/ticket/not-a-uuid/comments",
		"comment, wrong type":   "/api/v1/records/ticket/" + other.ID + "/comments",
		"link, malformed id":    "/api/v1/records/ticket/not-a-uuid/links",
		"link, wrong type":      "/api/v1/records/ticket/" + other.ID + "/links",
	} {
		body := `{"visibility": "public", "body": "x"}`
		if strings.HasSuffix(path, "/links") {
			body = `{"target_entity": "ticket", "target_id": "` + r.ID + `", "link_type": "relates_to"}`
		}
		// A plain key: spaces and commas in a header value are not one key.
		key := "bad-" + strings.NewReplacer(" ", "-", ",", "").Replace(name)
		sameResponse(t, name, e.do(t, http.MethodPost, path, "admin-a", key, body), want)
	}
	// A target id that is not a UUID is a target that does not exist.
	rec := e.addLink(t, "admin-a", "ticket", r.ID, "", `{"target_entity": "ticket", "target_id": "nope", "link_type": "relates_to"}`)
	if rec.Code != http.StatusUnprocessableEntity || patchProblemCode(t, rec) != "link_target_not_found" {
		t.Errorf("target id nope = %d: %s, want 422 link_target_not_found", rec.Code, rec.Body)
	}
	// A cursor of one record's comments does not decode on another's.
	r2 := e.mustCreateRec(t, "admin-a", "ticket", "cm-y3", `{"short_description": "s2"}`)
	for i := range 3 {
		e.addComment(t, "admin-a", "ticket", r.ID, "", fmt.Sprintf(`{"visibility": "public", "body": "c%d"}`, i))
	}
	page := e.comments(t, "admin-a", r.ID, "?limit=1")
	if page.NextCursor == nil {
		t.Fatal("no next cursor on a page of one of three")
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+r2.ID+"/comments?cursor="+*page.NextCursor, "admin-a", "", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("cursor of another record = %d, want 400", rec.Code)
	}
	// A link shows in the history of the agent and of the requester.
	e.addLink(t, "admin-a", "ticket", r.ID, "", `{"target_entity": "ticket", "target_id": "`+r2.ID+`", "link_type": "relates_to"}`)
	for _, token := range []string{"admin-a", "user-a"} {
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+r.ID+"/history", token, "", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"record_link"`) {
			t.Errorf("history as %s = %d: %s, want the link entry", token, rec.Code, rec.Body)
		}
	}
}

// covers: addRecordLink 422
// covers: listRecordComments 400
func TestAnUnreadableTargetInTheCallersOwnTenantIsTheMissingTarget(t *testing.T) {
	e := newCommentEnv(t)
	// user-a may now write tickets, but never reads a change.
	e.publishACL(t, e.a.id, "ticket",
		authz.Rule{ID: "agent", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}},
		authz.Rule{ID: "writer", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}},
	)
	src := e.mustCreateRec(t, "admin-a", "ticket", "ut-1", `{"short_description": "s"}`)
	hidden := e.mustCreateRec(t, "admin-a", "change", "ut-2", `{"short_description": "h"}`)
	if rec := e.do(t, http.MethodGet, "/api/v1/records/change/"+hidden.ID, "user-a", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("control: user-a reading the change = %d, want 404", rec.Code)
	}
	body := func(entity, id string) string {
		return fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, entity, id)
	}
	strip := func(rec *httptest.ResponseRecorder) string {
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "instance")
		out, _ := json.Marshal(m)
		return fmt.Sprintf("%d %s", rec.Code, out)
	}
	missing := e.addLink(t, "user-a", "ticket", src.ID, "", body("change", uuid.Must(uuid.NewV7()).String()))
	unreadable := e.addLink(t, "user-a", "ticket", src.ID, "", body("change", hidden.ID))
	if missing.Code != http.StatusUnprocessableEntity || patchProblemCode(t, missing) != "link_target_not_found" {
		t.Fatalf("control: a missing target = %d: %s, want 422 link_target_not_found", missing.Code, missing.Body)
	}
	if strip(unreadable) != strip(missing) {
		t.Errorf("an unreadable target = %s, want the missing target's %s", strip(unreadable), strip(missing))
	}
	// The same call by the agent, who reads the change, links it.
	if rec := e.addLink(t, "admin-a", "ticket", src.ID, "", body("change", hidden.ID)); rec.Code != http.StatusCreated {
		t.Errorf("control: the agent linking the change = %d: %s, want 201", rec.Code, rec.Body)
	}
	// A cursor that is not a cursor at all.
	if rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+src.ID+"/comments?cursor=%21%21%21", "admin-a", "", ""); rec.Code != http.StatusBadRequest || patchProblemCode(t, rec) != "invalid_cursor" {
		t.Errorf("garbage cursor = %d: %s, want 400 invalid_cursor", rec.Code, rec.Body)
	}
}

// A links read says when it is cut short, and only links the caller may read
// count toward the cap: links to unreadable records neither fill it nor set
// the flag (TICK-1243; the S12 isolation property, TICK-906).
//
// covers: listRecordLinks 200
func TestLinksSayWhenTheyAreCutShort(t *testing.T) {
	const limit = 3
	e := newCommentEnvWith(t, server.WithLinkCap(limit))
	linkTo := func(from, entity, to string) {
		t.Helper()
		body := fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, entity, to)
		if rec := e.addLink(t, "admin-a", "ticket", from, "", body); rec.Code != http.StatusCreated {
			t.Fatalf("link = %d: %s", rec.Code, rec.Body)
		}
	}
	list := func(token, id string) (n int, truncated bool) {
		t.Helper()
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+id+"/links", token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list links = %d: %s", rec.Code, rec.Body)
		}
		var p struct {
			Items     []json.RawMessage `json:"items"`
			Truncated *bool             `json:"truncated"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Truncated == nil {
			t.Fatalf("body %s: %v, want a truncated flag", rec.Body, err)
		}
		return len(p.Items), *p.Truncated
	}
	over := e.mustCreateRec(t, "admin-a", "ticket", "cap-over", `{"short_description": "o"}`)
	exact := e.mustCreateRec(t, "admin-a", "ticket", "cap-exact", `{"short_description": "e"}`)
	for i := range limit + 1 {
		linkTo(over.ID, "ticket", e.mustCreateRec(t, "admin-a", "ticket", fmt.Sprintf("cap-o%d", i), `{"short_description": "x"}`).ID)
	}
	for i := range limit {
		linkTo(exact.ID, "ticket", e.mustCreateRec(t, "admin-a", "ticket", fmt.Sprintf("cap-e%d", i), `{"short_description": "x"}`).ID)
	}
	// Five links the requester cannot read: more than the cap, invisible.
	for i := range 5 {
		linkTo(exact.ID, "change", e.mustCreateRec(t, "admin-a", "change", fmt.Sprintf("cap-h%d", i), `{"short_description": "h"}`).ID)
	}

	if n, cut := list("admin-a", over.ID); n != limit || !cut {
		t.Errorf("over the cap: %d links, truncated=%v, want %d and true", n, cut, limit)
	}
	if n, cut := list("user-a", exact.ID); n != limit || cut {
		t.Errorf("requester at the cap with hidden links: %d links, truncated=%v, want %d and false (hidden links must not count)", n, cut, limit)
	}
	if n, cut := list("admin-a", exact.ID); n != limit || !cut {
		t.Errorf("agent over the cap: %d links, truncated=%v, want %d and true", n, cut, limit)
	}
}

// A history never drops a comment or link entry quietly: when the record has
// more entries the caller may see than the cap, it is the 422 history_too_long;
// entries the caller may not see do not count (TICK-1243).
//
// covers: getRecordHistory 200 422
func TestHistoryRefusesRatherThanDroppingCommentsAndLinks(t *testing.T) {
	const limit = 4
	e := newCommentEnvWith(t, server.WithHistoryCap(limit, nil))
	history := func(token, id string) *httptest.ResponseRecorder {
		return e.do(t, http.MethodGet, "/api/v1/records/ticket/"+id+"/history", token, "", "")
	}
	// A record at the cap: its create and three comments.
	atCap := e.mustCreateRec(t, "admin-a", "ticket", "hc-at", `{"short_description": "a"}`)
	for range limit - 1 {
		e.addComment(t, "admin-a", "ticket", atCap.ID, "", `{"visibility": "public", "body": "c"}`)
	}
	if rec := history("admin-a", atCap.ID); rec.Code != http.StatusOK {
		t.Errorf("history at the cap = %d: %s, want 200", rec.Code, rec.Body)
	}
	// Over the cap by comments.
	e.addComment(t, "admin-a", "ticket", atCap.ID, "", `{"visibility": "internal", "body": "note"}`)
	if rec := history("admin-a", atCap.ID); rec.Code != http.StatusUnprocessableEntity || patchProblemCode(t, rec) != "history_too_long" {
		t.Errorf("agent's history over the cap = %d: %s, want 422 history_too_long", rec.Code, rec.Body)
	}
	// The requester cannot see the work note: three public comments and the
	// create are within the cap.
	if rec := history("user-a", atCap.ID); rec.Code != http.StatusOK {
		t.Errorf("requester's history = %d: %s, want 200 (the work note does not count)", rec.Code, rec.Body)
	}
	// Over the cap by links.
	byLinks := e.mustCreateRec(t, "admin-a", "ticket", "hc-links", `{"short_description": "l"}`)
	for i := range limit {
		other := e.mustCreateRec(t, "admin-a", "ticket", fmt.Sprintf("hc-l%d", i), `{"short_description": "x"}`)
		body := fmt.Sprintf(`{"target_entity": "ticket", "target_id": %q, "link_type": "relates_to"}`, other.ID)
		if rec := e.addLink(t, "admin-a", "ticket", byLinks.ID, "", body); rec.Code != http.StatusCreated {
			t.Fatalf("link = %d: %s", rec.Code, rec.Body)
		}
	}
	if rec := history("admin-a", byLinks.ID); rec.Code != http.StatusUnprocessableEntity || patchProblemCode(t, rec) != "history_too_long" {
		t.Errorf("history over the cap by links = %d: %s, want 422 history_too_long", rec.Code, rec.Body)
	}
}

// A links read keeps paging past pages that hold only links the caller cannot
// read, and still reports the right truncated value (TICK-1243).
//
// covers: listRecordLinks 200
func TestLinksPagePastUnreadableLinks(t *testing.T) {
	const limit = 3
	e := newCommentEnvWith(t, server.WithLinkCap(limit), server.WithLinkPageSize(2))
	linkTo := func(from, entity, to string) {
		t.Helper()
		body := fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, entity, to)
		if rec := e.addLink(t, "admin-a", "ticket", from, "", body); rec.Code != http.StatusCreated {
			t.Fatalf("link = %d: %s", rec.Code, rec.Body)
		}
	}
	list := func(token, id string) (ids []string, truncated bool) {
		t.Helper()
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+id+"/links", token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list links = %d: %s", rec.Code, rec.Body)
		}
		var p struct {
			Items []struct {
				Other struct{ ID string } `json:"other"`
			} `json:"items"`
			Truncated bool `json:"truncated"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		for _, it := range p.Items {
			ids = append(ids, it.Other.ID)
		}
		return ids, p.Truncated
	}
	// Five links the requester cannot read come first (older), so the first
	// two pages of two hold nothing it may see; the readable ones follow.
	build := func(name string, readable int) (string, []string) {
		src := e.mustCreateRec(t, "admin-a", "ticket", name, `{"short_description": "s"}`)
		for i := range 5 {
			linkTo(src.ID, "change", e.mustCreateRec(t, "admin-a", "change", fmt.Sprintf("%s-h%d", name, i), `{"short_description": "h"}`).ID)
		}
		var want []string
		for i := range readable {
			o := e.mustCreateRec(t, "admin-a", "ticket", fmt.Sprintf("%s-r%d", name, i), `{"short_description": "r"}`)
			linkTo(src.ID, "ticket", o.ID)
			want = append(want, o.ID)
		}
		return src.ID, want
	}
	over, wantOver := build("pg-over", limit+1)
	got, cut := list("user-a", over)
	if !cut || len(got) != limit || fmt.Sprint(got) != fmt.Sprint(wantOver[:limit]) {
		t.Errorf("over the cap: %v truncated=%v, want the oldest %d readable links and true", got, cut, limit)
	}
	under, wantUnder := build("pg-under", 2)
	got, cut = list("user-a", under)
	if cut || fmt.Sprint(got) != fmt.Sprint(wantUnder) {
		t.Errorf("under the cap: %v truncated=%v, want the 2 readable links and false", got, cut)
	}
}

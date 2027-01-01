//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The board (TICK-1969, ADR-024 D8, ADR-024-E4 E4-6 and E4-7), on the runs of
// newRunEnv.

// decideSteps waits before a choice that reads note.
const decideSteps = `{"key": "a", "type": "timer", "duration": "PT1H", "next": "pick"},
  {"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "late", "else": "z"},
  {"key": "late", "type": "timer", "duration": "PT1H", "next": "z"},
  {"key": "z", "type": "end"}`

type boardCount struct {
	Count  *int `json:"count"`
	NotAll bool `json:"not_all_counted"`
}

// String is the number, "many" if not every run was counted, or "null".
func (c *boardCount) String() string {
	switch {
	case c == nil:
		return "null"
	case c.NotAll && c.Count == nil:
		return "many"
	case c.NotAll || c.Count == nil:
		return "count and not_all_counted disagree"
	}
	return fmt.Sprint(*c.Count)
}

type boardBody struct {
	Workflow struct {
		Key            string  `json:"key"`
		Name           *string `json:"name"`
		CurrentVersion int     `json:"current_version"`
	} `json:"workflow"`
	Failed *boardCount `json:"failed"`
	Steps  []struct {
		ID        uuid.UUID   `json:"id"`
		Key       string      `json:"key"`
		Label     *string     `json:"label"`
		InCurrent bool        `json:"in_current_version"`
		Version   int         `json:"version"`
		Runs      *boardCount `json:"runs"`
	} `json:"steps"`
	Hidden *boardCount `json:"hidden"`
}

// String is "failed 3 | a 0, wait 2, old@1 1 | hidden null": a step that isn't
// in the current version has its version.
func (b boardBody) String() string {
	var steps []string
	for _, s := range b.Steps {
		name := s.Key
		if !s.InCurrent {
			name += fmt.Sprintf("@%d", s.Version)
		}
		steps = append(steps, name+" "+s.Runs.String())
	}
	return "failed " + b.Failed.String() + " | " + strings.Join(steps, ", ") + " | hidden " + b.Hidden.String()
}

type boardCard struct {
	ID     uuid.UUID `json:"id"`
	Record struct {
		Entity, ID, Number string
		Title              *string
	} `json:"record"`
	State     string     `json:"state"`
	Attention bool       `json:"needs_attention"`
	Since     *time.Time `json:"since"`
	EndedAt   *time.Time `json:"ended_at"`
	Failure   *struct {
		Code  string  `json:"code"`
		Step  string  `json:"step"`
		Label *string `json:"label"`
		Exact bool    `json:"exact"`
	} `json:"failure"`
}

func boardPath(key, query string) string { return wfPath + "/" + key + "/board" + query }

func (e *runEnv) boardOf(t *testing.T, token, key, query string) boardBody {
	t.Helper()
	b := decodeInto[boardBody](t, e.do(t, http.MethodGet, boardPath(key, query), token, "", ""), http.StatusOK)
	if b.Steps == nil || b.Failed == nil {
		t.Fatalf("the board has no steps or no failed: %+v", b)
	}
	return b
}

func (e *runEnv) wantBoard(t *testing.T, name, token, key, query, want string) {
	t.Helper()
	if got := e.boardOf(t, token, key, query).String(); got != want {
		t.Errorf("%s (%s):\n%s\nwant\n%s", name, token, got, want)
	}
}

// cards reads every page of the entry, limit cards at a time, and fails on a
// short page before the last or a cursor after it.
func (e *runEnv) cards(t *testing.T, token, key, query string, limit int) []boardCard {
	t.Helper()
	var out []boardCard
	next := ""
	for {
		q := fmt.Sprintf("?%s&limit=%d", query, limit)
		if next != "" {
			q += "&cursor=" + url.QueryEscape(next)
		}
		p := decodeInto[wfPage[boardCard]](t, e.do(t, http.MethodGet, boardPath(key, q), token, "", ""), http.StatusOK)
		if p.Items == nil || (len(p.Items) < limit && p.NextCursor != nil) || (next != "" && len(p.Items) == 0) {
			t.Fatalf("%s: a page of %d with limit %d, cursor %v", query, len(p.Items), limit, p.NextCursor)
		}
		out = append(out, p.Items...)
		if p.NextCursor == nil {
			break
		}
		next = *p.NextCursor
	}
	if !slices.IsSortedFunc(out, func(a, b boardCard) int { return strings.Compare(a.ID.String(), b.ID.String()) }) {
		t.Errorf("%s: the cards aren't in the order of their ids", query)
	}
	return out
}

func cardIDs(cards []boardCard) []uuid.UUID {
	out := make([]uuid.UUID, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

func sorted(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	return ids
}

// many adds n runs like the one r describes.
func (e *runEnv) many(t *testing.T, n int, r runRow) {
	t.Helper()
	id := e.run(t, r)
	if _, err := e.super.Exec(t.Context(), `
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome,
    failed_step_id, failure_code, wait_until, starter_version_ids, starter_step_ids, retry_of, write_key_run_id, start_step_id)
SELECT tenant_id, gen_random_uuid(), record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome,
    failed_step_id, failure_code, wait_until, starter_version_ids, starter_step_ids, CASE WHEN retry_of IS NOT NULL THEN gen_random_uuid() END, write_key_run_id, start_step_id
FROM workflow_ref, generate_series(2, $2) WHERE outbox_id = $1`, id, n); err != nil {
		t.Fatal(err)
	}
}

// rules publishes tenant A's policy of case: the rules, and the fields hidden
// from everyone but user-a.
func (e *runEnv) rules(t *testing.T, hidden []string, rules ...authz.Rule) {
	t.Helper()
	only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
	masks := make([]authz.Mask, len(hidden))
	for i, f := range hidden {
		masks[i] = authz.Mask{Field: f, Read: only, Write: only}
	}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		user := acltest.AllowUsers(e.a.user.PrincipalID)
		user.ID = "the_user"
		_, err := acltest.PublishPolicy(t.Context(), tx, "case", append(slices.Clone(rules), user), masks)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// byState admits every case to the admin and the auditor, by a condition: their
// rule then isn't one that admits every row whatever it holds.
func (e *runEnv) byState() authz.Rule {
	return authz.Rule{ID: "by_state", Ops: []string{authz.OpRead},
		Who:   authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID, e.tokens["auditor-a"].PrincipalID}},
		Where: []authz.Cond{{Column: "state", Op: authz.CondIn, Values: []string{"new", "closed"}}}}
}

// own admits to everyone the cases they raised.
func own() authz.Rule {
	return authz.Rule{ID: "own", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}}
}

// boardRun is a run of tenant A as its row says.
type boardRun struct {
	id           uuid.UUID
	open, failed bool
	step         *uuid.UUID
}

// agrees checks the board of the workflow against the page of every run of it:
// an open run with a saved step, or a failed one, is on the board exactly once
// if its page answers 200, and nothing else is. Each count is the number of its
// cards, and a card says what the page says.
func (e *runEnv) agrees(t *testing.T, name, token, key string) {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT r.outbox_id, r.closed_at IS NULL, coalesce(r.outcome = 'failed', false), r.step_id
FROM workflow_ref r LEFT JOIN workflow_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.definition_id
WHERE r.tenant_id = $1 AND (d.key = $2 OR d.key IS NULL) ORDER BY 1`, e.a.id, key)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r boardRun, err error) {
		err = row.Scan(&r.id, &r.open, &r.failed, &r.step)
		return r, err
	})
	if err != nil {
		t.Fatal(err)
	}
	b := e.boardOf(t, token, key, "")
	on := map[uuid.UUID]string{}
	cards := map[uuid.UUID]boardCard{}
	entry := func(id string, count *boardCount) {
		list := e.cards(t, token, key, "runs="+id, 7)
		if want := fmt.Sprint(len(list)); count.String() != want && (count != nil || len(list) > 0) {
			t.Errorf("%s, %s: %s has the count %s and %s cards", name, token, id, count, want)
		}
		for _, c := range list {
			if on[c.ID] != "" {
				t.Errorf("%s, %s: run %s is under %s and %s", name, token, c.ID, on[c.ID], id)
			}
			on[c.ID], cards[c.ID] = id, c
		}
	}
	entry("failed", b.Failed)
	entry("hidden", b.Hidden)
	listed := map[uuid.UUID]bool{}
	for _, s := range b.Steps {
		listed[s.ID] = true
		entry(s.ID.String(), s.Runs)
	}
	for _, r := range runs {
		rec := e.do(t, http.MethodGet, runPath+r.id.String(), token, "", "")
		if want := rec.Code == http.StatusOK && (r.failed || r.open && r.step != nil); want != (on[r.id] != "") {
			t.Errorf("%s, %s: run %s (open %v, failed %v): its page is %d and it is under %q", name, token, r.id, r.open, r.failed, rec.Code, on[r.id])
			continue
		}
		if on[r.id] == "" {
			delete(cards, r.id)
			continue
		}
		var p runPage
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		c := cards[r.id]
		if r.failed != (on[r.id] == "failed") {
			t.Errorf("%s, %s: run %s, failed %v, is under %s", name, token, r.id, r.failed, on[r.id])
		}
		if c.Attention != (p.State == "needs_attention") || (!c.Attention && c.State != p.State) || c.State == "needs_attention" {
			t.Errorf("%s, %s: the card's state is %s (%v), the page's %s", name, token, c.State, c.Attention, p.State)
		}
		if fmt.Sprint(c.EndedAt) != fmt.Sprint(p.EndedAt) || c.Record.ID != p.Record.ID || c.Record.Number != p.Record.Number ||
			c.Record.Entity != p.Record.Entity || fmt.Sprint(nilOr(c.Record.Title)) != fmt.Sprint(nilOr(p.Record.Title)) {
			t.Errorf("%s, %s: the card %+v and the page %+v differ", name, token, c, p)
		}
		switch f := c.Failure; {
		case (f == nil) != (p.Failure == nil):
			t.Errorf("%s, %s: run %s: the card's failure is %+v, the page's %+v", name, token, r.id, f, p.Failure)
		case f != nil && (f.Code != p.Failure.Code || f.Step != p.Failure.Step || f.Exact != p.Failure.Exact):
			t.Errorf("%s, %s: run %s: the card's failure is %+v, the page's %+v", name, token, r.id, *f, *p.Failure)
		}
		var since *time.Time
		if n := len(p.Steps); n > 0 && r.open && on[r.id] != "hidden" {
			since = &p.Steps[n-1].At
		}
		if fmt.Sprint(nilOr(c.Since)) != fmt.Sprint(nilOr(since)) {
			t.Errorf("%s, %s: run %s is there since %v, want %v", name, token, r.id, nilOr(c.Since), nilOr(since))
		}
	}
	if len(cards) != len(on) {
		t.Errorf("%s, %s: a card of a run that isn't the workflow's", name, token)
	}
	// A step that isn't listed answers as one that doesn't exist.
	unknown := e.do(t, http.MethodGet, boardPath(key, "?runs="+uuid.NewString()), token, "", "")
	for _, r := range runs {
		if r.step == nil || listed[*r.step] {
			continue
		}
		listed[*r.step] = true // ask once
		if got := e.do(t, http.MethodGet, boardPath(key, "?runs="+r.step.String()), token, "", ""); got.Code != http.StatusOK || got.Body.String() != unknown.Body.String() {
			t.Errorf("%s, %s: a step that isn't an entry: %d %s, want %s", name, token, got.Code, got.Body, unknown.Body)
		}
	}
}

func nilOr[T any](p *T) any {
	if p == nil {
		return "none"
	}
	return *p
}

// covers: getWorkflowBoard 200 400 401 403 404
func TestWorkflowBoardWhoGetsWhat(t *testing.T) {
	e := newRunEnv(t)
	run := e.run(t, runRow{version: e.open, step: "a", log: []logged{{steps: []string{"a"}}}})
	e.mustDraft(t, "admin-a", "only_draft", draftOf(`{}`, 0))
	e.publish(t, "admin-b", "theirs", openSteps)
	get := func(token, key, query string) *httptest.ResponseRecorder {
		return e.do(t, http.MethodGet, boardPath(key, query), token, "", "")
	}
	ids := e.ids[e.open]
	want := fmt.Sprintf(`{"workflow":{"key":"plain","name":null,"current_version":1},"failed":{"count":0,"not_all_counted":false},"steps":[`+
		`{"id":%q,"key":"a","label":null,"in_current_version":true,"version":1,"runs":{"count":1,"not_all_counted":false}},`+
		`{"id":%q,"key":"b","label":null,"in_current_version":true,"version":1,"runs":{"count":0,"not_all_counted":false}},`+
		`{"id":%q,"key":"z","label":null,"in_current_version":true,"version":1,"runs":{"count":0,"not_all_counted":false}}],"hidden":null}`, ids["a"], ids["b"], ids["z"])
	card := fmt.Sprintf(`{"items":[{"id":%q,"record":{"entity":"case","id":%q,"number":%q,"title":"Laptop won't start"},"state":"waiting",`+
		`"needs_attention":false,"since":%q,"ended_at":null,"failure":null}]}`, run, e.record, e.number, e.at.UTC().Format(time.RFC3339))
	same := func(name string, rec *httptest.ResponseRecorder, want string) {
		t.Helper()
		var g, w any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
			t.Fatalf("%s = %d: %s", name, rec.Code, rec.Body)
		}
		a, _ := json.Marshal(g)
		b, _ := json.Marshal(w)
		if string(a) != string(b) {
			t.Errorf("%s:\n%s\nwant\n%s", name, a, b)
		}
	}
	for _, token := range []string{"admin-a", "auditor-a"} {
		same(token, get(token, "plain", ""), want)
		same(token+"'s cards", get(token, "plain", "?runs="+ids["a"].String()), card)
	}
	for _, query := range []string{"", "?runs=failed", "?version=9"} {
		wantProblem(t, get("user-a", "plain", query), http.StatusForbidden, problem.Forbidden)
		wantProblem(t, get("user-a", "ghost", query), http.StatusForbidden, problem.Forbidden)
		wantProblem(t, get("outside-a", "plain", query), http.StatusForbidden, problem.ExternalNotAllowed)
		wantProblem(t, get("", "plain", query), http.StatusUnauthorized, problem.InvalidToken)
	}
	same404(t, map[string]*httptest.ResponseRecorder{
		"unknown":                 get("admin-a", "ghost", ""),
		"unknown, cards":          get("admin-a", "ghost", "?runs=failed"),
		"not a key":               get("admin-a", "No%00Key", ""),
		"another tenant's":        get("admin-a", "theirs", ""),
		"this tenant's, from B":   get("admin-b", "plain", "?runs=failed"),
		"a draft only":            get("admin-a", "only_draft", ""),
		"unknown version":         get("admin-a", "plain", "?version=2"),
		"unknown version, cards":  get("auditor-a", "plain", "?version=2&runs=failed"),
		"version 0":               get("admin-a", "plain", "?version=0"),
		"version beyond an int4":  get("admin-a", "plain", "?version=4294967297"),
		"version less than any":   get("admin-a", "plain", "?version=-1"),
		"not a key, wrong prefix": get("admin-a", "_plain", ""),
	})
	e.many(t, 2, runRow{version: e.open, step: "a"})
	next := decodeInto[wfPage[boardCard]](t, get("admin-a", "plain", "?limit=1&runs="+ids["a"].String()), http.StatusOK).NextCursor
	if next == nil {
		t.Fatal("no cursor although two runs follow")
	}
	cursor := "&cursor=" + url.QueryEscape(*next)
	for name, query := range map[string]string{
		"another word":              "?runs=waiting",
		"nothing":                   "?runs=",
		"a UUID in another form":    "?runs=" + strings.ReplaceAll(ids["a"].String(), "-", ""),
		"version, not a number":     "?version=x",
		"limit over 100":            "?runs=failed&limit=101",
		"limit less than 1":         "?runs=failed&limit=0",
		"not a cursor":              "?runs=failed&cursor=x",
		"another entry's cursor":    "?runs=failed" + cursor,
		"another version's cursor":  "?version=1&runs=" + ids["a"].String() + cursor,
		"another caller's cursor":   "",
		"another workflow's cursor": "other",
	} {
		token, key := "admin-a", "plain"
		switch query {
		case "":
			token, query = "auditor-a", "?runs="+ids["a"].String()+cursor
		case "other":
			key, query = "triage", "?runs="+ids["a"].String()+cursor
		}
		if rec := get(token, key, query); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400: %s", name, rec.Code, rec.Body)
		}
	}
	// Tenant B has the same key: nothing of tenant A's is in its board.
	e.publish(t, "admin-b", "plain", openSteps)
	e.wantBoard(t, "tenant B", "admin-b", "plain", "", "failed 0 | a 0, b 0, z 0 | hidden null")
}

// covers: getWorkflowBoard 200
func TestWorkflowBoardCounts(t *testing.T) {
	e := newRunEnv(t)
	e.many(t, 3, runRow{version: e.open, step: "b", outcome: "failed", failed: "b", code: "validation"})
	e.many(t, 30, runRow{version: e.open, step: "a"})
	for _, r := range []runRow{
		{version: e.open, step: "b", attention: true},
		{version: e.open, step: "z", outcome: "completed"},
		{version: e.open, step: "a", outcome: "stopped"},
		{version: e.open, step: "a", outcome: "none"},
		{version: e.open},
		{version: e.hidden, step: "wait"},
	} {
		e.run(t, r)
	}
	const all = "failed 3 | a 30, b 1, z 0 | hidden null"
	e.wantBoard(t, "all runs", "admin-a", "plain", "", all)

	// The auditor reads only what they raised.
	mine := e.newCase(t, e.tokens["auditor-a"].PrincipalID)
	e.many(t, 2, runRow{version: e.open, step: "a", record: mine.ID})
	e.run(t, runRow{version: e.open, step: "b", record: mine.ID, outcome: "failed", failed: "b", code: "validation"})
	e.rules(t, nil, own(), e.byState())
	const more = "failed 4 | a 32, b 1, z 0 | hidden null"
	e.wantBoard(t, "a rule with a condition", "admin-a", "plain", "", more)
	e.rules(t, nil, own(), acltest.AllowUsers(e.a.admin.PrincipalID))
	e.wantBoard(t, "every record", "admin-a", "plain", "", more)
	e.wantBoard(t, "some records", "auditor-a", "plain", "", "failed 1 | a 2, b 0, z 0 | hidden null")
	e.agrees(t, "some records", "auditor-a", "plain")

	// Version 2 has no b, and a new step in front of the rest.
	v2 := e.publish(t, "admin-a", "plain", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "new"},
		{"key": "new", "type": "timer", "duration": "PT2H", "next": "z"}, {"key": "z", "type": "end"}`)
	e.many(t, 5, runRow{version: v2, step: "new"})
	e.many(t, 4, runRow{version: v2, step: "a", record: mine.ID})
	e.run(t, runRow{version: v2, step: "a", outcome: "failed", failed: "a", code: "timeout"})
	for _, c := range []struct{ name, token, query, want string }{
		{"two versions", "admin-a", "", "failed 5 | a 36, new 5, z 0, b@1 1 | hidden null"},
		// The one run at b is on a record the auditor can't read.
		{"two versions", "auditor-a", "", "failed 1 | a 6, new 0, z 0 | hidden null"},
		{"version 1", "admin-a", "?version=1", "failed 4 | a 32, b@1 1, z 0 | hidden null"},
		{"version 1", "auditor-a", "?version=1", "failed 1 | a 2, b@1 0, z 0 | hidden null"},
		{"version 2", "admin-a", "?version=2", "failed 1 | a 4, new 5, z 0 | hidden null"},
		{"version 2", "auditor-a", "?version=2", "failed 0 | a 4, new 0, z 0 | hidden null"},
	} {
		e.wantBoard(t, c.name, c.token, "plain", c.query, c.want)
	}
	for _, token := range []string{"admin-a", "auditor-a"} {
		e.agrees(t, "two versions", token, "plain")
	}
	if got := len(e.cards(t, "admin-a", "plain", "version=1&runs="+e.ids[v2]["a"].String(), 9)); got != 32 {
		t.Errorf("version 1 has %d cards at a, want 32", got)
	}
}

// The limit of 1,000 runs read for each step, and the fast path without it.
// covers: getWorkflowBoard 200
// covers: listWorkflowDefinitions 200
func TestWorkflowBoardLimit(t *testing.T) {
	e := newRunEnv(t)
	mine := e.newCase(t, e.tokens["auditor-a"].PrincipalID)
	e.many(t, 1000, runRow{version: e.open, step: "a"})
	e.many(t, 1000, runRow{version: e.open, step: "b", outcome: "failed", failed: "b", code: "validation"})
	failedRuns := func(token string) string {
		t.Helper()
		for _, w := range decodeInto[wfPage[struct {
			Key    string      `json:"key"`
			Failed *boardCount `json:"failed_runs"`
		}]](t, e.do(t, http.MethodGet, wfPath, token, "", ""), http.StatusOK).Items {
			if w.Key == "plain" {
				return w.Failed.String()
			}
		}
		t.Fatal("the list has no plain")
		return ""
	}
	limited := []authz.Rule{own(), e.byState()}
	every := []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}
	check := func(name string, rules []authz.Rule, hidden []string, token, want string) {
		t.Helper()
		e.rules(t, hidden, rules...)
		e.wantBoard(t, name, token, "plain", "", want)
		if got := failedRuns(token); !strings.HasPrefix(want, "failed "+got+" |") {
			t.Errorf("%s (%s): the list has %s failed runs, the board %s", name, token, got, want)
		}
	}
	check("1,000, limited", limited, nil, "admin-a", "failed 1000 | a 1000, b 0, z 0 | hidden null")
	check("1,000, fast", every, nil, "admin-a", "failed 1000 | a 1000, b 0, z 0 | hidden null")
	check("1,000 unreadable", every, nil, "auditor-a", "failed 0 | a 0, b 0, z 0 | hidden null")
	e.run(t, runRow{version: e.open, step: "a", record: mine.ID})
	e.run(t, runRow{version: e.open, step: "b", record: mine.ID, outcome: "failed", failed: "b", code: "validation"})
	check("1,001, limited", limited, nil, "admin-a", "failed many | a many, b 0, z 0 | hidden null")
	check("1,001, fast", every, nil, "admin-a", "failed 1001 | a 1001, b 0, z 0 | hidden null")
	// It isn't being an administrator that counts everything.
	check("1,001, one readable", every, nil, "auditor-a", "failed many | a many, b 0, z 0 | hidden null")
	check("1,001, a masked field that no step reads", every, []string{"note"}, "admin-a", "failed many | a many, b 0, z 0 | hidden null")
	e.rules(t, nil, every...)
	e.wantBoard(t, "a version", "admin-a", "plain", "?version=1", "failed many | a many, b 0, z 0 | hidden null")
	// A list of cards has no limit.
	if got := len(e.cards(t, "auditor-a", "plain", "runs="+e.ids[e.open]["a"].String(), 100)); got != 1 {
		t.Errorf("the auditor has %d cards at a, want 1", got)
	}
	if got := len(e.cards(t, "admin-a", "plain", "runs="+e.ids[e.open]["a"].String(), 100)); got != 1001 {
		t.Errorf("the admin has %d cards at a, want 1001", got)
	}

	// A mask on a record type that has nothing to do with the workflow.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "asset", recTypeBody("asset", "AST")); rec.Code != http.StatusCreated {
		t.Fatalf("create asset = %d: %s", rec.Code, rec.Body)
	}
	e.wantBoard(t, "another type without a mask", "admin-a", "plain", "", "failed 1001 | a 1001, b 0, z 0 | hidden null")
	maskAsset := func(masks ...authz.Mask) {
		t.Helper()
		if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
			_, err := acltest.PublishPolicy(t.Context(), tx, "asset", []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID)}, masks)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
	maskAsset(authz.Mask{Field: "short_description", Read: only, Write: only})
	e.wantBoard(t, "a mask on another type", "admin-a", "plain", "", "failed many | a many, b 0, z 0 | hidden null")
	maskAsset()
	e.wantBoard(t, "that mask lifted", "admin-a", "plain", "", "failed 1001 | a 1001, b 0, z 0 | hidden null")

	// E4-7: at another step 1,001 runs, and "hidden" says that not all are
	// counted, because a retried run among the rest would be missing.
	v := e.publish(t, "admin-a", "decides", decideSteps)
	e.many(t, 1001, runRow{version: v, step: "a"})
	e.rules(t, []string{"note"}, every...)
	e.wantBoard(t, "a full step before the hidden choice", "admin-a", "decides", "", "failed 0 | a many | hidden many")
	e.rules(t, nil, every...)
	e.wantBoard(t, "nothing hidden", "admin-a", "decides", "", "failed 0 | a 1001, pick 0, late 0, z 0 | hidden null")
	// An old step whose runs nobody can see is listed for its limit alone.
	e.publish(t, "admin-a", "decides", openSteps)
	e.many(t, 1001, runRow{version: v, step: "late"})
	e.wantBoard(t, "an old step over the limit", "auditor-a", "decides", "", "failed 0 | a many, b 0, z 0, late@1 many | hidden null")
	e.wantBoard(t, "an old step, fast", "admin-a", "decides", "", "failed 0 | a 1001, b 0, z 0, late@1 1001 | hidden null")
	// To a reader with note hidden, late is a hidden step.
	e.rules(t, []string{"note"}, every...)
	for _, token := range []string{"admin-a", "auditor-a"} {
		e.wantBoard(t, "an old hidden step over the limit", token, "decides", "", "failed 0 | a many, b 0, z 0 | hidden many")
	}
}

// A hidden trigger hides the run from every count and list.
// covers: getWorkflowBoard 200
func TestWorkflowBoardHiddenTrigger(t *testing.T) {
	e := newRunEnv(t)
	body := strings.Replace(stepsBody(openSteps), `"entity": "incident"`, `"entity": "case", "when": {"field": {"path": "/note", "op": "eq", "value": "x"}}`, 1)
	id := mustPublishID(t, e.etEnv, "admin-a", "fires", body)
	e.ids[id] = e.ids[e.open]
	var ids map[string]uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT step_ids FROM workflow_definition_versions WHERE id = $1", id).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	e.ids[id] = ids
	open := e.run(t, runRow{version: id, step: "a"})
	bad := e.run(t, runRow{version: id, step: "b", outcome: "failed", failed: "b", code: "validation"})
	e.wantBoard(t, "control", "admin-a", "fires", "", "failed 1 | a 1, b 0, z 0 | hidden null")
	e.agrees(t, "control", "admin-a", "fires")
	e.policy(t, "note")
	e.wantBoard(t, "hidden", "admin-a", "fires", "", "failed 0 |  | hidden 0")
	e.agrees(t, "hidden", "admin-a", "fires")
	for _, run := range []uuid.UUID{open, bad} {
		wantProblem(t, e.do(t, http.MethodGet, runPath+run.String(), "admin-a", "", ""), http.StatusNotFound, problem.NotFound)
	}
}

// D8-b: a run counts under "hidden" at the hidden choice and after it left.
// covers: getWorkflowBoard 200
func TestWorkflowBoardHiddenChoice(t *testing.T) {
	e := newRunEnv(t)
	v := e.publish(t, "admin-a", "peeks", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "peek"},
		{"key": "peek", "type": "timer", "duration": "PT1H", "next": "late"}, {"key": "late", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	e.run(t, runRow{version: v, step: "a", log: []logged{{steps: []string{"a"}}}})
	id := e.run(t, runRow{version: v, step: "peek", log: []logged{{steps: []string{"a"}}, {"a", "next", []string{"peek"}}}})
	answer := func() string {
		t.Helper()
		out := e.do(t, http.MethodGet, boardPath("peeks", ""), "admin-a", "", "").Body.String()
		for _, entry := range []string{"hidden", "failed", e.ids[v]["a"].String(), e.ids[v]["peek"].String(), e.ids[v]["late"].String()} {
			out += "\n" + e.do(t, http.MethodGet, boardPath("peeks", "?runs="+entry), "admin-a", "", "").Body.String()
		}
		return out
	}
	e.wantBoard(t, "control", "admin-a", "peeks", "", "failed 0 | a 1, peek 1, late 0, z 0 | hidden null")
	shown := answer()
	e.policy(t, "note")
	e.wantBoard(t, "at the choice", "admin-a", "peeks", "", "failed 0 | a 1 | hidden 1")
	e.agrees(t, "at the choice", "admin-a", "peeks")
	there := answer()
	if _, err := e.super.Exec(t.Context(), "UPDATE workflow_ref SET step_id = $2 WHERE outbox_id = $1", id, e.ids[v]["late"]); err != nil {
		t.Fatal(err)
	}
	if gone := answer(); gone != there {
		t.Errorf("at the choice:\n%s\nafter it:\n%s", there, gone)
	}
	e.policy(t)
	if answer() == shown {
		t.Error("control: with nothing hidden the board must differ once the run went on")
	}
}

// E4-6: a failed run counts once, and its card says what its page says, in every
// case of E4-4.
// covers: getWorkflowBoard 200
func TestWorkflowBoardFailedRuns(t *testing.T) {
	e := newRunEnv(t)
	v := e.publish(t, "admin-a", "decides", decideSteps)
	before := []logged{{steps: []string{"a"}}}
	after := append(slices.Clone(before), logged{"a", "next", []string{"pick", "late"}})
	fails := []runRow{
		{step: "a", failed: "a", code: "validation", log: before},
		{step: "a", failed: "pick", code: "step_invalid", log: before},
		{step: "late", failed: "late", code: "timeout", log: after},
		{step: "late", failed: "z", code: "timeout", log: after},
		{step: "a", log: before},
		{step: "late", log: after},
		{},
		{failed: "a", code: "forbidden"},
		{step: "a", failed: "a", code: "validation", log: before, retry: true, start: "a"},
		{retry: true, start: "late"},
	}
	for i, r := range fails {
		r.version, r.outcome, r.minute = v, "failed", i
		e.run(t, r)
	}
	n := len(fails)
	for _, c := range []struct {
		name   string
		hidden []string
		want   string
	}{
		{"nothing hidden", nil, fmt.Sprintf("failed %d | a 0, pick 0, late 0, z 0 | hidden null", n)},
		{"a hidden choice", []string{"note"}, fmt.Sprintf("failed %d | a 0 | hidden 0", n)},
	} {
		e.policy(t, c.hidden...)
		for _, token := range []string{"admin-a", "auditor-a"} {
			e.wantBoard(t, c.name, token, "decides", "", c.want)
			e.agrees(t, c.name, token, "decides")
		}
		named := 0
		for _, card := range e.cards(t, "admin-a", "decides", "runs=failed", 100) {
			if card.State != "failed" || card.Since != nil || (card.EndedAt == nil) != (c.hidden != nil) {
				t.Errorf("%s: %+v", c.name, card)
			}
			if card.Failure != nil {
				named++
			}
		}
		if want := map[bool]int{true: n, false: 3}[c.hidden == nil]; named != want {
			t.Errorf("%s: %d cards say why, want %d", c.name, named, want)
		}
	}
}

// E4-7: to a reader with a hidden choice a retried run is only under "hidden",
// wherever it started.
// covers: getWorkflowBoard 200
func TestWorkflowBoardRetriedRuns(t *testing.T) {
	e := newRunEnv(t)
	v := e.publish(t, "admin-a", "decides", decideSteps)
	var retries []uuid.UUID
	for _, at := range []string{"a", "late", "a"} {
		retries = append(retries, e.run(t, runRow{version: v, step: at, retry: true, start: at, log: []logged{{steps: []string{at}}}}))
	}
	first := e.run(t, runRow{version: v, step: "a", log: []logged{{steps: []string{"a"}}}})
	e.wantBoard(t, "nothing hidden", "admin-a", "decides", "", "failed 0 | a 3, pick 0, late 1, z 0 | hidden null")
	e.agrees(t, "nothing hidden", "admin-a", "decides")
	e.policy(t, "note")
	e.wantBoard(t, "a hidden choice", "admin-a", "decides", "", "failed 0 | a 1 | hidden 3")
	e.agrees(t, "a hidden choice", "admin-a", "decides")
	hidden := e.cards(t, "admin-a", "decides", "runs=hidden", 2)
	if got := cardIDs(hidden); !slices.Equal(got, sorted(retries...)) {
		t.Errorf("hidden lists %v, want %v", got, retries)
	}
	for _, c := range hidden {
		if c.State != "running" || c.Since != nil || c.Failure != nil || c.EndedAt != nil {
			t.Errorf("a retried run's card: %+v", c)
		}
	}
	if got := cardIDs(e.cards(t, "admin-a", "decides", "runs="+e.ids[v]["a"].String(), 2)); !slices.Equal(got, []uuid.UUID{first}) {
		t.Errorf("a lists %v, want only %v", got, first)
	}
	// Version 2 has no hidden choice: its retried runs are at their steps.
	v2 := e.publish(t, "admin-a", "decides", openSteps)
	e.run(t, runRow{version: v2, step: "a", retry: true, start: "a", log: []logged{{steps: []string{"a"}}}})
	e.wantBoard(t, "each by its own version", "admin-a", "decides", "", "failed 0 | a 2, b 0, z 0 | hidden 3")
	e.wantBoard(t, "version 2 alone", "admin-a", "decides", "?version=2", "failed 0 | a 1, b 0, z 0 | hidden null")
	e.wantBoard(t, "version 1 alone", "admin-a", "decides", "?version=1", "failed 0 | a 1 | hidden 3")
	e.agrees(t, "each by its own version", "admin-a", "decides")
	if got := e.cards(t, "admin-a", "decides", "version=2&runs=hidden", 9); len(got) != 0 {
		t.Errorf("version 2 has no hidden entry but %d cards", len(got))
	}
	// A retried run that hasn't saved its first step isn't on the board, as any
	// other run without one.
	e.run(t, runRow{version: v, retry: true, start: "a"})
	e.wantBoard(t, "no step saved yet", "admin-a", "decides", "", "failed 0 | a 2, b 0, z 0 | hidden 3")
	e.agrees(t, "no step saved yet", "admin-a", "decides")
}

// Every case of CI-8 at once: the board and the pages agree.
// covers: getWorkflowBoard 200
func TestWorkflowBoardAgreesWithTheRunPages(t *testing.T) {
	e := newRunEnv(t)
	oneWay := e.publish(t, "admin-a", "peeks", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "peek"},
		{"key": "peek", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	other := e.newCase(t, e.tokens["auditor-a"].PrincipalID)
	chains := [][]starter{
		nil, {{e.hidden, "a"}}, {{oneWay, "peek"}}, {{e.hidden, "wait"}}, {{oneWay, "a"}}, {{e.hidden, "a"}, {e.open, "b"}}, {{oneWay, "a"}, {e.open, "b"}},
	}
	for _, v := range []uuid.UUID{e.hidden, e.open, oneWay} {
		for step := range e.ids[v] {
			for i, chain := range chains {
				if i > 1 && step != "a" {
					break // where a run is has no part in what its starters hide
				}
				r := runRow{version: v, step: step, starters: chain, minute: i, log: []logged{{steps: []string{step}}}}
				e.run(t, r)
				r.record, r.retry, r.start = other.ID, true, step
				e.run(t, r)
				r.outcome, r.failed, r.code = "failed", step, "validation"
				e.run(t, r)
			}
			e.run(t, runRow{version: v, step: step, attention: true, log: []logged{{steps: []string{step}}}})
			e.run(t, runRow{version: v, step: step, outcome: "stopped"})
			e.run(t, runRow{version: v, step: step, outcome: "completed"})
			e.run(t, runRow{version: v, step: step, outcome: "none"})
			e.run(t, runRow{version: v, outcome: "failed", failed: step, code: "timeout"})
		}
		e.run(t, runRow{version: v})
		e.run(t, runRow{version: v, outcome: "failed"})
	}
	e.run(t, runRow{})
	readers := []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}
	keys := []string{"triage", "plain", "peeks"}
	agree := func(name string, hidden []string, keys ...string) {
		t.Helper()
		e.rules(t, hidden, readers...)
		for _, token := range []string{"admin-a", "auditor-a"} {
			for _, key := range keys {
				e.agrees(t, name, token, key)
			}
		}
	}
	agree("nothing hidden", nil, keys...)
	agree("the title hidden", []string{"short_description"}, "plain")
	// A run from before S89 has no recorded starters, and its page is a 404, as
	// is that of a run with a starter of an unknown version. The slow path leaves
	// both out; the fast one can't know (see Reader.exact).
	e.run(t, runRow{version: e.open, step: "a", unrecorded: true})
	e.run(t, runRow{version: e.open, step: "a", starters: []starter{{uuid.New(), "a"}}})
	agree("note hidden", []string{"note"}, keys...)
	e.rules(t, nil, own(), e.byState())
	e.agrees(t, "unknown starters", "admin-a", "plain")
}

// covers: getWorkflowBoard 200
func TestWorkflowBoardEntries(t *testing.T) {
	e := newRunEnv(t)
	// Version 1 shows late, version 2 hides it behind a choice, and version 3
	// has neither.
	v1 := e.publish(t, "admin-a", "moves", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "late"},
		{"key": "late", "type": "timer", "duration": "PT1H", "next": "old"}, {"key": "old", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	v2 := e.publish(t, "admin-a", "moves", decideSteps)
	e.policy(t, "note")
	board := func(name, token, want string) {
		t.Helper()
		e.wantBoard(t, name, token, "moves", "", want)
		e.agrees(t, name, token, "moves")
	}
	board("empty", "admin-a", "failed 0 | a 0 | hidden 0")
	e.run(t, runRow{version: v2, step: "late"})
	board("late, hidden in its version", "admin-a", "failed 0 | a 0 | hidden 1")
	e.run(t, runRow{version: v1, step: "late", log: []logged{{steps: []string{"late"}}}})
	board("late, shown in version 1", "admin-a", "failed 0 | a 0, late 1 | hidden 1")
	e.run(t, runRow{version: v1, step: "old"})
	board("an older version's step", "admin-a", "failed 0 | a 0, late 1, old@1 1 | hidden 1")
	e.wantBoard(t, "version 1", "admin-a", "moves", "?version=1", "failed 0 | a 0, late 1, old@1 1, z 0 | hidden null")

	e.publish(t, "admin-a", "moves", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	board("newest version first", "admin-a", "failed 0 | a 0, z 0, late@1 1, old@1 1 | hidden 1")
	e.policy(t)
	board("newest version first, all shown", "admin-a", "failed 0 | a 0, z 0, late@2 2, old@1 1 | hidden null")
	b := e.boardOf(t, "admin-a", "moves", "")
	if b.Workflow.CurrentVersion != 3 || b.Steps[2].InCurrent || b.Steps[2].Version != 2 || b.Steps[2].ID != e.ids[v1]["late"] {
		t.Errorf("late: %+v, current version %d", b.Steps[2], b.Workflow.CurrentVersion)
	}

	// A step with runs the reader can't see is as empty as one without, down to
	// the bytes, and an older version's step isn't there.
	e.policy(t, "note")
	e.rules(t, []string{"note"}, own(), acltest.AllowUsers(e.a.admin.PrincipalID))
	answer := func() string {
		return e.do(t, http.MethodGet, boardPath("moves", ""), "auditor-a", "", "").Body.String()
	}
	unseen := answer()
	e.wantBoard(t, "runs that the auditor can't see", "auditor-a", "moves", "", "failed 0 | a 0, z 0 | hidden null")
	if _, err := e.super.Exec(t.Context(), "DELETE FROM workflow_ref WHERE tenant_id = $1", e.a.id); err != nil {
		t.Fatal(err)
	}
	if empty := answer(); empty != unseen {
		t.Errorf("without runs:\n%s\nwith runs that the auditor can't see:\n%s", empty, unseen)
	}

	// Names, from the version that the entry has.
	if _, err := e.super.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), `UPDATE workflow_definition_versions SET name = 'Moves ' || version, labels = jsonb_build_object('late', 'Late ' || version, 'z', '')
WHERE tenant_id = $1 AND definition_id = (SELECT definition_id FROM workflow_definition_versions WHERE id = $2)`, e.a.id, v1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "RESET session_replication_role"); err != nil {
		t.Fatal(err)
	}
	e.policy(t)
	e.run(t, runRow{version: v1, step: "late", outcome: "failed", failed: "late", code: "timeout"})
	e.run(t, runRow{version: v1, step: "late"})
	b = e.boardOf(t, "admin-a", "moves", "")
	if n := b.Workflow.Name; n == nil || *n != "Moves 3" || b.Steps[1].Label != nil || b.Steps[2].Label == nil || *b.Steps[2].Label != "Late 1" {
		t.Errorf("names: %+v", b)
	}
	if c := e.cards(t, "admin-a", "moves", "runs=failed", 5); len(c) != 1 || c[0].Failure == nil || c[0].Failure.Label == nil || *c[0].Failure.Label != "Late 1" {
		t.Errorf("the failed card: %+v", c)
	}
}

// The page of cards is full whatever is hidden, and a cursor means that a run
// follows that the reader may see.
// covers: getWorkflowBoard 200
func TestWorkflowBoardPaging(t *testing.T) {
	e := newRunEnv(t)
	v := e.publish(t, "admin-a", "decides", decideSteps)
	mine := e.newCase(t, e.tokens["auditor-a"].PrincipalID)
	e.policy(t, "note")
	// At a: more retried runs, hidden there, than one read takes, on both sides
	// of the runs shown there. Ids decide the order.
	e.many(t, 1200, runRow{version: v, step: "a", retry: true, start: "a"})
	e.many(t, 40, runRow{version: v, step: "late", record: mine.ID})
	place := func(id uuid.UUID, at string) uuid.UUID {
		t.Helper()
		to := uuid.MustParse(at)
		if _, err := e.super.Exec(t.Context(), "UPDATE workflow_ref SET outbox_id = $2 WHERE outbox_id = $1", id, to); err != nil {
			t.Fatal(err)
		}
		return to
	}
	var shown []uuid.UUID
	for _, at := range []string{"00000000-0000-4000-8000-000000000001", "80000000-0000-4000-8000-000000000001", "ffffffff-ffff-4fff-bfff-ffffffffff01"} {
		shown = append(shown, place(e.run(t, runRow{version: v, step: "a"}), at))
	}
	place(e.run(t, runRow{version: v, step: "a", retry: true, start: "a"}), "ffffffff-ffff-4fff-bfff-ffffffffff02")
	at := "runs=" + e.ids[v]["a"].String()
	page := func(limit int, next string) wfPage[boardCard] {
		t.Helper()
		return decodeInto[wfPage[boardCard]](t, e.do(t, http.MethodGet, boardPath("decides", fmt.Sprintf("?%s&limit=%d%s", at, limit, next)), "admin-a", "", ""), http.StatusOK)
	}
	p := page(2, "")
	if !slices.Equal(cardIDs(p.Items), shown[:2]) || p.NextCursor == nil {
		t.Fatalf("page 1 = %v, cursor %v, want %v and a cursor", cardIDs(p.Items), p.NextCursor, shown[:2])
	}
	if p = page(2, "&cursor="+url.QueryEscape(*p.NextCursor)); !slices.Equal(cardIDs(p.Items), shown[2:]) || p.NextCursor != nil {
		t.Errorf("page 2 = %v, cursor %v, want %v and none", cardIDs(p.Items), p.NextCursor, shown[2:])
	}
	if p = page(3, ""); len(p.Items) != 3 || p.NextCursor != nil {
		t.Errorf("a full last page has %d runs and the cursor %v: only hidden runs follow", len(p.Items), p.NextCursor)
	}
	// "hidden" merges the runs of a hidden step with the retried runs: each once.
	e.run(t, runRow{version: v, step: "late", retry: true, start: "late"})
	if got := e.cards(t, "admin-a", "decides", "runs=hidden", 100); len(got) != 1242 {
		t.Errorf("hidden lists %d runs, want 1242", len(got))
	}
	// The auditor reads the 40 on their record, between all the rest.
	e.rules(t, []string{"note"}, own(), acltest.AllowUsers(e.a.admin.PrincipalID))
	if got := e.cards(t, "auditor-a", "decides", "runs=hidden", 7); len(got) != 40 {
		t.Errorf("the auditor's hidden lists %d runs, want 40", len(got))
	}
	e.wantBoard(t, "the auditor", "auditor-a", "decides", "", "failed 0 | a many | hidden many")
}

// failed_runs in the list of workflows is the board's failed.
// covers: listWorkflowDefinitions 200
func TestWorkflowListFailedRuns(t *testing.T) {
	e := newRunEnv(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "asset", recTypeBody("asset", "AST")); rec.Code != http.StatusCreated {
		t.Fatalf("create asset = %d: %s", rec.Code, rec.Body)
	}
	mustPublishID(t, e.etEnv, "admin-a", "assets", strings.Replace(stepsBody(`{"key": "a", "type": "end"}`), `"incident"`, `"asset"`, 1))
	fires := strings.Replace(stepsBody(openSteps), `"entity": "incident"`, `"entity": "case", "when": {"field": {"path": "/note", "op": "eq", "value": "x"}}`, 1)
	trigger := mustPublishID(t, e.etEnv, "admin-a", "fires", fires)
	e.mustDraft(t, "admin-a", "only_draft", draftOf(`{}`, 0))
	mine := e.newCase(t, e.tokens["auditor-a"].PrincipalID)
	asset := e.mustCreateRec(t, "user-a", "asset", uuid.NewString(), `{"short_description": "A laptop"}`)
	fail := func(n int, version uuid.UUID, record string) {
		e.many(t, n, runRow{version: version, outcome: "failed", record: record})
	}
	fail(2, e.open, "")
	fail(1, e.open, mine.ID)
	fail(4, e.hidden, "")
	fail(5, trigger, mine.ID)
	assets := uuid.Nil
	if err := e.super.QueryRow(t.Context(), `SELECT v.id FROM workflow_definition_versions v JOIN workflow_definitions d ON d.id = v.definition_id WHERE d.key = 'assets'`).Scan(&assets); err != nil {
		t.Fatal(err)
	}
	fail(6, assets, asset.ID)
	list := func(token string) string {
		t.Helper()
		var out []string
		for _, w := range decodeInto[wfPage[struct {
			Key    string      `json:"key"`
			Failed *boardCount `json:"failed_runs"`
		}]](t, e.do(t, http.MethodGet, wfPath, token, "", ""), http.StatusOK).Items {
			out = append(out, w.Key+" "+w.Failed.String())
			if w.Key == "only_draft" {
				continue
			}
			if b := e.boardOf(t, token, w.Key, ""); b.Failed.String() != w.Failed.String() {
				t.Errorf("%s: %s has %s failed runs in the list and %s on its board", token, w.Key, w.Failed, b.Failed)
			}
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		name, token string
		hidden      []string
		rules       []authz.Rule
		want        string
	}{
		{"every record", "admin-a", nil, []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}, "assets 6, fires 5, only_draft null, plain 3, triage 4"},
		{"by a condition", "admin-a", nil, []authz.Rule{own(), e.byState()}, "assets 6, fires 5, only_draft null, plain 3, triage 4"},
		{"note hidden", "admin-a", []string{"note"}, []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}, "assets 6, fires 0, only_draft null, plain 3, triage 4"},
		{"some records", "auditor-a", nil, []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}, "assets 0, fires 5, plain 1, triage 0"},
		{"some records, note hidden", "auditor-a", []string{"note"}, []authz.Rule{own()}, "assets 0, fires 0, plain 1, triage 0"},
	} {
		e.rules(t, c.hidden, c.rules...)
		if got := list(c.token); got != c.want {
			t.Errorf("%s (%s): %s\nwant %s", c.name, c.token, got, c.want)
		}
	}
}

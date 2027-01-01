//go:build integration

package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// The ready-made actions of a new or an existing tenant (TICK-1647, ADR-019
// A3-11, A3-T11), against the real database and routes.

// newDAEnv has "incident", "request" and "change" in tenant A, and "incident"
// in tenant B. Their team field is "group", not the template's name.
func newDAEnv(t *testing.T) *arEnv {
	t.Helper()
	e := &arEnv{etEnv: newETEnv(t)}
	for _, tc := range []struct{ token, key, prefix string }{
		{"admin-a", "incident", "INC"}, {"admin-a", "request", "REQ"}, {"admin-a", "change", "CHG"}, {"admin-b", "incident", "INC"},
	} {
		e.daType(t, tc.token, tc.key, tc.prefix, func(s string) string { return s })
	}
	return e
}

func (e *arEnv) daType(t *testing.T, token, key, prefix string, change func(body string) string) {
	t.Helper()
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", token, "da-type-"+token+key, change(arTypeBody(key, prefix))); rec.Code != http.StatusCreated {
		t.Fatalf("create %s = %d: %s", key, rec.Code, rec.Body)
	}
}

// daVersions is each version of a tenant's documents with its audit entry, as
// "type version publisher: action actor source".
func (e *arEnv) daVersions(t *testing.T, tenant uuid.UUID) []string {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `
SELECT d.key || ' ' || v.version || ' ' || coalesce(v.published_by::text, 'nobody') || ': ' ||
       coalesce(string_agg(a.action || ' ' || coalesce(a.actor_system, 'a person') || ' ' || a.source, ', '), 'no entry')
FROM entity_action_versions v
JOIN entity_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.entity_definition_id
LEFT JOIN audit_log a ON a.tenant_id = v.tenant_id AND a.subject_type = 'entity_actions' AND a.subject_id = d.id AND a.version_after = v.version
WHERE v.tenant_id = $1 GROUP BY d.key, v.version, v.published_by ORDER BY 1`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func daLog() (*slog.Logger, *bytes.Buffer) {
	var b bytes.Buffer
	return slog.New(slog.NewJSONHandler(&b, nil)), &b
}

// daOnboard is onboarding's step for one type.
func (e *arEnv) daOnboard(t *testing.T, tenant uuid.UUID, key string) onboard.ActionsResult {
	t.Helper()
	log, _ := daLog()
	res, err := onboard.NewOnboardingActions(e.pool, log).PublishDefaultActions(t.Context(), tenant, key)
	if err != nil {
		t.Fatalf("publish %s: %v", key, err)
	}
	return res
}

func (e *arEnv) daReconcile(t *testing.T, tenants ...uuid.UUID) (onboard.ActionsReconcileSummary, string, error) {
	t.Helper()
	log, buf := daLog()
	sum, err := onboard.ReconcileDefaultActions(t.Context(), onboard.NewReconcileActions(e.pool, log), log, tenants)
	return sum, buf.String(), err
}

// Both write version 1 of each type once, with nobody as the publisher; the
// audit entry says which of the two it was. A run for A writes nothing for B.
func TestDefaultActionsAreWrittenOnce(t *testing.T) {
	e := newDAEnv(t)
	if got := e.daOnboard(t, e.a.id, "incident"); got != onboard.ActionsPublished {
		t.Errorf("onboarding = %v, want published", got)
	}
	if got := e.daOnboard(t, e.a.id, "incident"); got != onboard.ActionsUnchanged {
		t.Errorf("onboarding again = %v, want unchanged", got)
	}
	want := []string{
		"change 1 nobody: publish reconcile-default-actions system",
		"incident 1 nobody: publish onboarding onboarding",
		"request 1 nobody: publish reconcile-default-actions system",
	}
	for i, counts := range []onboard.ActionsReconcileSummary{{Published: 2, Unchanged: 1}, {Unchanged: 3}} {
		if sum, _, err := e.daReconcile(t, e.a.id); err != nil || sum != counts {
			t.Errorf("run %d = %+v, %v, want %+v", i+1, sum, err, counts)
		}
		wantLines(t, "tenant A", e.daVersions(t, e.a.id), want...)
	}
	wantLines(t, "tenant B", e.daVersions(t, e.b.id))
}

// Onboarding and the command at the same moment, with the types in opposite
// order: one transaction per type, so they can't deadlock.
func TestDefaultActionsAtTheSameMoment(t *testing.T) {
	e := newDAEnv(t)
	log, _ := daLog()
	keys := []string{"change", "incident", "request"}
	backwards := []string{"request", "incident", "change"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan onboard.ActionsResult, 24)
	for i := range 8 {
		pub, order := onboard.NewOnboardingActions(e.pool, log), keys
		if i%2 == 1 {
			pub, order = onboard.NewReconcileActions(e.pool, log), backwards
		}
		wg.Go(func() {
			<-start
			for _, key := range order {
				res, err := pub.PublishDefaultActions(t.Context(), e.a.id, key)
				if err != nil {
					t.Errorf("%s: %v", key, err)
				}
				results <- res
			}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	n := map[onboard.ActionsResult]int{}
	for r := range results {
		n[r]++
	}
	if n[onboard.ActionsPublished] != 3 || n[onboard.ActionsUnchanged] != 21 {
		t.Errorf("results = %v, want 3 published and 21 unchanged", n)
	}
	if got := e.daVersions(t, e.a.id); len(got) != 3 {
		t.Errorf("versions = %q, want one for each type", got)
	}
}

// A type that has a document keeps it, also one whose administrator removed
// every action.
func TestDefaultActionsLeaveADocumentAlone(t *testing.T) {
	e := newDAEnv(t)
	e.actions(t, e.a.id, "incident", arDoc(""))
	e.actions(t, e.a.id, "request", arDoc(""))
	e.actions(t, e.a.id, "request", `{"format": "nava.actions/v1", "actions": {}}`)
	before := e.state(t)
	for _, key := range []string{"incident", "request"} {
		if got := e.daOnboard(t, e.a.id, key); got != onboard.ActionsUnchanged {
			t.Errorf("onboarding %s = %v, want unchanged", key, got)
		}
	}
	if !slices.Equal(before, e.state(t)) {
		t.Error("onboarding changed rows")
	}
	if sum, _, err := e.daReconcile(t, e.a.id); err != nil || sum != (onboard.ActionsReconcileSummary{Published: 1, Unchanged: 2}) {
		t.Errorf("the command = %+v, %v, want only change published", sum, err)
	}
}

// The document names the type's own fields, whatever they are called. A type
// without both columns, or one the tenant lacks, is skipped with a warning.
func TestDefaultActionsUseTheTypesOwnFields(t *testing.T) {
	e := &arEnv{etEnv: newETEnv(t)}
	e.daType(t, "admin-a", "incident", "INC", func(s string) string {
		return strings.NewReplacer(`"group"`, `"crew"`, `"assignee"`, `"worker"`).Replace(s)
	})
	e.daType(t, "admin-a", "change", "CHG", func(s string) string { return strings.Replace(s, `"assignee": "assignee_id", `, "", 1) })

	sum, logs, err := e.daReconcile(t, e.a.id)
	if err != nil || sum != (onboard.ActionsReconcileSummary{Published: 1, Skipped: 2}) {
		t.Errorf("summary = %+v, %v, want 1 published and 2 skipped", sum, err)
	}
	for _, key := range []string{"change", "request"} {
		if !strings.Contains(logs, `"level":"WARN"`) || !strings.Contains(logs, `"tenant_id":"`+e.a.id.String()+`","entity_type":"`+key+`"`) {
			t.Errorf("no warning about %s:\n%s", key, logs)
		}
	}
	rec := e.do(t, http.MethodGet, "/api/v1/entity-types/incident/actions", "admin-a", "", "")
	var got struct{ Document any }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("read = %d %s", rec.Code, rec.Body)
	}
	const team, person = `"team": {"type": "string", "format": "uuid", "x-nava-ref": "group"}`, `"person": {"type": "string", "format": "uuid", "x-nava-ref": "principal"}`
	var want any
	if err := json.Unmarshal([]byte(`{"format": "nava.actions/v1", "actions": {
	  "assign_to_team": {"title": "Assign to team",
	    "params": {"type": "object", "additionalProperties": false, "required": ["team"], "properties": {`+team+`}},
	    "edits": [{"set": {"field": "crew", "param": "team"}}, {"set": {"field": "worker", "value": null}}]},
	  "assign_to_person": {"title": "Assign to person",
	    "params": {"type": "object", "additionalProperties": false, "required": ["team", "person"], "properties": {`+team+`, `+person+`}},
	    "criteria": {"in_group_param": {"principal": "person", "group": "team"}},
	    "edits": [{"set": {"field": "crew", "param": "team"}}, {"set": {"field": "worker", "param": "person"}}]}}}`), &want); err != nil {
		t.Fatal(err)
	}
	if g, w := fmt.Sprint(got.Document), fmt.Sprint(want); g != w {
		t.Errorf("document:\n got %s\nwant %s", g, w)
	}
}

// Each action changes the record in one save, and a person outside the team
// changes nothing.
func TestDefaultActionsAssign(t *testing.T) {
	e := newDAEnv(t)
	e.daOnboard(t, e.a.id, "incident")
	rec := e.mustCreateRec(t, "admin-a", "incident", "da-rec", `{"short_description": "printer"}`)
	team, member, outsider := e.a.lookalikeGroup, e.a.lookalike.PrincipalID, e.a.user.PrincipalID
	run := func(action, ifMatch, inputs string) arReq {
		return arReq{entity: "incident", id: rec.ID, action: action, ifMatch: ifMatch, body: `{"inputs": ` + inputs + `}`}
	}
	both := func(person uuid.UUID) string { return fmt.Sprintf(`{"team": %q, "person": %q}`, team, person) }
	fields := func(version int64, group, assignee any) {
		t.Helper()
		var b recBody
		w := e.do(t, http.MethodGet, "/api/v1/records/incident/"+rec.ID, "admin-a", "", "")
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || b.Version != version || b.Data["group"] != group || b.Data["assignee"] != assignee {
			t.Errorf("record = %d %s (%v), want version %d, group %v, assignee %v", w.Code, w.Body, err, version, group, assignee)
		}
	}

	e.refused(t, "a person outside the team", run("assign_to_person", `W/"1"`, both(outsider)), http.StatusUnprocessableEntity, "action_criteria_failed")
	e.refused(t, "no team", run("assign_to_team", `W/"1"`, `{}`), http.StatusUnprocessableEntity, "action_inputs_invalid", "/inputs/team required")
	fields(1, nil, nil)
	e.ran(t, run("assign_to_person", `W/"1"`, both(member)))
	fields(2, team.String(), member.String())
	e.ran(t, run("assign_to_team", `W/"2"`, fmt.Sprintf(`{"team": %q}`, e.a.adminGroup)))
	fields(3, e.a.adminGroup.String(), nil)
	if got := e.entries(t, "record", rec.ID); len(got) != 3 {
		t.Errorf("%d record entries, want the create and one for each run", len(got))
	}
}

// A tenant without a row fails, and a refused document fails its type alone.
// The other types and the next tenant are still done. A suspended tenant is
// done like an active one.
func TestReconcileDefaultActionsAfterFailures(t *testing.T) {
	e := newDAEnv(t)
	// "incident" of A now has a secret in its assignee field, which no action may set.
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE entity_definition_versions v SET schema = replace(v.schema::text, $2::text, $3::text)::json,
				schema_sha256 = sha256(convert_to(replace(v.schema::text, $2::text, $3::text), 'UTF8'))
			FROM entity_definitions d WHERE d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.tenant_id = $1 AND d.key = 'incident'`, e.a.id, `"assignee": {`, `"assignee": {"x-nava-secret": true, `)
		execTenant(t, e.super, platformtest.Update, e.b.id, "UPDATE tenants SET state = 'suspended' WHERE id = $1", e.b.id)
	})
	unknown := uuid.New()
	sum, logs, err := e.daReconcile(t, unknown, e.a.id, e.b.id)
	if err == nil || sum != (onboard.ActionsReconcileSummary{Published: 3, Skipped: 2, Failed: 4}) {
		t.Errorf("summary = %+v, %v, want 3 published, 2 skipped and 4 failed", sum, err)
	}
	wantLines(t, "tenant A", e.daVersions(t, e.a.id),
		"change 1 nobody: publish reconcile-default-actions system", "request 1 nobody: publish reconcile-default-actions system")
	wantLines(t, "tenant B", e.daVersions(t, e.b.id), "incident 1 nobody: publish reconcile-default-actions system")
	if !strings.Contains(logs, unknown.String()) || !strings.Contains(logs, "secret_field") {
		t.Errorf("the log lacks the unknown tenant or the refusal's rule:\n%s", logs)
	}
	var refused *actionstore.InvalidError
	log, _ := daLog()
	if _, err := onboard.NewOnboardingActions(e.pool, log).PublishDefaultActions(t.Context(), e.a.id, "incident"); !errors.As(err, &refused) {
		t.Errorf("onboarding = %v, want the refusal", err)
	}
}

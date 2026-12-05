//go:build integration

// TICK-1258 (PLAN-008 contract C8, ADR-007 D8): through the real handler and
// PostgreSQL, the widget form hints x-nava-widget and x-nava-rule publish as
// Compatible annotations, a rule that names a secret field, hides a required
// field or chains on another rule is 422 invalid_definition at the rule's
// pointer, and the handbook seeds that use the hints create.

package server_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const fhCanary = "hunter2-canary-value"

// fhSchema is etSchema with extra properties added before the existing ones
// and, when required is set, that list in place of the existing one.
func fhSchema(t *testing.T, extra, required string) string {
	t.Helper()
	s := strings.Replace(etSchema, `"properties": {`, `"properties": {`+extra, 1)
	if required != "" {
		s = strings.Replace(s, `"required": ["short_description", "state"]`, `"required": `+required, 1)
	}
	if s == etSchema {
		t.Fatal("etSchema layout changed")
	}
	return s
}

func TestFormHintsPublishAsCompatible(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	hinted := fhSchema(t, `"impact": {"type": "string", "x-nava-widget": "textarea", `+
		`"x-nava-rule": {"effect": "SHOW", "when": {"field": "state", "const": "closed"}}}, `, "")
	// Adding the property is Compatible on its own; the next two steps only
	// add, change and remove the hints.
	steps := []string{
		fhSchema(t, `"impact": {"type": "string"}, `, ""),
		hinted,
		strings.Replace(strings.Replace(hinted, `"textarea"`, `"plain"`, 1), `"const": "closed"`, `"enum": ["new"]`, 1),
		fhSchema(t, `"impact": {"type": "string"}, `, ""),
	}
	for i, s := range steps {
		rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", fmt.Sprintf("k-fh-%d", i), etPublishSchema(s))
		if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
			t.Fatalf("step %d = %d: %s", i, rec.Code, rec.Body)
		}
	}
	if n := etVersionCount(t, e); n != 1+len(steps) {
		t.Errorf("%d versions, want %d", n, 1+len(steps))
	}
}

func TestPublishRefusesBadRules(t *testing.T) {
	rule := func(field string) string {
		return `"x-nava-rule": {"effect": "HIDE", "when": {"field": "` + field + `", "const": "` + fhCanary + `"}}`
	}
	cases := []struct{ name, extra, required, pointer string }{
		{"rule on a secret field",
			`"pw": {"type": "string", "x-nava-secret": true}, "impact": {"type": "string", ` + rule("pw") + `}, `, "",
			"/definition/schema/properties/impact/x-nava-rule"},
		{"rule on a writeOnly field",
			`"pw": {"type": "string", "writeOnly": true}, "impact": {"type": "string", ` + rule("pw") + `}, `, "",
			"/definition/schema/properties/impact/x-nava-rule"},
		{"rule on a required field",
			`"impact": {"type": "string", ` + rule("state") + `}, `, `["short_description", "state", "impact"]`,
			"/definition/schema/properties/impact/x-nava-rule"},
		{"chained rule",
			`"other": {"type": "string", ` + rule("state") + `}, "impact": {"type": "string", ` + rule("other") + `}, `, "",
			"/definition/schema/properties/impact/x-nava-rule"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newETEnv(t)
			etCreateIncident(t, e)
			rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", fmt.Sprintf("k-rule-%d", i), etPublishSchema(fhSchema(t, tc.extra, tc.required)))
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidDefinition)
			if got := pointers(p); !slices.Contains(got, tc.pointer) {
				t.Errorf("pointers = %v, want %s among them", got, tc.pointer)
			}
			if strings.Contains(rec.Body.String(), fhCanary) {
				t.Errorf("the problem echoes the rule value: %s", rec.Body)
			}
			if n := etVersionCount(t, e); n != 1 {
				t.Errorf("%d versions, want 1", n)
			}
		})
	}
}

func TestHandbookSeedsCreate(t *testing.T) {
	e := newETEnv(t)
	for _, key := range []string{"loan_application", "visa_application", "incident"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "docs", "handbook", "examples", key+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-seed-"+key, string(body)); rec.Code != http.StatusCreated {
			t.Errorf("create %s = %d: %s", key, rec.Code, rec.Body)
		}
	}
}

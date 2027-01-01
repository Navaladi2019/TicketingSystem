//go:build integration

// TICK-1883 (ADR-024 D1, D12 to D14): the step types, and the check and publish
// of a draft, against a real PostgreSQL, through the real handler. Helpers are
// in workflowdrafts_integration_test.go and workflowdefs_integration_test.go.

package server_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
)

const stepTypesPath = "/api/v1/workflow-step-types"

func (e *etEnv) checkDraft(t *testing.T, token, key string) *httptest.ResponseRecorder {
	t.Helper()
	return e.hdr(t, http.MethodPost, wfPath+"/"+key+"/draft:check", token, "", "", nil)
}

// publishDraft publishes with a new Idempotency-Key when idem is empty.
func (e *etEnv) publishDraft(t *testing.T, token, key, idem, etag, body string) *httptest.ResponseRecorder {
	t.Helper()
	if idem == "" {
		idem = uuid.NewString()
	}
	return e.hdr(t, http.MethodPost, wfPath+"/"+key+"/draft:publish", token, idem, body, map[string]string{"If-Match": etag})
}

type wfCheck struct {
	Problems []struct {
		Step    *string `json:"step"`
		Pointer string  `json:"pointer"`
		Code    string  `json:"code"`
	} `json:"problems"`
	Warnings       json.RawMessage `json:"warnings"`
	DateTrigger    json.RawMessage `json:"date_trigger"`
	BaseVersion    int             `json:"base_version"`
	CurrentVersion int             `json:"current_version"`
	OpenRuns       []struct {
		Version int `json:"version"`
		Count   int `json:"count"`
	} `json:"open_runs"`
	OpenRunsCapped bool `json:"open_runs_capped"`
}

func (c wfCheck) list() []string {
	out := []string{}
	for _, p := range c.Problems {
		step := "-"
		if p.Step != nil {
			step = *p.Step
		}
		out = append(out, step+" "+p.Pointer+" "+p.Code)
	}
	return out
}

func (e *etEnv) mustCheck(t *testing.T, key string) wfCheck {
	t.Helper()
	return decodeInto[wfCheck](t, e.checkDraft(t, "admin-a", key), http.StatusOK)
}

// steps is a workflow on incident that starts at a.
func stepsBody(steps string) string {
	return `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"}, "start": "a", "steps": [` + steps + `]}`
}

const endStep = `{"key": "z", "type": "end"}`

// covers: listWorkflowStepTypes 200 403
func TestWorkflowStepTypes(t *testing.T) {
	bodies := map[def.StepType]string{
		def.TypeCondition:    `{"key": "a", "type": "condition", "field": "/state", "op": "eq", "value": "new", "then": "z", "else": "z"}, ` + endStep,
		def.TypeBranch:       `{"key": "a", "type": "branch", "cases": [{"field": "/state", "op": "eq", "value": "new", "next": "z"}], "default": "z"}, ` + endStep,
		def.TypeTimer:        `{"key": "a", "type": "timer", "duration": "PT5M", "next": "z"}, ` + endStep,
		def.TypeWaitSignal:   `{"key": "a", "type": "wait_signal", "name": "go", "timeout": "PT5M", "next": "z", "on_timeout": "z"}, ` + endStep,
		def.TypeUpdateRecord: `{"key": "a", "type": "update_record", "set": {"note": "x"}, "next": "z", "on_rejected": "z"}, ` + endStep,
		def.TypeEnd:          `{"key": "a", "type": "end", "result": "approved"}`,
	}
	list := func(t *testing.T, e *etEnv, token string) []json.RawMessage {
		t.Helper()
		return decodeInto[struct {
			StepTypes []json.RawMessage `json:"step_types"`
		}](t, e.do(t, http.MethodGet, stepTypesPath, token, "", ""), http.StatusOK).StepTypes
	}

	t.Run("every type in the list can be published", func(t *testing.T) {
		e := newWFEnv(t)
		e.addAuditor(t)
		e.addOutsideToken(t)
		for _, token := range []string{"admin-a", "auditor-a"} {
			got := list(t, e, token)
			all := slices.DeleteFunc(registry.All(), func(typ steptype.Type) bool { return !typ.Publishable })
			if len(got) != len(all) || len(all) != len(bodies) {
				t.Fatalf("%s: %d types, want %d", token, len(got), len(all))
			}
			for i, typ := range all {
				d, err := typ.Describe()
				if err != nil {
					t.Fatal(err)
				}
				want, err := json.Marshal(d)
				if err != nil {
					t.Fatal(err)
				}
				if string(got[i]) != string(want) {
					t.Errorf("%s: type %d = %s\nwant %s", token, i, got[i], want)
				}
				if token != "admin-a" {
					continue
				}
				key := "type_" + string(typ.Name)
				etag := e.mustDraft(t, "admin-a", key, draftOf(stepsBody(bodies[typ.Name]), 0))
				if c := e.mustCheck(t, key); len(c.Problems) != 0 {
					t.Errorf("%s: problems %v", typ.Name, c.list())
				}
				if rec := e.publishDraft(t, "admin-a", key, "", etag, `{}`); rec.Code != http.StatusCreated {
					t.Errorf("publish %s = %d: %s", typ.Name, rec.Code, rec.Body)
				}
			}
		}
		for _, token := range []string{"user-a", "lookalike-a"} {
			wantProblem(t, e.do(t, http.MethodGet, stepTypesPath, token, "", ""), http.StatusForbidden, problem.Forbidden)
		}
		wantProblem(t, e.do(t, http.MethodGet, stepTypesPath, "outside-a", "", ""), http.StatusForbidden, "external_not_allowed")
	})

	t.Run("a type that is not publishable is in neither", func(t *testing.T) {
		e := newETEnvWith(t, server.WithStepTypes(func() []steptype.Type {
			types := registry.All()
			for i := range types {
				types[i].Publishable = types[i].Name != def.TypeTimer
			}
			return types
		}))
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "ka", etBody("incident", "INC")); rec.Code != http.StatusCreated {
			t.Fatalf("create incident = %d: %s", rec.Code, rec.Body)
		}
		for _, raw := range list(t, e, "admin-a") {
			if strings.Contains(string(raw), `"type":"timer"`) {
				t.Errorf("timer is listed: %s", raw)
			}
		}
		body := stepsBody(bodies[def.TypeTimer])
		etag := e.mustDraft(t, "admin-a", "nap", draftOf(body, 0))
		if got := e.mustCheck(t, "nap").list(); !slices.Equal(got, []string{"a /steps/a/type not_available"}) {
			t.Errorf("check = %v", got)
		}
		wantRule := func(rec *httptest.ResponseRecorder) {
			t.Helper()
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
			if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: "/steps/a/type", Rule: "not_available"}}) {
				t.Errorf("errors = %+v", p.Errors)
			}
		}
		wantRule(e.publishDraft(t, "admin-a", "nap", "", etag, `{}`))
		wantRule(e.do(t, http.MethodPost, wfPath+"/nap/versions", "admin-a", "n1", body))
	})
}

// ADR-012 D7, ADR-012-A3 CI-1: in release N a workflow with an AI step can be
// saved as a draft but not published, by either way, and nothing is written.
// Without it the same workflow publishes.
// covers: publishWorkflowDefinitionDraft 201 422
func TestWorkflowWithAnAIStepIsNotPublished(t *testing.T) {
	e := newWFEnv(t)
	body := func(first string) string {
		return stepsBody(first + `, {"key": "acted", "type": "condition", "applied": "a", "then": "z", "else": "z"}, ` + endStep)
	}
	for _, typ := range []def.StepType{def.TypeAIClassify, def.TypeAIDecide, def.TypeAIDraft, def.TypeAgent} {
		const paths = `"next": "z", "on_rejected": "z", "on_timeout": "z", "on_error": "acted"`
		ai := `{"key": "a", "type": "` + string(typ) + `", "agent": {"key": "triage", "version": 1}, "apply": {"actions": ["triage"]}, ` + paths + `}`
		for name, tc := range map[string]struct {
			body string
			want []problem.FieldError
		}{
			"complete":       {body(ai), []problem.FieldError{{Pointer: "/steps/a/type", Rule: "not_available"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
			"a path missing": {body(strings.Replace(ai, `"on_timeout": "z", `, "", 1)), []problem.FieldError{{Pointer: "/steps/a/on_timeout", Rule: "required"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
			"on_suggested":   {body(strings.Replace(ai, paths, paths+`, "on_suggested": "z"`, 1)), []problem.FieldError{{Pointer: "/steps/a/on_suggested", Rule: "invalid"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
			"on_needs_input": {body(strings.Replace(ai, paths, paths+`, "on_needs_input": "z"`, 1)), []problem.FieldError{{Pointer: "/steps/a/on_needs_input", Rule: "invalid"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
			"apply.fields":   {body(strings.Replace(ai, `["triage"]`, `["triage"], "fields": ["state"]`, 1)), []problem.FieldError{{Pointer: "/steps/a/apply/fields", Rule: "invalid"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
			"a huge number":  {body(strings.Replace(ai, paths, paths+`, "threshold": 1e9999999`, 1)), []problem.FieldError{{Pointer: "/steps/a/threshold", Rule: "invalid"}, {Pointer: "/steps/acted/applied", Rule: "not_available"}}},
		} {
			t.Run(string(typ)+" "+name, func(t *testing.T) {
				key := strings.ReplaceAll(strings.ReplaceAll(string(typ)+"_"+name, " ", "_"), ".", "_")
				etag := e.mustDraft(t, "admin-a", key, draftOf(tc.body, 0))
				rows := e.wfWrites(t) + e.draftRows(t)
				for way, rec := range map[string]*httptest.ResponseRecorder{
					"draft:publish": e.publishDraft(t, "admin-a", key, "", etag, `{}`),
					"versions":      e.do(t, http.MethodPost, wfPath+"/"+key+"/versions", "admin-a", uuid.NewString(), tc.body),
				} {
					p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
					if !slices.Equal(p.Errors, tc.want) {
						t.Errorf("%s: errors = %+v, want %+v", way, p.Errors, tc.want)
					}
				}
				if rows != e.wfWrites(t)+e.draftRows(t) {
					t.Error("a refused publish wrote")
				}
			})
		}
	}
	etag := e.mustDraft(t, "admin-a", "plain", draftOf(stepsBody(`{"key": "a", "type": "timer", "duration": "PT5M", "next": "z"}, `+endStep), 0))
	if rec := e.publishDraft(t, "admin-a", "plain", "", etag, `{}`); rec.Code != http.StatusCreated {
		t.Errorf("publish without an AI step = %d: %s", rec.Code, rec.Body)
	}
}

// CI-3: the check, the publish of the draft and the publish of a body name the
// same places with the same codes, twice the same, and the check writes
// nothing.
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 422
func TestWorkflowCheckAndPublishSayTheSame(t *testing.T) {
	e := newDateEnv(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "kc", etBody("change", "CHG")); rec.Code != http.StatusCreated {
		t.Fatalf("create change = %d: %s", rec.Code, rec.Body)
	}
	mustPublishID(t, e, "admin-a", "on_incident", wfBody("incident", "short_description"))
	const timer = `{"key": "a", "type": "timer", "duration": "PT5M", "next": "z"}`
	onEntity := func(entity, steps string) string {
		return strings.Replace(stepsBody(steps), `"incident"`, `"`+entity+`"`, 1)
	}
	for i, tc := range []struct {
		name, key, body string
		want            []string // step pointer code
	}{
		{"loop", "", stepsBody(`{"key": "a", "type": "condition", "field": "/state", "op": "eq", "value": "new", "then": "a", "else": "z"}, ` + endStep), []string{"a /steps/a/then loop"}},
		{"unreachable", "", stepsBody(timer + `, ` + endStep + `, {"key": "lost", "type": "end"}`), []string{"lost /steps/lost unreachable"}},
		{"missing_target", "", stepsBody(`{"key": "a", "type": "timer", "duration": "PT5M", "next": "ghost"}`), []string{"a /steps/a/next missing_target"}},
		{"missing_target of start", "", strings.Replace(stepsBody(endStep), `"start": "a"`, `"start": "ghost"`, 1), []string{"- /start missing_target"}},
		{"duration_out_of_range", "", stepsBody(`{"key": "a", "type": "timer", "duration": "PT0S", "next": "z"}, ` + endStep), []string{"a /steps/a/duration duration_out_of_range"}},
		{"duplicate_key", "", stepsBody(timer + `, ` + endStep + `, {"key": "a", "type": "end"}`), []string{"a /steps/2/key duplicate_key"}},
		{"required", "", stepsBody(`{"key": "a", "type": "timer", "next": "z"}, ` + endStep), []string{"a /steps/a/duration required"}},
		{"invalid", "", stepsBody(`{"key": "a", "type": "timer", "duration": "soon", "next": "z"}, ` + endStep), []string{"a /steps/a/duration invalid"}},
		{"invalid, a step without a usable key", "", strings.Replace(stepsBody(`{"key": "A!", "type": "end"}`), `"start": "a"`, `"start": "z"`, 1), []string{"- /steps/0/key invalid"}},
		{"no workflow at all", "", `{}`, []string{"- /format required", "- /start required", "- /steps required", "- /trigger required"}},
		{"unknown_field", "", stepsBody(`{"key": "a", "type": "update_record", "set": {"ghost": 1}, "next": "z"}, ` + endStep), []string{"a /steps/a/set/ghost unknown_field"}},
		{"unknown_entity", "", onEntity("ghost", timer+`, `+endStep), []string{"- /trigger/entity unknown_entity"}},
		{"entity_change", "on_incident", onEntity("change", timer+`, `+endStep), []string{"- /trigger/entity entity_change"}},
		{"entity_type_mismatch", "", stepsBody(`{"key": "a", "type": "condition", "policy": {"entity_type": "change", "name": "p"}, "who": "requester", "op": "read", "then": "z", "else": "z"}, ` + endStep),
			[]string{"a /steps/a/policy/entity_type entity_type_mismatch"}},
		{"date_field_required", "", dueBody("plain", "P0D", ""), []string{"- /trigger/field date_field_required"}},
		{"not_available", "", wfTriggerBody("record.created", `, "when": {"linked": {}}`), []string{"- /trigger/when/linked not_available"}},
		{"null_comparison in when", "", wfTriggerBody("record.updated", `, "when": {"field": {"path": "/note", "op": "ne", "value": null}}`), []string{"- /trigger/when/field/value null_comparison"}},
		{"null_comparison in when, under not and in lists", "", wfTriggerBody("record.created", `, "when": {"any": [{"not": {"field": {"path": "/note", "op": "eq", "value": null}}}, {"field": {"path": "/note", "op": "in", "value": ["x", null]}}, {"not": {"field": {"path": "/note", "op": "in", "value": [null]}}}]}`),
			[]string{"- /trigger/when/any/0/not/field/value null_comparison", "- /trigger/when/any/1/field/value/1 null_comparison", "- /trigger/when/any/2/not/field/value/0 null_comparison"}},
		{"null_comparison in condition steps", "", stepsBody(`{"key": "a", "type": "condition", "field": "/note", "op": "eq", "value": null, "then": "b", "else": "b"},
			{"key": "b", "type": "condition", "field": "/note", "op": "ne", "value": null, "then": "c", "else": "c"},
			{"key": "c", "type": "condition", "field": "/note", "op": "in", "value": [null, "x"], "then": "z", "else": "z"}, ` + endStep),
			[]string{"a /steps/a/value null_comparison", "b /steps/b/value null_comparison", "c /steps/c/value/0 null_comparison"}},
		{"null_comparison in branch cases", "", stepsBody(`{"key": "a", "type": "branch", "cases": [{"field": "/note", "op": "eq", "value": null, "next": "z"}, {"field": "/note", "op": "ne", "value": null, "next": "z"},
			{"field": "/note", "op": "eq", "value": "x", "next": "z"}, {"field": "/note", "op": "in", "value": ["x", null], "next": "z"}], "default": "z"}, ` + endStep),
			[]string{"a /steps/a/cases/0/value null_comparison", "a /steps/a/cases/1/value null_comparison", "a /steps/a/cases/3/value/1 null_comparison"}},
		{"unreachable, 0 seconds and a missing target at once", "", stepsBody(`{"key": "a", "type": "condition", "field": "/state", "op": "eq", "value": "new", "then": "b", "else": "ghost"},
			{"key": "b", "type": "timer", "duration": "PT0S", "next": "z"}, ` + endStep + `, {"key": "lost", "type": "end"}`),
			[]string{"a /steps/a/else missing_target", "b /steps/b/duration duration_out_of_range", "lost /steps/lost unreachable"}},
		{"the record type is checked beside a step of the wrong shape", "", stepsBody(`{"key": "a", "type": "update_record", "set": {"ghost": 1}, "next": "b"}, {"key": "b", "type": "timer", "next": "z"}, ` + endStep),
			[]string{"b /steps/b/duration required", "a /steps/a/set/ghost unknown_field"}},
		{"text jsonb cannot hold", "", stepsBody(`{"key": "a", "type": "update_record", "set": {"short_description": "x\u0000y"}, "next": "z"}, ` + endStep),
			[]string{"a /steps/a/set/short_description invalid"}},
		{"a number jsonb cannot hold", "", stepsBody(`{"key": "a", "type": "update_record", "set": {"short_description": 1e999999}, "next": "z"}, ` + endStep),
			[]string{"a /steps/a/set/short_description invalid"}},
		{"two steps with one key, the first of the wrong shape", "", stepsBody(`{"key": "a", "type": "timer", "next": "z"}, {"key": "a", "type": "update_record", "set": {"ghost": 1}, "next": "z"}, ` + endStep),
			[]string{"a /steps/a/duration required", "a /steps/1/key duplicate_key", "a /steps/1/set/ghost unknown_field"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, base := tc.key, 1
			if key == "" {
				key, base = fmt.Sprintf("case_%d", i), 0
			}
			etag := e.mustDraft(t, "admin-a", key, draftOf(tc.body, base))
			counts, rows := e.rowCounts(t), e.wfWrites(t)+e.draftRows(t)
			for range 2 {
				c := e.mustCheck(t, key)
				if !slices.Equal(c.list(), tc.want) {
					t.Errorf("check = %q\nwant    %q", c.list(), tc.want)
				}
				if string(c.DateTrigger) != "null" || string(c.Warnings) != "[]" || c.BaseVersion != base || c.CurrentVersion != base || len(c.OpenRuns) != 0 || c.OpenRunsCapped {
					t.Errorf("check = %+v", c)
				}
			}
			if after := e.rowCounts(t); !slices.Equal(counts, after) || rows != e.wfWrites(t)+e.draftRows(t) {
				t.Errorf("the check wrote:\n%v\n%v", counts, after)
			}
			for name, rec := range map[string]*httptest.ResponseRecorder{
				"draft:publish": e.publishDraft(t, "admin-a", key, "", etag, `{}`),
				"versions":      e.do(t, http.MethodPost, wfPath+"/"+key+"/versions", "admin-a", uuid.NewString(), tc.body),
				"dry run":       e.do(t, http.MethodPost, wfPath+"/"+key+"/versions?dry_run=true", "admin-a", uuid.NewString(), tc.body),
			} {
				p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
				got := make([]string, len(p.Errors))
				for i, f := range p.Errors {
					got[i] = f.Pointer + " " + f.Rule
				}
				want := make([]string, len(tc.want))
				for i, w := range tc.want {
					_, want[i], _ = strings.Cut(w, " ")
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if rows != e.wfWrites(t)+e.draftRows(t) {
				t.Error("a refused publish wrote")
			}
		})
	}
	// key, the one code that no draft can have.
	p := wantProblem(t, e.publishDraft(t, "admin-a", "Bad-Key", "", `"x"`, `{}`), http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
	if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: "/key", Rule: "key"}}) {
		t.Errorf("errors = %+v", p.Errors)
	}
}

// The date trigger of a check is that of a trial publish, and a publish of the
// draft can include the records already due.
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 201 422
func TestWorkflowDraftWithADateTrigger(t *testing.T) {
	e := newDateEnv(t)
	body := dueBody("due", "P0D", "")
	etag := e.mustDraft(t, "admin-a", "renewal", draftOf(body, 0))
	_, trial := e.wfPublishQ(t, "admin-a", "renewal", "t1", "?dry_run=true", body)
	var want wfCheck
	if err := json.Unmarshal(trial, &want); err != nil {
		t.Fatal(err)
	}
	if got := e.mustCheck(t, "renewal"); string(got.DateTrigger) != string(want.DateTrigger) || string(got.DateTrigger) == "null" || len(got.Problems) != 0 {
		t.Errorf("check says %s, a trial %s", got.DateTrigger, trial)
	}
	rec := e.publishDraft(t, "admin-a", "renewal", "", etag, `{"include_already_due": true}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"included":true`) {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	if s, ok := e.dateSweepOf(t, "renewal"); !ok || s.From != nil || s.Through != nil || e.chains(t) != 1 {
		t.Errorf("sweep state %s, %v, %d chains; want no lower bound and one chain", s, ok, e.chains(t))
	}

	etag = e.mustDraft(t, "admin-a", "triage", draftOf(wfBody("incident", "short_description"), 0))
	p := wantProblem(t, e.publishDraft(t, "admin-a", "triage", "", etag, `{"include_already_due": true}`), http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
	if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: "/trigger/on", Rule: "invalid"}}) {
		t.Errorf("errors = %+v", p.Errors)
	}
}

// The check sends no statement that writes or locks, whether the draft can be
// published or not (readOnlyPosts).
func TestWorkflowDraftCheckWritesNothing(t *testing.T) {
	e := newDateEnv(t)
	mustPublishID(t, e, "admin-a", "renewal", dueBody("due", "P0D", ""))
	e.mustDraft(t, "admin-a", "renewal", draftOf(dueBody("due", "P1D", ""), 1))
	e.mustDraft(t, "admin-a", "broken", draftOf(`{}`, 0))
	tr := &stmtTracer{}
	cfg := e.pool.Config().Copy()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h, err := newTestHandler(slog.New(slog.DiscardHandler), e.tel, e.tokens, stubPaths{}, server.WithPool(pool), server.WithAllocatorPool(etAllocPool(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	locks := regexp.MustCompile(`(?i)\bFOR (UPDATE|SHARE|NO KEY|KEY SHARE)\b`)
	for _, key := range []string{"renewal", "broken"} {
		tr.sql = nil
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, wfPath+"/"+key+"/draft:check", nil)
		req.Header.Set("Authorization", "Bearer admin-a")
		req.Header.Set("Idempotency-Key", "ignored")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(strings.Join(tr.sql, "\n"), "workflow_drafts") {
			t.Fatalf("%s = %d: %s\n%s", key, rec.Code, rec.Body, strings.Join(tr.sql, "\n"))
		}
		for _, sql := range tr.sql {
			if evalWrites.MatchString(sql) || locks.MatchString(sql) {
				t.Errorf("%s: the check sent %s", key, sql)
			}
		}
	}
}

// TICK-1903: a blank value the field can't hold is the same problem in the
// check, a trial run and both ways to publish, and nothing is stored. A blank
// plain text field clears it.
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 201 422
// covers: publishWorkflowDefinitionVersion 422
func TestWorkflowBlankSetValue(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {
    "assignment_group": {"type": "string", "format": "uuid"}, "impact": {"type": "integer"}, "due": {"type": "string", "format": "date"},`, 1)
	body := strings.Replace(etBodyWithSchema("incident", "INC", schema), `"fixed_columns": {`, `"fixed_columns": {"assignment_group": "assignment_group_id", `, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "ka", body); rec.Code != http.StatusCreated {
		t.Fatalf("create incident = %d: %s", rec.Code, rec.Body)
	}
	set := func(field string) string {
		return stepsBody(`{"key": "a", "type": "update_record", "set": {"` + field + `": ""}, "next": "z"}, ` + endStep)
	}
	stored := func() string { return e.wfWrites(t) + e.draftRows(t) }
	for _, field := range []string{"assignment_group", "impact", "due", "state"} {
		t.Run(field, func(t *testing.T) {
			etag := e.mustDraft(t, "admin-a", field, draftOf(set(field), 0))
			before := stored()
			at := "/steps/a/set/" + field
			if got := e.mustCheck(t, field).list(); !slices.Equal(got, []string{"a " + at + " required"}) {
				t.Errorf("check = %v", got)
			}
			for _, tc := range []struct {
				name string
				rec  *httptest.ResponseRecorder
			}{
				{"draft:publish", e.publishDraft(t, "admin-a", field, "", etag, `{}`)},
				{"versions", e.do(t, http.MethodPost, wfPath+"/"+field+"/versions", "admin-a", uuid.NewString(), set(field))},
				{"trial run", e.do(t, http.MethodPost, wfPath+"/"+field+"/versions?dry_run=true", "admin-a", uuid.NewString(), set(field))},
			} {
				p := wantProblem(t, tc.rec, http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
				if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: at, Rule: "required"}}) {
					t.Errorf("%s: errors = %+v", tc.name, p.Errors)
				}
			}
			if after := stored(); after != before {
				t.Errorf("a refused publish stored something:\n%s\nbefore:\n%s", after, before)
			}
		})
	}
	etag := e.mustDraft(t, "admin-a", "clear_note", draftOf(set("note"), 0))
	if got := e.mustCheck(t, "clear_note").list(); len(got) != 0 {
		t.Errorf("a blank text field: %v", got)
	}
	if rec := e.publishDraft(t, "admin-a", "clear_note", "", etag, `{}`); rec.Code != http.StatusCreated {
		t.Errorf("publish with a blank text field = %d: %s", rec.Code, rec.Body)
	}
}

// TICK-1903 (ADR-004 R6): a step or a start condition that uses a secret field
// is the same problem in the check, a trial run and both ways to publish. Its
// value is in no answer, no version and no audit entry, and no auditor reaches
// the draft that holds it.
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 422
// covers: publishWorkflowDefinitionVersion 422
func TestWorkflowSecretField(t *testing.T) {
	e := newETEnv(t)
	e.addAuditor(t)
	const value = "hunter2-of-the-door"
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {
    "door_code": {"type": "string", "x-nava-secret": true}, "pin": {"type": "string", "writeOnly": true},`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "ka", etBodyWithSchema("incident", "INC", schema)); rec.Code != http.StatusCreated {
		t.Fatalf("create incident = %d: %s", rec.Code, rec.Body)
	}
	quiet := func(t *testing.T, what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if strings.Contains(rec.Body.String(), value) {
			t.Errorf("%s shows the value: %s", what, rec.Body)
		}
	}
	for _, tc := range []struct{ key, body, step, at string }{
		{"sets", stepsBody(`{"key": "a", "type": "update_record", "set": {"door_code": "` + value + `"}, "next": "z"}, ` + endStep), "a", "/steps/a/set/door_code"},
		{"sets_blank", stepsBody(`{"key": "a", "type": "update_record", "set": {"pin": ""}, "next": "z"}, ` + endStep), "a", "/steps/a/set/pin"},
		{"tests", stepsBody(`{"key": "a", "type": "condition", "field": "/pin", "op": "eq", "value": "` + value + `", "then": "z", "else": "z"}, ` + endStep), "a", "/steps/a/field"},
		{"branches", stepsBody(`{"key": "a", "type": "branch", "cases": [{"field": "/door_code", "op": "in", "value": ["` + value + `"], "next": "z"}], "default": "z"}, ` + endStep), "a", "/steps/a/cases/0/field"},
		{"starts", strings.Replace(stepsBody(`{"key": "a", "type": "end"}`), `"entity": "incident"`, `"entity": "incident", "when": {"field": {"path": "/door_code", "op": "eq", "value": "`+value+`"}}`, 1), "-", "/trigger/when/field/path"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			etag := e.mustDraft(t, "admin-a", tc.key, draftOf(tc.body, 0))
			before := e.wfWrites(t) + e.draftRows(t)
			quiet(t, "draft:check", e.checkDraft(t, "admin-a", tc.key))
			if got := e.mustCheck(t, tc.key).list(); !slices.Equal(got, []string{tc.step + " " + tc.at + " secret_field"}) {
				t.Errorf("check = %v", got)
			}
			for _, send := range []struct {
				name string
				rec  *httptest.ResponseRecorder
			}{
				{"draft:publish", e.publishDraft(t, "admin-a", tc.key, "", etag, `{}`)},
				{"versions", e.do(t, http.MethodPost, wfPath+"/"+tc.key+"/versions", "admin-a", uuid.NewString(), tc.body)},
				{"trial run", e.do(t, http.MethodPost, wfPath+"/"+tc.key+"/versions?dry_run=true", "admin-a", uuid.NewString(), tc.body)},
			} {
				quiet(t, send.name, send.rec)
				p := wantProblem(t, send.rec, http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
				if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: tc.at, Rule: "secret_field"}}) {
					t.Errorf("%s: errors = %+v", send.name, p.Errors)
				}
			}
			if after := e.wfWrites(t) + e.draftRows(t); after != before {
				t.Errorf("a refused publish stored something:\n%s\nbefore:\n%s", after, before)
			}
			wantProblem(t, e.do(t, http.MethodGet, wfPath+"/"+tc.key+"/draft", "auditor-a", "", ""), http.StatusForbidden, problem.Forbidden)
		})
	}
	quiet(t, "the auditor's list", e.do(t, http.MethodGet, wfPath, "auditor-a", "", ""))
	var held int
	if err := e.super.QueryRow(t.Context(), `SELECT
  (SELECT count(*) FROM workflow_definition_versions v WHERE v::text LIKE '%' || $1 || '%') +
  (SELECT count(*) FROM audit_log a WHERE a::text LIKE '%' || $1 || '%')`, value).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != 0 {
		t.Errorf("%d versions or audit entries hold the value", held)
	}
}

// A version with a secret field, published before the check refused one, still
// loads and runs; the next publish has to leave the field out.
func TestWorkflowStoredVersionWithASecretField(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"pins": {"type": "string", "x-nava-secret": true},`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "ka", etBodyWithSchema("incident", "INC", schema)); rec.Code != http.StatusCreated {
		t.Fatalf("create incident = %d: %s", rec.Code, rec.Body)
	}
	body := stepsBody(`{"key": "a", "type": "update_record", "set": {"note": "x"}, "next": "z"}, ` + endStep)
	withSecret := strings.Replace(body, `"note"`, `"pins"`, 1)
	publish := func(body string) *httptest.ResponseRecorder {
		return e.do(t, http.MethodPost, wfPath+"/stored/versions", "admin-a", uuid.NewString(), body)
	}
	if rec := publish(body); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	var id uuid.UUID
	if err := pgx.BeginFunc(t.Context(), e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `UPDATE workflow_definition_versions SET body = $2::text::json, body_sha256 = sha256(convert_to($2::text, 'UTF8'))
WHERE tenant_id = $1 RETURNING id`, e.a.id, withSecret).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(t, http.MethodGet, wfPath+"/stored/versions/1", "admin-a", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pins"`) {
		t.Errorf("read the stored version = %d: %s", rec.Code, rec.Body)
	}
	if v, err := e.workerReader(t).Load(workerguard.ContextWithTenant(t.Context(), e.a.id), e.a.id, id); err != nil || v.Definition == nil {
		t.Errorf("a worker loads it: %+v, %v", v, err)
	}
	p := wantProblem(t, publish(withSecret), http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
	if !slices.Equal(p.Errors, []problem.FieldError{{Pointer: "/steps/a/set/pins", Rule: "secret_field"}}) {
		t.Errorf("publish it again: errors = %+v", p.Errors)
	}
	if rec := publish(body); rec.Code != http.StatusCreated {
		t.Errorf("publish without the field = %d: %s", rec.Code, rec.Body)
	}
}

// TICK-1966: a version that compares with null, published before the check
// refused it, still loads, starts and decides as before; the next publish has
// to leave null out. A record without a note: "ne null" holds, "eq null" and
// "in [null]" don't.
func TestWorkflowStoredVersionThatComparesWithNull(t *testing.T) {
	e := newWFEnv(t)
	body := func(op, value string) string {
		test := `"op": "` + op + `", "value": ` + value
		return `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident", "when": {"field": {"path": "/note", ` + test + `}}}, "start": "a", "steps": [
{"key": "a", "type": "condition", "field": "/note", ` + test + `, "then": "yes", "else": "b"},
{"key": "b", "type": "branch", "cases": [{"field": "/note", ` + test + `, "next": "yes"}], "default": "no"},
{"key": "yes", "type": "end"}, {"key": "no", "type": "end"}]}`
	}
	for _, tc := range []struct {
		key, op, value, at string
		holds              bool
	}{
		{"ne_null", "ne", `null`, "", true},
		{"eq_null", "eq", `null`, "", false},
		{"in_null", "in", `[null]`, "/0", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			publish := func(body string) *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, wfPath+"/"+tc.key+"/versions", "admin-a", uuid.NewString(), body)
			}
			if rec := publish(body("eq", `"x"`)); rec.Code != http.StatusCreated {
				t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
			}
			stored := body(tc.op, tc.value)
			var id uuid.UUID
			if err := pgx.BeginFunc(t.Context(), e.super, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
					return err
				}
				return tx.QueryRow(t.Context(), `UPDATE workflow_definition_versions v SET body = $3::text::json, body_sha256 = sha256(convert_to($3::text, 'UTF8'))
FROM workflow_definitions d WHERE v.tenant_id = $1 AND d.tenant_id = $1 AND d.key = $2 AND v.definition_id = d.id RETURNING v.id`, e.a.id, tc.key, stored).Scan(&id)
			}); err != nil {
				t.Fatal(err)
			}

			if rec := e.do(t, http.MethodGet, wfPath+"/"+tc.key+"/versions/1", "admin-a", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), stored) {
				t.Errorf("read the stored version = %d: %s", rec.Code, rec.Body)
			}
			v, err := e.workerReader(t).Load(workerguard.ContextWithTenant(t.Context(), e.a.id), e.a.id, id)
			if err != nil || v.Definition == nil {
				t.Fatalf("a worker loads it: %+v, %v", v, err)
			}
			for step, want := range map[string][2]string{"a": {"b", "yes"}, "b": {"no", "yes"}} {
				s, _ := v.Definition.Step(step)
				typ, _ := registry.ByName(s.Type)
				to := want[0]
				if tc.holds {
					to = want[1]
				}
				if got := typ.Decide(s, map[string]any{"state": "new"}, false); got != to {
					t.Errorf("step %s goes to %q, want %q", step, got, to)
				}
			}
			if rec := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", uuid.NewString(), `{"data": {"short_description": "no note"}}`); rec.Code != http.StatusCreated {
				t.Fatalf("create a record = %d: %s", rec.Code, rec.Body)
			}
			var starts int
			if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind = 'nava.interpreter' AND payload::text LIKE '%' || $2 || '%'`,
				e.a.id, id.String()).Scan(&starts); err != nil {
				t.Fatal(err)
			}
			if starts > 1 || (starts == 1) != tc.holds {
				t.Errorf("%d starts for a record without a note, want one: %v", starts, tc.holds)
			}

			p := wantProblem(t, publish(stored), http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
			want := []problem.FieldError{{Pointer: "/trigger/when/field/value" + tc.at, Rule: "null_comparison"},
				{Pointer: "/steps/a/value" + tc.at, Rule: "null_comparison"}, {Pointer: "/steps/b/cases/0/value" + tc.at, Rule: "null_comparison"}}
			if !slices.Equal(p.Errors, want) {
				t.Errorf("publish it again: errors = %+v, want %+v", p.Errors, want)
			}
			if rec := publish(body("ne", `"x"`)); rec.Code != http.StatusCreated {
				t.Errorf("publish without null = %d: %s", rec.Code, rec.Body)
			}
		})
	}
}

// fixtureTypes makes the record types the workflow fixtures name.
func (e *etEnv) fixtureTypes(t *testing.T) {
	t.Helper()
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {
    "risk": {"type": "string"}, "priority": {"type": "integer"}, "status": {"type": "string"}, "region": {"type": "string"}, "owner": {"type": "string"},
    "end_date": {"type": "string", "format": "date", "x-nava-filterable": true},`, 1)
	for i, key := range []string{"incident", "change", "contract", "request"} {
		body := strings.Replace(etBody(key, fmt.Sprintf("FX%c", 'A'+i)), etSchema, schema, 1)
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "fx-"+key, body); rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", key, rec.Code, rec.Body)
		}
	}
}

// CI-1 (API), the publish half: the version has the draft's bytes, for every
// workflow fixture, and what the builder shows. Without name, layout and labels
// the body's hash and the step ids are the same.
// covers: publishWorkflowDefinitionDraft 201
func TestWorkflowDraftPublishKeepsTheBytes(t *testing.T) {
	e := newETEnv(t)
	e.fixtureTypes(t)
	files, err := filepath.Glob("../configsurface/testdata/fixtures/workflow/*.json")
	if err != nil || len(files) < 10 {
		t.Fatalf("%d fixtures, %v", len(files), err)
	}
	layout := `{ "z" : [1,  2.50], "a":null }`
	for i, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			body, key := strings.TrimSpace(string(b)), fmt.Sprintf("bytes_%d", i)
			if strings.Contains(body, `"applied"`) {
				t.Skip("AI steps can't be published before S40: TestWorkflowWithAnAIStepIsNotPublished")
			}
			etag := e.mustDraft(t, "admin-a", key, `{"layout": `+layout+`, "name": "Größe", "labels": {"done": "Fertig", "ghost": "x"}, "result_labels": {"approved": "Gut", "ghost": "x"}, "base_version": 0, "body": `+body+`}`)
			rec := e.publishDraft(t, "admin-a", key, "", etag, `{}`)
			if rec.Code != http.StatusCreated {
				t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
			}
			v1 := wfParse(t, rec.Body.Bytes())
			if !strings.Contains(rec.Body.String(), `"body":`+body+`,`) || v1.BodySHA256 != etSHA(body) || v1.Version != 1 || !v1.Current {
				t.Errorf("version 1 = %s", rec.Body)
			}
			get := e.do(t, http.MethodGet, wfPath+"/"+key+"/versions/1", "admin-a", "", "")
			show := decodeInto[wfShow](t, get, http.StatusOK)
			results := map[string]string{}
			if strings.Contains(body, `"result": "approved"`) {
				results["approved"] = "Gut"
			}
			labels := map[string]string{}
			if _, ok := v1.StepIDs["done"]; ok {
				labels["done"] = "Fertig"
			}
			if !strings.Contains(get.Body.String(), `"body":`+body+`,`) || !strings.Contains(get.Body.String(), `"layout":`+layout) || show.Name == nil || *show.Name != "Größe" ||
				!maps.Equal(show.Labels, labels) || !maps.Equal(show.ResultLabels, results) {
				t.Errorf("version 1 shows %s; want labels %v, %v", get.Body, labels, results)
			}
			wantProblem(t, e.do(t, http.MethodGet, wfPath+"/"+key+"/draft", "admin-a", "", ""), http.StatusNotFound, problem.NotFound)

			etag = e.mustDraft(t, "admin-a", key, draftOf(body, 1))
			v2 := wfParse(t, e.publishDraft(t, "admin-a", key, "", etag, `{}`).Body.Bytes())
			if v2.Version != 2 || v2.BodySHA256 != v1.BodySHA256 || !maps.Equal(v2.StepIDs, v1.StepIDs) {
				t.Errorf("without names: version %d, sha %s, steps %v; want 2, %s, %v", v2.Version, v2.BodySHA256, v2.StepIDs, v1.BodySHA256, v1.StepIDs)
			}
			if show := decodeInto[wfShow](t, e.do(t, http.MethodGet, wfPath+"/"+key+"/versions/2", "admin-a", "", ""), http.StatusOK); show.Name != nil || len(show.Labels) != 0 || string(show.Layout) != "null" {
				t.Errorf("version 2 shows %+v", show)
			}
		})
	}
}

// POST .../versions keeps the previous version's name, layout, and the labels
// of the steps and results it still has.
func TestWorkflowPublishKeepsNameLayoutAndLabels(t *testing.T) {
	e := newWFEnv(t)
	const wait, end = `{"key": "a", "type": "timer", "duration": "PT5M", "next": "z"}`, `{"key": "z", "type": "end", "result": "ok"}`
	etag := e.mustDraft(t, "admin-a", "triage", `{"body": `+stepsBody(wait+`, `+end)+`, "base_version": 0, "name": "Triage", "layout": { "a" : 1 }, "labels": {"a": "Wait", "z": "Stop"}, "result_labels": {"ok": "Approved"}}`)
	if rec := e.publishDraft(t, "admin-a", "triage", "", etag, `{}`); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	for i, tc := range []struct {
		body            string
		labels, results map[string]string
	}{
		{stepsBody(`{"key": "a", "type": "timer", "duration": "PT6M", "next": "z"}, ` + end), map[string]string{"a": "Wait", "z": "Stop"}, map[string]string{"ok": "Approved"}},
		{stepsBody(`{"key": "a", "type": "timer", "duration": "PT6M", "next": "y"}, {"key": "y", "type": "end"}`), map[string]string{"a": "Wait"}, map[string]string{}},
	} {
		if code, b := e.wfPublish(t, "admin-a", "triage", fmt.Sprintf("p%d", i), tc.body); code != http.StatusCreated {
			t.Fatalf("publish = %d: %s", code, b)
		}
		rec := e.do(t, http.MethodGet, fmt.Sprintf("%s/triage/versions/%d", wfPath, i+2), "admin-a", "", "")
		show := decodeInto[wfShow](t, rec, http.StatusOK)
		if show.Name == nil || *show.Name != "Triage" || !strings.Contains(rec.Body.String(), `"layout":{ "a" : 1 }`) || !maps.Equal(show.Labels, tc.labels) || !maps.Equal(show.ResultLabels, tc.results) {
			t.Errorf("version %d shows %s", i+2, rec.Body)
		}
	}
}

type versionChanged struct {
	Code           problem.Code `json:"code"`
	CurrentVersion int          `json:"current_version"`
	PublishedBy    *wfPerson    `json:"published_by"`
	PublishedAt    *string      `json:"published_at"`
}

func (e *etEnv) wantVersionChanged(t *testing.T, rec *httptest.ResponseRecorder, current int) {
	t.Helper()
	c := decodeInto[versionChanged](t, rec, http.StatusConflict)
	if c.Code != problem.VersionChanged || c.CurrentVersion != current || c.PublishedBy == nil || c.PublishedBy.ID != e.a.admin.PrincipalID || c.PublishedAt == nil || *c.PublishedAt == "" {
		t.Errorf("conflict = %s, want version %d", rec.Body, current)
	}
}

// CI-4: a draft whose base version is not the current one is refused and stays,
// until it is saved again on the current one.
// covers: publishWorkflowDefinitionDraft 201 409
func TestWorkflowDraftPublishAfterAnotherVersion(t *testing.T) {
	e := newWFEnv(t)
	body := wfBodyV2("incident", "short_description")
	for i := range 3 {
		mustPublishID(t, e, "admin-a", "triage", strings.Replace(body, "PT1H", fmt.Sprintf("PT%dH", i+1), 1))
	}
	old := e.mustDraft(t, "admin-a", "triage", draftOf(body, 3))
	fresh := e.mustDraft(t, "admin-a", "fresh", draftOf(body, 0))
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	mustPublishID(t, e, "admin-a", "fresh", wfBody("incident", "short_description"))
	before := e.wfWrites(t) + e.draftRows(t)
	e.wantVersionChanged(t, e.publishDraft(t, "admin-a", "triage", "", old, `{}`), 4)
	e.wantVersionChanged(t, e.publishDraft(t, "admin-a", "fresh", "", fresh, `{}`), 1)
	if after := e.wfWrites(t) + e.draftRows(t); after != before {
		t.Errorf("a refused publish wrote:\n%s\n%s", before, after)
	}
	if c := e.mustCheck(t, "triage"); c.BaseVersion != 3 || c.CurrentVersion != 4 {
		t.Errorf("check says %d and %d, want 3 and 4", c.BaseVersion, c.CurrentVersion)
	}
	rec := e.saveDraft(t, "admin-a", "triage", old, draftOf(body, 4))
	if rec := e.publishDraft(t, "admin-a", "triage", "", rec.Header().Get("ETag"), `{}`); rec.Code != http.StatusCreated || wfParse(t, rec.Body.Bytes()).Version != 5 {
		t.Errorf("publish on the current version = %d: %s", rec.Code, rec.Body)
	}
	// The audit entry is that of the other publish route.
	var actions string
	if err := e.super.QueryRow(t.Context(), `SELECT string_agg(a.action || ' ' || coalesce(a.version_before::text, '-') || '>' || a.version_after, ', ' ORDER BY a.version_after)
FROM audit_log a JOIN workflow_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.subject_id WHERE d.tenant_id = $1 AND d.key = 'triage'`, e.a.id).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if want := "create ->1, publish 1>2, publish 2>3, publish 3>4, publish 4>5"; actions != want {
		t.Errorf("audit entries %q, want %q", actions, want)
	}
}

// CI-4, at once: a first publish of the draft and one through the other route
// make one version, and so do two publishes of the same draft.
// covers: publishWorkflowDefinitionDraft 201 404 409
func TestWorkflowDraftPublishRaces(t *testing.T) {
	e := newWFEnv(t)
	body := wfBody("incident", "short_description")
	race := func(a, b func() *httptest.ResponseRecorder) (ofA, ofB *httptest.ResponseRecorder) {
		t.Helper()
		var wg sync.WaitGroup
		wg.Go(func() { ofA = a() })
		wg.Go(func() { ofB = b() })
		wg.Wait()
		if ofA.Code != http.StatusCreated && ofB.Code != http.StatusCreated {
			t.Fatalf("no publish won: %d %s, %d %s", ofA.Code, ofA.Body, ofB.Code, ofB.Body)
		}
		return ofA, ofB
	}
	versions := func(key string) (n int) {
		t.Helper()
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id WHERE d.tenant_id = $1 AND d.key = $2`, e.a.id, key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	draftLost := 0
	for i := range 8 {
		key := fmt.Sprintf("first_%d", i)
		etag := e.mustDraft(t, "admin-a", key, draftOf(body, 0))
		direct := func() *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, wfPath+"/"+key+"/versions", "admin-a", uuid.NewString(), body)
		}
		fromDraft := func() *httptest.ResponseRecorder { return e.publishDraft(t, "admin-a", key, "", etag, `{}`) }
		// The draft publish either loses (409, the draft stays) or comes first
		// and makes version 1. The other route always adds a version.
		first, second := race(direct, fromDraft)
		if first.Code != http.StatusCreated {
			t.Fatalf("%s: the publish without a draft = %d: %s", key, first.Code, first.Body)
		}
		if second.Code == http.StatusCreated {
			if !strings.Contains(second.Body.String(), `"version":1,`) || versions(key) != 2 {
				t.Errorf("%s has %d versions, want 2 with the draft's first: %s", key, versions(key), second.Body)
			}
		} else {
			draftLost++
			e.wantVersionChanged(t, second, 1)
			if versions(key) != 1 || e.do(t, http.MethodGet, wfPath+"/"+key+"/draft", "admin-a", "", "").Header().Get("ETag") != etag {
				t.Errorf("%s: %d versions, or the draft changed", key, versions(key))
			}
		}

		twice := fmt.Sprintf("twice_%d", i)
		tag := e.mustDraft(t, "admin-a", twice, draftOf(body, 0))
		same := func() *httptest.ResponseRecorder { return e.publishDraft(t, "admin-a", twice, "", tag, `{}`) }
		lost, other := race(same, same)
		if lost.Code == http.StatusCreated {
			lost = other
		}
		if lost.Code != http.StatusNotFound && lost.Code != http.StatusPreconditionFailed {
			t.Errorf("the second publish of one draft = %d: %s", lost.Code, lost.Body)
		}
		if versions(twice) != 1 {
			t.Errorf("%s has %d versions, want 1", twice, versions(twice))
		}
	}
	t.Logf("the draft lost %d of 8 races", draftLost)
}

// covers: publishWorkflowDefinitionDraft 201 400 404 409 412 428
// covers: checkWorkflowDefinitionDraft 404
func TestWorkflowDraftPublishRefusalsAndReplay(t *testing.T) {
	e := newWFEnv(t)
	body := wfBody("incident", "short_description")
	stale := e.mustDraft(t, "admin-a", "triage", draftOf(`{}`, 0))
	etag := e.saveDraft(t, "admin-a", "triage", stale, draftOf(body, 0)).Header().Get("ETag")
	before := e.wfWrites(t) + e.draftRows(t)

	wantProblem(t, e.hdr(t, http.MethodPost, wfPath+"/triage/draft:publish", "admin-a", "", `{}`, map[string]string{"If-Match": etag}), http.StatusBadRequest, problem.ValidationFailed)
	for _, tc := range []struct {
		name, body, pointer string
		code                problem.Code
	}{
		{"not JSON", `{"x":`, "/body", problem.ValidationFailed}, {"an array", `[]`, "", problem.ValidationFailed}, {"text", `{"include_already_due": "yes"}`, "/include_already_due", problem.ValidationFailed},
		{"null", `{"include_already_due": null}`, "/include_already_due", problem.ValidationFailed}, {"an unknown member", `{"body": {}}`, "", problem.UnknownField},
	} {
		p := wantProblem(t, e.publishDraft(t, "admin-a", "triage", "", etag, tc.body), http.StatusBadRequest, tc.code)
		if tc.pointer != "" && !slices.Contains(pointers(p), tc.pointer) {
			t.Errorf("%s: errors %+v, want %s", tc.name, p.Errors, tc.pointer)
		}
	}
	wantProblem(t, e.do(t, http.MethodPost, wfPath+"/triage/draft:publish", "admin-a", "no-match", `{}`), http.StatusPreconditionRequired, problem.IfMatchRequired)
	c := decodeInto[draftConflict](t, e.publishDraft(t, "admin-a", "triage", "", stale, `{}`), http.StatusPreconditionFailed)
	if c.Code != problem.VersionConflict || c.UpdatedBy.ID != e.a.admin.PrincipalID || c.UpdatedAt == "" {
		t.Errorf("a stale If-Match = %+v", c)
	}
	mustPublishID(t, e, "admin-a", "no_draft", body)
	for _, key := range []string{"no_draft", "no_such"} {
		wantProblem(t, e.publishDraft(t, "admin-a", key, "", etag, `{}`), http.StatusNotFound, problem.NotFound)
		wantProblem(t, e.checkDraft(t, "admin-a", key), http.StatusNotFound, problem.NotFound)
	}
	wantProblem(t, e.checkDraft(t, "admin-a", "Bad-Key"), http.StatusNotFound, problem.NotFound)
	if after := e.draftRows(t); !strings.HasSuffix(before, after) {
		t.Errorf("a refused publish changed the draft:\n%s\n%s", before, after)
	}

	// The stored answer comes before everything else, although the draft is gone.
	first := e.publishDraft(t, "admin-a", "triage", "once", etag, `{}`)
	writes := e.wfWrites(t)
	again := e.publishDraft(t, "admin-a", "triage", "once", etag, `{}`)
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated || first.Body.String() != again.Body.String() || e.wfWrites(t) != writes {
		t.Errorf("first %d %s, repeat %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	wantProblem(t, e.publishDraft(t, "admin-a", "triage", "once", etag, `{"include_already_due": false}`), http.StatusConflict, problem.IdempotencyKeyReuse)
	wantProblem(t, e.publishDraft(t, "admin-a", "triage", "once", stale, `{}`), http.StatusConflict, problem.IdempotencyKeyReuse)
}

// The open runs of the check: by version, newest first, without closed runs,
// runs without a saved version, other workflows' and other tenants' runs; and
// at most 1,000 of them.
// covers: checkWorkflowDefinitionDraft 200
func TestWorkflowCheckCountsOpenRuns(t *testing.T) {
	e := newWFEnv(t)
	// Before any publish, so that they start no run of their own.
	record := map[uuid.UUID]string{
		e.a.id: e.mustCreateRec(t, "user-a", "incident", "ra", `{"short_description": "a"}`).ID,
		e.b.id: e.mustCreateRec(t, "user-b", "incident", "rb", `{"short_description": "b"}`).ID,
	}
	body := wfBody("incident", "short_description")
	v1 := mustPublishID(t, e, "admin-a", "triage", body)
	v2 := mustPublishID(t, e, "admin-a", "triage", wfBodyV2("incident", "short_description"))
	other := mustPublishID(t, e, "admin-a", "other", body)
	foreign := mustPublishID(t, e, "admin-b", "triage", body)
	e.mustDraft(t, "admin-a", "triage", draftOf(body, 2))
	runs := func(tenant uuid.UUID, version uuid.UUID, n int, closed, saved bool) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, definition_version_id, step_id, closed_at)
SELECT $1, gen_random_uuid(), $6, 'nava.interpreter', (SELECT definition_id FROM workflow_definition_versions WHERE id = $2), CASE WHEN $5 THEN $2::uuid END, gen_random_uuid(), CASE WHEN $4 THEN now() END
FROM generate_series(1, $3::int)`, tenant, version, n, closed, saved, record[tenant]); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		c := e.mustCheck(t, "triage")
		if got := fmt.Sprintf("%v %v", c.OpenRuns, c.OpenRunsCapped); got != want || c.OpenRuns == nil {
			t.Errorf("open runs %s, want %s", got, want)
		}
	}
	check("[] false")
	runs(e.a.id, v1, 3, false, true)
	runs(e.a.id, v2, 2, false, true)
	runs(e.a.id, v2, 5, true, true)
	runs(e.a.id, v2, 4, false, false)
	runs(e.a.id, other, 6, false, true)
	runs(e.b.id, foreign, 7, false, true)
	check("[{2 2} {1 3}] false")
	runs(e.a.id, v2, 991, false, true) // 1,000 with the 4 without a version
	check("[{2 993} {1 3}] false")
	runs(e.a.id, v2, 1, false, true) // 1,001
	c := e.mustCheck(t, "triage")
	total := 0
	for _, r := range c.OpenRuns {
		total += r.Count
	}
	if !c.OpenRunsCapped || total > 1000 || total < 996 {
		t.Errorf("1,001 open runs: %v, capped %v", c.OpenRuns, c.OpenRunsCapped)
	}
	if again := e.mustCheck(t, "triage"); !slices.Equal(again.OpenRuns, c.OpenRuns) {
		t.Errorf("the same runs gave %v and %v", c.OpenRuns, again.OpenRuns)
	}
}

// An open run goes on while its workflow is off: the worker still loads the
// version it is pinned to.
func TestWorkflowSwitchedOffStillLoadsForAnOpenRun(t *testing.T) {
	e := newWFEnv(t)
	id := mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	e.mustState(t, "triage", false)
	v, err := e.workerReader(t).Load(workerguard.ContextWithTenant(t.Context(), e.a.id), e.a.id, id)
	if err != nil || v.Definition == nil || len(v.StepIDs) != 3 {
		t.Errorf("loaded %+v, %v", v, err)
	}
}

// The values the check refuses because jsonb cannot hold them are those
// PostgreSQL refuses.
func TestWorkflowBodyValuesFitJSONB(t *testing.T) {
	e := newWFEnv(t)
	raw, err := os.ReadFile("../workflow/def/testdata/jsonb-values.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range decodeValues(t, raw) {
		var holds bool
		if err := e.super.QueryRow(t.Context(), `SELECT pg_input_is_valid($1, 'jsonb')`, v.Value).Scan(&holds); err != nil {
			t.Fatal(err)
		}
		if holds != v.Holds {
			t.Errorf("%s: PostgreSQL says %v, the file %v", v.Value, holds, v.Holds)
		}
	}
}

type jsonbValue struct {
	Value string `json:"value"`
	Holds bool   `json:"holds"`
}

func decodeValues(t *testing.T, raw []byte) (out []jsonbValue) {
	t.Helper()
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		t.Fatalf("%d values, %v", len(out), err)
	}
	return out
}

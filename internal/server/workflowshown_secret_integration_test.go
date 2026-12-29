//go:build integration

// Security review of TICK-1883 (PR #1583): ADR-004 R6 refuses a secret in every
// *_versions writer. A version's name, labels, result labels and layout are not
// in its audit entry, so they need the check of their own.

package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// covers: checkWorkflowDefinitionDraft 422
// covers: publishWorkflowDefinitionDraft 422
func TestWorkflowPublishRefusesASecretInWhatTheBuilderShows(t *testing.T) {
	e := newWFEnv(t)
	const secret = "https://u:canary-9b1e@example.com"
	body := strings.Replace(wfBody("incident", "short_description"), `"type": "end"`, `"type": "end", "result": "approved"`, 1)
	for i, tc := range []struct{ name, member, pointer string }{
		{"name", `"name": "` + secret + `"`, "/name"},
		{"a step's label", `"labels": {"mark": "` + secret + `"}`, "/labels/mark"},
		{"a result's label", `"result_labels": {"approved": "` + secret + `"}`, "/result_labels/approved"},
		{"a value in the layout", `"layout": {"nodes": [{"note": "` + secret + `"}]}`, "/layout/nodes/0/note"},
		// The key is the secret, so the pointer names its parent.
		{"a key in the layout", `"layout": {"nodes": {"` + secret + `": 1}}`, "/layout/nodes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("shown_%d", i)
			etag := e.mustDraft(t, "admin-a", key, fmt.Sprintf(`{"body": %s, "base_version": 0, %s}`, body, tc.member))
			before := e.wfWrites(t) + e.draftRows(t)
			want := []problem.FieldError{{Pointer: tc.pointer, Rule: "secret"}}
			check, publish := e.checkDraft(t, "admin-a", key), e.publishDraft(t, "admin-a", key, "", etag, `{}`)
			if check.Code != http.StatusUnprocessableEntity || publish.Code != http.StatusUnprocessableEntity {
				t.Fatalf("check = %d, publish = %d, want 422 from both", check.Code, publish.Code)
			}
			if p := wantProblem(t, check, http.StatusUnprocessableEntity, problem.ConfigSecretInContent); !slices.Equal(p.Errors, want) {
				t.Errorf("check: errors = %+v, want %+v", p.Errors, want)
			}
			if p := wantProblem(t, publish, http.StatusUnprocessableEntity, problem.ConfigSecretInContent); !slices.Equal(p.Errors, want) {
				t.Errorf("publish: errors = %+v, want %+v", p.Errors, want)
			}
			if strings.Contains(check.Body.String()+publish.Body.String(), "canary") {
				t.Error("an answer holds the value")
			}
			if after := e.wfWrites(t) + e.draftRows(t); after != before {
				t.Errorf("a refused publish wrote:\n%s\n%s", before, after)
			}
		})
	}
}

// POST .../versions keeps what the previous version shows, so it refuses a
// secret there too, and so does its trial run. A version written before this
// check can hold one; here SQL puts it there. Publishing a draft with other
// names is the way out.
// covers: publishWorkflowDefinitionVersion 422
func TestWorkflowPublishRefusesASecretKeptFromThePreviousVersion(t *testing.T) {
	e := newWFEnv(t)
	const secret = "https://u:canary-9b1e@example.com"
	body := strings.Replace(wfBody("incident", "short_description"), `"type": "end"`, `"type": "end", "result": "approved"`, 1)
	// 70 MB of names, each value's own path, in a layout of 100 KB.
	large := `{"` + strings.Repeat("n", 100_000) + `": [` + strings.TrimSuffix(strings.Repeat("1,", 700), ",") + `]}`
	for i, tc := range []struct {
		name, column, value string
		code                problem.Code
		pointer             string
	}{
		{"name", "name", secret, problem.ConfigSecretInContent, "/name"},
		{"a step's label", "labels", `{"mark": "` + secret + `"}`, problem.ConfigSecretInContent, "/labels/mark"},
		{"a result's label", "result_labels", `{"approved": "` + secret + `"}`, problem.ConfigSecretInContent, "/result_labels/approved"},
		{"layout", "layout", `{"note": "` + secret + `"}`, problem.ConfigSecretInContent, "/layout/note"},
		{"a layout too large to check", "layout", large, problem.ChangeTooLarge, ""},
		{"a layout nested too deep to check", "layout", `{"a": ` + nested(300) + `}`, problem.ChangeTooLarge, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("kept_%d", i)
			path := wfPath + "/" + key + "/versions"
			id := mustPublishID(t, e, "admin-a", key, body)
			cast := map[string]string{"name": "text", "layout": "json"}[tc.column]
			if cast == "" {
				cast = "jsonb"
			}
			if _, err := e.super.Exec(t.Context(), `UPDATE workflow_definition_versions SET `+tc.column+` = $2::text::`+cast+` WHERE id = $1`, id, tc.value); err != nil {
				t.Fatal(err)
			}
			refused := func(body string, code problem.Code, pointer string) {
				t.Helper()
				before := e.wfWrites(t)
				for _, query := range []string{"?dry_run=true", ""} {
					rec := e.do(t, http.MethodPost, path+query, "admin-a", uuid.NewString(), body)
					p := wantProblem(t, rec, http.StatusUnprocessableEntity, code)
					if pointer != "" && !slices.Equal(p.Errors, []problem.FieldError{{Pointer: pointer, Rule: "secret"}}) {
						t.Errorf("%q: errors = %+v, want a secret at %s", query, p.Errors, pointer)
					}
					if strings.Contains(rec.Body.String(), "canary") {
						t.Errorf("%q: the answer holds the value", query)
					}
				}
				if after := e.wfWrites(t); after != before {
					t.Errorf("a refused publish wrote:\n%s\n%s", before, after)
				}
			}
			refused(body, tc.code, tc.pointer)
			// The body comes first, in the trial as in the publish.
			refused(strings.Replace(body, `"x"`, `"`+secret+`"`, 1), problem.ConfigSecretInContent, "/steps/1/set/short_description")

			etag := e.mustDraft(t, "admin-a", key, fmt.Sprintf(`{"body": %s, "base_version": 1, "name": "Triage"}`, body))
			if rec := e.publishDraft(t, "admin-a", key, "", etag, `{}`); rec.Code != http.StatusCreated {
				t.Fatalf("publish a draft with other names = %d: %s", rec.Code, rec.Body)
			}
			if code, b := e.wfPublish(t, "admin-a", key, key+"_after", body); code != http.StatusCreated {
				t.Errorf("publish after it = %d: %s", code, b)
			}
		})
	}
}

// A layout nested too deep to check is a 422, not our error.
// covers: checkWorkflowDefinitionDraft 422
// covers: publishWorkflowDefinitionDraft 422
func TestWorkflowPublishRefusesALayoutNestedTooDeep(t *testing.T) {
	e := newWFEnv(t)
	for i, levels := range []int{300, 9_000} {
		key := fmt.Sprintf("deep_%d", i)
		etag := e.mustDraft(t, "admin-a", key, fmt.Sprintf(`{"body": %s, "base_version": 0, "layout": {"a": %s}}`, wfBody("incident", "short_description"), nested(levels)))
		before := e.wfWrites(t) + e.draftRows(t)
		wantProblem(t, e.checkDraft(t, "admin-a", key), http.StatusUnprocessableEntity, problem.ChangeTooLarge)
		wantProblem(t, e.publishDraft(t, "admin-a", key, "", etag, `{}`), http.StatusUnprocessableEntity, problem.ChangeTooLarge)
		if after := e.wfWrites(t) + e.draftRows(t); after != before {
			t.Errorf("%d levels: a refused publish wrote:\n%s\n%s", levels, before, after)
		}
	}
}

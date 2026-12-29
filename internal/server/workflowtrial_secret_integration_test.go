//go:build integration

// TICK-1883: a trial run and the check of a draft refuse what the audit entry
// of the real publish refuses, a secret and a change too large to check. Helpers
// are in workflowdrafts_integration_test.go and workflowpublish_integration_test.go.

package server_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// nested is an array of n levels.
func nested(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }

// refusedBodies are workflows without a problem of their own that the audit
// entry of a publish refuses. As version 2 of wfBody the entry compares them
// with it, so the place can differ from that in version 1.
func refusedBodies() []struct {
	name, body string
	code       problem.Code
} {
	secret := func(body string) string {
		return strings.Replace(body, `"x"`, `"https://u:canary-9b1e@example.com"`, 1)
	}
	// 70 MB of names, each value's own path, in a body of 100 KB.
	large := `{"` + strings.Repeat("n", 100_000) + `": [` + strings.TrimSuffix(strings.Repeat("1,", 700), ",") + `]}`
	return []struct {
		name, body string
		code       problem.Code
	}{
		{"a secret in a value", secret(wfBody("incident", "short_description")), problem.ConfigSecretInContent},
		{"a secret behind a new step", secret(wfBodyV2("incident", "short_description")), problem.ConfigSecretInContent},
		{"a secret with a date trigger", secret(strings.Replace(wfBody("incident", "short_description"),
			`"on": "record.created"`, `"on": "date.due", "field": "due", "offset": "P0D"`, 1)), problem.ConfigSecretInContent},
		{"nested too deep to check", strings.Replace(wfBody("incident", "short_description"), `"x"`, nested(300), 1), problem.ChangeTooLarge},
		{"nested far too deep to check", strings.Replace(wfBody("incident", "short_description"), `"x"`, nested(9_000), 1), problem.ChangeTooLarge},
		{"too large to check", strings.Replace(wfBody("incident", "short_description"), `"x"`, large, 1), problem.ChangeTooLarge},
	}
}

// eachRefusedBody runs f for every refused body, once as a first version and once as
// a change of version 1, with the workflow's key and current version.
func eachRefusedBody(t *testing.T, f func(t *testing.T, e *etEnv, key, body string, code problem.Code, current int)) {
	t.Helper()
	e := newDateEnv(t)
	for i, tc := range refusedBodies() {
		for current, state := range []string{"first version", "changed version"} {
			t.Run(tc.name+", "+state, func(t *testing.T) {
				key := string(rune('a'+i)) + "_" + strings.ReplaceAll(state, " ", "_")
				if current > 0 {
					mustPublishID(t, e, "admin-a", key, wfBody("incident", "short_description"))
				}
				f(t, e, key, tc.body, tc.code, current)
			})
		}
	}
}

// wantSameRefusal compares the trial's answer with the real publish's.
func wantSameRefusal(t *testing.T, trial, publish *httptest.ResponseRecorder, code problem.Code) {
	t.Helper()
	want := wantProblem(t, publish, http.StatusUnprocessableEntity, code)
	got := wantProblem(t, trial, http.StatusUnprocessableEntity, code)
	if !slices.Equal(got.Errors, want.Errors) {
		t.Errorf("the trial says %+v, the publish %+v", got.Errors, want.Errors)
	}
	if code == problem.ConfigSecretInContent && (len(got.Errors) != 1 || got.Errors[0].Rule != "secret" || !strings.HasPrefix(got.Errors[0].Pointer, "/steps")) {
		t.Errorf("errors = %+v, want one secret in a step", got.Errors)
	}
	for _, rec := range []*httptest.ResponseRecorder{trial, publish} {
		if strings.Contains(rec.Body.String(), "canary") {
			t.Errorf("the answer holds the value: %s", rec.Body)
		}
	}
}

// storedCanaries counts the stored idempotency answers that hold the value.
func (e *etEnv) storedCanaries(t *testing.T) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM idempotency_keys k WHERE k::text LIKE '%canary%'
		OR position('canary'::bytea IN k.response_body) > 0`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// covers: publishWorkflowDefinitionVersion 422
func TestWorkflowTrialPublishRefusesWhatThePublishRefuses(t *testing.T) {
	eachRefusedBody(t, func(t *testing.T, e *etEnv, key, body string, code problem.Code, _ int) {
		counts, path := e.rowCounts(t), wfPath+"/"+key+"/versions"
		trial := e.do(t, http.MethodPost, path+"?dry_run=true", "admin-a", uuid.NewString(), body)
		if after := e.rowCounts(t); !slices.Equal(counts, after) {
			t.Errorf("the trial wrote:\n%v\n%v", counts, after)
		}
		publish := e.do(t, http.MethodPost, path, "admin-a", uuid.NewString(), body)
		wantSameRefusal(t, trial, publish, code)
		if after := e.rowCounts(t); !slices.Equal(withoutIdempotencyKeys(counts), withoutIdempotencyKeys(after)) {
			t.Errorf("the refused publish wrote:\n%v\n%v", counts, after)
		}
		if n := e.storedCanaries(t); n != 0 {
			t.Errorf("%d stored answers hold the value", n)
		}
	})
}

// covers: checkWorkflowDefinitionDraft 200 422
// covers: publishWorkflowDefinitionDraft 422
func TestWorkflowDraftCheckRefusesWhatThePublishRefuses(t *testing.T) {
	eachRefusedBody(t, func(t *testing.T, e *etEnv, key, body string, code problem.Code, current int) {
		etag := e.mustDraft(t, "admin-a", key, draftOf(body, current))
		// Saving a draft stores its answer, and so the draft, under the save's key.
		counts, saved := e.rowCounts(t), e.storedCanaries(t)
		check := e.checkDraft(t, "admin-a", key)
		if after := e.rowCounts(t); !slices.Equal(counts, after) {
			t.Errorf("the check wrote:\n%v\n%v", counts, after)
		}
		publish := e.publishDraft(t, "admin-a", key, "", etag, `{}`)
		wantSameRefusal(t, check, publish, code)
		if after := e.rowCounts(t); !slices.Equal(withoutIdempotencyKeys(counts), withoutIdempotencyKeys(after)) {
			t.Errorf("the refused publish wrote:\n%v\n%v", counts, after)
		}
		if n := e.storedCanaries(t); n != saved {
			t.Errorf("%d more stored answers hold the value", n-saved)
		}
		if current == 0 {
			return
		}

		// Another version since the draft was made comes first in a publish, and
		// the check says so with its two versions.
		mustPublishID(t, e, "admin-a", key, wfBodyV2("incident", "short_description"))
		if c := e.mustCheck(t, key); c.BaseVersion != 1 || c.CurrentVersion != 2 || len(c.Problems) != 0 {
			t.Errorf("check of an old draft = %+v", c)
		}
		e.wantVersionChanged(t, e.publishDraft(t, "admin-a", key, "", etag, `{}`), 2)
	})
}

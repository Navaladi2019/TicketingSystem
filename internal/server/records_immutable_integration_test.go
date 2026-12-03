//go:build integration

// P6-13 (ADR-005 §3.4 rule 2, Sec C7): PATCH of an x-nava-immutable property
// against a real PostgreSQL, through the real handler.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// immutableTypeBody is an entity type whose branch and serial are immutable.
func immutableTypeBody(key, prefix string) string {
	return fmt.Sprintf(`{"key": %q, "name": "Type %s", "number_prefix": %q, "definition": {"schema": {
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["short_description", "state"],
  "properties": {
    "short_description": {"type": "string", "minLength": 1},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "branch": {"type": "string", "x-nava-immutable": true},
    "serial": {"type": "string", "x-nava-immutable": true},
    "note": {"type": "string"}
  }},
  "fixed_columns": {"state": "state"},
  "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}}`,
		key, key, prefix)
}

// immutableProblem is the part of a field_immutable body the test checks.
type immutableProblem struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
	Errors []struct {
		Pointer string `json:"pointer"`
		Rule    string `json:"rule"`
	} `json:"errors"`
}

// covers: patchRecord 422
func TestPatchImmutableFieldIs422AndWritesNothing(t *testing.T) {
	e := newETEnvWith(t)
	for tok, key := range map[string]string{"admin-a": "im-a", "admin-b": "im-b"} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tok, key, immutableTypeBody("asset", "AST")); rec.Code != http.StatusCreated {
			t.Fatalf("seed type as %s = %d: %s", tok, rec.Code, rec.Body)
		}
	}
	// Create sets the immutable properties normally.
	r := e.mustCreateRec(t, "user-a", "asset", "c1", `{"short_description": "laptop", "branch": "secret-branch-1", "serial": "SN-1"}`)
	if r.Data["branch"] != "secret-branch-1" || r.Data["serial"] != "SN-1" {
		t.Fatalf("create data = %v, want branch and serial set", r.Data)
	}
	get := func() string {
		t.Helper()
		rec := e.do(t, http.MethodGet, "/api/v1/records/asset/"+r.ID, "user-a", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get = %d: %s", rec.Code, rec.Body)
		}
		return rec.Header().Get("ETag") + " " + rec.Body.String()
	}
	stored, audits := get(), e.auditCount(t, r.ID)

	for name, c := range map[string]struct {
		body     string
		pointers []string
	}{
		"change":         {`{"data": {"branch": "other"}}`, []string{"/data/branch"}},
		"remove (null)":  {`{"data": {"branch": null}}`, []string{"/data/branch"}},
		"two, sorted":    {`{"data": {"serial": "SN-2", "branch": "other", "note": "n"}}`, []string{"/data/branch", "/data/serial"}},
		"with a refusal": {`{"data": {"serial": "SN-2", "short_description": ""}}`, []string{"/data/serial"}},
	} {
		t.Run(name, func(t *testing.T) {
			// The same refused PATCH twice is refused twice.
			for range 2 {
				rec := e.patch(t, "user-a", "asset", r.ID, `W/"1"`, c.body)
				var p immutableProblem
				if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
					t.Fatalf("body: %v: %s", err, rec.Body)
				}
				if rec.Code != http.StatusUnprocessableEntity || p.Status != 422 || p.Code != "field_immutable" {
					t.Fatalf("PATCH %s = %d %s: %s", c.body, rec.Code, p.Code, rec.Body)
				}
				var pointers []string
				for _, fe := range p.Errors {
					pointers = append(pointers, fe.Pointer)
					if fe.Rule != "immutable" {
						t.Errorf("rule = %q, want immutable", fe.Rule)
					}
				}
				if !reflect.DeepEqual(pointers, c.pointers) {
					t.Errorf("pointers = %q, want %q", pointers, c.pointers)
				}
				// Neither the stored value nor the sent one is echoed.
				for _, v := range []string{"secret-branch-1", "SN-1", "other", "SN-2"} {
					if strings.Contains(rec.Body.String(), v) {
						t.Errorf("body carries the value %q: %s", v, rec.Body)
					}
				}
			}
		})
	}
	if got := get(); got != stored {
		t.Errorf("record after the refusals = %s, want unchanged %s", got, stored)
	}
	if got := e.auditCount(t, r.ID); got != audits {
		t.Errorf("audit rows = %d, want %d: a refusal writes nothing", got, audits)
	}

	// Tenant B patching tenant A's record gets the 404, not field_immutable.
	if rec := e.patch(t, "user-b", "asset", r.ID, `W/"1"`, `{"data": {"branch": "other"}}`); rec.Code != http.StatusNotFound {
		t.Errorf("tenant B PATCH = %d, want 404: %s", rec.Code, rec.Body)
	}

	// The same value is accepted, and a property not yet held is set once.
	rec := e.patch(t, "user-a", "asset", r.ID, `W/"1"`, `{"data": {"branch": "secret-branch-1", "note": "n"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH with the same value = %d: %s", rec.Code, rec.Body)
	}
	empty := e.mustCreateRec(t, "user-a", "asset", "c2", `{"short_description": "desk"}`)
	if rec := e.patch(t, "user-a", "asset", empty.ID, `W/"1"`, `{"data": {"branch": "b"}}`); rec.Code != http.StatusOK {
		t.Fatalf("fill from absent = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.patch(t, "user-a", "asset", empty.ID, `W/"2"`, `{"data": {"branch": "c"}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("second set = %d, want 422: %s", rec.Code, rec.Body)
	}
}

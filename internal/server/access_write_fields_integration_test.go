//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// writeFieldsPolicy is a publish body with one policy of the caller's own
// records with fields.
func writeFieldsPolicy(format int, ops, fields string) string {
	if format == 1 {
		return `{"rules": [{"id": "own", "ops": ` + ops + `, "fields": ` + fields + `, "who": {"requester": true}}]}`
	}
	return `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "own", "ops": ` + ops + `, "fields": ` + fields + `, "when": ` + requesterWhen + `}]}}`
}

// ADR-010-A7 A7-1: a write policy is published, stored and read back with its
// fields, in either format.
// covers: putEntityTypeAccess 200
// covers: getEntityTypeAccess 200
func TestPutAccessStoresWriteFields(t *testing.T) {
	e := newPatchEnv(t)
	for i, format := range []int{1, 2} {
		body := writeFieldsPolicy(format, `["read", "write"]`, `["short_description", "note"]`)
		rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("wf-ok-%d", i), etag1(int64(i+1)), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d: %s", body, rec.Code, rec.Body)
		}
		got := e.access(t, http.MethodGet, accessPath, "admin-a", "", "", "")
		if p := decodeAccess(t, got).Rules.Policies; len(p) != 1 || fmt.Sprint(p[0]["fields"]) != "[short_description note]" {
			t.Errorf("GET after %s = %s", body, got.Body)
		}
	}
}

// A7-5: each malformed list is refused at its pointer, in either format, and
// writes nothing.
// covers: putEntityTypeAccess 422
func TestPutAccessRefusesMalformedWriteFields(t *testing.T) {
	e := newPatchEnv(t)
	for i, tc := range []struct{ name, ops, fields, want string }{
		{"without write", `["read"]`, `["note"]`, "/fields value"},
		{"empty", `["write"]`, `[]`, "/fields empty"},
		{"a name twice", `["write"]`, `["note", "note"]`, "/fields/1 duplicate"},
		{"not a property", `["write"]`, `["note", "gone"]`, "/fields/1 field"},
		{"not an array", `["write"]`, `null`, "/fields type"},
	} {
		for format, at := range map[int]string{1: "/rules/0", 2: "/rules/policies/0"} {
			versions, entries := e.aclCounts(t)
			rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("wf-bad-%d-%d", i, format), `W/"1"`, writeFieldsPolicy(format, tc.ops, tc.fields))
			wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
			if got := pointerRules(t, rec); len(got) != 1 || got[0] != at+tc.want {
				t.Errorf("%s, format %d: errors %v, want only %q", tc.name, format, got, at+tc.want)
			}
			if v, n := e.aclCounts(t); v != versions || n != entries {
				t.Errorf("%s, format %d: wrote versions %d -> %d, entries %d -> %d", tc.name, format, versions, v, entries, n)
			}
		}
	}
}

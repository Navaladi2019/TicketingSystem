//go:build integration

// TICK-1455 (ADR-004 R3): a version's audit entry covers the whole version,
// not only its schema, against a real PostgreSQL through the real handler.

package server_test

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// recomputeContentSHA256 is how anyone with the database checks an entry's
// content_sha256. It is written out here, not shared with the code under test.
const recomputeContentSHA256 = `
SELECT encode(sha256(convert_to(jsonb_build_object(
  'schema_sha256', encode(sha256(convert_to(v.schema::text, 'UTF8')), 'hex'),
  'fixed_columns', v.fixed_columns,
  'states', v.states,
  'layout', v.layout,
  'number_format', CASE WHEN num_nonnulls(v.number_format_id, v.number_format_version, v.number_compiled) > 0 THEN
    jsonb_build_object('id', v.number_format_id, 'version', v.number_format_version, 'compiled', v.number_compiled) END
)::text, 'UTF8')), 'hex')
FROM entity_definition_versions v WHERE v.tenant_id = $1 AND v.version = $2`

type etPatchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

// versionEntry is the one config entry of tenant A's version n: its hash and diff.
func (e *etEnv) versionEntry(t *testing.T, n int) (string, []etPatchOp) {
	t.Helper()
	var sum, diff string
	if err := e.super.QueryRow(t.Context(), `
SELECT encode(content_sha256, 'hex'), diff::text FROM audit_log
WHERE tenant_id = $1 AND domain = 'config' AND subject_type = 'entity_definition' AND version_after = $2 AND source <> 'system'`,
		e.a.id, n).Scan(&sum, &diff); err != nil {
		t.Fatalf("entry of version %d: %v", n, err)
	}
	var ops []etPatchOp
	if err := json.Unmarshal([]byte(diff), &ops); err != nil {
		t.Fatalf("diff %s: %v", diff, err)
	}
	return sum, ops
}

func (e *etEnv) recomputed(t *testing.T, n int) string {
	t.Helper()
	var sum string
	if err := e.super.QueryRow(t.Context(), recomputeContentSHA256, e.a.id, n).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	return sum
}

const etReopenTail = `"fixed_columns": {"state": "state"},
    "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}, {"from": "closed", "to": "new"}]}`

// covers: publishEntityTypeVersion 201
func TestAuditEntryCoversTheWholeVersion(t *testing.T) {
	e := newLinkEnv(t)
	e.createType(t, "incident", "INC")
	f := e.createFormat(t, "admin-a", "monthly", linkSlash)
	reopen := func(extra string) string {
		return fmt.Sprintf(`{"definition": {"schema": %s, %s}%s}`, etSchema, etReopenTail, extra)
	}
	prev, _ := e.versionEntry(t, 1)
	if got := e.recomputed(t, 1); got != prev {
		t.Errorf("create entry hash = %s, recomputed %s", prev, got)
	}
	for i, c := range []struct{ name, body, under string }{
		{"layout", layoutBody(etSchema, etLayout), "/layout"},
		{"states", reopen(""), "/states/transitions"},
		{"number format", reopen(`, "number_format": ` + ref(f, 1)), "/number_format"},
		{"number format removed", reopen(`, "number_format": null`), "/number_format"},
		{"schema", strings.Replace(reopen(""), `a <b>&amp; tag`, "changed", 1), "/schema/properties/note/description"},
	} {
		version := i + 2
		if rec := e.publish(t, "admin-a", "incident", "", c.body); rec.Code != http.StatusCreated {
			t.Fatalf("%s = %d: %s", c.name, rec.Code, rec.Body)
		}
		sum, ops := e.versionEntry(t, version)
		if sum == prev {
			t.Errorf("%s: content_sha256 did not change", c.name)
		}
		if got := e.recomputed(t, version); got != sum {
			t.Errorf("%s: content_sha256 = %s, recomputed %s", c.name, sum, got)
		}
		if len(ops) == 0 {
			t.Errorf("%s: the diff is empty", c.name)
		}
		for _, op := range ops {
			if !strings.HasPrefix(op.Path, c.under) {
				t.Errorf("%s: the diff touches %s, want only %s", c.name, op.Path, c.under)
			}
		}
		prev = sum
	}

	// What an admin reads: the create entry's document has every member, and
	// the layout publish shows the layout. Tenant B's admin sees neither.
	_, created := e.versionEntry(t, 1)
	var doc map[string]json.RawMessage
	if len(created) != 1 || json.Unmarshal(created[0].Value, &doc) != nil || len(doc) != 5 ||
		string(doc["layout"]) != "null" || string(doc["number_format"]) != "null" {
		t.Errorf("create diff = %+v, want the five-member document", created)
	}
	rec, page := e.auditGet(t, "admin-a", "?subject_type=entity_definition&limit=200")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"Main `) && !strings.Contains(rec.Body.String(), `"title": "Main `) {
		t.Errorf("the audit log does not show the published layout: %d %s", rec.Code, rec.Body)
	}
	var ids []string
	for _, it := range page.Items {
		ids = append(ids, it.ID)
	}
	_, other := e.auditGet(t, "admin-b", "?limit=200")
	for _, it := range other.Items {
		if slices.Contains(ids, it.ID) {
			t.Errorf("tenant B's admin sees tenant A's entry %s", it.ID)
		}
	}
	if _, bySubject := e.auditGet(t, "admin-b", "?subject_id="+page.Items[0].SubjectID); len(bySubject.Items) != 0 {
		t.Errorf("tenant B's admin reads %d entries of tenant A's type", len(bySubject.Items))
	}
}

// Altering any covered column leaves the entry's hash behind.
func TestAlteringAStoredVersionBreaksItsAuditHash(t *testing.T) {
	e := newLinkEnv(t)
	e.createType(t, "incident", "INC")
	f := e.createFormat(t, "admin-a", "monthly", linkSlash)
	body := strings.TrimSuffix(layoutBody(etSchema, etLayout), "}") + `, "number_format": ` + ref(f, 1) + `}`
	if rec := e.publish(t, "admin-a", "incident", "", body); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	sum, _ := e.versionEntry(t, 2)
	if got := e.recomputed(t, 2); got != sum {
		t.Fatalf("content_sha256 = %s, recomputed %s", sum, got)
	}
	for name, set := range map[string]string{
		"schema":                `schema = '{}'::json, schema_sha256 = sha256(convert_to('{}', 'UTF8'))`,
		"fixed_columns":         `fixed_columns = '{}'`,
		"states":                `states = jsonb_set(states, '{transitions}', '[]')`,
		"layout":                `layout = jsonb_set(layout, '{sections,0,title}', '"Altered"')`,
		"layout removed":        `layout = NULL`,
		"number_format_id":      `number_format_id = gen_random_uuid()`,
		"number_format_version": `number_format_version = 99`,
		"number_compiled":       `number_compiled = '{}'`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := e.super.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			// Triggers and foreign keys off: what someone with the database can do.
			for _, q := range []string{"SET LOCAL session_replication_role = replica",
				"UPDATE entity_definition_versions SET " + set + " WHERE tenant_id = '" + e.a.id.String() + "' AND version = 2"} {
				if _, err := tx.Exec(t.Context(), q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			var got string
			if err := tx.QueryRow(t.Context(), recomputeContentSHA256, e.a.id, 2).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got == sum {
				t.Error("the altered version still matches its audit entry")
			}
		})
	}
}

// covers: publishEntityTypeVersion 422
// covers: putEntityTypeAccess 422
func TestSecretInALayoutTitleIsRefusedAtItsPointer(t *testing.T) {
	const secret = "AKIA" + "ABCDEFGHIJKLMNOP"
	e := newETEnv(t)
	etCreateIncident(t, e)
	path := "/api/v1/entity-types/incident/access"
	etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
	before := e.etWrites(t)
	acl, _ := e.aclCounts(t)
	body := layoutBody(etSchema, `{"format":1,"sections":[{"key":"a","title":"A","fields":[]},{"key":"b","title":"`+secret+`","fields":[]}]}`)
	rules := `{"rules":[{"id":"r1","ops":["read"],"who":{"groups":[` + uuidList(e.a.adminGroup) + `]}}],`
	for name, refused := range map[string]func() (string, etProblem){
		"publish": func() (string, etProblem) {
			rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-sec", body)
			return rec.Body.String(), wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
		},
		"coupled publish": func() (string, etProblem) {
			rec := e.access(t, http.MethodPut, path, "admin-a", "k-sec-acl", etag, strings.Replace(body, "{", rules, 1))
			return rec.Body.String(), wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
		},
	} {
		text, p := refused()
		if got := pointers(p); !slices.Equal(got, []string{"/definition/layout/sections/1/title"}) {
			t.Errorf("%s: pointers %v, want /definition/layout/sections/1/title", name, got)
		}
		if strings.Contains(text, secret) {
			t.Errorf("%s: the response echoes the secret", name)
		}
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Error("the log carries the secret")
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("versions, audit, outbox rows = %v, were %v", after, before)
	}
	if n, _ := e.aclCounts(t); n != acl {
		t.Errorf("%v ACL versions, were %v", n, acl)
	}
}

// covers: publishEntityTypeVersion 201
func TestReplayedLayoutPublishWritesOneEntry(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	for range 2 {
		if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout)); rec.Code != http.StatusCreated {
			t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
		}
	}
	rows := etAuditRows(t, e)
	if len(rows) != 2 || hex.EncodeToString(rows[1].ContentSHA) != e.recomputed(t, 2) {
		t.Errorf("entries = %+v, want the create and one publish of the whole version", rows)
	}
}

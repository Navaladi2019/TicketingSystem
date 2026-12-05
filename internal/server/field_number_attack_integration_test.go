//go:build integration

// TICK-682 (PLAN-006 P6-16; ADR-005 §3.4 [Sec C5-C7], I5): adversarial tests
// for "a role reads a masked field's value through a record number". Each
// attack is one test through the real nava-core handler over a throwaway
// PostgreSQL as nava_app; each fails if its guard is removed
// (docs/security/s19-field-number-attacks.md lists the rows and the guards).

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// tenantRows is every row of the tables a type, ACL or numbering publish
// writes, for one tenant, as text in a stable order. Read as the superuser,
// so RLS hides nothing: two snapshots compare byte for byte.
func (e *etEnv) tenantRows(t *testing.T, tenant uuid.UUID) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{
		"entity_definitions", "entity_definition_versions", "acl_versions",
		"numbering_epochs", "number_formats", "number_format_versions", "audit_log",
	} {
		var s string
		q := fmt.Sprintf(`SELECT coalesce(string_agg(x::text, E'\n' ORDER BY x::text), '') FROM %s x WHERE x.tenant_id = $1`, table)
		if err := e.super.QueryRow(t.Context(), q, tenant).Scan(&s); err != nil {
			t.Fatalf("snapshot %s: %v", table, err)
		}
		out[table] = s
	}
	return out
}

func sameRows(t *testing.T, who string, before, after map[string]string) {
	t.Helper()
	for table, b := range before {
		if after[table] != b {
			t.Errorf("%s: %s rows changed:\nbefore:\n%s\nafter:\n%s", who, table, b, after[table])
		}
	}
}

// pinIn is the current definition version of key in tenant: its version and
// its compiled number format ("" for the default numbering).
func (e *etEnv) pinIn(t *testing.T, tenant uuid.UUID, key string) (version int, compiled string) {
	t.Helper()
	var c *string
	if err := e.super.QueryRow(t.Context(), `
SELECT v.version, v.number_compiled::text
FROM entity_definitions d
JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE d.tenant_id = $1 AND d.key = $2`, tenant, key).Scan(&version, &c); err != nil {
		t.Fatal(err)
	}
	if c != nil {
		compiled = *c
	}
	return version, compiled
}

// setupBranchVisa creates "visa" in the token's tenant and links it to a
// format of that tenant that puts {field:branch} in every number.
func (e *linkEnv) setupBranchVisa(t *testing.T, token string) {
	t.Helper()
	schema := branchETSchema(true, true, branchEnum)
	body := fmt.Sprintf(`{"key": "visa", "name": "Visa", "number_prefix": "VISA", "definition": {"schema": %s, %s}}`, schema, etDefTail)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", token, linkKey("ct"), body); rec.Code != http.StatusCreated {
		t.Fatalf("%s create type = %d: %s", token, rec.Code, rec.Body)
	}
	f := e.createFormat(t, token, "by_branch", branchFormat)
	pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, schema, etDefTail, ref(f, 1))
	if rec := e.publish(t, token, "visa", "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("%s link = %d: %s", token, rec.Code, rec.Body)
	}
}

// accessETag is the ETag of the type's newest ACL version for the token.
func (e *linkEnv) accessETag(t *testing.T, token, key string) string {
	t.Helper()
	rec := e.access(t, http.MethodGet, "/api/v1/entity-types/"+key+"/access", token, "", "", "")
	if rec.Code == http.StatusNotFound {
		return `W/"0"`
	}
	return rec.Header().Get("ETag")
}

// coupledDropBody is a PUT access body that reads to group, masks branch for
// group, and publishes a new visa version on the default numbering.
func coupledDropBody(group uuid.UUID) string {
	g := uuidList(group)
	return fmt.Sprintf(`{"rules": [{"id": "r1", "ops": ["read", "write"], "who": {"groups": [%s]}}],
  "masks": [{"field": "branch", "read": {"groups": [%s]}, "write": {"groups": [%s]}}],
  "definition": {"schema": %s, %s}, "number_format": null}`, g, g, g, branchETSchema(true, true, branchEnum), etDefTail)
}

// Row 1 (deferred from TICK-681, I5 review note on PR #1054): a real rival.
// Tenants A and B each own a "visa" type linked to their own {field:branch}
// format. B's coupled PUT .../visa/access changes only B's ACL, definition
// and epoch rows; A's rows stay byte-identical. Then the reverse.
// covers: putEntityTypeAccess 200
func TestFieldNumberAttackRivalTenantCoupledPublishTouchesOnlyItsOwnRows(t *testing.T) {
	e := newLinkEnv(t)
	e.setupBranchVisa(t, "admin-a")
	e.setupBranchVisa(t, "admin-b")
	path := "/api/v1/entity-types/visa/access"

	for _, side := range []struct {
		token       string
		self, rival uuid.UUID
		group       uuid.UUID
		rivalToken  string
	}{
		{"admin-b", e.b.id, e.a.id, e.b.adminGroup, "admin-a"},
		{"admin-a", e.a.id, e.b.id, e.a.adminGroup, "admin-b"},
	} {
		t.Run(side.token, func(t *testing.T) {
			rival := e.tenantRows(t, side.rival)
			rivalPin, rivalFmt := e.pinIn(t, side.rival, "visa")
			ownPin, _ := e.pinIn(t, side.self, "visa")
			rec := e.access(t, http.MethodPut, path, side.token, linkKey("acl"), e.accessETag(t, side.token, "visa"), coupledDropBody(side.group))
			if rec.Code != http.StatusOK {
				t.Fatalf("own coupled publish = %d: %s", rec.Code, rec.Body)
			}
			sameRows(t, "rival tenant", rival, e.tenantRows(t, side.rival))
			if v, c := e.pinIn(t, side.rival, "visa"); v != rivalPin || c != rivalFmt {
				t.Errorf("rival pin v%d -> v%d, format kept=%v", rivalPin, v, c == rivalFmt)
			}
			if v, c := e.pinIn(t, side.self, "visa"); v != ownPin+1 || c != "" {
				t.Errorf("own pin v%d -> v%d compiled %q, want the next version on the default numbering", ownPin, v, c)
			}
		})
	}
}

// Row 2: a schema-version upgrade that drops a §3.4 rule from the field while
// the format still uses it, on every route that publishes a definition. Each
// is refused with the rule, writes nothing, and the field stays immutable on
// a stored record.
// covers: publishEntityTypeVersion 422
// covers: putEntityTypeAccess 422
// covers: patchRecord 422
func TestFieldNumberAttackSchemaUpgradeCannotDropAFieldRule(t *testing.T) {
	e := newLinkEnv(t)
	e.setupBranchVisa(t, "admin-a")
	r := e.mustCreateRec(t, "admin-a", "visa", linkKey("rec"), `{"short_description": "a", "branch": "bangalore"}`)
	if !strings.Contains(r.Number, "/BLR/") {
		t.Fatalf("number %q does not carry the branch code", r.Number)
	}
	secret := strings.Replace(branchETSchema(true, true, branchEnum), `"x-nava-immutable": true`, `"x-nava-immutable": true, "x-nava-secret": true`, 1)
	// rule is the §3.4 rule named by number_format_invalid; "" where an
	// earlier publish check (the breaking-change or secret-in-content check)
	// refuses the version first, with another 422.
	for _, tc := range []struct{ name, schema, rule string }{
		{"drop x-nava-immutable", branchETSchema(true, false, branchEnum), "immutable"},
		{"drop required", branchETSchema(false, true, branchEnum), ""},
		{"drop the enum", branchETSchema(true, true, ""), ""},
		{"widen the enum past the mapping", branchETSchema(true, true, `, "enum": ["bangalore", "chennai", "delhi"]`), "enum"},
		{"mark the field secret", secret, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v0, c0 := e.pinIn(t, e.a.id, "visa")
			rows := e.tenantRows(t, e.a.id)
			// POST .../versions with number_format omitted keeps the pinned format.
			direct := fmt.Sprintf(`{"definition": {"schema": %s, %s}}`, tc.schema, etDefTail)
			rec := e.publish(t, "admin-a", "visa", "", direct)
			if tc.rule == "" {
				if rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("direct publish = %d, want 422: %s", rec.Code, rec.Body)
				}
			} else {
				p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.NumberFormatInvalid)
				if len(p.Errors) != 1 || p.Errors[0].Rule != tc.rule {
					t.Errorf("direct errors = %+v, want rule %s", p.Errors, tc.rule)
				}
			}
			// The same definition carried by a PUT access body (TICK-681's
			// coupled publish), with no number_format: the link is kept.
			coupled := fmt.Sprintf(`{"rules": [{"id": "rw", "ops": ["read", "write"], "who": {"groups": [%s]}}], "definition": {"schema": %s, %s}}`,
				uuidList(e.a.adminGroup), tc.schema, etDefTail)
			if rec := e.access(t, http.MethodPut, "/api/v1/entity-types/visa/access", "admin-a", linkKey("acl"), e.accessETag(t, "admin-a", "visa"), coupled); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("coupled publish = %d, want 422: %s", rec.Code, rec.Body)
			}
			if v, c := e.pinIn(t, e.a.id, "visa"); v != v0 || c != c0 {
				t.Errorf("pin v%d -> v%d: a refused upgrade moved the type", v0, v)
			}
			sameRows(t, "refused upgrade", rows, e.tenantRows(t, e.a.id))
		})
	}
	// The stored record's branch stays immutable on the version it runs under.
	rec := e.patch(t, "admin-a", "visa", r.ID, `W/"1"`, `{"data": {"branch": "chennai"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.FieldImmutable)
	if strings.Contains(rec.Body.String(), "bangalore") || strings.Contains(rec.Body.String(), "chennai") {
		t.Errorf("the refusal echoes a branch value: %s", rec.Body)
	}
}

// Row 3: the mask comes first, the field token second. visa is on a format
// without the field and masks branch (allowed); the format's next version
// adds {field:branch}. Neither "re-publish linked types" nor a direct link
// may move visa onto it.
// covers: republishLinkedTypes 200
// covers: publishEntityTypeVersion 422
func TestFieldNumberAttackFieldTokenAddedAfterTheMaskIsRefusedOnEveryLinkRoute(t *testing.T) {
	e := newLinkEnv(t)
	schema := branchETSchema(true, true, branchEnum)
	body := fmt.Sprintf(`{"key": "visa", "name": "Visa", "number_prefix": "VISA", "definition": {"schema": %s, %s}}`, schema, etDefTail)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	plain := `{"template":"{prefix}-{yyyy}-{seq:3}","overflow":"refuse"}`
	f := e.createFormat(t, "admin-a", "evolving", plain)
	pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, schema, etDefTail, ref(f, 1))
	if rec := e.publish(t, "admin-a", "visa", "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("link v1 = %d: %s", rec.Code, rec.Body)
	}
	g := uuidList(e.a.adminGroup)
	acl := `{"rules": [{"id": "rw", "ops": ["read", "write"], "who": {"groups": [` + g + `]}}, {"id": "req", "ops": ["read"], "who": {"requester": true}}],
  "masks": [{"field": "branch", "read": {"groups": [` + g + `]}, "write": {"groups": [` + g + `]}}]}`
	if rec := e.access(t, http.MethodPut, "/api/v1/entity-types/visa/access", "admin-a", linkKey("acl"), e.accessETag(t, "admin-a", "visa"), acl); rec.Code != http.StatusOK {
		t.Fatalf("mask on a field the format does not use = %d: %s", rec.Code, rec.Body)
	}
	e.publishFormat(t, f, 1, branchFormat)
	v0, c0 := e.pinOf(t, "visa").version, *e.pinOf(t, "visa").compiled

	got := decodeRepublish(t, e.republish(t, "admin-a", f, 2))
	if len(got.Results) != 1 || got.Results[0].EntityType != "visa" || got.Results[0].Status != "refused" {
		t.Errorf("republish results = %+v, want visa refused", got.Results)
	} else if r := got.Results[0]; r.Code != string(problem.NumberFormatInvalid) || len(r.Errors) != 1 || r.Errors[0].Rule != "masked" {
		t.Errorf("republish line = code %q errors %+v, want number_format_invalid with rule masked", r.Code, r.Errors)
	}
	direct := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, schema, etDefTail, ref(f, 2))
	if rec := e.publish(t, "admin-a", "visa", "", direct); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("direct link to v2 = %d, want 422: %s", rec.Code, rec.Body)
	}
	if p := e.pinOf(t, "visa"); p.version != v0 || *p.compiled != c0 {
		t.Errorf("visa moved from v%d to v%d onto the masked field", v0, p.version)
	}
	// A record created now carries no branch code.
	r := e.mustCreateRec(t, "admin-a", "visa", linkKey("rec"), `{"short_description": "a", "branch": "bangalore"}`)
	if strings.Contains(r.Number, "BLR") {
		t.Errorf("number %q carries the masked branch", r.Number)
	}
}

// Row 4: reference-code tokens (deferred by ADR-005 §3.4 rule 3, Sec C6) are
// refused at every entry point that compiles a template: format create and
// format publish. A {field:<key>} token over a reference property compiles
// but cannot be linked (rule enum).
// covers: createNumberFormat 422
// covers: publishNumberFormatVersion 422
// covers: publishEntityTypeVersion 422
func TestFieldNumberAttackReferenceCodeTokensAreRefusedAtEveryEntryPoint(t *testing.T) {
	e := newLinkEnv(t)
	f := e.createFormat(t, "admin-a", "base", `{"template":"{prefix}-{seq:4}","overflow":"refuse"}`)
	for _, tmpl := range []string{
		"{prefix}/{ref:requester_id}/{seq:3}",
		"{prefix}/{reference:group}/{seq:3}",
		"{prefix}/{field:group.code}/{seq:3}",
		"{prefix}/{field:group/code}/{seq:3}",
		"{prefix}/{field:Group}/{seq:3}",
		"{prefix}/{field:requester_id.code}/{seq:3}",
		"{prefix}/{code:group}/{seq:3}",
	} {
		doc := fmt.Sprintf(`{"template":%q,"overflow":"refuse"}`, tmpl)
		create := e.do(t, http.MethodPost, nfPath, "admin-a", linkKey("cf"), fmt.Sprintf(`{"key":"ref_%d","document":%s}`, linkSeq.Add(1), doc))
		wantProblem(t, create, http.StatusUnprocessableEntity, problem.NumberFormatInvalid)
		put := e.doIf(t, http.MethodPut, nfPath+"/"+f, "admin-a", linkKey("pf"), `W/"1"`, fmt.Sprintf(`{"document":%s}`, doc))
		wantProblem(t, put, http.StatusUnprocessableEntity, problem.NumberFormatInvalid)
	}
	// A reference property (a uuid), required and immutable, named by a
	// plain field token: the template compiles, the link is refused.
	refSchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object", "additionalProperties": false,
  "required": ["short_description", "state", "group_ref"],
  "properties": {
    "short_description": {"type": "string", "minLength": 1, "maxLength": 160},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "group_ref": {"type": "string", "format": "uuid", "x-nava-immutable": true}
  }
}`
	body := fmt.Sprintf(`{"key": "visa", "name": "Visa", "number_prefix": "VISA", "definition": {"schema": %s, %s}}`, refSchema, etDefTail)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	byRef := e.createFormat(t, "admin-a", "by_ref", `{"template":"{prefix}/{field:group_ref}/{seq:3}","overflow":"refuse","fields":{"group_ref":{"x":"X"}}}`)
	pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, refSchema, etDefTail, ref(byRef, 1))
	p := wantProblem(t, e.publish(t, "admin-a", "visa", "", pub), http.StatusUnprocessableEntity, problem.NumberFormatInvalid)
	if len(p.Errors) != 1 || p.Errors[0].Rule != "enum" {
		t.Errorf("errors = %+v, want rule enum", p.Errors)
	}
}

// Row 5: a mask publish and a field-token link race on one type. Either may
// win; never both. The definition row lock both publishes take orders them,
// so the loser's re-check sees the winner's commit.
// covers: putEntityTypeAccess 200 422
// covers: publishEntityTypeVersion 201 422
func TestFieldNumberAttackMaskAndLinkRaceNeverLeaveAMaskedFieldInTheNumber(t *testing.T) {
	e := newLinkEnv(t)
	f := e.createFormat(t, "admin-a", "by_branch", branchFormat)
	schema := branchETSchema(true, true, branchEnum)
	g := uuidList(e.a.adminGroup)
	acl := `{"rules": [{"id": "rw", "ops": ["read", "write"], "who": {"groups": [` + g + `]}}],
  "masks": [{"field": "branch", "read": {"groups": [` + g + `]}, "write": {"groups": [` + g + `]}}]}`
	const rounds = 12
	for i := range rounds {
		key := fmt.Sprintf("race_%d", i)
		body := fmt.Sprintf(`{"key": %q, "name": "Race", "number_prefix": "RC%c", "definition": {"schema": %s, %s}}`, key, 'A'+rune(i), schema, etDefTail)
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", key, rec.Code, rec.Body)
		}
		etag := e.accessETag(t, "admin-a", key)
		pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, schema, etDefTail, ref(f, 1))
		var wg sync.WaitGroup
		var link, mask *httptest.ResponseRecorder
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; link = e.publish(t, "admin-a", key, "", pub) }()
		go func() {
			defer wg.Done()
			<-start
			mask = e.access(t, http.MethodPut, "/api/v1/entity-types/"+key+"/access", "admin-a", linkKey("acl"), etag, acl)
		}()
		close(start)
		wg.Wait()
		if link.Code >= 500 || mask.Code >= 500 {
			t.Fatalf("%s: link %d, mask %d: %s %s", key, link.Code, mask.Code, link.Body, mask.Body)
		}
		linked, masked := link.Code == http.StatusCreated, mask.Code == http.StatusOK
		if linked == masked {
			t.Errorf("%s: link %d, mask %d: want exactly one to win: %s %s", key, link.Code, mask.Code, link.Body, mask.Body)
		}
		_, compiled := e.pinIn(t, e.a.id, key)
		masks := decodeAccess(t, e.access(t, http.MethodGet, "/api/v1/entity-types/"+key+"/access", "admin-a", "", "", "")).Masks
		if strings.Contains(compiled, `"branch"`) && len(masks) > 0 {
			t.Errorf("%s: the number format uses branch and branch is masked", key)
		}
	}
}

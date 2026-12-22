//go:build integration

// TICK-1515 (P17-06, ADR-017 D17, ADR-017-E1 E1-6): a publish is refused when
// the new version has a unique property outside users can write, or has no
// requester column while the type is listed in external_access_settings. Both
// apply while outside access is off, and nothing is written.

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const etSettingsEntry = `WITH entry AS (INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
	VALUES ($1::uuid, gen_random_uuid(), 'config', 'update', 'external_access_settings', $1::uuid, 'system', 'system',
		sha256(convert_to($2::text, 'UTF8')))) INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1::uuid, $2::text::jsonb)`

func etSetSettings(t *testing.T, e *etEnv, tenant uuid.UUID, doc string) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), etSettingsEntry, tenant, doc); err != nil {
		t.Fatal(err)
	}
}

const (
	etRequesterProp = `"requester": {"type": "string", "format": "uuid"}, `
	etRequesterTail = `"fixed_columns": {"state": "state", "requester": "requester_id"}`
)

// etReqPublish is a publish body with a requester column (a column cannot be
// added or dropped later: that is Breaking) and these extra properties.
func etReqPublish(t *testing.T, extra string) string {
	t.Helper()
	body := etPublishBody(t, `"note": {`, etRequesterProp+extra+`"note": {`)
	return strings.Replace(body, `"fixed_columns": {"state": "state"}`, etRequesterTail, 1)
}

// etCreateBody is a create body for "incident" with a requester column and
// these extra properties.
func etCreateBody(extra string) string {
	body := strings.Replace(etBody("incident", "INC"), `"note": {`, etRequesterProp+extra+`"note": {`, 1)
	return strings.Replace(body, `"fixed_columns": {"state": "state"}`, etRequesterTail, 1)
}

// etCreateWithRequester creates "incident" with a requester column and these
// extra properties. A unique property can only be added at create: adding one
// later is Breaking.
func etCreateWithRequester(t *testing.T, e *etEnv, extra string) {
	t.Helper()
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-create", etCreateBody(extra)); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
}

const etSerial = `"serial": {"type": "string", "x-nava-unique": true}, `

// covers: publishEntityTypeVersion 422
func TestPublishRefusesAnExposedWritableUniqueFieldEvenWhileAccessIsOff(t *testing.T) {
	e := newETEnv(t)
	etCreateWithRequester(t, e, etSerial)
	etSetSettings(t, e, e.a.id, `{"enabled":false,"types":{"incident":{"read":["serial"],"write":["serial","note"]}}}`)
	rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-x13", etReqPublish(t, etSerial))
	p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalUniqueField)
	if got := pointers(p); len(got) != 1 || got[0] != "/definition/schema/properties/serial" {
		t.Errorf("pointers = %v", got)
	}
	if n := etVersionCount(t, e); n != 1 {
		t.Errorf("versions = %d, want 1: nothing written", n)
	}
	// The same key after the 422 replays it and writes nothing.
	rec = e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-x13", etReqPublish(t, etSerial))
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalUniqueField)
	if n := etVersionCount(t, e); n != 1 {
		t.Errorf("versions after replay = %d, want 1", n)
	}
}

// covers: publishEntityTypeVersion 201
func TestPublishAllowsUniqueFieldThatIsReadOnlyOrNotExposed(t *testing.T) {
	e := newETEnv(t)
	etCreateWithRequester(t, e, etSerial)
	// Listed with a requester column, the unique field only readable.
	etSetSettings(t, e, e.a.id, `{"enabled":true,"types":{"incident":{"read":["serial"],"write":["note"]}}}`)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-ro", etReqPublish(t, etSerial+`"extra": {"type": "string"}, `)); rec.Code != http.StatusCreated {
		t.Fatalf("read-only unique = %d: %s", rec.Code, rec.Body)
	}
	// Tenant B's settings never affect A's publish.
	etSetSettings(t, e, e.b.id, `{"enabled":true,"types":{"incident":{"read":[],"write":["serial"]}}}`)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-b", etReqPublish(t, etSerial+`"extra": {"type": "string"}, "extra2": {"type": "string"}, `)); rec.Code != http.StatusCreated {
		t.Fatalf("other tenant's settings changed the publish = %d: %s", rec.Code, rec.Body)
	}
}

// covers: publishEntityTypeVersion 422
func TestPublishRefusesAListedTypeWithNoRequesterColumn(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	etSetSettings(t, e, e.a.id, `{"enabled":false,"types":{"incident":{"read":["note"],"write":["note"]}}}`)
	rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-e16", etPublishBody(t, `"note": {`, `"extra": {"type": "string"}, "note": {`))
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalRequesterMissing)
	if n := etVersionCount(t, e); n != 1 {
		t.Errorf("versions = %d, want 1", n)
	}
}

// covers: publishEntityTypeVersion 201
func TestPublishAllowsATypeThatIsNotListedWithNoRequesterColumn(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	etSetSettings(t, e, e.a.id, `{"enabled":true,"types":{"other":{"read":[],"write":[]}}}`)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-nl", etPublishBody(t, `"note": {`, `"extra": {"type": "string"}, "note": {`)); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
}

// covers: publishEntityTypeVersion 201
//
// Tenants (security review, TICK-1515): B's settings never reach A's publish.
// A has no settings row. A's "incident" has a unique field from creation (it
// cannot be added later: that is Breaking) and no requester column. B lists
// "incident" with that field writable, so B's row would refuse A's publish
// under both rules (D17 and E1-6). A 422 here means the settings read crossed
// the tenant boundary (a missing tenant predicate or RLS policy).
func TestPublishIgnoresAnotherTenantsExternalAccessSettings(t *testing.T) {
	e := newETEnv(t)
	create := strings.Replace(etBody("incident", "INC"), `"note": {`, etSerial+`"note": {`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-iso-create", create); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	etSetSettings(t, e, e.b.id, `{"enabled":true,"types":{"incident":{"read":["serial"],"write":["serial","note"]}}}`)
	rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-iso", etPublishBody(t, `"note": {`, etSerial+`"extra": {"type": "string"}, "note": {`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("A's publish with only B's settings present = %d, want 201: %s", rec.Code, rec.Body)
	}
	// The control: the same row under A's own tenant refuses the same publish.
	etSetSettings(t, e, e.a.id, `{"enabled":true,"types":{"incident":{"read":["serial"],"write":["serial","note"]}}}`)
	rec = e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-iso-own", etPublishBody(t, `"note": {`, etSerial+`"extra2": {"type": "string"}, "note": {`))
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalUniqueField)
}

const etListedWritable = `{"enabled":false,"types":{"incident":{"read":["serial"],"write":["serial","note"]}}}`

// covers: createEntityType 422
// Create is checked like a publish (ADR-017 D17, E1-6): a unique field can only
// be added at create, so a create that skipped the check would be a way round D17.
func TestCreateRefusesAListedTypeWithAWritableUniqueField(t *testing.T) {
	e := newETEnv(t)
	etSetSettings(t, e, e.a.id, etListedWritable)
	rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cu", etCreateBody(etSerial))
	p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalUniqueField)
	if got := pointers(p); len(got) != 1 || got[0] != "/definition/schema/properties/serial" {
		t.Errorf("pointers = %v", got)
	}
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM entity_definitions WHERE tenant_id = $1", e.a.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("entity_definitions = %d (err %v), want nothing written", n, err)
	}
}

// covers: createEntityType 422
func TestCreateRefusesAListedTypeWithNoRequesterColumn(t *testing.T) {
	e := newETEnv(t)
	etSetSettings(t, e, e.a.id, `{"enabled":false,"types":{"incident":{"read":["note"],"write":["note"]}}}`)
	rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cr", etBody("incident", "INC"))
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ExternalRequesterMissing)
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM entity_definitions WHERE tenant_id = $1", e.a.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("entity_definitions = %d (err %v), want nothing written", n, err)
	}
}

// covers: createEntityType 201
func TestCreateAllowsUnlistedAndReadOnlyUniqueTypes(t *testing.T) {
	e := newETEnv(t)
	etSetSettings(t, e, e.a.id, `{"enabled":true,"types":{"incident":{"read":["serial"],"write":["note"]}}}`)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-ok", etCreateBody(etSerial)); rec.Code != http.StatusCreated {
		t.Fatalf("read-only unique at create = %d: %s", rec.Code, rec.Body)
	}
}

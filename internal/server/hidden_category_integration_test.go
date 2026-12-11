//go:build integration

// TICK-1463 (ADR-015 D7, amending ADR-004 R7): a user who may not read the
// category selector may not read or write any category field, nor write the
// selector, and cannot learn the category from the audit log or its export.
// Through the real handlers, on real PostgreSQL.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// hcCategories: hardware (model, vendor) and software (release, vendor).
const hcCategories = `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"model":{"type":"string"},"vendor":{"type":"string"}}},
  "software":{"properties":{"release":{"type":"integer"},"vendor":{"type":"string"}}}}}`

// hcSecrets are what a user who may not read the selector must never see:
// the category field names, the selector's values and the fields' values.
//
//nolint:gochecknoglobals // read-only fixture
var hcSecrets = []string{`"model"`, `"vendor"`, `"release"`, `"category"`, "hardware", "software", "M-SECRET-7", "V-SECRET-7", "424242"}

type hcEnv struct {
	*exportEnv
	desk uuid.UUID
}

// newHCEnv: type "incident" with categories in tenants A and B. In A the
// selector is readable by the desk group only (lookalike-a); everyone may
// read and write every record. B publishes no mask.
func newHCEnv(t *testing.T) *hcEnv {
	t.Helper()
	x := newExportEnv(t)
	h := &hcEnv{exportEnv: x, desk: x.a.lookalikeGroup}
	for _, tn := range []etTenant{x.a, x.b} {
		x.inTenant(t, tn, func(tx pgx.Tx) {
			x.storeCreate(t, tx, tn, catDefinition(t, `"cost": {"type": "number"}, `, hcCategories))
		})
	}
	h.publish(t, h.deskOnly())
	if err := tenancy.InTenantTx(t.Context(), x.pool, x.b.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident",
			[]authz.Rule{acltest.AllowUsers(x.b.admin.PrincipalID, x.b.user.PrincipalID, x.b.lookalike.PrincipalID)}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *hcEnv) deskOnly() []authz.Mask {
	desk := authz.Subject{Groups: []uuid.UUID{h.desk}}
	return []authz.Mask{{Field: "category", Read: desk, Write: desk}}
}

// deskAndAdmins lets the admins read the selector too.
func (h *hcEnv) deskAndAdmins() []authz.Mask {
	both := authz.Subject{Groups: []uuid.UUID{h.desk, h.a.adminGroup}}
	return []authz.Mask{{Field: "category", Read: both, Write: both}}
}

func (h *hcEnv) publish(t *testing.T, masks []authz.Mask) {
	t.Helper()
	rules := []authz.Rule{acltest.AllowUsers(h.a.admin.PrincipalID, h.a.user.PrincipalID, h.a.lookalike.PrincipalID)}
	if err := tenancy.InTenantTx(t.Context(), h.pool, h.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident", rules, masks)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// seed: the desk creates a hardware record, moves it to software, removes a
// category field, then changes a shared field only.
func (h *hcEnv) seed(t *testing.T) recBody {
	t.Helper()
	r := h.mustCreateRec(t, "lookalike-a", "incident", "hc-1",
		`{"short_description": "s", "category": "hardware", "model": "M-SECRET-7", "vendor": "V-SECRET-7"}`)
	for i, body := range []string{
		`{"data": {"category": "software", "model": null, "release": 424242}}`,
		`{"data": {"vendor": null}}`,
		`{"data": {"short_description": "shared only"}}`,
	} {
		if rec := h.patch(t, "lookalike-a", "incident", r.ID, fmt.Sprintf(`W/"%d"`, i+1), body); rec.Code != http.StatusOK {
			t.Fatalf("desk patch %d = %d: %s", i, rec.Code, rec.Body)
		}
	}
	return r
}

func noSecrets(t *testing.T, name, body string) {
	t.Helper()
	for _, s := range hcSecrets {
		if strings.Contains(body, s) {
			t.Errorf("%s holds %s: %s", name, s, body)
		}
	}
}

// covers: getRecord 200
// covers: listRecords 200 400
// covers: getRecordHistory 200
func TestHiddenCategoryIsNeverRead(t *testing.T) {
	h := newHCEnv(t)
	r := h.seed(t)
	h.flagField(t, h.a.id, "incident", "model", "text", "ready", 100)
	h.flagField(t, h.a.id, "incident", "category", "text", "ready", 100)

	reads := map[string]string{
		"GET":     "/api/v1/records/incident/" + r.ID,
		"list":    "/api/v1/records/incident",
		"history": "/api/v1/records/incident/" + r.ID + "/history",
	}
	for name, path := range reads {
		rec := h.do(t, http.MethodGet, path, "user-a", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("user %s = %d: %s", name, rec.Code, rec.Body)
		}
		noSecrets(t, "user "+name, rec.Body.String())
		// Control: the desk reads the selector, so the category fields.
		rec = h.do(t, http.MethodGet, path, "lookalike-a", "", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "software") {
			t.Fatalf("control: desk %s = %d, want the category: %s", name, rec.Code, rec.Body)
		}
	}
	caps := h.do(t, http.MethodGet, "/api/v1/entity-types/incident/capabilities", "user-a", "", "")
	if caps.Code != http.StatusOK {
		t.Fatalf("capabilities = %d: %s", caps.Code, caps.Body)
	}
	noSecrets(t, "user capabilities", caps.Body.String())
	for _, q := range []string{"filter[model]=x", "filter[category]=software", "filter[release]=1"} {
		rec, _ := h.list(t, "user-a", "incident", q)
		listCode(t, rec, http.StatusBadRequest, "masked_field")
	}
	// A list sorts on fixed columns only, and neither the selector nor a
	// category field can be one (D1), so a sort on one is unsortable for
	// everyone: the same answer, no oracle.
	for _, q := range []string{"sort=category", "sort=-model"} {
		for _, token := range []string{"user-a", "lookalike-a"} {
			rec, _ := h.list(t, token, "incident", q)
			listCode(t, rec, http.StatusBadRequest, "validation_failed")
		}
	}

	// Tenant A's selector mask changes nothing in tenant B.
	rb := h.mustCreateRec(t, "user-b", "incident", "hc-b",
		`{"short_description": "s", "category": "hardware", "model": "B-MODEL"}`)
	rec := h.do(t, http.MethodGet, "/api/v1/records/incident/"+rb.ID, "user-b", "", "")
	if d := recordData(t, rec); d["category"] != "hardware" || d["model"] != "B-MODEL" {
		t.Fatalf("tenant B GET data = %v, want the category and its field", d)
	}
}

// covers: createRecord 422
// covers: patchRecord 422
func TestHiddenCategoryIsNeverWritten(t *testing.T) {
	h := newHCEnv(t)
	r := h.seed(t)
	// The selector's Write names the user too: reading it still decides.
	both := authz.Subject{Groups: []uuid.UUID{h.desk}, Users: []uuid.UUID{h.a.user.PrincipalID}}
	h.publish(t, []authz.Mask{{Field: "category", Read: authz.Subject{Groups: []uuid.UUID{h.desk}}, Write: both}})
	records, audits := h.recordCount(t, "a"), h.auditCount(t, r.ID)

	for name, c := range map[string]struct{ body, pointer string }{
		"selector":            {`{"short_description": "s", "category": "hardware"}`, "/data/category"},
		"selector null":       {`{"short_description": "s", "category": null}`, "/data/category"},
		"category field":      {`{"short_description": "s", "model": "m"}`, "/data/model"},
		"category field null": {`{"short_description": "s", "vendor": null}`, "/data/vendor"},
		"both":                {`{"short_description": "s", "category": "hardware", "model": "m"}`, ""},
	} {
		rec := h.createRec(t, "user-a", "incident", "hcw-"+strings.ReplaceAll(name, " ", "-"), c.body)
		if c.pointer == "" {
			wantNotWritable(t, "POST "+name, rec, "/data/category", "/data/model")
		} else {
			wantNotWritable(t, "POST "+name, rec, c.pointer)
		}
	}
	for name, c := range map[string]struct{ body, pointer string }{
		"selector, equal":        {`{"data": {"category": "software"}}`, "/data/category"},
		"selector, another":      {`{"data": {"category": "hardware"}}`, "/data/category"},
		"selector, null":         {`{"data": {"category": null}}`, "/data/category"},
		"field, equal":           {`{"data": {"release": 424242}}`, "/data/release"},
		"field, a guess":         {`{"data": {"release": 1}}`, "/data/release"},
		"field, null":            {`{"data": {"release": null}}`, "/data/release"},
		"field, absent and null": {`{"data": {"model": null}}`, "/data/model"},
	} {
		wantNotWritable(t, "PATCH "+name, h.patch(t, "user-a", "incident", r.ID, `W/"4"`, c.body), c.pointer)
	}
	if got := h.recordCount(t, "a"); got != records {
		t.Fatalf("records = %d, want %d: a refused create wrote", got, records)
	}
	if got := h.auditCount(t, r.ID); got != audits {
		t.Fatalf("audit entries = %d, want %d: a refused write wrote", got, audits)
	}
	// A shared field stays writable.
	if rec := h.patch(t, "user-a", "incident", r.ID, `W/"4"`, `{"data": {"cost": 3}}`); rec.Code != http.StatusOK {
		t.Fatalf("shared patch = %d: %s", rec.Code, rec.Body)
	}
}

// covers: listAuditEntries 200
// covers: exportAuditEntries 200
func TestHiddenCategoryRedactsWholeAuditDiffs(t *testing.T) {
	h := newHCEnv(t)
	r := h.seed(t)
	h.sealAll(t)

	check := func(t *testing.T, name string, entries []exportedEntry) {
		t.Helper()
		if len(entries) != 4 {
			t.Fatalf("%s: %d entries with a diff, want 4", name, len(entries))
		}
		var whole, shared int
		for _, e := range entries {
			switch {
			case *e.Diff == `{"redacted":"diff"}`:
				whole++
				if !e.DiffRedacted || (e.DiffSalt != nil && *e.DiffSalt != "") {
					t.Errorf("%s: a whole redaction with redacted %v salt %v", name, e.DiffRedacted, e.DiffSalt)
				}
			case strings.Contains(*e.Diff, "shared only"):
				shared++
				if e.DiffRedacted || e.DiffSalt == nil || *e.DiffSalt == "" {
					t.Errorf("%s: the shared-field entry changed: %+v", name, e)
				}
			default:
				t.Errorf("%s: unexpected diff %s", name, *e.Diff)
			}
		}
		if whole != 3 || shared != 1 {
			t.Errorf("%s: %d whole redactions and %d shared entries, want 3 and 1", name, whole, shared)
		}
	}

	list, page := h.auditGet(t, "admin-a", "?domain=record&subject_type=record&subject_id="+r.ID)
	if list.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", list.Code, list.Body)
	}
	noSecrets(t, "audit list", list.Body.String())
	entries := make([]exportedEntry, 0, len(page.Items))
	for _, it := range page.Items {
		d, salt := string(it.Diff), it.DiffSalt
		entries = append(entries, exportedEntry{Kind: "entry", Diff: &d, DiffSalt: &salt, DiffRedacted: it.DiffRedacted})
	}
	check(t, "list", entries)

	for _, q := range []string{"", "&format=csv"} {
		exp := h.export(t, "admin-a", "?domain=record&subject_id="+r.ID+q)
		if exp.Code != http.StatusOK {
			t.Fatalf("export%s = %d: %s", q, exp.Code, exp.Body)
		}
		noSecrets(t, "export"+q, strings.ReplaceAll(exp.Body.String(), `""`, `"`))
		check(t, "export"+q, exportedEntries(t, exp.Body.String(), q != ""))
	}

	// An auditor who may read the selector gets the stored diffs.
	h.publish(t, h.deskAndAdmins())
	list, _ = h.auditGet(t, "admin-a", "?domain=record&subject_type=record&subject_id="+r.ID)
	if b := list.Body.String(); list.Code != http.StatusOK || strings.Contains(b, `{\"redacted\":\"diff\"}`) || !strings.Contains(b, "M-SECRET-7") {
		t.Fatalf("control: allowed auditor's list = %d: %s", list.Code, b)
	}
}

// covers: explainAccess 200
// covers: getEntityTypeAccess 200
// covers: putEntityTypeAccess 200
func TestHiddenCategoryInExplainAndAccessRoundTrip(t *testing.T) {
	h := newHCEnv(t)
	r := h.seed(t)
	explain := func() []string {
		t.Helper()
		rec := h.explain(t, "admin-a", "incident", r.ID, h.a.user.PrincipalID.String())
		var ex explanation
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &ex) != nil {
			t.Fatalf("explain = %d: %s", rec.Code, rec.Body)
		}
		slices.Sort(ex.MaskedFields)
		return ex.MaskedFields
	}
	// The admin does not read the selector: nothing of the category is listed.
	if got := explain(); len(got) != 0 {
		t.Fatalf("explain by an admin who cannot read the selector: masked %v, want none", got)
	}
	h.publish(t, h.deskAndAdmins())
	if got, want := explain(), []string{"category", "model", "release", "vendor"}; !slices.Equal(got, want) {
		t.Fatalf("explain: masked %v, want %v", got, want)
	}

	// GET then PUT stores no computed mask; a mask on a category field is 200.
	const path = "/api/v1/entity-types/incident/access"
	get := h.access(t, http.MethodGet, path, "admin-a", "", "", "")
	b := decodeAccess(t, get)
	if get.Code != http.StatusOK || len(b.Masks) != 1 {
		t.Fatalf("GET access = %d, %d masks, want 200 and the published one: %s", get.Code, len(b.Masks), get.Body)
	}
	// GET echoes a converted rule's legacy_id, which a PUT does not take.
	for _, np := range b.Rules.Policies {
		delete(np, "legacy_id")
	}
	rules, _ := json.Marshal(b.Rules)
	masks, _ := json.Marshal(b.Masks)
	put := h.access(t, http.MethodPut, path, "admin-a", "hc-put-1", fmt.Sprintf(`W/"%d"`, b.Version),
		fmt.Sprintf(`{"rules": %s, "masks": %s}`, rules, masks))
	if put.Code != http.StatusOK {
		t.Fatalf("PUT access = %d: %s", put.Code, put.Body)
	}
	if got := decodeAccess(t, put); len(got.Masks) != 1 {
		t.Fatalf("PUT stored %d masks, want the one published: %v", len(got.Masks), got.Masks)
	}
	admins := `{"groups": [` + uuidList(h.a.adminGroup) + `]}`
	put = h.access(t, http.MethodPut, path, "admin-a", "hc-put-2", fmt.Sprintf(`W/"%d"`, b.Version+1),
		fmt.Sprintf(`{"rules": %s, "masks": [{"field": "model", "read": %s, "write": %s}]}`, rules, admins, admins))
	if put.Code != http.StatusOK {
		t.Fatalf("PUT a mask on a category field = %d: %s", put.Code, put.Body)
	}
}

// covers: getRecord 500
// covers: listRecords 500
// covers: getRecordHistory 500
// covers: listAuditEntries 500
// covers: exportAuditEntries 500
// covers: explainAccess 500
// TestHiddenCategoryFailsClosedOnAnUnreadableDefinition: the type's stored
// definition does not compile, so the computed masks are unknown. Every path
// answers 500 with nothing of the category, and nothing is written.
func TestHiddenCategoryFailsClosedOnAnUnreadableDefinition(t *testing.T) {
	h := newHCEnv(t)
	r := h.seed(t)
	h.sealAll(t)
	h.storeV1(t, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"category":{"type":7}}}`)
	records, audits := h.recordCount(t, "a"), h.auditCount(t, r.ID)

	for name, c := range map[string]struct{ token, path string }{
		"GET":          {"user-a", "/api/v1/records/incident/" + r.ID},
		"list":         {"user-a", "/api/v1/records/incident"},
		"history":      {"user-a", "/api/v1/records/incident/" + r.ID + "/history"},
		"capabilities": {"user-a", "/api/v1/entity-types/incident/capabilities"},
	} {
		rec := h.do(t, http.MethodGet, c.path, c.token, "", "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s = %d, want 500: %s", name, rec.Code, rec.Body)
		}
		noSecrets(t, name, rec.Body.String())
	}
	list, _ := h.auditGet(t, "admin-a", "?domain=record&subject_type=record&subject_id="+r.ID)
	if list.Code != http.StatusInternalServerError {
		t.Errorf("audit list = %d, want 500", list.Code)
	}
	noSecrets(t, "audit list", list.Body.String())
	exp := h.export(t, "admin-a", "?domain=record&subject_id="+r.ID)
	if exp.Code != http.StatusInternalServerError {
		t.Errorf("export = %d, want 500", exp.Code)
	}
	noSecrets(t, "export", exp.Body.String())
	ex := h.explain(t, "admin-a", "incident", r.ID, h.a.user.PrincipalID.String())
	if ex.Code != http.StatusInternalServerError {
		t.Errorf("explain = %d, want 500", ex.Code)
	}
	noSecrets(t, "explain", ex.Body.String())

	if rec := h.createRec(t, "user-a", "incident", "hc-broken", `{"short_description": "s"}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("POST = %d, want 500: %s", rec.Code, rec.Body)
	}
	if rec := h.patch(t, "user-a", "incident", r.ID, `W/"4"`, `{"data": {"cost": 3}}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("PATCH = %d, want 500: %s", rec.Code, rec.Body)
	}
	if got := h.recordCount(t, "a"); got != records {
		t.Errorf("records = %d, want %d", got, records)
	}
	if got := h.auditCount(t, r.ID); got != audits {
		t.Errorf("audit entries = %d, want %d", got, audits)
	}
}

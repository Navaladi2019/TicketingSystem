//go:build integration

// TICK-1465 (ADR-015): categories on the record routes through the real
// handler, against a real PostgreSQL: saves, a hidden category, the locked
// selector and two tenants with other categories under one schema.

package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// newCatRecEnv is the export environment with the switch on and tenant A's
// type "incident" with apiCats.
func newCatRecEnv(t *testing.T) *exportEnv {
	t.Helper()
	x := newExportEnv(t, server.WithCategoriesEnabled(true))
	if rec := x.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "cr-t", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("seed type = %d: %s", rec.Code, rec.Body)
	}
	return x
}

func (e *etEnv) recGet(t *testing.T, token, id string) recBody {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/records/incident/"+id, token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("read = %d: %s", rec.Code, rec.Body)
	}
	var b recBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// recPatch is patch at the record's current version, returning the record when it is 200.
func (e *etEnv) recPatch(t *testing.T, token, id string, version int64, body string) (*httptest.ResponseRecorder, recBody) {
	t.Helper()
	rec := e.patch(t, token, "incident", id, `W/"`+strconv.FormatInt(version, 10)+`"`, body)
	var b recBody
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
	}
	return rec, b
}

func hasField(d map[string]any, fields ...string) bool {
	for _, f := range fields {
		if _, ok := d[f]; ok {
			return true
		}
	}
	return false
}

// covers: createRecord 201 422
// covers: patchRecord 200 422
// covers: getRecord 200
// covers: listRecords 200
// covers: getRecordHistory 200
// covers: listAuditEntries 200
func TestCategoryRecordsSaveChangeAndRefuse(t *testing.T) {
	x := newCatRecEnv(t)
	const hw = `{"short_description": "s", "category": "hardware", "device_model": "X1"}`
	before := x.recordCount(t, "a")
	rec := x.createRec(t, "admin-a", "incident", "cr-bad", `{"short_description": "s", "category": "hardware"}`)
	p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.RecordInvalid)
	if !strings.Contains(rec.Body.String(), "device_model") || len(p.Errors) == 0 {
		t.Errorf("refusal does not name device_model: %s", rec.Body)
	}
	if got := x.recordCount(t, "a"); got != before {
		t.Errorf("a refused create wrote: %d -> %d", before, got)
	}
	r := x.mustCreateRec(t, "admin-a", "incident", "cr-1", hw)

	// Software: Device model is set aside; a foreign field is refused; back, it returns.
	pr, sw := x.recPatch(t, "admin-a", r.ID, r.Version, `{"data": {"category": "software"}}`)
	if pr.Code != http.StatusOK || hasField(sw.Data, "device_model") {
		t.Fatalf("to software = %d: %s", pr.Code, pr.Body)
	}
	if pr, _ = x.recPatch(t, "admin-a", r.ID, sw.Version, `{"data": {"device_model": "Z9"}}`); pr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a hardware field on a software record = %d, want 422: %s", pr.Code, pr.Body)
	}
	pr, back := x.recPatch(t, "admin-a", r.ID, sw.Version, `{"data": {"category": "hardware"}}`)
	if pr.Code != http.StatusOK || back.Data["device_model"] != "X1" {
		t.Fatalf("back to hardware = %d: %s", pr.Code, pr.Body)
	}

	// Reads: the record, the list, the history, the audit log.
	if got := x.recGet(t, "admin-a", r.ID); got.Data["device_model"] != "X1" {
		t.Errorf("read: %v", got.Data)
	}
	list := x.do(t, http.MethodGet, "/api/v1/records/incident", "admin-a", "", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), r.ID) {
		t.Errorf("list = %d: %s", list.Code, list.Body)
	}
	hist := x.do(t, http.MethodGet, "/api/v1/records/incident/"+r.ID+"/history", "admin-a", "", "")
	if hist.Code != http.StatusOK || !strings.Contains(hist.Body.String(), "category") {
		t.Errorf("history = %d: %s", hist.Code, hist.Body)
	}
	if rec, page := x.auditGet(t, "admin-a", "?domain=record&subject_id="+r.ID); rec.Code != http.StatusOK || len(page.Items) < 3 {
		t.Errorf("audit = %d with %d entries, want the create and both changes: %s", rec.Code, len(page.Items), rec.Body)
	}
}

// covers: getRecord 200
// covers: listRecords 200 400
// covers: patchRecord 422
// covers: listAuditEntries 200
// covers: exportAuditEntries 200
func TestHiddenCategoryIsOnNoRecordRead(t *testing.T) {
	x := newCatRecEnv(t)
	r := x.mustCreateRec(t, "admin-a", "incident", "hc-1", `{"short_description": "s", "category": "hardware", "device_model": "X1"}`)
	// Control, before the mask: the audit entry shows the field.
	if rec, _ := x.auditGet(t, "admin-a", "?domain=record&subject_id="+r.ID); !strings.Contains(rec.Body.String(), "device_model") {
		t.Fatalf("control: the audit entry shows no device_model: %s", rec.Body)
	}
	// The mask on category is for the desk group; admin-a and user-a are not in it.
	desk := authz.Subject{Groups: []uuid.UUID{x.a.lookalikeGroup}}
	rules := acltest.AllowUsers(x.a.admin.PrincipalID, x.a.user.PrincipalID, x.a.lookalike.PrincipalID)
	if err := tenancy.InTenantTx(t.Context(), x.pool, x.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident", []authz.Rule{rules}, []authz.Mask{{Field: "category", Read: desk, Write: desk}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	hidden := []string{"category", "device_model", "release"}
	if got := x.recGet(t, "lookalike-a", r.ID); got.Data["device_model"] != "X1" || got.Data["category"] != "hardware" {
		t.Fatalf("control: the desk group reads %v", got.Data)
	}
	if d := x.recGet(t, "user-a", r.ID).Data; hasField(d, hidden...) {
		t.Errorf("a hidden caller reads %v", d)
	}
	list := x.do(t, http.MethodGet, "/api/v1/records/incident", "user-a", "", "")
	var page struct {
		Items []recBody `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || list.Code != http.StatusOK || len(page.Items) == 0 {
		t.Fatalf("list = %d: %s", list.Code, list.Body)
	}
	for _, it := range page.Items {
		if hasField(it.Data, hidden...) {
			t.Errorf("the list shows %v", it.Data)
		}
	}
	hist := x.do(t, http.MethodGet, "/api/v1/records/incident/"+r.ID+"/history", "user-a", "", "")
	if hist.Code != http.StatusOK || strings.Contains(hist.Body.String(), "device_model") || strings.Contains(hist.Body.String(), "hardware") {
		t.Errorf("history = %d: %s", hist.Code, hist.Body)
	}
	for _, f := range hidden {
		if rec := x.do(t, http.MethodGet, "/api/v1/records/incident?filter%5B"+f+"%5D=hardware", "user-a", "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("filter by %s = %d, want 400: %s", f, rec.Code, rec.Body)
		}
	}
	for _, body := range []string{`{"data": {"device_model": "Z9"}}`, `{"data": {"category": "software"}}`} {
		if rec := x.patch(t, "user-a", "incident", r.ID, `W/"1"`, body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("hidden caller sets %s = %d, want 422: %s", body, rec.Code, rec.Body)
		}
	}
	// The audit log and its export, as an admin the mask hides it from.
	rec, _ := x.auditGet(t, "admin-a", "?domain=record&subject_id="+r.ID)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "device_model") {
		t.Errorf("audit list = %d: %s", rec.Code, rec.Body)
	}
	x.sealAll(t)
	exp := x.export(t, "admin-a", "?domain=record&subject_id="+r.ID)
	if exp.Code != http.StatusOK || strings.Contains(exp.Body.String(), "device_model") {
		t.Errorf("audit export = %d: %s", exp.Code, exp.Body)
	}
}

// covers: publishEntityTypeVersion 201
// covers: patchRecord 200 422
func TestLockedCategorySelector(t *testing.T) {
	x := newCatRecEnv(t)
	locked := strings.Replace(apiCatSchema, `"enum": ["hardware", "software"]}`, `"enum": ["hardware", "software"], "x-nava-immutable": true}`, 1)
	if rec := x.do(t, http.MethodPost, etVersionsPath, "admin-a", "lk-on", apiCatPublish(locked, "")); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
		t.Fatalf("lock = %d: %s", rec.Code, rec.Body)
	}
	set := x.mustCreateRec(t, "admin-a", "incident", "lk-1", `{"short_description": "s", "category": "hardware", "device_model": "X1"}`)
	none := x.mustCreateRec(t, "admin-a", "incident", "lk-2", `{"short_description": "s"}`)

	audits := x.auditCount(t, set.ID)
	for _, body := range []string{`{"data": {"category": "software"}}`, `{"data": {"category": null}}`} {
		rec := x.patch(t, "admin-a", "incident", set.ID, `W/"1"`, body)
		p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.FieldImmutable)
		if len(p.Errors) == 0 || p.Errors[0].Pointer != "/data/category" || p.Errors[0].Rule != "immutable" {
			t.Errorf("%s: errors %+v, want immutable at /data/category", body, p.Errors)
		}
	}
	got := x.recGet(t, "admin-a", set.ID)
	var dormantNull bool
	if err := x.super.QueryRow(t.Context(), `SELECT dormant_data IS NULL FROM records WHERE id = $1`, set.ID).Scan(&dormantNull); err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Data["category"] != "hardware" || got.Data["device_model"] != "X1" || !dormantNull || x.auditCount(t, set.ID) != audits {
		t.Errorf("a refused change left version %d, data %v, dormant_data null %v, audit %d (was %d)", got.Version, got.Data, dormantNull, x.auditCount(t, set.ID), audits)
	}
	// From no category to one; the same category again; another field.
	if pr, b := x.recPatch(t, "admin-a", none.ID, 1, `{"data": {"category": "hardware", "device_model": "X2"}}`); pr.Code != http.StatusOK || b.Data["category"] != "hardware" {
		t.Errorf("from no category to one = %d: %s", pr.Code, pr.Body)
	}
	pr, again := x.recPatch(t, "admin-a", set.ID, 1, `{"data": {"category": "hardware"}}`)
	if pr.Code != http.StatusOK {
		t.Errorf("the same category again = %d: %s", pr.Code, pr.Body)
	}
	if pr, _ = x.recPatch(t, "admin-a", set.ID, again.Version, `{"data": {"short_description": "t"}}`); pr.Code != http.StatusOK {
		t.Errorf("another field = %d: %s", pr.Code, pr.Body)
	}
	// Removing the lock is Compatible, and the change works again.
	if rec := x.do(t, http.MethodPost, etVersionsPath, "admin-a", "lk-off", apiCatPublish("", "")); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
		t.Fatalf("unlock = %d: %s", rec.Code, rec.Body)
	}
	cur := x.recGet(t, "admin-a", set.ID)
	if pr, b := x.recPatch(t, "admin-a", set.ID, cur.Version, `{"data": {"category": "software"}}`); pr.Code != http.StatusOK || b.Data["category"] != "software" {
		t.Errorf("after the lock is removed = %d: %s", pr.Code, pr.Body)
	}
}

// Two tenants, one schema, other categories: each tenant's records are checked
// by its own, whichever tenant's type loads first.
//
// covers: createRecord 201 422
func TestTwoTenantsOtherCategoriesBothLoadOrders(t *testing.T) {
	const catsB = `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"serial":{"type":"string"}},"required":["serial"]},
  "software":{"properties":{"release":{"type":"integer"}}}}}`
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		t.Run(strings.Join(order, "-"), func(t *testing.T) {
			x := newETEnvWith(t, server.WithCategoriesEnabled(true))
			admin := map[string]string{"a": "admin-a", "b": "admin-b"}
			cats := map[string]string{"a": apiCats, "b": catsB}
			good := map[string]string{"a": `{"short_description": "s", "category": "hardware", "device_model": "X1"}`, "b": `{"short_description": "s", "category": "hardware", "serial": "S1"}`}
			other := map[string]string{"a": `{"short_description": "s", "category": "hardware", "serial": "S1"}`, "b": `{"short_description": "s", "category": "hardware", "device_model": "X1"}`}
			for _, tn := range order {
				if rec := x.do(t, http.MethodPost, "/api/v1/entity-types", admin[tn], "iso-t-"+tn, apiCatBody("incident", "INC", cats[tn])); rec.Code != http.StatusCreated {
					t.Fatalf("tenant %s type = %d: %s", tn, rec.Code, rec.Body)
				}
			}
			for _, tn := range order {
				before := x.recordCount(t, tn)
				if rec := x.createRec(t, admin[tn], "incident", "iso-bad-"+tn, other[tn]); rec.Code != http.StatusUnprocessableEntity {
					t.Errorf("tenant %s with the other tenant's fields = %d, want 422: %s", tn, rec.Code, rec.Body)
				}
				if got := x.recordCount(t, tn); got != before {
					t.Errorf("tenant %s: a refused create wrote", tn)
				}
				if rec := x.createRec(t, admin[tn], "incident", "iso-ok-"+tn, good[tn]); rec.Code != http.StatusCreated {
					t.Errorf("tenant %s with its own fields = %d, want 201: %s", tn, rec.Code, rec.Body)
				}
			}
		})
	}
}

// Tenant B, with a type of the same key and other categories, cannot read,
// patch or see in its list tenant A's category ticket: the 404 of an unknown id.
//
// covers: getRecord 404
func TestOtherTenantCannotReadACategoryTicket(t *testing.T) {
	x := newCatRecEnv(t)
	if rec := x.do(t, http.MethodPost, "/api/v1/entity-types", "admin-b", "ct-b", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("tenant B type = %d: %s", rec.Code, rec.Body)
	}
	r := x.mustCreateRec(t, "admin-a", "incident", "ct-1", `{"short_description": "s", "category": "hardware", "device_model": "X1"}`)
	unknown := x.do(t, http.MethodGet, "/api/v1/records/incident/"+uuid.NewString(), "admin-b", "", "")
	for _, token := range []string{"admin-b", "user-b"} {
		rec := x.do(t, http.MethodGet, "/api/v1/records/incident/"+r.ID, token, "", "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s reads A's ticket = %d, want 404: %s", token, rec.Code, rec.Body)
		}
		if token == "admin-b" && withoutInstance(t, rec) != withoutInstance(t, unknown) {
			t.Errorf("the 404 differs from an unknown id's: %s vs %s", rec.Body, unknown.Body)
		}
	}
	if rec := x.patch(t, "admin-b", "incident", r.ID, `W/"1"`, `{"data": {"category": "software"}}`); rec.Code != http.StatusNotFound {
		t.Errorf("B patches A's ticket = %d, want 404: %s", rec.Code, rec.Body)
	}
	if list := x.do(t, http.MethodGet, "/api/v1/records/incident", "admin-b", "", ""); list.Code != http.StatusOK || strings.Contains(list.Body.String(), r.ID) {
		t.Errorf("B's list = %d: %s", list.Code, list.Body)
	}
}

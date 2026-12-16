//go:build integration

// TICK-1456 (AR-S60-01): a category change brings set-aside values back in
// the same save. The answer of that save must not show one the caller may
// not read.

package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// covers: patchRecord 200
// covers: getRecord 200
func TestRestoredHiddenFieldIsNotInTheAnswer(t *testing.T) {
	c := newCCEnv(t, "")
	id := c.create(t, "lookalike-a", `{"short_description":"s","category":"hardware","device_model":"X1","serial":"S-SECRET"}`)
	c.mustPatch(t, "lookalike-a", id, `{"category":"network"}`)
	c.hide(t, "serial")

	rec := c.patchNow(t, "user-a", id, `{"category":"hardware"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"X1"`) {
		t.Fatalf("control: the change back = %d, want the readable field restored: %s", rec.Code, rec.Body)
	}
	if got := c.row(t, id); !strings.Contains(got.Data, "S-SECRET") {
		t.Fatalf("control: the hidden value was not restored in the row: %+v", got)
	}
	answers := map[string]string{"PATCH 200": rec.Body.String()}
	for name, path := range map[string]string{"GET": "/api/v1/records/incident/" + id, "list": "/api/v1/records/incident", "history": "/api/v1/records/incident/" + id + "/history"} {
		r := c.do(t, http.MethodGet, path, "user-a", "", "")
		if r.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", name, r.Code, r.Body)
		}
		answers[name] = r.Body.String()
	}
	for name, body := range answers {
		if strings.Contains(body, "S-SECRET") {
			t.Errorf("%s shows the hidden value: %s", name, body)
		}
		if name != "history" && strings.Contains(body, `"serial"`) {
			t.Errorf("%s names the hidden field: %s", name, body)
		}
	}
	// Control: the desk reads it on its own answers.
	if r := c.do(t, http.MethodGet, "/api/v1/records/incident/"+id, "lookalike-a", "", ""); !strings.Contains(r.Body.String(), "S-SECRET") {
		t.Errorf("control: the desk's GET lacks the value: %s", r.Body)
	}
}

// covers: patchRecord 200
func TestHiddenCategoryIsNotInTheAnswerOfASave(t *testing.T) {
	c := newCCEnv(t, "")
	id := c.create(t, "lookalike-a", `{"short_description":"s","category":"hardware","device_model":"X1","serial":"S-SECRET"}`)
	c.hide(t, "category")

	rec := c.patchNow(t, "user-a", id, `{"short_description":"t"}`)
	if rec.Code != http.StatusOK || recordData(t, rec)["short_description"] != "t" {
		t.Fatalf("control: the save of a shared field = %d: %s", rec.Code, rec.Body)
	}
	for _, hidden := range []string{`"category"`, "hardware", "device_model", `"serial"`, "S-SECRET"} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Errorf("PATCH 200 shows %s: %s", hidden, rec.Body)
		}
	}
	if got := c.row(t, id); !strings.Contains(got.Data, "S-SECRET") {
		t.Errorf("control: the save lost the hidden value: %+v", got)
	}
}

//go:build integration

// TICK-1535 security review: an outside user who guesses property names gets
// the same answer for a hidden one as for one the type does not have
// (ADR-017 D9).

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// sameForGuess sends the same request for a hidden and an unknown name and compares
// the answers, with the guessed name itself taken out.
func sameForGuess(t *testing.T, name string, send func(field string) (int, string)) {
	t.Helper()
	hc, hb := send("fraud_note")
	uc, ub := send("no_such_fld")
	hb, ub = strings.ReplaceAll(hb, "fraud_note", "X"), strings.ReplaceAll(ub, "no_such_fld", "X")
	t.Logf("%s: hidden %d %s | unknown %d %s", name, hc, hb, uc, ub)
	if hc != uc || hb != ub {
		t.Errorf("%s tells a hidden field from an unknown one:\n hidden  %d %s\n unknown %d %s", name, hc, hb, uc, ub)
	}
}

// A create is refused by the write list before the schema is read.
func TestExternalCreateTellsNoHiddenNameFromUnknown(t *testing.T) {
	e, _ := newCaseEnv(t)
	for name, value := range map[string]string{"right type": `"x"`, "wrong type": `7`, "null": `null`, "object": `{"a": 1}`} {
		sameForGuess(t, "create, "+name, func(f string) (int, string) {
			rec := e.createRec(t, "outside-a", "case", uuid.NewString(), `{"title": "t", "`+f+`": `+value+`}`)
			return rec.Code, withoutInstance(t, rec)
		})
	}
}

// A list filter or sort by a guessed name.
func TestExternalListTellsNoHiddenNameFromUnknown(t *testing.T) {
	e, _ := newCaseEnv(t)
	for name, q := range map[string]string{"filter": "filter[F]=x", "in": "filter[F][in]=x,y", "empty": "filter[F][empty]=true", "contains": "filter[F][contains]=x", "sort": "sort=F"} {
		sameForGuess(t, "list, "+name, func(f string) (int, string) {
			rec := e.do(t, http.MethodGet, "/api/v1/records/case?"+strings.ReplaceAll(q, "F", f), "outside-a", "", "")
			return rec.Code, withoutInstance(t, rec)
		})
	}
}

// The same for a hidden field mapped to a fixed column, which can be sorted by.
func TestExternalSortTellsNoHiddenColumnFromUnknown(t *testing.T) {
	e, _ := newPortalEnv(t)
	get := func(f string) (int, string) {
		rec := e.do(t, http.MethodGet, "/api/v1/records/portal?sort="+f, "outside-a", "", "")
		return rec.Code, strings.ReplaceAll(withoutInstance(t, rec), f, "X")
	}
	hc, hb := get("assignee")
	uc, ub := get("no_such_fld")
	if hc != uc || hb != ub {
		t.Errorf("sort tells a hidden column from an unknown name:\n hidden  %d %s\n unknown %d %s", hc, hb, uc, ub)
	}
}

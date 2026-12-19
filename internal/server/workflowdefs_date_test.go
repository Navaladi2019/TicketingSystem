package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

func TestWorkflowDefResponseDateTrigger(t *testing.T) {
	v := func(d *workflowdefs.DateTrigger) *workflowdefs.Version {
		return &workflowdefs.Version{Key: "k", Entity: "e", Version: 1, Current: true, ID: uuid.New(), Body: []byte(`{"a": 1}`),
			StepIDs: map[string]uuid.UUID{}, PublishedAt: time.Unix(0, 0), DateTrigger: d}
	}
	body := func(r *workflowDefResponse) (int, string) {
		rec := httptest.NewRecorder()
		if err := r.write(rec); err != nil {
			t.Fatal(err)
		}
		return rec.Code, rec.Body.String()
	}
	// A trial run is date_trigger alone.
	code, b := body(&workflowDefResponse{status: http.StatusOK, trial: true, published: true,
		v: v(&workflowdefs.DateTrigger{AlreadyDue: &datesweep.DueCount{Count: 3, Capped: true}, Included: true})})
	if code != http.StatusOK || b != `{"date_trigger":{"already_due":{"capped":true,"count":3},"included":true}}` {
		t.Errorf("trial: %d %s", code, b)
	}
	// An index that is not readable is already_due null.
	if _, b := body(&workflowDefResponse{status: http.StatusOK, trial: true, v: v(&workflowdefs.DateTrigger{})}); !strings.Contains(b, `"already_due":null`) {
		t.Errorf("not readable: %s", b)
	}
	// A publish carries date_trigger, null for another trigger; a read has none.
	if _, b := body(&workflowDefResponse{status: http.StatusCreated, published: true, v: v(nil)}); !strings.HasSuffix(b, `,"date_trigger":null}`) || !strings.Contains(b, `"body":{"a": 1}`) {
		t.Errorf("publish, record trigger: %s", b)
	}
	if _, b := body(&workflowDefResponse{status: http.StatusOK, v: v(nil)}); strings.Contains(b, "date_trigger") {
		t.Errorf("read: %s", b)
	}
}

func TestDefinitionProblemTriggerReference(t *testing.T) {
	h := &handlers{}
	err := &entitytypes.TriggerReferenceError{Refs: []entitytypes.TriggerRef{{Field: "a/b~c", Workflow: "renewal"}}}
	pe := h.definitionProblem(t.Context(), err)
	if pe == nil || pe.code != problem.TriggerReference || len(pe.fields) != 1 {
		t.Fatalf("got %+v", pe)
	}
	f := pe.fields[0]
	if f.Pointer != "/definition/schema/properties/a~1b~0c" || f.Rule != "trigger_reference" || !strings.Contains(f.Detail, "renewal") {
		t.Errorf("field = %+v", f)
	}
	if !errors.Is(pe, err) {
		t.Error("the cause is lost")
	}
}

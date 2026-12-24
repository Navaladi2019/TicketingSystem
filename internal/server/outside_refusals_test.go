package server

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestOutsideFieldsHidesWhatTheCallerMayNotKnow(t *testing.T) {
	t.Parallel()
	known := func(prop string) bool { return prop == "title" || prop == "a/b~c" }
	general := invalid("/data", generalRule)
	for name, c := range map[string]struct{ in, want []problem.FieldError }{
		"known fields stay": {
			[]problem.FieldError{invalid("/data/title", "type"), invalid("/data/title/0/x", "type"), invalid("/data/a~1b~0c", "unique")},
			[]problem.FieldError{invalid("/data/title", "type"), invalid("/data/title/0/x", "type"), invalid("/data/a~1b~0c", "unique")},
		},
		"hidden fields become one error": {
			[]problem.FieldError{invalid("/data/fraud", "required"), invalid("/data/title", "type"), invalid("/data/fraud/x", "type")},
			[]problem.FieldError{invalid("/data/title", "type"), general},
		},
		"the request's own members stay": {
			[]problem.FieldError{invalid("/data", "required"), invalid("/to", "type"), invalid("/comment", "maxLength")},
			[]problem.FieldError{invalid("/data", "required"), invalid("/to", "type"), invalid("/comment", "maxLength")},
		},
		"a scope is not shown": {
			[]problem.FieldError{invalid("/entity", "scope:secret")}, []problem.FieldError{invalid("/entity", "scope")},
		},
	} {
		if got := outsideFields(c.in, known); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// With no policy to read, every field is hidden from an outside user; staff
// answers never change.
func TestOutsideRefusalFailsClosed(t *testing.T) {
	t.Parallel()
	h, _ := recHandler()
	in := recordInvalid(invalid("/data/title", "type"))
	var pe *problemError
	outside := identity.Principal{Kind: identity.PrincipalKindExternal, TenantID: uuid.New(), PrincipalID: uuid.New()}
	if err := h.outsideRefusal(t.Context(), outside, "case", in); !errors.As(err, &pe) || pe.code != problem.RecordInvalid ||
		!slices.Equal(pe.fields, []problem.FieldError{invalid("/data", generalRule)}) {
		t.Errorf("outside user: %+v", err)
	}
	staff := outside
	staff.Kind = identity.PrincipalKindUser
	if err := h.outsideRefusal(t.Context(), staff, "case", in); !errors.Is(err, in) {
		t.Errorf("staff: %+v, want the error itself", err)
	}
}

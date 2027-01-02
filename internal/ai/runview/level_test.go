package runview_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/runview"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// ADR-012-A3 P11: who sees what of an AI run.
func TestLevelOf(t *testing.T) {
	d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":{"entity":"ticket","on":"record.created"},"start":"before","steps":[
		{"key":"before","type":"timer","duration":"PT1H","next":"split"},
		{"key":"split","type":"condition","field":"/secret","op":"eq","value":1,"then":"after","else":"done"},
		{"key":"after","type":"timer","duration":"PT1H","next":"done"},
		{"key":"done","type":"end"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	mask := func(fields ...string) visibility.Mask {
		pol := &authz.Policy{EntityType: "ticket"}
		for _, f := range fields {
			pol.Masks = append(pol.Masks, authz.Mask{Field: f, Read: authz.Subject{Users: []uuid.UUID{uuid.New()}}})
		}
		return visibility.MaskOf(pol, identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}, nil)
	}
	seenBy := func(m visibility.Mask, recorded bool) visibility.Result {
		return visibility.Of(registry.ByName, &visibility.Version{Definition: d}, m, visibility.Chain{Recorded: recorded})
	}
	// The last step's type is unknown to the one who asks.
	unresolved := visibility.Of(func(name def.StepType) (steptype.Type, bool) {
		if name == def.TypeEnd {
			return steptype.Type{}, false
		}
		return registry.ByName(name)
	}, &visibility.Version{Definition: d}, mask(), visibility.Chain{Recorded: true})
	none, secret, other := mask(), mask("secret"), mask("other")
	for _, c := range []struct {
		what     string
		seen     visibility.Result
		retried  *bool
		step     string
		mask     visibility.Mask
		readable bool
		want     runview.Level
	}{
		{"nothing is hidden", seenBy(none, true), new(false), "after", none, true, runview.Full},
		{"the record can't be opened", seenBy(none, true), new(false), "after", none, false, runview.Hidden},
		{"what started the run isn't recorded", seenBy(none, false), new(false), "after", none, true, runview.Hidden},
		{"the definition has no such step", seenBy(none, true), new(false), "gone", none, true, runview.Hidden},
		{"before a hidden choice", seenBy(secret, true), new(false), "before", secret, true, runview.OutcomeHidden},
		{"after a hidden choice", seenBy(secret, true), new(false), "after", secret, true, runview.Hidden},
		// The type may not have the field any more: its mask still counts.
		{"a mask that the definition doesn't read", seenBy(other, true), new(false), "after", other, true, runview.OutcomeHidden},
		{"no result", visibility.Result{}, new(false), "after", none, true, runview.Hidden},
		// ADR-012-E9: a retried run.
		{"a retry, nothing is hidden", seenBy(none, true), new(true), "after", none, true, runview.Full},
		{"a retry, before a hidden choice", seenBy(secret, true), new(true), "before", secret, true, runview.Hidden},
		{"a retry, a mask that the definition doesn't read", seenBy(other, true), new(true), "before", other, true, runview.OutcomeHidden},
		{"a retry, a step that can't be resolved, no mask", unresolved, new(true), "before", none, true, runview.Hidden},
		{"no retry, a step that can't be resolved, no mask", unresolved, new(false), "before", none, true, runview.Full},
		{"whether it is a retry isn't recorded", seenBy(none, true), nil, "before", none, true, runview.Hidden},
		{"no mask was computed", seenBy(none, true), new(false), "after", visibility.Mask{}, true, runview.OutcomeHidden},
	} {
		if got := runview.LevelOf(c.seen, c.retried, c.step, c.mask, c.readable); got != c.want {
			t.Errorf("%s: level %d, want %d", c.what, got, c.want)
		}
	}
	var zero runview.Level
	if zero != runview.Hidden {
		t.Error("the zero level doesn't hide")
	}
}

package onboard

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// The override against PostgreSQL is tested in internal/server; these are its
// refusals and faults.

func twoPersonOffInput() TwoPersonOff {
	return TwoPersonOff{Tenant: uuid.New(), Operator: identity.Operator{PrincipalID: "op-1"}, Reason: "one admin"}
}

func TestDisableTwoPersonRefusesBadInput(t *testing.T) {
	t.Parallel()
	closed := scriptedPool(t, startFakePGServer(t, func(string) scripted { return scripted{} }))
	closed.Close()
	for name, change := range map[string]func(*TwoPersonOff){
		"no tenant":        func(o *TwoPersonOff) { o.Tenant = uuid.Nil },
		"blank reason":     func(o *TwoPersonOff) { o.Reason = "  " },
		"two lines":        func(o *TwoPersonOff) { o.Reason = "a\nb" },
		"long reason":      func(o *TwoPersonOff) { o.Reason = strings.Repeat("a", 501) },
		"no operator":      func(o *TwoPersonOff) { o.Operator = identity.Operator{} },
		"database is away": func(*TwoPersonOff) {},
	} {
		o := twoPersonOffInput()
		change(&o)
		if err := DisableTwoPerson(t.Context(), closed, closed, o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDisableTwoPersonWriteFaults(t *testing.T) {
	t.Parallel()
	one := "1"
	for name, update := range map[string]scripted{
		"the update fails":     {err: "injected fault"},
		"no row changed":       {tag: "UPDATE 0"},
		"the audit is refused": {tag: "UPDATE 1"},
	} {
		pool := scriptedPool(t, startFakePGServer(t, func(sql string) scripted {
			switch {
			case strings.Contains(sql, "count(*)"):
				return scripted{cols: []uint32{20}, rows: [][]*string{{&one}}}
			case strings.Contains(sql, "UPDATE tenants"):
				return update
			}
			return scripted{err: "injected fault"}
		}))
		if err := DisableTwoPerson(t.Context(), pool, pool, twoPersonOffInput()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

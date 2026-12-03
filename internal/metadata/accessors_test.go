package metadata_test

import (
	"maps"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// The record write pipeline reads the mapping, state property, initial state
// and prefix through these; FixedColumns hands out a copy.
func TestCompiledAccessors(t *testing.T) {
	d := baseDefinition(t, baseSchema())
	c := mustCompile(t, d)
	if c.NumberPrefix() != "TKT" || c.StateProperty() != "state" || c.InitialState() != "open" {
		t.Fatalf("prefix %q, state property %q, initial %q", c.NumberPrefix(), c.StateProperty(), c.InitialState())
	}
	got := c.FixedColumns()
	if !maps.Equal(got, d.FixedColumns) {
		t.Fatalf("fixed columns %v, want %v", got, d.FixedColumns)
	}
	got["title"] = metadata.ColumnAssigneeID
	if _, leaked := c.FixedColumns()["title"]; leaked {
		t.Fatal("FixedColumns returned the compiled map itself")
	}
}

// The incident template's state model, as the pipeline reads it (P3-11):
// exactly the four listed transitions are allowed, no reverse and no
// self-transition.
func TestAllowsTransition(t *testing.T) {
	d, err := metadata.Template("incident")
	if err != nil {
		t.Fatal(err)
	}
	c := mustCompile(t, d)
	allowed := map[metadata.Transition]bool{}
	for _, tr := range d.States.Transitions {
		allowed[tr] = true
	}
	if len(allowed) != 4 {
		t.Fatalf("incident template lists %d transitions, want 4", len(allowed))
	}
	states := c.States()
	if len(states) != 4 {
		t.Fatalf("States() = %v", states)
	}
	for _, from := range states {
		for _, to := range states {
			if got := c.AllowsTransition(from, to); got != allowed[metadata.Transition{From: from, To: to}] {
				t.Errorf("AllowsTransition(%q, %q) = %v", from, to, got)
			}
		}
	}
	states[0] = "changed"
	if c.States()[0] == "changed" {
		t.Fatal("States returned the compiled slice itself")
	}
}

// The number-format publish reads required and enum through these (ADR-005
// §3.4 rules 1 and 3, TICK-680); PropertyEnum hands out a copy.
func TestRequiredPropertiesAndPropertyEnum(t *testing.T) {
	c := mustCompile(t, baseDefinition(t, baseSchema()))
	if got := c.RequiredProperties(); len(got) != 2 || got[0] != "state" || got[1] != "title" {
		t.Fatalf("RequiredProperties = %v, want [state title]", got)
	}
	enum, ok := c.PropertyEnum("state")
	if !ok || len(enum) != 2 || enum[0] != "open" || enum[1] != "closed" {
		t.Fatalf("PropertyEnum(state) = %v, %v", enum, ok)
	}
	enum[0] = "changed"
	if again, _ := c.PropertyEnum("state"); again[0] != "open" {
		t.Fatal("PropertyEnum returned the compiled slice itself")
	}
	if p, ok := c.PropertyEnum("priority"); !ok || len(p) != 3 {
		t.Errorf("PropertyEnum(priority) = %v, %v; want three numbers", p, ok)
	} else if _, isString := p[0].(string); isString {
		t.Errorf("PropertyEnum(priority)[0] is a string, want a number")
	}
	for _, name := range []string{"title", "missing"} {
		if _, ok := c.PropertyEnum(name); ok {
			t.Errorf("PropertyEnum(%s): ok, want no enum", name)
		}
	}
}

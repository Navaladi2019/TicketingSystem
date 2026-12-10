package metadata_test

import (
	"maps"
	"strings"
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
	allowed := map[[2]string]bool{}
	for _, tr := range d.States.Transitions {
		allowed[[2]string{tr.From, tr.To}] = true
	}
	if len(allowed) != 6 {
		t.Fatalf("incident template lists %d transitions, want 6", len(allowed))
	}
	states := c.States()
	if len(states) != 5 {
		t.Fatalf("States() = %v", states)
	}
	for _, from := range states {
		for _, to := range states {
			if got := c.AllowsTransition(from, to); got != allowed[[2]string{from, to}] {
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

// ADR-007-A2: a transition's label is presentation. It is validated, copied
// out by TransitionsFrom, and never part of the edge check.
func TestTransitionLabels(t *testing.T) {
	d, err := metadata.Template("incident")
	if err != nil {
		t.Fatal(err)
	}
	c := mustCompile(t, d)
	got := c.TransitionsFrom("resolved")
	if len(got) != 2 || got[0].To != "closed" || got[0].Label != nil || got[1].To != "in_progress" || got[1].Label["en"] != "Reopen" {
		t.Fatalf("TransitionsFrom(resolved) = %+v", got)
	}
	got[1].Label["en"] = "changed"
	if c.TransitionsFrom("resolved")[1].Label["en"] != "Reopen" {
		t.Fatal("TransitionsFrom returned the compiled label map itself")
	}
	if len(c.TransitionsFrom("closed")) != 0 {
		t.Error("closed has no edges out")
	}
	// The XSS payload is data: valid, and returned unchanged.
	const markup = `<img src=x onerror=alert(1)>`
	d.States.Transitions[3].Label = map[string]string{"en": markup}
	if got := mustCompile(t, d).TransitionsFrom("resolved")[1].Label["en"]; got != markup {
		t.Errorf("label = %q", got)
	}
}

func TestTransitionLabelRefusals(t *testing.T) {
	long := strings.Repeat("x", 61)
	many := map[string]string{}
	for i := range 17 {
		many["a"+string(rune('a'+i))] = "x"
	}
	for name, label := range map[string]map[string]string{
		"bad locale":   {"en us": "Reopen"},
		"empty locale": {"": "Reopen"},
		"empty text":   {"en": ""},
		"long text":    {"en": long},
		"nul":          {"en": "a\x00b"},
		"too many":     many,
	} {
		d, err := metadata.Template("incident")
		if err != nil {
			t.Fatal(err)
		}
		d.States.Transitions[3].Label = label
		if _, err := metadata.Compile(d); err == nil {
			t.Errorf("%s: compiled", name)
		}
	}
}

package pipeline_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// immutableDef has two immutable properties, one whose name needs escaping
// in a JSON pointer, and one plain property.
func immutableDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	c, err := metadata.Compile(metadata.Definition{
		Key: "incident", NumberPrefix: "INC",
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
			"status":{"type":"string","enum":["open"]},
			"branch":{"type":"string","x-nava-immutable":true},
			"a/b":{"type":"number","x-nava-immutable":true},
			"note":{"type":"string","x-nava-immutable":false}}}`),
		FixedColumns: map[string]string{"status": metadata.ColumnState},
		States:       metadata.StateModel{Initial: "open", States: []string{"open"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// decoded is a payload as the pipeline holds it: JSON with numbers as
// json.Number.
func decoded(t *testing.T, s string) map[string]any {
	t.Helper()
	m, err := store.DecodeObject([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestImmutableChanges (P6-13, decision 3): set-once from absent or null; a
// non-null stored value may not become absent, null or unequal; equality is
// reflect.DeepEqual on decoded JSON with no normalisation; every failing
// property is named, escaped and sorted.
func TestImmutableChanges(t *testing.T) {
	def := immutableDef(t)
	tests := []struct {
		name          string
		before, after string
		want          []string // nil: allowed
	}{
		{"fill from absent", `{}`, `{"branch":"x","a/b":1}`, nil},
		{"fill from null", `{"branch":null}`, `{"branch":"x"}`, nil},
		{"null stays null", `{"branch":null}`, `{"branch":null}`, nil},
		{"same value", `{"branch":"x","a/b":1}`, `{"branch":"x","a/b":1}`, nil},
		{"not immutable", `{"note":"x"}`, `{"note":"y"}`, nil},
		{"change", `{"branch":"x"}`, `{"branch":"y"}`, []string{"/branch"}},
		{"case is a change", `{"branch":"a"}`, `{"branch":"A"}`, []string{"/branch"}},
		{"remove", `{"branch":"x"}`, `{}`, []string{"/branch"}},
		{"set null", `{"branch":"x"}`, `{"branch":null}`, []string{"/branch"}},
		{"type change", `{"a/b":1}`, `{"a/b":"1"}`, []string{"/a~1b"}},
		// No normalisation: the decoded numbers are the literals, so 1 and
		// 1.0 differ and the write is refused (fail closed).
		{"1 to 1.0", `{"a/b":1}`, `{"a/b":1.0}`, []string{"/a~1b"}},
		{"both named, sorted", `{"branch":"x","a/b":1}`, `{"branch":"y"}`, []string{"/a~1b", "/branch"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := pipeline.ImmutableChanges(def, decoded(t, tt.before), decoded(t, tt.after))
			if tt.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			var fi *pipeline.ErrFieldImmutable
			if !errors.As(err, &fi) || !slices.Equal(fi.Fields, tt.want) {
				t.Fatalf("err = %v, want *ErrFieldImmutable %q", err, tt.want)
			}
		})
	}
}

// TestErrorCodeFieldImmutable: the stable code, also through ErrAtVersion and
// a wrap, and the text carries no value.
func TestErrorCodeFieldImmutable(t *testing.T) {
	err := &pipeline.ErrFieldImmutable{Fields: []string{"/branch"}}
	at := fmt.Errorf("wrapped: %w", &pipeline.ErrAtVersion{SchemaVersion: 2, Err: err})
	if got := pipeline.ErrorCode(at); got != "field_immutable" {
		t.Fatalf("ErrorCode = %q, want field_immutable", got)
	}
	if got, want := err.Error(), "pipeline: immutable field changed at /branch"; got != want {
		t.Fatalf("Error = %q, want %q", got, want)
	}
}

// TestMaterializedRefusesImmutableChange reaches materialize's P6-13
// defence in depth through a fake defaults step: ApplyDefaults never
// overwrites a present key, so only a changed apply can produce the change
// the guard refuses (TL decision Q2). The real ApplyDefaults path, the
// unchanged compare and the validation refusal are covered alongside.
func TestMaterializedRefusesImmutableChange(t *testing.T) {
	def := immutableDef(t)
	stored := func() map[string]any { return decoded(t, `{"status":"open","branch":"b1","a/b":1}`) }

	overwrite := func(m map[string]any) map[string]any {
		m["branch"] = "default-branch"
		delete(m, "a/b")
		return m
	}
	after, changed, err := pipeline.Materialized(def, stored(), overwrite)
	var fi *pipeline.ErrFieldImmutable
	if !errors.As(err, &fi) || !slices.Equal(fi.Fields, []string{"/a~1b", "/branch"}) || changed || after != nil {
		t.Fatalf("Materialized(overwrite) = %v, %v, %v; want *ErrFieldImmutable [/a~1b /branch], nothing to write", after, changed, err)
	}
	if pipeline.ErrorCode(err) != pipeline.CodeFieldImmutable {
		t.Errorf("ErrorCode = %q, want field_immutable", pipeline.ErrorCode(err))
	}

	// The production step: nothing to default, nothing changes (D3).
	if after, changed, err := pipeline.Materialized(def, stored(), def.ApplyDefaults); err != nil || changed || after != nil {
		t.Errorf("Materialized(ApplyDefaults) = %v, %v, %v; want unchanged", after, changed, err)
	}
	// A fill from absent is allowed and returned.
	fill := func(m map[string]any) map[string]any { m["note"] = "n"; return m }
	if after, changed, err := pipeline.Materialized(def, stored(), fill); err != nil || !changed || after["note"] != "n" || after["branch"] != "b1" {
		t.Errorf("Materialized(fill) = %v, %v, %v; want the filled payload", after, changed, err)
	}
	// A result that fails the schema is the validation refusal.
	bad := func(m map[string]any) map[string]any { m["note"] = 7; return m }
	var ve *pipeline.ErrValidation
	if _, _, err := pipeline.Materialized(def, stored(), bad); !errors.As(err, &ve) {
		t.Errorf("Materialized(bad) err = %v, want *ErrValidation", err)
	}
}

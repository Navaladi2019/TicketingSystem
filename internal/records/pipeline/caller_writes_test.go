package pipeline

import (
	"slices"
	"testing"
)

// ADR-010-A7 A7-3: the caller writes every key of a create, and each key of a
// patch that changes the stored payload.
func TestCallerWrites(t *testing.T) {
	t.Parallel()
	stored := map[string]any{"a": "x", "n": float64(3), "o": map[string]any{"k": "v", "l": "w"}, "other": "y"}
	for _, c := range []struct {
		name          string
		before, patch map[string]any
		want          []string
	}{
		{"a create", nil, map[string]any{"b": "x", "a": nil}, []string{"a", "b"}},
		{"an empty create", nil, map[string]any{}, nil},
		{"a changed value", stored, map[string]any{"a": "z"}, []string{"a"}},
		{"an unchanged value", stored, map[string]any{"a": "x", "n": float64(3)}, nil},
		{"a new key", stored, map[string]any{"b": "x"}, []string{"b"}},
		{"a removed key", stored, map[string]any{"a": nil}, []string{"a"}},
		{"removing an absent key", stored, map[string]any{"b": nil}, nil},
		{"a changed member of an object", stored, map[string]any{"o": map[string]any{"k": "z"}}, []string{"o"}},
		{"an unchanged member of an object", stored, map[string]any{"o": map[string]any{"k": "v"}}, nil},
		{"a patch of a record with no data", map[string]any{}, map[string]any{"a": "x"}, []string{"a"}},
	} {
		if got := callerWrites(c.before, c.patch); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if o, _ := stored["o"].(map[string]any); o["k"] != "v" || len(stored) != 4 {
		t.Errorf("the stored payload changed: %v", stored)
	}
}

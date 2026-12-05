package metadata_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// TestImmutableKeywordCompiles (P6-13, decision 1): a boolean x-nava-immutable
// on a top-level property compiles; ImmutableProperties lists the true ones,
// sorted, and false is the same as absent.
func TestImmutableKeywordCompiles(t *testing.T) {
	s := baseSchema()
	prop(s, "title")[metadata.ImmutableKeyword] = true
	prop(s, "code")[metadata.ImmutableKeyword] = true
	prop(s, "priority")[metadata.ImmutableKeyword] = false
	c := mustCompile(t, baseDefinition(t, s))
	if got, want := c.ImmutableProperties(), []string{"code", "title"}; !slices.Equal(got, want) {
		t.Fatalf("ImmutableProperties = %q, want %q", got, want)
	}
	c.ImmutableProperties()[0] = "mutated"
	if c.ImmutableProperties()[0] != "code" {
		t.Fatal("ImmutableProperties returned internal state")
	}
	if got := mustCompile(t, baseDefinition(t, baseSchema())).ImmutableProperties(); len(got) != 0 {
		t.Fatalf("ImmutableProperties without the keyword = %q, want none", got)
	}
}

// TestImmutableKeywordMisplaced (decision 1): a non-boolean value, or the
// keyword anywhere but a top-level property, is refused like a misplaced
// x-nava-unique: *ErrInvalidDefinition at the keyword's pointer.
func TestImmutableKeywordMisplaced(t *testing.T) {
	kw := metadata.ImmutableKeyword
	tests := []struct {
		name   string
		mutate func(s map[string]any)
		want   string
	}{
		{"non-boolean", func(s map[string]any) { prop(s, "title")[kw] = "yes" },
			"/schema/properties/title/" + kw},
		{"nested property", func(s map[string]any) {
			props(s)["address"] = map[string]any{"type": "object", "properties": map[string]any{
				"city": map[string]any{"type": "string", kw: true},
			}}
		}, "/schema/properties/address/properties/city/" + kw},
		{"items", func(s map[string]any) {
			props(s)["tags"] = map[string]any{"type": "array", "items": map[string]any{"type": "string", kw: true}}
		}, "/schema/properties/tags/items/" + kw},
		{"$defs", func(s map[string]any) {
			s["$defs"] = map[string]any{"code": map[string]any{"type": "string", kw: true}}
		}, "/schema/$defs/code/" + kw},
		{"root", func(s map[string]any) { s[kw] = true }, "/schema/" + kw},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := baseSchema()
			tt.mutate(s)
			_, err := metadata.Compile(baseDefinition(t, s))
			if got := invalidPaths(t, err); !slices.Equal(got, []string{tt.want}) {
				t.Fatalf("paths = %q, want [%q]", got, tt.want)
			}
		})
	}
}

// TestClassifyImmutableKeyword (decision 2): adding or removing the keyword is
// configuration, so Compatible, on an existing property and on a new one.
func TestClassifyImmutableKeyword(t *testing.T) {
	kw := metadata.ImmutableKeyword
	plain := baseSchema()
	marked := baseSchema()
	prop(marked, "title")[kw] = true
	withNew := baseSchema()
	props(withNew)["serial"] = map[string]any{"type": "string", kw: true}
	flipped := baseSchema()
	prop(flipped, "title")[kw] = false

	tests := []struct {
		name       string
		prev, next map[string]any
	}{
		{"add to existing property", plain, marked},
		{"remove from property", marked, plain},
		{"set to false", marked, flipped},
		{"new optional property marked immutable", plain, withNew},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prev := mustCompile(t, baseDefinition(t, clone(t, tt.prev)))
			next := mustCompile(t, baseDefinition(t, clone(t, tt.next)))
			got, paths, err := metadata.Classify(prev, next)
			if err != nil {
				t.Fatal(err)
			}
			if got != metadata.Compatible || paths != nil {
				t.Fatalf("Classify = %v %q, want compatible", got, paths)
			}
		})
	}
}

func clone(t *testing.T, s map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

package metadata_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Contract C8 (ADR-007 D8, TICK-1258): x-nava-widget and x-nava-rule are
// annotations; a rule may not hide a required field, name a secret field or
// name a field that has a rule itself.

const hintCanary = "hunter2-canary-value"

func rule(field string, cond string, v any) map[string]any {
	return map[string]any{"effect": "SHOW", "when": map[string]any{"field": field, cond: v}}
}

// hintSchema is baseSchema plus an optional nested object "addr".
func hintSchema() map[string]any {
	s := baseSchema()
	props(s)["addr"] = map[string]any{
		"type":     "object",
		"required": []any{"city"},
		"properties": map[string]any{
			"city":    map[string]any{"type": "string"},
			"country": map[string]any{"type": "string"},
		},
	}
	return s
}

func nested(s map[string]any, name string) map[string]any {
	return prop(s, "addr")["properties"].(map[string]any)[name].(map[string]any)
}

func TestClassifyFormHints(t *testing.T) {
	type mut = func(s map[string]any)
	none := func(map[string]any) {}
	tests := []struct {
		name       string
		prev, next mut
		want       metadata.Compat
		paths      []string
	}{
		{"add x-nava-widget", none, func(s map[string]any) { prop(s, "title")[metadata.WidgetKeyword] = "textarea" },
			metadata.Compatible, nil},
		{"change x-nava-widget",
			func(s map[string]any) { prop(s, "title")[metadata.WidgetKeyword] = "textarea" },
			func(s map[string]any) { prop(s, "title")[metadata.WidgetKeyword] = "plain" },
			metadata.Compatible, nil},
		{"remove x-nava-widget", func(s map[string]any) { prop(s, "title")[metadata.WidgetKeyword] = "textarea" }, none,
			metadata.Compatible, nil},
		{"add x-nava-rule", none, func(s map[string]any) { prop(s, "priority")[metadata.RuleKeyword] = rule("state", "const", "closed") },
			metadata.Compatible, nil},
		{"change x-nava-rule",
			func(s map[string]any) { prop(s, "priority")[metadata.RuleKeyword] = rule("state", "const", "closed") },
			func(s map[string]any) {
				prop(s, "priority")[metadata.RuleKeyword] = rule("state", "enum", []any{"open"})
			},
			metadata.Compatible, nil},
		{"remove x-nava-rule", func(s map[string]any) { prop(s, "priority")[metadata.RuleKeyword] = rule("state", "const", "closed") }, none,
			metadata.Compatible, nil},
		{"add hints inside a nested object", none, func(s map[string]any) {
			nested(s, "country")[metadata.WidgetKeyword] = "textarea"
			nested(s, "country")[metadata.RuleKeyword] = rule("city", "const", "x")
		}, metadata.Compatible, nil},
		{"change a rule inside a nested object",
			func(s map[string]any) { nested(s, "country")[metadata.RuleKeyword] = rule("city", "const", "x") },
			func(s map[string]any) { nested(s, "country")[metadata.RuleKeyword] = rule("city", "const", "y") },
			metadata.Compatible, nil},
		{"add x-nava-widget at the root", none, func(s map[string]any) { s[metadata.WidgetKeyword] = "x" },
			metadata.Compatible, nil},

		// Any other unknown keyword change keeps its class (Breaking).
		{"add another unknown keyword", none, func(s map[string]any) { prop(s, "title")["x-nava-other"] = "textarea" },
			metadata.Breaking, []string{"/schema/properties/title/x-nava-other"}},
		{"add an unknown keyword inside a nested object", none, func(s map[string]any) { nested(s, "country")["x-other"] = 1 },
			metadata.Breaking, []string{"/schema/properties/addr/properties"}},
		{"a hint next to a real nested change", none, func(s map[string]any) {
			nested(s, "country")[metadata.WidgetKeyword] = "textarea"
			nested(s, "country")["maxLength"] = 5
		}, metadata.Breaking, []string{"/schema/properties/addr/properties"}},
		{"a hint-shaped key inside data is data", func(s map[string]any) {
			prop(s, "priority")["const"] = map[string]any{metadata.WidgetKeyword: "a"}
		}, func(s map[string]any) {
			prop(s, "priority")["const"] = map[string]any{metadata.WidgetKeyword: "b"}
		}, metadata.Breaking, []string{"/schema/properties/priority/const"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps, ns := hintSchema(), hintSchema()
			tt.prev(ps)
			tt.next(ns)
			prev := mustCompile(t, baseDefinition(t, ps))
			next := mustCompile(t, baseDefinition(t, ns))
			got, paths, err := metadata.Classify(prev, next)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("class = %v (paths %v), want %v", got, paths, tt.want)
			}
			if tt.paths != nil && !slices.Equal(paths, tt.paths) {
				t.Errorf("paths = %v, want %v", paths, tt.paths)
			}
		})
	}
}

func TestCompileRefusesBadRules(t *testing.T) {
	secretProps := func(s map[string]any) {
		props(s)["pw"] = map[string]any{"type": "string", "x-nava-secret": true}
		props(s)["token"] = map[string]any{"type": "string", "writeOnly": true}
	}
	tests := []struct {
		name string
		mut  func(s map[string]any)
		want []string // nil: accepted
	}{
		{"rule on an optional field", func(s map[string]any) {
			prop(s, "priority")[metadata.RuleKeyword] = rule("state", "const", "closed")
		}, nil},
		{"rule in a nested object", func(s map[string]any) {
			nested(s, "country")[metadata.RuleKeyword] = rule("city", "enum", []any{"x"})
		}, nil},
		{"rule the interpreter cannot read", func(s map[string]any) {
			prop(s, "priority")[metadata.RuleKeyword] = "SHOW"
		}, nil},
		{"rule on a secret field", func(s map[string]any) {
			secretProps(s)
			prop(s, "priority")[metadata.RuleKeyword] = rule("pw", "const", hintCanary)
		}, []string{"/schema/properties/priority/x-nava-rule"}},
		{"rule on a secret field by enum", func(s map[string]any) {
			secretProps(s)
			prop(s, "priority")[metadata.RuleKeyword] = rule("pw", "enum", []any{hintCanary})
		}, []string{"/schema/properties/priority/x-nava-rule"}},
		{"rule on a writeOnly field", func(s map[string]any) {
			secretProps(s)
			prop(s, "priority")[metadata.RuleKeyword] = rule("token", "const", hintCanary)
		}, []string{"/schema/properties/priority/x-nava-rule"}},
		{"rule placed in a root applicator with a secret present", func(s map[string]any) {
			secretProps(s)
			s["allOf"] = []any{map[string]any{"properties": map[string]any{
				"x": map[string]any{metadata.RuleKeyword: rule("pw", "const", hintCanary)},
			}}}
		}, []string{"/schema/allOf/0/properties/x/x-nava-rule", "/schema/allOf/0/properties/x/x-nava-rule/when/const"}},
		// Adversarial (security review, C8): a rule carried by the marked
		// property itself, and a rule hidden in $defs behind a root $ref.
		{"rule carried by a secret field", func(s map[string]any) {
			secretProps(s)
			props(s)["pw"].(map[string]any)[metadata.RuleKeyword] = rule("priority", "const", hintCanary)
		}, []string{"/schema/properties/pw/x-nava-rule", "/schema/properties/pw/x-nava-rule/when/const"}},
		{"rule in $defs behind a root $ref naming a secret", func(s map[string]any) {
			secretProps(s)
			s["$defs"] = map[string]any{"d": map[string]any{"properties": map[string]any{
				"x": map[string]any{metadata.RuleKeyword: rule("pw", "const", hintCanary)},
			}}}
			s["allOf"] = []any{map[string]any{"$ref": "#/$defs/d"}}
		}, []string{"/schema/$defs/d/properties/x/x-nava-rule", "/schema/$defs/d/properties/x/x-nava-rule/when/const", "/schema/allOf/0/$ref"}},
		{"nested rule naming a nested field that shares a secret's name", func(s map[string]any) {
			secretProps(s)
			prop(s, "addr")["properties"].(map[string]any)["pw"] = map[string]any{"type": "string"}
			nested(s, "country")[metadata.RuleKeyword] = rule("pw", "const", "x")
		}, nil},
		{"rule on a required field", func(s map[string]any) {
			prop(s, "title")[metadata.RuleKeyword] = rule("state", "const", "closed")
		}, []string{"/schema/properties/title/x-nava-rule"}},
		{"rule on a required nested field", func(s map[string]any) {
			nested(s, "city")[metadata.RuleKeyword] = rule("country", "const", "x")
		}, []string{"/schema/properties/addr/properties/city/x-nava-rule"}},
		{"chained rule", func(s map[string]any) {
			props(s)["notes"] = map[string]any{"type": "string", metadata.RuleKeyword: rule("state", "const", "closed")}
			prop(s, "priority")[metadata.RuleKeyword] = rule("notes", "const", "x")
		}, []string{"/schema/properties/priority/x-nava-rule"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := hintSchema()
			tt.mut(s)
			_, err := metadata.CompileNew(baseDefinition(t, s))
			if tt.want == nil {
				if err != nil {
					t.Fatalf("CompileNew: %v", err)
				}
				return
			}
			if paths := invalidPaths(t, err); !slices.Equal(paths, tt.want) {
				t.Errorf("paths = %q, want %q", paths, tt.want)
			}
			if strings.Contains(err.Error(), hintCanary) {
				t.Errorf("the refusal echoes the rule value: %v", err)
			}
		})
	}
}

// TestHandbookSeedsCompile: the handbook seeds, which use both hints, publish.
func TestHandbookSeedsCompile(t *testing.T) {
	for _, key := range []string{"loan_application", "visa_application", "incident"} {
		t.Run(key, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "handbook", "examples", key+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var seed struct {
				Key          string              `json:"key"`
				NumberPrefix string              `json:"number_prefix"`
				Definition   metadata.Definition `json:"definition"`
			}
			if err := json.Unmarshal(raw, &seed); err != nil {
				t.Fatal(err)
			}
			d := seed.Definition
			d.Key, d.NumberPrefix = seed.Key, seed.NumberPrefix
			if _, err := metadata.CompileNew(d); err != nil {
				t.Fatalf("CompileNew: %v", err)
			}
		})
	}
}

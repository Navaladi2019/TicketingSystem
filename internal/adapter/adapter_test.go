package adapter_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
)

const dialect = `"$schema":"https://json-schema.org/draft/2020-12/schema",`

func valid() adapter.Descriptor {
	return adapter.Descriptor{
		Port: adapter.PortInboundWebhook, Key: "webhook.some_sender2", Version: 1,
		Name: "Some sender", Description: "Receives messages.",
		ConfigSchema: json.RawMessage(`{` + dialect + `"type":"object","properties":{"site":{"type":"string"}},"additionalProperties":false}`),
	}
}

func TestDescriptorValidateAccepts(t *testing.T) {
	d := valid()
	d.Version, d.DefaultEnabled, d.Deprecated = 7, true, true
	d.Name, d.Description = strings.Repeat("ü", adapter.MaxName), strings.Repeat("ü", adapter.MaxDescription)
	d.ConfigSchema = json.RawMessage(`{` + dialect + `"type":"object","properties":{"site":{"type":"string","x-nava-secret":false}},"additionalProperties":false}`)
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDescriptorValidateRefuses(t *testing.T) {
	schema := func(s string) func(*adapter.Descriptor) {
		return func(d *adapter.Descriptor) { d.ConfigSchema = json.RawMessage(s) }
	}
	field := func(s string) func(*adapter.Descriptor) {
		return schema(`{` + dialect + `"type":"object","properties":{"f":` + s + `},"additionalProperties":false}`)
	}
	for _, tc := range []struct {
		name  string
		spoil func(*adapter.Descriptor)
		want  string
	}{
		{"no port", func(d *adapter.Descriptor) { d.Port = "" }, "port"},
		{"unknown port", func(d *adapter.Descriptor) { d.Port = "outbound.fax" }, "port"},
		{"no key", func(d *adapter.Descriptor) { d.Key = "" }, "key"},
		{"key without a dot", func(d *adapter.Descriptor) { d.Key = "webhook" }, "key"},
		{"key in capitals", func(d *adapter.Descriptor) { d.Key = "webhook.Generic" }, "key"},
		{"key with a slash", func(d *adapter.Descriptor) { d.Key = "webhook.a/b" }, "key"},
		{"key with a newline", func(d *adapter.Descriptor) { d.Key = "webhook.a\n" }, "key"},
		{"version 0", func(d *adapter.Descriptor) { d.Version = 0 }, "version"},
		{"feature not on the port's list", func(d *adapter.Descriptor) { d.Features = []string{"fast"} }, "feature"},
		{"no name", func(d *adapter.Descriptor) { d.Name = "" }, "name"},
		{"blank name", func(d *adapter.Descriptor) { d.Name = " \t" }, "name"},
		{"name over 60 characters", func(d *adapter.Descriptor) { d.Name = strings.Repeat("ü", 61) }, "name"},
		{"no description", func(d *adapter.Descriptor) { d.Description = "" }, "description"},
		{"description over 200 characters", func(d *adapter.Descriptor) { d.Description = strings.Repeat("ü", 201) }, "description"},
		{"no schema", schema(``), "config schema"},
		{"schema not JSON", schema(`{`), "config schema"},
		{"schema not an object", schema(`true`), "config schema"},
		{"no dialect", schema(`{"type":"object","additionalProperties":false}`), "2020-12"},
		{"old dialect", schema(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false}`), "2020-12"},
		{"not of type object", schema(`{` + dialect + `"additionalProperties":false}`), "type"},
		{"open", schema(`{` + dialect + `"type":"object"}`), "additionalProperties"},
		{"additionalProperties true", schema(`{` + dialect + `"type":"object","additionalProperties":true}`), "additionalProperties"},
		{"invalid keyword value", field(`{"type":"text"}`), "config schema"},
		{"reference to a file", field(`{"$ref":"file:///etc/passwd"}`), "schema loading is disabled"},
		{"x-nava-secret", field(`{"type":"string","x-nava-secret":true}`), "secret"},
		{"x-nava-secret as a string", field(`{"type":"string","x-nava-secret":"true"}`), "secret"},
		{"x-nava-secret null", field(`{"type":"string","x-nava-secret":null}`), "secret"},
		{"patternProperties at the root", schema(`{` + dialect + `"type":"object","patternProperties":{".*":{}},"additionalProperties":false}`), "patternProperties"},
		{"writeOnly", field(`{"type":"string","writeOnly":true}`), "secret"},
		{"password format", field(`{"type":"string","format":"password"}`), "secret"},
		{"secret in a nested list", field(`{"anyOf":[{"type":"object","properties":{"g":{"x-nava-secret":true}}}]}`), "secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := valid()
			tc.spoil(&d)
			err := d.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one about %q", err, tc.want)
			}
		})
	}
}

// Without a row a tenant uses the configuration {}, so a connector that is on by
// default must accept it. One that is off needs a change first, with a
// configuration of its own.
func TestDescriptorOnByDefaultAcceptsEmptyConfig(t *testing.T) {
	d := valid()
	d.ConfigSchema = json.RawMessage(`{` + dialect + `"type":"object","required":["site"],"properties":{"site":{"type":"string"}},"additionalProperties":false}`)
	if err := d.Validate(); err != nil {
		t.Errorf("off by default: %v", err)
	}
	d.DefaultEnabled = true
	if err := d.Validate(); err == nil || !strings.Contains(err.Error(), "on by default") {
		t.Errorf("on by default: error = %v, want a refusal", err)
	}
}

// A validator that fell back to an older draft would ignore prefixItems.
func TestCompileSchemaIs2020(t *testing.T) {
	s, err := adapter.CompileSchema(json.RawMessage(`{"prefixItems":[{"type":"string"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Validate([]any{true}) == nil {
		t.Error("prefixItems is not enforced")
	}
	if err := s.Validate([]any{"a"}); err != nil {
		t.Error(err)
	}
}

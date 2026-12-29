package catalog

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
)

const (
	fakeKey    = "webhook.fake"
	openSchema = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,` +
		`"properties":{"region":{"enum":["eu","us"]},"a/b~c":{"type":"integer"},"note":{"type":"string"}}}`
	strictSchema = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,` +
		`"required":["region"],"properties":{"region":{"enum":["eu","us"]}}}`
)

// fake is a version of a connector that no release has.
func fake(version int, on, deprecated bool) adapter.Descriptor {
	return adapter.Descriptor{
		Port: adapter.PortInboundWebhook, Key: fakeKey, Version: version, Name: "Fake", Description: "For tests.",
		ConfigSchema: json.RawMessage(openSchema), DefaultEnabled: on, Deprecated: deprecated,
	}
}

func TestCurrent(t *testing.T) {
	for _, tc := range []struct {
		name string
		list []adapter.Descriptor
		want int
	}{
		{"the newest", []adapter.Descriptor{fake(2, true, false), fake(1, true, false)}, 2},
		{"not a deprecated one", []adapter.Descriptor{fake(1, true, false), fake(3, true, true), fake(2, true, false)}, 2},
		{"the newest when all are deprecated", []adapter.Descriptor{fake(1, true, true), fake(2, true, true)}, 2},
	} {
		s := unset(versionsOf(tc.list, fakeKey))
		if s.Current().Version != tc.want || s.Pin.Version != tc.want || string(s.Pin.Config) != "{}" || s.Version != 0 {
			t.Errorf("%s: %+v, want version %d", tc.name, s, tc.want)
		}
	}
	if unset(versionsOf([]adapter.Descriptor{fake(1, true, false), fake(2, false, false)}, fakeKey)).Enabled {
		t.Error("the default comes from an older version")
	}
}

func TestHas(t *testing.T) {
	if !Has("webhook.generic", 1) || Has("webhook.generic", 2) || Has("webhook.nope", 1) || Has("", 0) {
		t.Error("Has does not follow the catalogue")
	}
}

func TestPutInputCheck(t *testing.T) {
	strict := fake(2, true, true)
	strict.ConfigSchema = json.RawMessage(strictSchema)
	list := []adapter.Descriptor{fake(1, true, false), strict}
	check := func(key string, version int, config string) error {
		return PutInput{Key: key, Pin: adapter.Pin{Version: version, Config: json.RawMessage(config)}}.check(list)
	}
	if err := check("webhook.nope", 1, `{}`); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown key: %v", err)
	}
	if err := check(fakeKey, 3, `{}`); !errors.Is(err, ErrVersionUnsupported) {
		t.Errorf("unknown version: %v", err)
	}
	for _, tc := range []struct {
		version int
		config  string
		want    []FieldError // nil = accepted
	}{
		{1, `{}`, nil},
		{1, `{"region":"eu","a/b~c":1}`, nil},
		{2, `{"region":"us"}`, nil}, // a deprecated version still works
		{1, `{"region":"mars"}`, []FieldError{{"/region", "enum"}}},
		{1, `{"a/b~c":"x"}`, []FieldError{{"/a~1b~0c", "type"}}},
		{1, `{"zz":1,"region":"mars","yy":2}`, []FieldError{{"/region", "enum"}, {"/yy", "additionalProperties"}, {"/zz", "additionalProperties"}}},
		{2, `{}`, []FieldError{{"/region", "required"}}},
		{1, `[]`, []FieldError{{"", "type"}}},
		{1, `{`, []FieldError{{"", "type"}}},
	} {
		err := check(fakeKey, tc.version, tc.config)
		var ce *ConfigError
		errors.As(err, &ce)
		if tc.want == nil && err != nil || tc.want != nil && (ce == nil || !slices.Equal(ce.Fields, tc.want)) {
			t.Errorf("version %d %s: %v %+v, want %v", tc.version, tc.config, err, ce, tc.want)
		}
	}
}

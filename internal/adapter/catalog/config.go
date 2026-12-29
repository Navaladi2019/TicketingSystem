package catalog

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
)

// ConfigError means the configuration does not match the connector's schema.
type ConfigError struct{ Fields []FieldError }

// FieldError is one refused place: a JSON Pointer into the configuration and
// the schema keyword that refused it. It never holds a value.
type FieldError struct{ Pointer, Rule string }

func (e *ConfigError) Error() string {
	return fmt.Sprintf("catalog: configuration refused in %d place(s)", len(e.Fields))
}

func checkConfig(d adapter.Descriptor, config json.RawMessage) error {
	schema, err := adapter.CompileSchema(d.ConfigSchema)
	if err != nil {
		return fmt.Errorf("catalog: configuration schema of %s version %d: %w", d.Key, d.Version, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(config))
	if err != nil {
		return &ConfigError{Fields: []FieldError{{Rule: "type"}}}
	}
	err = schema.Validate(doc)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return fmt.Errorf("catalog: validate configuration: %w", err)
	}
	fields := leaves(ve)
	slices.SortFunc(fields, func(a, b FieldError) int {
		return cmp.Or(cmp.Compare(a.Pointer, b.Pointer), cmp.Compare(a.Rule, b.Rule))
	})
	return &ConfigError{Fields: slices.Compact(fields)}
}

func leaves(e *jsonschema.ValidationError) []FieldError {
	var out []FieldError
	for _, c := range e.Causes {
		out = append(out, leaves(c)...)
	}
	if len(e.Causes) > 0 {
		return out
	}
	var names []string
	rule := "schema"
	if kp := e.ErrorKind.KeywordPath(); len(kp) > 0 {
		rule = kp[0]
	}
	switch k := e.ErrorKind.(type) {
	case *kind.Required:
		names = k.Missing
	case *kind.AdditionalProperties:
		names = k.Properties
	default:
		return []FieldError{{pointer(e.InstanceLocation), rule}}
	}
	for _, n := range names {
		out = append(out, FieldError{pointer(append(slices.Clone(e.InstanceLocation), n)), rule})
	}
	return out
}

func pointer(path []string) string {
	var b strings.Builder
	for _, p := range path {
		b.WriteByte('/')
		b.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(p))
	}
	return b.String()
}

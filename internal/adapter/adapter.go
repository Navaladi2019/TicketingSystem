// Package adapter describes the connectors built into the platform (ADR-023
// D15 to D17). A connector's type is its port; the ports are subpackages, and
// internal/adapter/catalog lists every connector.
package adapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// PortInboundWebhook is the port of connectors that receive webhooks.
const PortInboundWebhook = "inbound.webhook"

// The limits of a descriptor's texts, in characters.
const (
	MaxName        = 60
	MaxDescription = 200
)

const draft2020 = "https://json-schema.org/draft/2020-12/schema"

// Descriptor declares one version of a connector.
type Descriptor struct {
	Port string
	// Key names the connector, for example webhook.generic.
	Key string
	// Version starts at 1 and rises only for a breaking change to the
	// configuration, the events or the behaviour.
	Version int
	// Name and Description are plain English for the admin screens. Name has at
	// most MaxName characters, Description at most MaxDescription.
	Name, Description string
	// Features come from the port's closed list.
	Features []string
	// ConfigSchema is a closed JSON Schema 2020-12 object. It may not mark a
	// secret: credentials belong to the resource that uses the connector.
	ConfigSchema   json.RawMessage
	DefaultEnabled bool
	Deprecated     bool
}

// Pin is the version and configuration of a connector that a tenant uses.
type Pin struct {
	Version int
	Config  json.RawMessage
}

// portFeatures returns the closed feature list of a port, false for a port that
// does not exist.
func portFeatures(port string) ([]string, bool) {
	switch port {
	case PortInboundWebhook:
		return nil, true // none defined yet
	}
	return nil, false
}

// Validate reports every rule the descriptor breaks.
func (d Descriptor) Validate() error {
	var errs []error
	features, ok := portFeatures(d.Port)
	if !ok {
		errs = append(errs, fmt.Errorf("unknown port %q", d.Port))
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`).MatchString(d.Key) {
		errs = append(errs, fmt.Errorf("key %q is not of the form name.name", d.Key))
	}
	if d.Version < 1 {
		errs = append(errs, fmt.Errorf("version %d is below 1", d.Version))
	}
	errs = append(errs, checkText("name", d.Name, MaxName), checkText("description", d.Description, MaxDescription))
	for _, f := range d.Features {
		if !slices.Contains(features, f) {
			errs = append(errs, fmt.Errorf("feature %q is not on the list of port %q", f, d.Port))
		}
	}
	if err := validateConfigSchema(d.ConfigSchema); err != nil {
		errs = append(errs, fmt.Errorf("config schema: %w", err))
	} else if err := d.checkDefault(); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("connector %q version %d: %w", d.Key, d.Version, err)
	}
	return nil
}

// checkDefault refuses a connector that is on by default and does not accept the
// configuration {}, which a tenant uses until an admin changes it.
func (d Descriptor) checkDefault() error {
	if !d.DefaultEnabled {
		return nil
	}
	schema, err := CompileSchema(d.ConfigSchema)
	if err != nil {
		return err
	}
	if err := schema.Validate(map[string]any{}); err != nil {
		return fmt.Errorf("on by default, but its config schema refuses {}: %w", err)
	}
	return nil
}

func checkText(field, s string, limit int) error {
	if n := utf8.RuneCountInString(s); strings.TrimSpace(s) == "" || n > limit {
		return fmt.Errorf("%s is blank or over %d characters", field, limit)
	}
	return nil
}

func validateConfigSchema(raw json.RawMessage) error {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return err
	}
	if root["$schema"] != draft2020 {
		return errors.New("$schema is not JSON Schema 2020-12")
	}
	if root["type"] != "object" {
		return errors.New("type is not object")
	}
	if root["additionalProperties"] != false {
		return errors.New("additionalProperties is not false")
	}
	if _, ok := root["patternProperties"]; ok {
		return errors.New("patternProperties admits properties that the schema does not name")
	}
	if marksSecret(root) {
		return errors.New("a property is marked as a secret")
	}
	_, err := CompileSchema(raw)
	return err
}

// marksSecret looks at every level, so it also refuses a property that is named
// like a marker and has the schema true.
func marksSecret(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		if mark, ok := v["x-nava-secret"]; ok && mark != false {
			return true
		}
		if v["writeOnly"] == true || v["format"] == "password" {
			return true
		}
		for _, c := range v {
			if marksSecret(c) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, marksSecret)
	}
	return false
}

// noLoader stops a schema from reading a file or a URL: the library's default
// loader reads files.
type noLoader struct{}

func (noLoader) Load(string) (any, error) { return nil, errors.New("schema loading is disabled") }

// CompileSchema compiles a JSON Schema 2020-12 document and enforces its
// formats. The schema cannot load another one, from a file or a URL.
func CompileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	const url = "urn:nava:adapter-schema"
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(noLoader{})
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url)
}

// Package externalaccess holds the rules about which ticket types and fields
// outside users may reach (ADR-017 D14, D17; ADR-017-E1 E1-6). This part is
// the publish-time check of a ticket type against a tenant's
// external_access_settings document. nava-core's entity type publish calls it,
// and the settings API (S70) calls it too, so both refuse the same things.
package externalaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Violation codes. They are the problem codes external_unique_field and
// external_requester_missing.
const (
	CodeUniqueField      = "external_unique_field"
	CodeRequesterMissing = "external_requester_missing"
)

// TypeSettings is one ticket type's entry of the settings document: the
// fields outside users may read and may write.
type TypeSettings struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
}

// Settings is the part of the external_access_settings document the check
// reads. The zero value is "no row": everything off and no type listed.
type Settings struct {
	Enabled bool                    `json:"enabled"`
	Types   map[string]TypeSettings `json:"types"`
}

// ParseSettings reads a settings document. An empty doc is no settings. Keys
// it does not read are ignored: S70 adds keys, and its own write refuses an
// unknown one.
func ParseSettings(doc []byte) (Settings, error) {
	if len(bytes.TrimSpace(doc)) == 0 {
		return Settings{}, nil
	}
	if !bytes.HasPrefix(bytes.TrimSpace(doc), []byte("{")) {
		return Settings{}, errors.New("externalaccess: settings document is not an object")
	}
	var s Settings
	if err := json.Unmarshal(doc, &s); err != nil {
		return Settings{}, fmt.Errorf("externalaccess: settings document: %w", err)
	}
	return s, nil
}

// Violation is one refusal. Field is the schema property it is about; it is
// empty when the whole type is (CodeRequesterMissing).
type Violation struct {
	Code  string
	Field string
}

// Check returns what refuses publishing the compiled schema of typeKey under
// these settings, sorted by field, or nil. A type the settings do not list is
// never refused. A listed type is refused when:
//   - a property marked x-nava-unique is on its write list (D17), or
//   - no property maps to the requester column, so its tickets would have no
//     owner (E1-6).
//
// It does not look at Enabled: both rules hold while outside access is off.
func Check(s Settings, typeKey string, c *metadata.Compiled) []Violation {
	ts, listed := s.Types[typeKey]
	if !listed {
		return nil
	}
	var out []Violation
	for _, f := range c.UniqueFields() {
		if slices.Contains(ts.Write, f) {
			out = append(out, Violation{Code: CodeUniqueField, Field: f})
		}
	}
	if !slices.Contains(mapValues(c.FixedColumns()), metadata.ColumnRequesterID) {
		out = append(out, Violation{Code: CodeRequesterMissing})
	}
	return out
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Outside users' view of an entity type (ADR-017-E1 E1-6: "only fields they
// may see or write, in the schema, layout and categories alike"). visible
// reports whether a top-level property is one the caller may read or write.
// Everything is an allow-list, so a new part of a definition stays hidden
// until it is added here.

// outsideSchemaKeys returns the top-level schema keywords an outside user sees.
// Anything else (allOf, if/then, dependentRequired, $defs, ...) can name a
// property and is left out; the server still validates every write against
// the whole schema.
func outsideSchemaKeys() []string {
	return []string{"$schema", "type", "title", "description", "properties", "required", "additionalProperties"}
}

// outsideVersion returns a copy of v, and of its form schema fs, holding only
// the visible properties, each naming no hidden one (metadata.VisibleSchema):
// in the schema (whose schema_sha256 is then the hash
// of the bytes returned), the fixed-column mapping, the layout and the
// categories. The categories and the form schema are dropped whole when the
// category selector is not visible. v itself is not changed.
func outsideVersion(v *entitytypes.Version, fs json.RawMessage, selector string, visible func(string) bool) (*entitytypes.Version, json.RawMessage, error) {
	out := *v
	var err error
	if out.Schema, err = pruneSchema(v.Schema, visible); err != nil {
		return nil, nil, err
	}
	out.SchemaSHA256 = sha256.Sum256(out.Schema)
	out.FixedColumns = maps.Clone(v.FixedColumns)
	maps.DeleteFunc(out.FixedColumns, func(prop, _ string) bool { return !visible(prop) })
	if v.Layout != nil {
		if out.Layout, err = pruneLayout(v.Layout, visible); err != nil {
			return nil, nil, err
		}
	}
	if v.Categories == nil || selector == "" || !visible(selector) {
		out.Categories = nil
		return &out, nil, nil
	}
	// A category field refers into the shared schema and its sibling fields,
	// which the form schema holds together.
	root := v.Schema
	if fs != nil {
		root = fs
	}
	if out.Categories, err = pruneCategories(v.Categories, root, visible); err != nil {
		return nil, nil, err
	}
	if fs != nil {
		if fs, err = pruneSchema(fs, visible); err != nil {
			return nil, nil, err
		}
	}
	return &out, fs, nil
}

// pruneSchema keeps the allow-listed top-level keywords of a JSON Schema
// object, with only the visible properties and required names.
func pruneSchema(raw json.RawMessage, visible func(string) bool) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("outside schema: %w", err)
	}
	out := map[string]json.RawMessage{}
	for _, k := range outsideSchemaKeys() {
		if v, ok := doc[k]; ok {
			out[k] = v
		}
	}
	view, err := metadata.NewVisibleSchema(raw, visible)
	if err != nil {
		return nil, err
	}
	if err := pruneMembers(out, view, visible); err != nil {
		return nil, err
	}
	if ap, ok := out["additionalProperties"]; ok && string(ap) != "true" && string(ap) != "false" {
		delete(out, "additionalProperties") // a schema there could name a property
	}
	return json.Marshal(out)
}

// pruneMembers filters the "properties" object and the "required" list of m
// to the visible names, in place and in written order, and each property kept
// to what view shows.
func pruneMembers(m map[string]json.RawMessage, view *metadata.VisibleSchema, visible func(string) bool) error {
	if raw, ok := m["properties"]; ok {
		var props map[string]json.RawMessage
		if err := json.Unmarshal(raw, &props); err != nil {
			return fmt.Errorf("outside schema properties: %w", err)
		}
		maps.DeleteFunc(props, func(k string, _ json.RawMessage) bool { return !visible(k) })
		for _, k := range slices.Sorted(maps.Keys(props)) {
			p, err := view.Property(props[k])
			if err != nil {
				return err
			}
			props[k] = p
		}
		// A form is drawn in this order.
		b, err := metadata.InWrittenOrder(raw, props)
		if err != nil {
			return err
		}
		m["properties"] = b
	}
	if raw, ok := m["required"]; ok {
		var req []string
		if err := json.Unmarshal(raw, &req); err != nil {
			return fmt.Errorf("outside schema required: %w", err)
		}
		req = slices.DeleteFunc(req, func(k string) bool { return !visible(k) })
		b, err := json.Marshal(req)
		if err != nil {
			return err
		}
		m["required"] = b
	}
	return nil
}

// outsideLayout is the closed shape of EntityTypeLayout.
type outsideLayout struct {
	Format   int              `json:"format"`
	Pinned   []string         `json:"pinned"`
	Sections []outsideSection `json:"sections"`
	Portal   *outsidePortal   `json:"portal,omitempty"`
}

type outsideSection struct {
	Key    string   `json:"key"`
	Title  string   `json:"title"`
	Fields []string `json:"fields"`
}

type outsidePortal struct {
	Fields []string `json:"fields"`
	Steps  []string `json:"steps,omitempty"`
}

// pruneLayout keeps the visible fields of a layout. A section left with no
// field is dropped, and with it its step.
func pruneLayout(raw json.RawMessage, visible func(string) bool) (json.RawMessage, error) {
	var l outsideLayout
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, fmt.Errorf("outside layout: %w", err)
	}
	hidden := func(f string) bool { return !visible(f) }
	l.Pinned = slices.DeleteFunc(l.Pinned, hidden)
	kept := l.Sections[:0]
	dropped := map[string]bool{}
	for _, s := range l.Sections {
		if s.Fields = slices.DeleteFunc(s.Fields, hidden); len(s.Fields) == 0 {
			dropped[s.Key] = true
			continue
		}
		kept = append(kept, s)
	}
	l.Sections = kept
	if l.Portal != nil {
		l.Portal.Fields = slices.DeleteFunc(l.Portal.Fields, hidden)
		l.Portal.Steps = slices.DeleteFunc(l.Portal.Steps, func(k string) bool { return dropped[k] })
	}
	return json.Marshal(l)
}

// pruneCategories keeps, in each category, only the visible properties and
// required names; the categories themselves (the selector's values) stay.
// root is the schema the fields' references resolve in.
func pruneCategories(raw, root json.RawMessage, visible func(string) bool) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("outside categories: %w", err)
	}
	view, err := metadata.NewVisibleSchema(root, visible)
	if err != nil {
		return nil, err
	}
	if itemsRaw, ok := doc["items"]; ok {
		var items map[string]map[string]json.RawMessage
		if err := json.Unmarshal(itemsRaw, &items); err != nil {
			return nil, fmt.Errorf("outside categories items: %w", err)
		}
		for _, key := range slices.Sorted(maps.Keys(items)) { // in order: they share the view's budget
			if err := pruneMembers(items[key], view, visible); err != nil {
				return nil, err
			}
		}
		b, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		doc["items"] = b
	}
	return json.Marshal(doc)
}

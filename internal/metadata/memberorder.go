package metadata

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
)

// A form is drawn in the order of a schema's "properties", and a decoded map
// has none: these keep the order the tenant wrote when a schema is rewritten.

// InWrittenOrder marshals values, members kept from the JSON object src, in
// the order src holds them. When src's order can't be read, or values holds a
// name src doesn't, the members are in name order.
func InWrittenOrder(src json.RawMessage, values map[string]json.RawMessage) (json.RawMessage, error) {
	members, err := objectMembers(src)
	if err != nil {
		return json.Marshal(values)
	}
	names := make([]string, len(members))
	for i, m := range members {
		names[i] = m.name
	}
	return marshalInOrder(names, values)
}

// marshalInOrder writes the members of values that names holds, in its order,
// then any others in name order.
func marshalInOrder[V any](names []string, values map[string]V) ([]byte, error) {
	if values == nil {
		return []byte("null"), nil
	}
	rest := maps.Clone(values)
	var members bytes.Buffer
	for _, name := range append(slices.Clone(names), slices.Sorted(maps.Keys(values))...) {
		v, ok := rest[name]
		if !ok {
			continue
		}
		delete(rest, name)
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		writeMember(&members, name, b)
	}
	return appendMembers([]byte("{}"), members.Bytes()), nil
}

// memberOrder records, for each object decoded from a schema, the order its
// members were written in, by the identity of the decoded map.
type memberOrder map[uintptr][]string

// read records the order of node, which was decoded from raw, and of every
// object under it. What it can't read stays without an order.
func (o memberOrder) read(raw []byte, node any) {
	switch node := node.(type) {
	case map[string]any:
		members, err := objectMembers(raw)
		if err != nil {
			return
		}
		// A new list: the address may have been a freed map's.
		at := reflect.ValueOf(node).Pointer()
		o[at] = make([]string, 0, len(members))
		for _, m := range members {
			o[at] = append(o[at], m.name)
			o.read(m.value, node[m.name])
		}
	case []any:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil || len(items) != len(node) {
			return
		}
		for i, item := range items {
			o.read(item, node[i])
		}
	}
}

// orderedObject is a rewritten object that marshals in its source's order.
type orderedObject struct {
	names  []string
	values map[string]any
}

// MarshalJSON writes the members in the source's order.
func (o orderedObject) MarshalJSON() ([]byte, error) {
	return marshalInOrder(o.names, o.values)
}

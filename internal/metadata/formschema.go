package metadata

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strconv"
)

// formRule is the x-nava-rule FormSchema gives a category field.
type formRule struct {
	Effect string       `json:"effect"`
	When   formRuleWhen `json:"when"`
}

type formRuleWhen struct {
	Field string   `json:"field"`
	Enum  []string `json:"enum"`
}

// FormSchema returns the schema a form renders (ADR-015 D11): the shared one,
// with every category field after the shared properties, in written order, each
// shown only for the categories that have it. It is nil when the type has no
// categories.
func (c *Compiled) FormSchema() (json.RawMessage, error) {
	s := c.categories
	if s == nil {
		return nil, nil
	}
	fields, err := s.formFields()
	if err != nil {
		return nil, err
	}
	members, err := objectMembers(s.schemaRaw)
	if err != nil {
		return nil, err
	}
	var all bytes.Buffer
	for _, m := range members {
		if m.name == "properties" {
			m.value = appendMembers(m.value, fields)
		}
		writeMember(&all, m.name, m.value)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, appendMembers([]byte("{}"), all.Bytes())); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// formFields is FormSchema's category fields, as JSON object members.
func (s *categorySet) formFields() ([]byte, error) {
	raw, err := memberOf(s.raw, "items")
	if err != nil {
		return nil, err
	}
	items, err := objectMembers(raw)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	done := map[string]bool{}
	for _, item := range items {
		props, err := memberOf(item.value, "properties")
		if err != nil {
			return nil, err
		}
		fields, err := objectMembers(props)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			if done[f.name] {
				continue
			}
			done[f.name] = true
			rule, err := json.Marshal(formRule{Effect: "SHOW", When: formRuleWhen{Field: s.selector, Enum: s.having(f.name)}})
			if err != nil {
				return nil, err
			}
			var member bytes.Buffer
			writeMember(&member, RuleKeyword, rule)
			writeMember(&out, f.name, appendMembers(f.value, member.Bytes()))
		}
	}
	return out.Bytes(), nil
}

// having returns the categories that have the field, sorted.
func (s *categorySet) having(field string) []string {
	var keys []string
	for _, key := range s.keys {
		if _, ok := s.items[key].props[field]; ok {
			keys = append(keys, key)
		}
	}
	return keys
}

// rawMember is one member of a JSON object, its value as written.
type rawMember struct {
	name  string
	value []byte
}

// objectMembers returns the members of a JSON object in written order.
func objectMembers(raw []byte) ([]rawMember, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.ReadToken(); err != nil || t.Kind() != '{' {
		return nil, errors.New("metadata: not a JSON object")
	}
	var out []rawMember
	for {
		t, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		if t.Kind() == '}' {
			return out, nil
		}
		name := t.String() // before ReadValue, which reuses the token's bytes
		v, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		out = append(out, rawMember{name, v.Clone()})
	}
}

// memberOf returns the value of the object's member name.
func memberOf(raw []byte, name string) ([]byte, error) {
	members, err := objectMembers(raw)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if m.name == name {
			return m.value, nil
		}
	}
	return nil, errors.New("metadata: no member " + strconv.Quote(name))
}

// writeMember appends "name":value to members, with the comma between two.
func writeMember(members *bytes.Buffer, name string, value []byte) {
	if members.Len() > 0 {
		members.WriteByte(',')
	}
	quoted, _ := jsontext.AppendQuote(nil, name) // name came from valid JSON
	members.Write(quoted)
	members.WriteByte(':')
	members.Write(value)
}

// appendMembers returns the JSON object obj with members after its own.
func appendMembers(obj, members []byte) []byte {
	body := bytes.TrimSpace(bytes.TrimSuffix(bytes.TrimSpace(obj), []byte("}")))
	if len(members) > 0 && len(body) > 1 {
		return slices.Concat(body, []byte(","), members, []byte("}"))
	}
	return slices.Concat(body, members, []byte("}"))
}

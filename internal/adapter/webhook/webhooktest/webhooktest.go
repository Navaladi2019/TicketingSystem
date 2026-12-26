// Package webhooktest is the conformance suite of the port inbound.webhook
// (ADR-023 D15). Only tests import it.
package webhooktest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

// Sample is a delivery and the events Parse must return for it.
type Sample struct {
	Name   string
	Header http.Header
	Body   []byte
	Events []webhook.Event
}

// Conformance fails t for every rule of the port that a breaks.
func Conformance(t *testing.T, a webhook.Adapter, samples []Sample) {
	t.Helper()
	conformance(t, a, samples)
}

type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

func conformance(r reporter, a webhook.Adapter, samples []Sample) {
	r.Helper()
	for _, v := range check(a, samples) {
		r.Errorf("%s: %s", v.rule, v.detail)
	}
}

// The rules.
const (
	ruleValid         = "valid"
	ruleSchemes       = "schemes"
	ruleWindow        = "window"
	ruleSamples       = "samples"
	ruleEvents        = "events"
	ruleDeterministic = "deterministic"
	ruleEventSchema   = "event-schema"
	ruleInput         = "input-unchanged"
	ruleRefuses       = "refuses-malformed"
	rulePanic         = "no-panic"
	ruleSource        = "pure-source"
)

type violation struct{ rule, detail string }

func check(a webhook.Adapter, samples []Sample) []violation {
	vs := checkDeclaration(a)
	schemas, bad := compileSchemas(a)
	vs = append(vs, bad...)
	if len(samples) == 0 {
		vs = append(vs, violation{ruleSamples, "the adapter has no samples"})
	}
	for _, s := range samples {
		vs = append(vs, checkSample(a, s, schemas)...)
	}
	vs = append(vs, checkMalformed(a, samples)...)
	dir, err := sourceDir(a)
	if err != nil {
		return append(vs, violation{ruleSource, err.Error()})
	}
	return append(vs, checkSource(dir)...)
}

func checkDeclaration(a webhook.Adapter) []violation {
	var vs []violation
	if err := webhook.Validate(a); err != nil {
		vs = append(vs, violation{ruleValid, err.Error()})
	}
	schemes := a.Schemes()
	if len(schemes) == 0 {
		vs = append(vs, violation{ruleSchemes, "no scheme is declared"})
	}
	for _, s := range schemes {
		if !s.Known() {
			vs = append(vs, violation{ruleSchemes, fmt.Sprintf("unknown scheme %q", s)})
		}
	}
	if w := a.Window(); w < 0 || w > webhook.MaxWindow {
		vs = append(vs, violation{ruleWindow, fmt.Sprintf("window %s is not between 0 and %s", w, webhook.MaxWindow)})
	}
	return vs
}

func compileSchemas(a webhook.Adapter) (map[string]*jsonschema.Schema, []violation) {
	var vs []violation
	out := map[string]*jsonschema.Schema{}
	for typ, raw := range a.EventSchemas() {
		s, err := adapter.CompileSchema(raw)
		if err != nil {
			vs = append(vs, violation{ruleEventSchema, fmt.Sprintf("schema of %q: %v", typ, err)})
			continue
		}
		out[typ] = s
	}
	return out, vs
}

type result struct {
	events   []webhook.Event
	err      error
	panicked any
	// changed says that Parse wrote to its input.
	changed bool
}

// parse gives the adapter its own copy of the input.
func parse(a webhook.Adapter, h http.Header, body []byte) (r result) {
	hc, bc := h.Clone(), bytes.Clone(body)
	defer func() {
		r.panicked = recover()
		r.changed = !bytes.Equal(bc, body) || !reflect.DeepEqual(hc, h)
	}()
	r.events, r.err = a.Parse(hc, bc)
	return r
}

func checkSample(a webhook.Adapter, s Sample, schemas map[string]*jsonschema.Schema) []violation {
	var vs []violation
	add := func(rule, format string, args ...any) {
		vs = append(vs, violation{rule, fmt.Sprintf("sample %q: ", s.Name) + fmt.Sprintf(format, args...)})
	}
	first, second := parse(a, s.Header, s.Body), parse(a, s.Header, s.Body)
	if first.changed || second.changed {
		add(ruleInput, "Parse changed its headers or body")
	}
	if first.panicked != nil {
		add(rulePanic, "Parse panicked: %v", first.panicked)
		return vs
	}
	if first.err != nil {
		add(ruleEvents, "Parse failed: %v", first.err)
		return vs
	}
	if !sameEvents(first.events, s.Events) {
		add(ruleEvents, "events = %s, want %s", show(first.events), show(s.Events))
	}
	if second.panicked != nil || second.err != nil || !sameEvents(first.events, second.events) {
		add(ruleDeterministic, "second call: events = %s, error = %v, panic = %v; the first gave %s",
			show(second.events), second.err, second.panicked, show(first.events))
	}
	for _, e := range first.events {
		if err := matchesSchema(e, schemas); err != nil {
			add(ruleEventSchema, "event %q: %v", e.Type, err)
		}
	}
	return vs
}

func sameEvents(a, b []webhook.Event) bool {
	return slices.EqualFunc(a, b, func(x, y webhook.Event) bool {
		return x.Type == y.Type && bytes.Equal(x.Payload, y.Payload)
	})
}

func show(events []webhook.Event) string {
	var b bytes.Buffer
	for _, e := range events {
		fmt.Fprintf(&b, "{%q %s}", e.Type, e.Payload)
	}
	return "[" + b.String() + "]"
}

func matchesSchema(e webhook.Event, schemas map[string]*jsonschema.Schema) error {
	s, ok := schemas[e.Type]
	if !ok {
		s, ok = schemas[webhook.AnyType]
	}
	if !ok {
		return errors.New("no valid schema for this type")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(e.Payload))
	if err != nil {
		return err
	}
	return s.Validate(doc)
}

const (
	// maxCuts bounds how many truncations of one sample are tried.
	maxCuts      = 256
	randomBodies = 256
)

// checkMalformed reports the first body that Parse accepts and the first that
// makes it panic.
func checkMalformed(a webhook.Adapter, samples []Sample) []violation {
	var accepted, panicked *violation
	try := func(kind string, h http.Header, body []byte) {
		r := parse(a, h, body)
		switch {
		case r.panicked != nil && panicked == nil:
			panicked = &violation{rulePanic, fmt.Sprintf("Parse panicked on %s %q: %v", kind, body, r.panicked)}
		case r.panicked == nil && r.err == nil && accepted == nil:
			accepted = &violation{ruleRefuses, fmt.Sprintf("Parse accepted %s %q", kind, body)}
		}
	}
	headers := []http.Header{nil}
	for _, s := range samples {
		headers = append(headers, s.Header)
		body := bytes.TrimSpace(s.Body)
		for n := 0; n < len(body); n += len(body)/maxCuts + 1 {
			try("a truncated body", s.Header, body[:n])
		}
	}
	for _, h := range headers {
		try("an empty body", h, nil)
		for i := range randomBodies {
			try("a random body", h, randomBody(i))
		}
	}
	var vs []violation
	for _, v := range []*violation{accepted, panicked} {
		if v != nil {
			vs = append(vs, *v)
		}
	}
	return vs
}

// randomBody returns 1 to 32 bytes that look random and are the same in every
// run.
func randomBody(i int) []byte {
	sum := sha256.Sum256(strconv.AppendInt(nil, int64(i), 10))
	return sum[:1+i%len(sum)]
}

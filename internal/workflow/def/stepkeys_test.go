package def_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

func parseSteps(t *testing.T, steps string) (*def.Definition, error) {
	t.Helper()
	return def.Parse(fmt.Appendf(nil, `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"one","steps":[%s]}`, steps))
}

func wantInvalidAt(t *testing.T, err error, paths ...string) {
	t.Helper()
	inv, ok := errors.AsType[*def.ErrInvalidDefinition](err)
	if !ok {
		t.Fatalf("error %v, want ErrInvalidDefinition at %q", err, paths)
	}
	if !slices.Equal(inv.Paths, paths) {
		t.Errorf("invalid at %q, want %q", inv.Paths, paths)
	}
}

// ADR-024 D12: an end step may name a result, and two may name the same one.
func TestEndResult(t *testing.T) {
	d, err := parseSteps(t, `{"key":"one","type":"timer","duration":"PT1S","next":"two"},{"key":"two","type":"end","result":"approved"}`)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := d.Step("two"); s.Result != "approved" {
		t.Errorf("result %q, want approved", s.Result)
	}
	if _, err := parseSteps(t, `{"key":"one","type":"condition","field":"/a","op":"eq","value":1,"then":"two","else":"three"},
		{"key":"two","type":"end","result":"done"},{"key":"three","type":"end","result":"done"}`); err != nil {
		t.Errorf("two end steps with one result: %v", err)
	}
	for _, bad := range []string{`""`, `"Approved"`, `"1st"`, `"a-b"`, `null`, `7`, `"a2345678901234567890123456789012345678901"`} {
		_, err := parseSteps(t, `{"key":"one","type":"end","result":`+bad+`}`)
		wantInvalidAt(t, err, "/steps/0/result")
	}
	_, err = parseSteps(t, `{"key":"one","type":"timer","duration":"PT1S","next":"two","result":"x"},{"key":"two","type":"end"}`)
	wantInvalidAt(t, err, "/steps/0/result")
}

// ADR-024 D14: on_rejected is an edge, so every graph check covers it.
func TestOnRejectedIsAnEdge(t *testing.T) {
	const upd = `{"key":"one","type":"update_record","set":{"a":1},"next":"two"%s}`
	d, err := parseSteps(t, fmt.Sprintf(upd, `,"on_rejected":"three"`)+`,{"key":"two","type":"end"},{"key":"three","type":"end"}`)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := d.Step("one")
	if want := []def.Edge{{Field: "/next", To: "two"}, {Field: "/on_rejected", To: "three"}}; !reflect.DeepEqual(s.Edges(), want) {
		t.Errorf("edges %v, want %v", s.Edges(), want)
	}
	d, err = parseSteps(t, fmt.Sprintf(upd, "")+`,{"key":"two","type":"end"}`)
	if err != nil {
		t.Fatal(err)
	}
	s, _ = d.Step("one")
	if want := []def.Edge{{Field: "/next", To: "two"}}; !reflect.DeepEqual(s.Edges(), want) {
		t.Errorf("edges without on_rejected %v, want %v", s.Edges(), want)
	}

	_, err = parseSteps(t, fmt.Sprintf(upd, `,"on_rejected":"ghost"`)+`,{"key":"two","type":"end"}`)
	wantInvalidAt(t, err, "/steps/0/on_rejected")
	_, err = parseSteps(t, fmt.Sprintf(upd, `,"on_rejected":"one"`)+`,{"key":"two","type":"end"}`)
	wantInvalidAt(t, err, "/steps/0/on_rejected")
	_, err = parseSteps(t, fmt.Sprintf(upd, "")+`,{"key":"two","type":"end"},{"key":"three","type":"end"}`)
	wantInvalidAt(t, err, "/steps/2")
	_, err = parseSteps(t, `{"key":"one","type":"timer","duration":"PT1S","next":"two","on_rejected":"two"},{"key":"two","type":"end"}`)
	wantInvalidAt(t, err, "/steps/0/on_rejected")
}

func aiStandalone(typ def.StepType) string {
	return `{"key":"a","type":"` + string(typ) + `","agent":{"key":"k","version":1},"apply":{"actions":["x"]},"next":"b","on_rejected":"b","on_timeout":"b","on_error":"b"}`
}

// StepSchema is schema.json's own definition of the step, with every $defs
// entry it refers to, so it compiles by itself.
func TestStepSchemaStandsAlone(t *testing.T) {
	for typ, good := range map[def.StepType]string{
		def.TypeCondition:    `{"key":"a","type":"condition","field":"/a","op":"in","value":[1],"then":"b","else":"c"}`,
		def.TypeBranch:       `{"key":"a","type":"branch","cases":[{"field":"/a","op":"eq","value":1,"next":"b"}],"default":"c"}`,
		def.TypeTimer:        `{"key":"a","type":"timer","duration":"P1D","next":"b"}`,
		def.TypeWaitSignal:   `{"key":"a","type":"wait_signal","name":"n","timeout":"P1D","next":"b","on_timeout":"c"}`,
		def.TypeUpdateRecord: `{"key":"a","type":"update_record","set":{"a":1},"next":"b","on_rejected":"c"}`,
		def.TypeAIClassify:   aiStandalone(def.TypeAIClassify),
		def.TypeAIDecide:     aiStandalone(def.TypeAIDecide),
		def.TypeAIDraft:      aiStandalone(def.TypeAIDraft),
		def.TypeAgent:        aiStandalone(def.TypeAgent),
		def.TypeEnd:          `{"key":"a","type":"end","result":"ok"}`,
	} {
		t.Run(string(typ), func(t *testing.T) {
			raw, err := def.StepSchema(typ)
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			c := jsonschema.NewCompiler()
			if err := c.AddResource("https://nava.local/step.json", doc); err != nil {
				t.Fatal(err)
			}
			sch, err := c.Compile("https://nava.local/step.json")
			if err != nil {
				t.Fatal(err)
			}
			var step map[string]any
			if err := json.Unmarshal([]byte(good), &step); err != nil {
				t.Fatal(err)
			}
			if err := sch.Validate(step); err != nil {
				t.Errorf("refuses %s: %v", good, err)
			}
			step["surprise"] = true
			if sch.Validate(step) == nil {
				t.Error("accepts an unknown property")
			}
		})
	}
	if _, err := def.StepSchema("loop"); err == nil {
		t.Error("an unknown step type has a schema")
	}
}

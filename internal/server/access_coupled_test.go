package server

import (
	"encoding/json"
	"errors"
	"testing"
)

const coupledDef = `{"schema":{"type":"object"},"fixed_columns":{"state":"state"},"states":{"initial":"new","states":["new"],"transitions":[]}}`

func TestSplitCoupledLeavesAPlainACLBodyAlone(t *testing.T) {
	for _, body := range []string{`{"rules":[]}`, `[1]`, `nope`, ``} {
		rest, c, err := splitCoupled(json.RawMessage(body))
		if string(rest) != body || c != nil || err != nil {
			t.Errorf("%q -> %q %v %v, want it unchanged", body, rest, c, err)
		}
	}
}

func TestSplitCoupledTakesTheDefinitionAndFormatOut(t *testing.T) {
	rest, c, err := splitCoupled(json.RawMessage(`{"rules":[],"masks":[],"definition":` + coupledDef + `,"number_format":null}`))
	if err != nil || c == nil || c.def == nil || !c.format.Set || c.format.Ref != nil {
		t.Fatalf("split = %v %+v", err, c)
	}
	var got map[string]json.RawMessage
	if json.Unmarshal(rest, &got) != nil || len(got) != 2 {
		t.Errorf("rest = %s, want rules and masks only", rest)
	}
}

func TestSplitCoupledRefusals(t *testing.T) {
	var bad *accessPolicyError
	for name, body := range map[string]string{
		"format without definition": `{"rules":[],"number_format":null}`,
		"duplicate member":          `{"rules":[],"rules":[],"definition":` + coupledDef + `}`,
	} {
		if _, _, err := splitCoupled(json.RawMessage(body)); !errors.As(err, &bad) {
			t.Errorf("%s: err = %v, want accessPolicyError", name, err)
		}
	}
	_, _, err := splitCoupled(json.RawMessage(`{"rules":[],"definition":` + coupledDef + `,"number_format":{"id":"x"}}`))
	if err == nil {
		t.Error("malformed number_format was accepted")
	}
}

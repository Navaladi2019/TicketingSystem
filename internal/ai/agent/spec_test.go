package agent

import (
	"slices"
	"testing"
)

func TestParseSpec(t *testing.T) {
	s, err := ParseSpec([]byte(`{"model_role":"triage","prompt":"Triage.","tools":["get_subject"],"output_schema":{"type":"object"},"max_proposals":10}`))
	if err != nil || s.ModelRole != "triage" || s.Prompt != "Triage." || !slices.Equal(s.Tools, []string{"get_subject"}) || s.OutputSchema == nil || s.MaxProposals != 10 {
		t.Errorf("%+v, %v", s, err)
	}
	if s, err = ParseSpec([]byte(`{"model_role":"triage","prompt":"p","tools":[]}`)); err != nil || s.MaxProposals != 1 || s.OutputSchema != nil {
		t.Errorf("the defaults: %+v, %v", s, err)
	}
	for name, raw := range map[string]string{
		"empty":            `{}`,
		"no role":          `{"prompt":"p","tools":[]}`,
		"no prompt":        `{"model_role":"triage","tools":[]}`,
		"blank prompt":     `{"model_role":"triage","prompt":" ","tools":[]}`,
		"no tools":         `{"model_role":"triage","prompt":"p"}`,
		"null tools":       `{"model_role":"triage","prompt":"p","tools":null}`,
		"a proposal":       `{"model_role":"triage","prompt":"p","tools":["propose_close"]}`,
		"a tool twice":     `{"model_role":"triage","prompt":"p","tools":["a","a"]}`,
		"unknown key":      `{"model_role":"triage","prompt":"p","tools":[],"temperature":1}`,
		"0 proposals":      `{"model_role":"triage","prompt":"p","tools":[],"max_proposals":0}`,
		"11 proposals":     `{"model_role":"triage","prompt":"p","tools":[],"max_proposals":11}`,
		"half a proposal":  `{"model_role":"triage","prompt":"p","tools":[],"max_proposals":1.5}`,
		"schema no object": `{"model_role":"triage","prompt":"p","tools":[],"output_schema":true}`,
		"null schema":      `{"model_role":"triage","prompt":"p","tools":[],"output_schema":null}`,
		"bad schema":       `{"model_role":"triage","prompt":"p","tools":[],"output_schema":{"type":"thing"}}`,
		"schema by URL":    `{"model_role":"triage","prompt":"p","tools":[],"output_schema":{"$ref":"https://example.test/s"}}`,
		"trailing":         `{"model_role":"triage","prompt":"p","tools":[]} {}`,
	} {
		if s, err := ParseSpec([]byte(raw)); err == nil {
			t.Errorf("%s: accepted as %+v", name, s)
		}
	}
}

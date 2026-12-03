//go:build integration

// TICK-680 (PLAN-006 P6-14; ADR-005 §3.4, §3.5, §4.3): the 422s of field
// tokens through the real handlers and a real PostgreSQL. A format refused
// by the compiler names its rule (cardinality) or position; a type publish
// whose linked format names a property that breaks a §3.4 rule answers
// number_format_invalid at that property with the rule, and writes nothing.

package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// branchETSchema is etSchema with a branch property; each argument drops
// one §3.4 rule when false.
func branchETSchema(required, immutable bool, enum string) string {
	req := `"short_description", "state"`
	if required {
		req += `, "branch"`
	}
	imm := ""
	if immutable {
		imm = `, "x-nava-immutable": true`
	}
	return fmt.Sprintf(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": [%s],
  "properties": {
    "short_description": {"type": "string", "minLength": 1, "maxLength": 160},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "branch": {"type": "string"%s%s}
  }
}`, req, enum, imm)
}

const branchEnum = `, "enum": ["bangalore", "chennai"]`

const branchFormat = `{"template":"{prefix}/{field:branch}/{yy}/{seq:2}/{MM}","overflow":"refuse",
  "fields":{"branch":{"bangalore":"BLR","chennai":"MAA"}}}`

// covers: createNumberFormat 422
func TestFieldFormatCompileRefusalsNameTheirRule(t *testing.T) {
	e := newLinkEnv(t)
	codes := func(n int, p string) string {
		var parts []string
		for i := range n {
			parts = append(parts, fmt.Sprintf(`"%s%d":"%s%d"`, strings.ToLower(p), i, p, i))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	for _, tc := range []struct {
		name, document, pointer, rule string
	}{
		{"cardinality", `{"template":"{prefix}-{field:aa}-{field:bb}-{seq:3}","overflow":"refuse","fields":{"aa":` + codes(40, "A") + `,"bb":` + codes(26, "B") + `}}`,
			"/document/fields", "cardinality"},
		{"grow touches a code", `{"template":"{prefix}-{field:br}{seq:3}","overflow":"grow","fields":{"br":{"a":"X"}}}`,
			"/document/overflow", "position:9"},
		{"letters after prefix", `{"template":"{prefix}{field:br}-{seq:3}","overflow":"refuse","fields":{"br":{"a":"X"}}}`,
			"/document/template", "position:8"},
		{"lower-case code", `{"template":"{prefix}-{field:br}-{seq:3}","overflow":"refuse","fields":{"br":{"a":"x"}}}`,
			"/document/fields/br/a", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := e.do(t, http.MethodPost, nfPath, "admin-a", linkKey("ff"), fmt.Sprintf(`{"key":"f_%d","document":%s}`, linkSeq.Add(1), tc.document))
			code := problem.NumberFormatInvalid
			if tc.name == "letters after prefix" {
				code = problem.NumberFormatPrefixRequired
			}
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, code)
			if len(p.Errors) != 1 || p.Errors[0].Pointer != tc.pointer || p.Errors[0].Rule != tc.rule {
				t.Errorf("errors = %+v, want %s %s", p.Errors, tc.pointer, tc.rule)
			}
		})
	}
}

// covers: publishEntityTypeVersion 422
func TestFieldFormatPublishRulesPerType(t *testing.T) {
	e := newLinkEnv(t)
	f := e.createFormat(t, "admin-a", "by_branch", branchFormat)
	for i, tc := range []struct {
		name, schema, rule string
	}{
		{"required", branchETSchema(false, true, branchEnum), "required"},
		{"immutable", branchETSchema(true, false, branchEnum), "immutable"},
		{"not an enum", branchETSchema(true, true, ""), "enum"},
		{"an unmapped enum value", branchETSchema(true, true, `, "enum": ["bangalore", "chennai", "delhi"]`), "enum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("visa_%d", i)
			body := fmt.Sprintf(`{"key": %q, "name": "Visa", "number_prefix": "V%c", "definition": {"schema": %s, %s}}`, key, 'A'+rune(i), tc.schema, etDefTail)
			if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
				t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
			}
			versions := etVersionCount(t, e.etEnv)
			pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, tc.schema, etDefTail, ref(f, 1))
			p := wantProblem(t, e.publish(t, "admin-a", key, "", pub), http.StatusUnprocessableEntity, problem.NumberFormatInvalid)
			if len(p.Errors) != 1 || p.Errors[0].Pointer != "/definition/schema/properties/branch" || p.Errors[0].Rule != tc.rule {
				t.Errorf("errors = %+v, want /definition/schema/properties/branch %s", p.Errors, tc.rule)
			}
			if got := etVersionCount(t, e.etEnv); got != versions {
				t.Errorf("version rows %d -> %d: a refused publish wrote one", versions, got)
			}
			if heads := e.epochRows(t, key); len(heads) != 0 {
				t.Errorf("a refused publish took an epoch: %v", heads)
			}
		})
	}

	// The same shared format links to a type whose branch meets every rule.
	ok := branchETSchema(true, true, branchEnum)
	body := fmt.Sprintf(`{"key": "visa_ok", "name": "Visa", "number_prefix": "VISA", "definition": {"schema": %s, %s}}`, ok, etDefTail)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", linkKey("ct"), body); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	pub := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`, ok, etDefTail, ref(f, 1))
	if rec := e.publish(t, "admin-a", "visa_ok", "", pub); rec.Code != http.StatusCreated {
		t.Fatalf("link = %d: %s", rec.Code, rec.Body)
	}
	if heads := e.epochRows(t, "visa_ok"); len(heads) != 1 || heads[0] != "VISA/" {
		t.Fatalf("epochs = %v, want [VISA/]", heads)
	}
}

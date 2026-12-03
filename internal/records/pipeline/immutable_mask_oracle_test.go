package pipeline_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// immutableMaskedAssetDef is the asset type with "name" marked
// x-nava-immutable. maskingAuthz masks "name" from everyone.
func immutableMaskedAssetDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	c, err := metadata.Compile(metadata.Definition{
		Key: "asset",
		Schema: json.RawMessage(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "name": {"type": "string", "x-nava-immutable": true},
    "status": {"type": "string", "enum": ["active", "retired"]}
  }
}`),
		NumberPrefix: "AST",
		FixedColumns: map[string]string{"status": metadata.ColumnState},
		States: metadata.StateModel{Initial: "active", States: []string{"active", "retired"},
			Transitions: []metadata.Transition{{From: "active", To: "retired"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Adversarial (security review of PR #1045, Sec C7): the immutable check
// answers "is this the stored value?" (equal: accepted; unequal: 422
// field_immutable) and "is it set?" (absent or null: set-once accepted). For a
// field the caller cannot read, either answer is a value oracle. The mask
// check must therefore run first and refuse every guess, the stored value,
// a wrong value and null alike, with field_not_writable, and the error must
// never carry a value. A regression that moves immutableChanges above
// canWriteFields fails the "wrong" and "null" cases with
// *ErrFieldImmutable.
//
// This relies on publish rule R3 (authz/policycheck.go: a mask's write set is
// within its read set), so no principal can write a field it cannot read; the
// mask check then always fires first for a masked immutable field.
func TestImmutableNeverAnswersForAMaskedField(t *testing.T) {
	const secret = "the-secret"
	for _, stored := range []string{`{"name":"the-secret"}`, `{"name":null}`, `{}`} {
		for _, guess := range []any{"wrong-guess", secret, nil} {
			name := stored + " guess " + strings.TrimSpace(toString(guess))
			t.Run(name, func(t *testing.T) {
				f := newFixture()
				p := unitPipeline(maskingAuthz{}, fakeDefs{cur: immutableMaskedAssetDef(t), curVersion: 1})
				rec := storedRecord{tenant: f.tenant, id: uuid.New(), def: f.defID, key: "asset", version: 1, schemaVersion: 1,
					state: "active", data: stored}
				tx := f.tx(t, stmt{match: sqlGet, scan: rec.scan}, stmt{match: sqlPayload, err: errBoom})
				_, err := p.Write(t.Context(), tx, f.update(rec.id, map[string]any{"name": guess}))
				if _, ok := errors.AsType[*pipeline.ErrFieldImmutable](err); ok {
					t.Fatalf("PATCH name=%v on %s: %v: field_immutable answered for a masked field (value oracle)", guess, stored, err)
				}
				nw, ok := errors.AsType[*authz.ErrFieldNotWritable](err)
				if !ok {
					t.Fatalf("PATCH name=%v on %s: %v, want *authz.ErrFieldNotWritable for every guess", guess, stored, err)
				}
				if strings.Contains(err.Error(), secret) || strings.Contains(strings.Join(nw.Fields, ","), secret) {
					t.Fatalf("refusal carries the stored value: %v", err)
				}
			})
		}
	}
}

func toString(v any) string {
	if v == nil {
		return "null"
	}
	return v.(string)
}

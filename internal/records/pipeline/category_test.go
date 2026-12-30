package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

const sqlDormant = "SELECT dormant_data FROM records"

// unreadableAuthz answers UnreadableFields with fields or err.
type unreadableAuthz struct {
	fakeAuthz
	fields    []string
	hiddenErr error
}

func (a unreadableAuthz) UnreadableFields(context.Context, pgx.Tx, identity.Principal, string, []string) ([]string, error) {
	return a.fields, a.hiddenErr
}

func categoryDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	c, err := metadata.Compile(metadata.Definition{
		Key: "asset", NumberPrefix: "AST", FixedColumns: map[string]string{"status": metadata.ColumnState},
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
		  "status":{"type":"string","enum":["active"]},"kind":{"type":"string","enum":["laptop","phone"]}}}`),
		States: metadata.StateModel{Initial: "active", States: []string{"active"}},
		Categories: json.RawMessage(`{"format":1,"field":"kind","items":{
		  "laptop":{"properties":{"model":{"type":"string"}},"required":["model"]},
		  "phone":{"properties":{"imei":{"type":"string"}}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// What a category change or a hidden field needs and cannot read refuses the
// write; nothing is written and nothing is taken for granted.
func TestCategoryReadFailures(t *testing.T) {
	stored := func(v string) stmt {
		return stmt{match: sqlDormant, scan: func(dest ...any) error { *dest[0].(*[]byte) = []byte(v); return nil }}
	}
	toLaptop, nulled := map[string]any{"kind": "laptop"}, map[string]any{"model": nil}
	for name, tc := range map[string]struct {
		data    string
		patch   map[string]any
		dormant stmt
		authz   unreadableAuthz
		want    error
	}{
		"the row moved on":                {`{}`, toLaptop, stmt{match: sqlDormant, err: pgx.ErrNoRows}, unreadableAuthz{}, pipeline.ErrVersionConflict},
		"dormant_data read fails":         {`{}`, toLaptop, stmt{match: sqlDormant, err: errBoom}, unreadableAuthz{}, errBoom},
		"dormant_data does not decode":    {`{}`, toLaptop, stored(`{"laptop":7}`), unreadableAuthz{}, nil},
		"masks unknown, category changes": {`{}`, toLaptop, stored(`{"laptop":{"model":"X1"}}`), unreadableAuthz{hiddenErr: errBoom}, errBoom},
		"masks refused, category changes": {`{}`, toLaptop, stored(`{"laptop":{"model":"X1"}}`), unreadableAuthz{hiddenErr: authz.ErrForbidden}, authz.ErrForbidden},
		"masks unknown, null sent":        {`{"kind":"laptop"}`, nulled, stmt{match: "none"}, unreadableAuthz{hiddenErr: errBoom}, errBoom},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			p := unitPipeline(tc.authz, fakeDefs{cur: categoryDef(t), curVersion: 1})
			rec := storedRecord{tenant: f.tenant, id: uuid.New(), def: f.defID, key: "asset", version: 1, schemaVersion: 1, state: "active", data: tc.data}
			tx := f.tx(t, stmt{match: sqlGet, scan: rec.scan}, tc.dormant)
			_, err := p.Write(t.Context(), tx, f.update(rec.id, tc.patch))
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("Write = %v, want %v", err, tc.want)
			}
			if _, ok := errors.AsType[*pipeline.ErrValidation](err); ok {
				t.Fatalf("Write = %v, want no answer about the fields", err)
			}
			if tx.ranAny(sqlUpdate) {
				t.Fatal("a refused write updated the record")
			}
		})
	}
}

// What a category requires counts towards the most problems a refused write
// lists, and a record that takes too much work to check has that one problem
// only (TICK-1954).
func TestCategoryProblemsAreLimited(t *testing.T) {
	names := make([]string, 150)
	fields := map[string]any{}
	for i := range names {
		names[i] = fmt.Sprintf("f%03d", i)
		fields[names[i]] = map[string]any{"type": "string"}
	}
	items, err := json.Marshal(map[string]any{"format": 1, "field": "kind", "items": map[string]any{"laptop": map[string]any{"properties": fields, "required": names}}})
	if err != nil {
		t.Fatal(err)
	}
	def, err := metadata.Compile(metadata.Definition{
		Key: "asset", NumberPrefix: "AST", FixedColumns: map[string]string{"status": metadata.ColumnState},
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
		  "status":{"type":"string","enum":["active"]},"kind":{"type":"string","enum":["laptop"]},
		  "tags":{"allOf":[` + strings.Repeat(`{"uniqueItems":true},`, 999) + `{"uniqueItems":true}]}}}`),
		States:     metadata.StateModel{Initial: "active", States: []string{"active"}},
		Categories: items,
	})
	if err != nil {
		t.Fatal(err)
	}
	tags := make([]any, 100_000)
	for i := range tags {
		tags[i] = json.Number(strconv.Itoa(i))
	}
	for name, tc := range map[string]struct {
		data map[string]any
		want []metadata.FieldError
	}{
		"many required fields": {map[string]any{"kind": "laptop"}, func() []metadata.FieldError {
			var first []metadata.FieldError
			for _, name := range names[:100] {
				first = append(first, metadata.FieldError{Path: "/" + name, Code: "required"})
			}
			return first
		}()},
		"too much work": {map[string]any{"kind": "laptop", "tags": tags}, []metadata.FieldError{{Path: "", Code: "schema"}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			_, err := unitPipeline(fakeAuthz{}, fakeDefs{cur: def, curVersion: 1}).Write(t.Context(), f.tx(t), f.create(tc.data))
			refused, ok := errors.AsType[*pipeline.ErrValidation](err)
			if !ok {
				t.Fatalf("Write = %v, want ErrValidation", err)
			}
			if !slices.Equal(refused.Fields, tc.want) {
				t.Errorf("%d problems, want %d:\n%v", len(refused.Fields), len(tc.want), refused.Fields)
			}
		})
	}
}

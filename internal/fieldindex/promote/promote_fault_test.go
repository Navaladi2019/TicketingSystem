package promote_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/promote"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

var errInjected = errors.New("injected database failure")

// faultTx is a pgx.Tx with no database: every Exec and QueryRow answers what
// a healthy run would, except call number failAt (1-based), which fails with
// errInjected. Any other pgx.Tx method panics on the nil embedded Tx.
type faultTx struct {
	pgx.Tx
	tenant  uuid.UUID
	storage fieldindex.Storage
	slot    *int16
	failAt  int
	calls   int
}

func (f *faultTx) fail() bool {
	f.calls++
	return f.calls == f.failAt
}

func (f *faultTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	if f.fail() {
		return pgconn.CommandTag{}, errInjected
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (f *faultTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if f.fail() {
		return faultRow{err: errInjected}
	}
	return faultRow{sql: sql, tx: f}
}

type faultRow struct {
	sql string
	tx  *faultTx
	err error
}

func (r faultRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	switch {
	case strings.Contains(r.sql, "FROM tenants"):
		*dest[0].(*int) = 1
	case strings.Contains(r.sql, "current_setting"):
		*dest[0].(*string) = r.tx.tenant.String()
	case strings.Contains(r.sql, "FROM record_index_fields f"):
		*dest[0].(*uuid.UUID) = uuid.New()
		*dest[1].(*uuid.UUID) = uuid.New()
		*dest[2].(*fieldindex.ValueType) = fieldindex.TypeNum
		*dest[3].(*fieldindex.State) = fieldindex.StateReady
		*dest[4].(*fieldindex.Storage) = r.tx.storage
		*dest[5].(**int16) = r.tx.slot
		*dest[6].(*int) = 1
		*dest[7].(*string) = "n1"
	case strings.Contains(r.sql, "count(*)"):
		*dest[0].(*int) = 0
	case strings.Contains(r.sql, "unnest"):
		*dest[0].(*int16) = 1
	default: // the outbox insert's RETURNING id
		*dest[0].(*uuid.UUID) = uuid.New()
	}
	return nil
}

type fixedDefs struct{ c *metadata.Compiled }

func (d fixedDefs) Current(context.Context, pgx.Tx, string) (*metadata.Compiled, int, error) {
	return d.c, 1, nil
}

func flaggedDefs(t *testing.T) fixedDefs {
	t.Helper()
	schema, err := json.Marshal(map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"title", "state"},
		"properties": map[string]any{
			"title":     map[string]any{"type": "string", "minLength": 1, "maxLength": 80, "pattern": "^[^<>]*$"},
			"state":     map[string]any{"type": "string", "enum": []any{"open", "closed"}, "default": "open"},
			"requester": map[string]any{"type": "string", "format": "uuid"},
			"n1":        map[string]any{"type": "number", metadata.FilterableKeyword: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := metadata.Compile(metadata.Definition{
		Key: "asset", Schema: schema, NumberPrefix: "AST",
		FixedColumns: map[string]string{"state": metadata.ColumnState, "requester": metadata.ColumnRequesterID},
		States: metadata.StateModel{
			Initial: "open", States: []string{"open", "closed"},
			Transitions: []metadata.Transition{{From: "open", To: "closed"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return fixedDefs{c}
}

// Every database call on the promote and demote paths: when it fails, Run
// returns an error that wraps the failure and a zero Result, so a dropped
// error check (the outbox row, the audit entry, the key's completion) cannot
// answer 202 for a change that was not written.
func TestRunFailsOnEveryDatabaseCall(t *testing.T) {
	t.Parallel()
	defs := flaggedDefs(t)
	one := int16(1)
	for _, c := range []struct {
		name    string
		op      promote.Op
		storage fieldindex.Storage
		slot    *int16
	}{
		{"promote", promote.OpPromote, fieldindex.StorageSide, nil},
		{"demote", promote.OpDemote, fieldindex.StorageSlot, &one},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			req := valid()
			req.Op = c.op
			newTx := func(failAt int) *faultTx {
				return &faultTx{tenant: req.Tenant, storage: c.storage, slot: c.slot, failAt: failAt}
			}
			ok := newTx(0)
			res, err := promote.Run(context.Background(), ok, defs, req)
			if err != nil || res.Replayed || res.Field.FieldKey != "n1" {
				t.Fatalf("healthy run = %+v, %v", res, err)
			}
			if ok.calls < 8 {
				t.Fatalf("healthy run made %d database calls, want at least 8", ok.calls)
			}
			for n := 1; n <= ok.calls; n++ {
				res, err := promote.Run(context.Background(), newTx(n), defs, req)
				if !errors.Is(err, errInjected) {
					t.Errorf("call %d failing: err = %v, want it to wrap the injected error", n, err)
				}
				if res != (promote.Result{}) {
					t.Errorf("call %d failing: Result = %+v, want zero", n, res)
				}
			}
		})
	}
}

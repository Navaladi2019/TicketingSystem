package preupgrade_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/preupgrade"
)

func row(schema string) preupgrade.Row {
	return preupgrade.Row{
		TenantID: uuid.New(), DefinitionID: uuid.New(), Version: 2,
		Definition: metadata.Definition{
			Key: "ticket", NumberPrefix: "TKT", Schema: json.RawMessage(schema),
			FixedColumns: map[string]string{"state": metadata.ColumnState},
			States: metadata.StateModel{Initial: "open", States: []string{"open", "closed"},
				Transitions: []metadata.Transition{{From: "open", To: "closed"}}},
		},
	}
}

func schemaWith(prop string) string {
	return `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["state"],"properties":{"state":{"type":"string","enum":["open","closed"]},` + prop + `}}`
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name     string
		schema   string
		wantCode string // empty: not reported
		wantPath string
	}{
		{"valid filterable is not reported", schemaWith(`"d":{"type":"string","format":"date","x-nava-filterable":true}`), "", ""},
		{"no marker is not reported", schemaWith(`"d":{"type":"string"}`), "", ""},
		{"nested filterable is reported",
			schemaWith(`"o":{"type":"object","properties":{"a":{"type":"string","x-nava-filterable":true}}}`),
			metadata.RefusalFilterableNotTopLevel, "/schema/properties/o/properties/a/x-nava-filterable"},
		{"searchable is reported", schemaWith(`"s":{"type":"string","x-nava-searchable":true}`),
			metadata.RefusalSearchableNotAvailable, "/schema/properties/s/x-nava-searchable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := preupgrade.Classify([]preupgrade.Row{row(tt.schema)})
			if tt.wantCode == "" {
				if len(got) != 0 {
					t.Fatalf("reported %v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Code != tt.wantCode {
				t.Fatalf("got %+v, want one %s", got, tt.wantCode)
			}
			if len(got[0].Paths) != 1 || got[0].Paths[0] != tt.wantPath {
				t.Fatalf("paths = %q, want %q", got[0].Paths, tt.wantPath)
			}
			if got[0].Key != "ticket" || got[0].Version != 2 {
				t.Fatalf("finding does not name the version: %+v", got[0])
			}
		})
	}
}

func TestClassifyReportsOnlyTheRefusedOnes(t *testing.T) {
	ok := row(schemaWith(`"d":{"type":"string","format":"date","x-nava-filterable":true}`))
	bad := row(schemaWith(`"s":{"type":"string","x-nava-searchable":true}`))
	got := preupgrade.Classify([]preupgrade.Row{ok, bad, ok})
	if len(got) != 1 || got[0].DefinitionID != bad.DefinitionID {
		t.Fatalf("got %+v, want only the searchable one", got)
	}
}

func TestClassifyEmpty(t *testing.T) {
	if got := preupgrade.Classify(nil); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// fakeQ answers the probes with true and fails the call numbered failAt
// (1 table probe, 2 SET row_security, 3 categories probe, 4 numbering_mode
// probe, 5 the read).
type fakeQ struct{ n, failAt int }

var errFake = errors.New("fake failure")

type fakeRow struct{ err error }

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*bool)) = true
	return nil
}

func (q *fakeQ) fail() error {
	q.n++
	if q.n == q.failAt {
		return errFake
	}
	return nil
}

func (q *fakeQ) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, q.fail()
}

func (q *fakeQ) QueryRow(context.Context, string, ...any) pgx.Row { return fakeRow{q.fail()} }

func (q *fakeQ) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, q.fail()
}

func TestStoredMarkersReturnsDatabaseErrors(t *testing.T) {
	for failAt, name := range map[int]string{1: "table probe", 2: "SET row_security", 3: "categories probe", 4: "numbering_mode probe", 5: "read"} {
		t.Run(name, func(t *testing.T) {
			got, err := preupgrade.StoredMarkers(context.Background(), &fakeQ{failAt: failAt})
			if !errors.Is(err, errFake) || len(got) != 0 {
				t.Fatalf("got %v, %v; want the error and no findings", got, err)
			}
		})
	}
}

func TestClassifyReportsFaultThatIsNotAMarker(t *testing.T) {
	r := row(schemaWith(`"d":{"type":"string","format":"date","x-nava-filterable":true}`))
	r.Definition.Key = "Bad Key"
	got := preupgrade.Classify([]preupgrade.Row{r})
	if len(got) != 1 || got[0].Code != "invalid_definition" || got[0].Err == "" ||
		len(got[0].Paths) != 1 || got[0].Paths[0] != "/key" {
		t.Fatalf("got %+v, want invalid_definition at /key", got)
	}
}

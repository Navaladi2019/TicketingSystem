package entitytypes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// refRows replays the (workflow key, trigger field) rows of the date.due read.
type refRows struct {
	pgx.Rows
	data [][2]*string
	i    int
	err  error
}

func (r *refRows) Close()     {}
func (r *refRows) Err() error { return r.err }
func (r *refRows) Next() bool {
	if r.i >= len(r.data) {
		return false
	}
	r.i++
	return true
}
func (r *refRows) Scan(dest ...any) error {
	row := r.data[r.i-1]
	*dest[0].(*string) = *row[0]
	*dest[1].(**string) = row[1]
	return nil
}

func sp(s string) *string { return &s }

func TestCheckTriggerReferences(t *testing.T) {
	d := template(t)
	d.Schema = []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
"required":["state"],"properties":{"state":{"type":"string","enum":["open","closed"]},
"due":{"type":"string","format":"date","x-nava-filterable":true},
"seen":{"type":"string","format":"date-time","x-nava-filterable":true},"plain":{"type":"string","format":"date"}}}`)
	d.FixedColumns = map[string]string{"state": metadata.ColumnState}
	d.States = metadata.StateModel{Initial: "open", States: []string{"open", "closed"}, Transitions: []metadata.Transition{{From: "open", To: "closed"}}}
	c, err := metadata.CompileNew(d)
	if err != nil {
		t.Fatal(err)
	}
	ctx, tenant, def := context.Background(), uuid.New(), uuid.New()
	tx := func(rows *refRows, qErr error) *tripTx { return &tripTx{fakeTx: &fakeTx{t: t}, rows: rows, err: qErr} }

	if err := checkTriggerReferences(ctx, tx(nil, errDB), tenant, def, c); err == nil || !strings.Contains(err.Error(), "read date triggers") {
		t.Errorf("query error: %v", err)
	}
	if err := checkTriggerReferences(ctx, tx(&refRows{err: errDB}, nil), tenant, def, c); err == nil || !strings.Contains(err.Error(), "read date triggers") {
		t.Errorf("rows error: %v", err)
	}
	// Fields the new version still offers as dates, and a workflow with no field, are fine.
	ok := &refRows{data: [][2]*string{{sp("a"), sp("due")}, {sp("b"), nil}}}
	if err := checkTriggerReferences(ctx, tx(ok, nil), tenant, def, c); err != nil {
		t.Errorf("valid references refused: %v", err)
	}
	bad := &refRows{data: [][2]*string{{sp("w2"), sp("seen")}, {sp("w1"), sp("seen")}, {sp("w3"), sp("ghost")}, {sp("w4"), sp("plain")}, {sp("w5"), sp("due")}}}
	err = checkTriggerReferences(ctx, tx(bad, nil), tenant, def, c)
	var ref *TriggerReferenceError
	if !errors.As(err, &ref) {
		t.Fatalf("err = %v, want *TriggerReferenceError", err)
	}
	got := make([]string, len(ref.Refs))
	for i, r := range ref.Refs {
		got[i] = r.Field + "/" + r.Workflow
	}
	if want := "ghost/w3 plain/w4 seen/w1 seen/w2"; strings.Join(got, " ") != want {
		t.Errorf("refs = %v, want sorted %s", got, want)
	}
	if !strings.Contains(err.Error(), `"seen" used by workflow "w1"`) {
		t.Errorf("message = %q", err)
	}
}

// tripTx answers the one Query of checkTriggerReferences.
type tripTx struct {
	*fakeTx
	rows *refRows
	err  error
}

func (x *tripTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	if x.err != nil {
		return nil, x.err
	}
	return x.rows, nil
}

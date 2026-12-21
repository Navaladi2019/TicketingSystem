package workflowdefs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// step is one scripted database call: scan fills a QueryRow's destinations, err
// fails the call.
type step struct {
	scan func(dest []any) error
	err  error
}

// scripted is a pgx.Tx that replays steps in order and records each SQL text.
// A call past the script fails the test, so a publish that goes further than
// the case expects is caught.
type scripted struct {
	pgx.Tx
	t     *testing.T
	steps []step
	sql   []string
}

func (s *scripted) next(sql string) step {
	s.t.Helper()
	s.sql = append(s.sql, sql)
	if len(s.steps) == 0 {
		s.t.Fatalf("unexpected database call: %s", sql)
	}
	st := s.steps[0]
	s.steps = s.steps[1:]
	return st
}

type scriptedRow struct{ st step }

func (r scriptedRow) Scan(dest ...any) error {
	if r.st.err != nil {
		return r.st.err
	}
	if r.st.scan != nil {
		return r.st.scan(dest)
	}
	return nil
}

func (s *scripted) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return scriptedRow{s.next(sql)}
}

func (s *scripted) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("OK"), s.next(sql).err
}

var errDB = errors.New("db down")

func zone(z string) step { return step{scan: func(d []any) error { *d[0].(*string) = z; return nil }} }
func fail() step         { return step{err: errDB} }
func noRows() step       { return step{err: pgx.ErrNoRows} }
func ok() step           { return step{} }

const dueBodyJSON = `{"format":"nava.workflow/v1","trigger":{"on":"date.due","entity":"ticket","field":"due","offset":"P0D"},"start":"done","steps":[{"key":"done","type":"end"}]}`
const recordBodyJSON = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"done","steps":[{"key":"done","type":"end"}]}`

func parsed(t *testing.T, body string) *def.Definition {
	t.Helper()
	d, err := def.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDateStateErrorPaths(t *testing.T) {
	tenant, defID, entity := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		name    string
		body    string
		prev    string
		include bool
		steps   []step
		want    string // part of the error; "" is success
	}{
		{"no date trigger: the state row is deleted", recordBodyJSON, "", false, []step{ok()}, ""},
		{"no date trigger: delete fails", recordBodyJSON, "", false, []step{fail()}, "delete date sweep state"},
		{"same trigger: state read fails", dueBodyJSON, dueBodyJSON, false, []step{fail()}, "read date sweep state"},
		{"same trigger, no row: reset reads the zone", dueBodyJSON, dueBodyJSON, false, []step{noRows(), fail()}, "read time zone"},
		{"zone unknown", dueBodyJSON, "", false, []step{zone("Mars/Olympus")}, "unknown time zone"},
		{"reset fails", dueBodyJSON, "", false, []step{zone("UTC"), fail()}, "reset date sweep state"},
		{"reset with include needs no zone", dueBodyJSON, "", true, []step{fail()}, "reset date sweep state"},
		{"another field resets", dueBodyJSON, strings.Replace(dueBodyJSON, `"due"`, `"other"`, 1), true, []step{fail()}, "reset date sweep state"},
		{"another offset resets", dueBodyJSON, strings.Replace(dueBodyJSON, `"P0D"`, `"P1D"`, 1), true, []step{fail()}, "reset date sweep state"},
		{"previous version is a record trigger: resets", dueBodyJSON, recordBodyJSON, true, []step{fail()}, "reset date sweep state"},
		{"previous body unreadable: resets", dueBodyJSON, `{`, true, []step{fail()}, "reset date sweep state"},
		{"chain cannot start", dueBodyJSON, "", true, []step{ok(), fail()}, "ensure date sweep chain"},
		{"same trigger, row kept: no reset, chain cannot start", dueBodyJSON, dueBodyJSON, false, []step{ok(), fail()}, "ensure date sweep chain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scripted{t: t, steps: tc.steps}
			var prev []byte
			if tc.prev != "" {
				prev = []byte(tc.prev)
			}
			dt, err := (Store{}).dateState(context.Background(), tx, tenant, defID, entity, parsed(t, tc.body), prev, tc.include, nil)
			switch {
			case tc.want == "" && (err != nil || dt != nil):
				t.Fatalf("got %v, %v; want no error and no date trigger", dt, err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(tx.steps) != 0 {
				t.Errorf("%d scripted calls were not made; sql: %v", len(tx.steps), tx.sql)
			}
		})
	}
}

func TestDryRunPaths(t *testing.T) {
	tenant, entity := uuid.New(), uuid.New()
	in := PublishInput{Key: "renewal", DryRun: true}
	for _, tc := range []struct {
		name  string
		body  string
		steps []step
		want  string
		kind  string // a failure that is an InvalidError rule
	}{
		{"definition read fails", recordBodyJSON, []step{fail()}, "read definition", ""},
		{"another entity type", recordBodyJSON, []step{{scan: func(d []any) error { *d[0].(*uuid.UUID) = uuid.New(); *d[1].(*uuid.UUID) = uuid.New(); return nil }}}, "", RuleEntityChange},
		{"new definition, record trigger", recordBodyJSON, []step{noRows()}, "", ""},
		{"new definition, date trigger: the zone read fails", dueBodyJSON, []step{noRows(), fail()}, "read time zone", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scripted{t: t, steps: tc.steps}
			v, err := (Store{}).dryRun(context.Background(), tx, tenant, in, parsed(t, tc.body), entity)
			if tc.kind != "" {
				inv, isInv := errors.AsType[*InvalidError](err)
				if !isInv || inv.Fields[0].Rule != tc.kind {
					t.Fatalf("err = %v, want InvalidError %s", err, tc.kind)
				}
				return
			}
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil || v == nil || v.DateTrigger != nil {
				t.Fatalf("got %+v, %v; want an empty version", v, err)
			}
		})
	}
}

func TestEntityIDReadsShared(t *testing.T) {
	tenant := uuid.New()
	for _, share := range []bool{false, true} {
		tx := &scripted{t: t, steps: []step{{scan: func(d []any) error { *d[0].(*uuid.UUID) = tenant; return nil }}}}
		id, err := entityID(context.Background(), tx, tenant, "ticket", share)
		if err != nil || id != tenant {
			t.Fatalf("share=%v: %v, %v", share, id, err)
		}
		if got := strings.Contains(tx.sql[0], "FOR SHARE"); got != share {
			t.Errorf("share=%v: FOR SHARE in %q is %v", share, tx.sql[0], got)
		}
		if !strings.Contains(tx.sql[0], "tenant_id = $1") {
			t.Errorf("the lookup does not name the tenant: %q", tx.sql[0])
		}
	}
	_, err := entityID(context.Background(), &scripted{t: t, steps: []step{noRows()}}, tenant, "ghost", true)
	if inv, ok := errors.AsType[*InvalidError](err); !ok || inv.Fields[0].Rule != RuleUnknownEntity {
		t.Errorf("no row: %v, want unknown_entity", err)
	}
	if _, err := entityID(context.Background(), &scripted{t: t, steps: []step{fail()}}, tenant, "ghost", true); !errors.Is(err, errDB) {
		t.Errorf("database error: %v", err)
	}
}

func TestAuditVersionErrorPaths(t *testing.T) {
	// The jsonb re-read fails.
	err := auditVersion(context.Background(), &scripted{t: t, steps: []step{fail()}}, uuid.New(), 2, nil, [32]byte{}, uuid.New(), nil)
	if err == nil || !strings.Contains(err.Error(), "read body as jsonb") {
		t.Errorf("err = %v", err)
	}
	// A diff that is not JSON is refused while the include op is added.
	err = auditVersion(context.Background(), &scripted{t: t, steps: []step{{scan: func(d []any) error { *d[0].(*string) = `not json`; return nil }}}},
		uuid.New(), 1, nil, [32]byte{}, uuid.New(), new(bool))
	if err == nil {
		t.Error("an unreadable body must fail")
	}
	if _, err := withIncludeOp([]byte(`{`), true); err == nil {
		t.Error("withIncludeOp accepted a diff that is not an array")
	}
}

// A field masked from the caller is not counted: no database call, nil.
func TestCountSkipsAMaskedField(t *testing.T) {
	d := &def.Definition{Trigger: def.Trigger{On: def.OnDateDue, Entity: "incident", Field: "due", Offset: "-P1D"}}
	var gotEntity, gotField string
	hidden := func(_ context.Context, _ pgx.Tx, entity, field string) (bool, error) {
		gotEntity, gotField = entity, field
		return true, nil
	}
	tx := &scripted{t: t} // any call fails the test
	got, err := (Store{}).count(context.Background(), tx, uuid.New(), uuid.Nil, uuid.New(), d, hidden)
	if got != nil || err != nil || gotEntity != "incident" || gotField != "due" {
		t.Errorf("masked: %+v, %v, asked %q %q", got, err, gotEntity, gotField)
	}
	boom := errors.New("policy down")
	_, err = (Store{}).count(context.Background(), tx, uuid.New(), uuid.Nil, uuid.New(), d,
		func(context.Context, pgx.Tx, string, string) (bool, error) { return false, boom })
	if !errors.Is(err, boom) {
		t.Errorf("policy error: %v", err)
	}
}

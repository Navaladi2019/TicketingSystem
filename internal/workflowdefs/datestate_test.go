package workflowdefs

import (
	"context"
	"errors"
	"slices"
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

// The database reads of check, in order: the workflow, the record type's row,
// its schema. A failure of any is an error, not a problem of the body.
func TestCheckDatabasePaths(t *testing.T) {
	tenant, defID, entity := uuid.New(), uuid.New(), uuid.New()
	workflow := step{scan: func(d []any) error {
		*d[0].(*uuid.UUID), *d[1].(*uuid.UUID), *d[2].(*int) = defID, entity, 4
		return nil
	}}
	for _, tc := range []struct {
		name  string
		steps []step
		want  string // the error, "" for none
		rule  string // the one problem, at /trigger/entity
	}{
		{"the workflow can't be read", []step{fail()}, "read definition", ""},
		{"the record type can't be read", []step{noRows(), fail()}, "read trigger entity id", ""},
		{"no such record type", []step{workflow, noRows()}, "", RuleUnknownEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := (Store{}).check(context.Background(), &scripted{t: t, steps: tc.steps}, tenant, "renewal", []byte(recordBodyJSON), false, true)
			if tc.want != "" {
				if err == nil || !errors.Is(err, errDB) || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil || !slices.Equal(c.fields, []FieldError{{"/trigger/entity", tc.rule}}) || c.defID != defID || c.current != 4 {
				t.Fatalf("got %+v, %v", c, err)
			}
		})
	}
}

// Only a publish of a date trigger holds the record type's row.
func TestCheckHoldsTheRecordTypeForADatePublish(t *testing.T) {
	for _, tc := range []struct {
		body          string
		publish, want bool
	}{{dueBodyJSON, true, true}, {dueBodyJSON, false, false}, {recordBodyJSON, true, false}} {
		tx := &scripted{t: t, steps: []step{noRows(), noRows()}}
		if _, err := (Store{}).check(context.Background(), tx, uuid.New(), "renewal", []byte(tc.body), false, tc.publish); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(tx.sql[1], "FOR SHARE"); got != tc.want {
			t.Errorf("publish=%v: FOR SHARE in %q is %v", tc.publish, tx.sql[1], got)
		}
		for _, q := range tx.sql {
			if !strings.Contains(q, "tenant_id = $1") {
				t.Errorf("a lookup does not name the tenant: %q", q)
			}
		}
	}
}

func TestTrialDateTrigger(t *testing.T) {
	dt, err := (Store{}).trialDateTrigger(context.Background(), nil, uuid.New(), &checked{d: parsed(t, recordBodyJSON)}, nil)
	if dt != nil || err != nil {
		t.Errorf("record trigger: %v, %v", dt, err)
	}
	_, err = (Store{}).trialDateTrigger(context.Background(), &scripted{t: t, steps: []step{fail()}}, uuid.New(), &checked{d: parsed(t, dueBodyJSON)}, nil)
	if err == nil || !strings.Contains(err.Error(), "read time zone") {
		t.Errorf("err = %v, want the zone read to fail", err)
	}
}

func TestVersionEntryErrorPaths(t *testing.T) {
	// The jsonb re-read fails.
	in, d := PublishInput{PublishedBy: uuid.New()}, parsed(t, dueBodyJSON)
	_, err := versionEntry(context.Background(), &scripted{t: t, steps: []step{fail()}}, uuid.New(), version{number: 1}, in, d)
	if err == nil || !strings.Contains(err.Error(), "read body as jsonb") {
		t.Errorf("err = %v", err)
	}
	// A body that is not JSON is refused.
	_, err = versionEntry(context.Background(), &scripted{t: t, steps: []step{{scan: func(d []any) error { *d[0].(*string) = `not json`; return nil }}}},
		uuid.New(), version{}, in, d)
	if err == nil {
		t.Error("an unreadable body must fail")
	}
	if _, err := withIncludeOp([]byte(`{`), true); err == nil {
		t.Error("withIncludeOp accepted a diff that is not an array")
	}
}

// A trial run fails when the previous version, the body or the names kept from
// that version cannot be read; it does not pass them unchecked.
func TestTrialAuditErrorPaths(t *testing.T) {
	c := &checked{d: parsed(t, recordBodyJSON), defID: uuid.New()}
	in := PublishInput{PublishedBy: uuid.New(), Body: []byte(recordBodyJSON)}
	text := func(i int) step {
		return step{scan: func(d []any) error { *d[i].(*string) = recordBodyJSON; return nil }}
	}
	previous := step{scan: func(d []any) error { *d[0].(*int) = 1; return text(3).scan(d) }}
	for want, steps := range map[string][]step{
		"read previous version": {fail()},
		"read body as jsonb":    {noRows(), fail()},
		"read version":          {previous, text(0), fail()},
	} {
		if err := trialAudit(context.Background(), &scripted{t: t, steps: steps}, uuid.New(), in, c, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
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

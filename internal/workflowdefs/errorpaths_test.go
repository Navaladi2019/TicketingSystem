package workflowdefs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Query takes the next step: err fails the query, scan is its one row.
func (s *scripted) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	st := s.next(sql)
	if st.err != nil {
		return nil, st.err
	}
	return &oneRow{scan: st.scan}, nil
}

// oneRow is a result of one row, or of a broken connection if scan is nil.
type oneRow struct {
	pgx.Rows
	scan func([]any) error
	read bool
}

func (r *oneRow) Next() bool {
	first := !r.read && r.scan != nil
	r.read = true
	return first
}
func (r *oneRow) Scan(dest ...any) error { return r.scan(dest) }
func (*oneRow) Close()                   {}
func (r *oneRow) Err() error {
	if r.scan == nil {
		return errDB
	}
	return nil
}

const resultBodyJSON = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"done","steps":[{"key":"done","type":"end","result":"approved"}]}`

func wantDBError(t *testing.T, name string, tx *scripted, err error, want string) {
	t.Helper()
	if !errors.Is(err, errDB) || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: err = %v, want the database's error with %q", name, err, want)
	}
	if len(tx.steps) != 0 {
		t.Errorf("%s: %d scripted calls were not made; sql: %v", name, len(tx.steps), tx.sql)
	}
}

// A count that fails is an error, never "no open runs".
func TestOpenRunsErrorPaths(t *testing.T) {
	for name, st := range map[string]step{
		"the query fails":     fail(),
		"a row can't be read": {scan: func([]any) error { return errDB }},
		"the rows break off":  ok(),
	} {
		tx := &scripted{t: t, steps: []step{st}}
		out, capped, err := openRuns(context.Background(), tx, uuid.New(), uuid.New())
		wantDBError(t, name, tx, err, "count open runs")
		if out != nil || capped {
			t.Errorf("%s: %v, %v beside the error", name, out, capped)
		}
	}
}

// The warning about hidden results needs the record type's access policy. If it
// can't be read, the check fails instead of giving no warning.
func TestHiddenResultsPolicyRead(t *testing.T) {
	tenant := step{scan: func(d []any) error { *d[0].(*string) = uuid.NewString(); return nil }}
	c := &checked{d: parsed(t, resultBodyJSON)}
	tx := &scripted{t: t, steps: []step{tenant, fail()}}
	_, err := (Store{}).hiddenResults(context.Background(), tx, c)
	wantDBError(t, "the policy can't be read", tx, err, "read acl")

	if got, err := (Store{}).hiddenResults(context.Background(), &scripted{t: t, steps: []step{tenant, noRows()}}, c); got != nil || err != nil {
		t.Errorf("no policy: %v, %v, want no warning", got, err)
	}
	// A body without results reads nothing.
	if got, err := (Store{}).hiddenResults(context.Background(), &scripted{t: t}, &checked{d: parsed(t, recordBodyJSON)}); got != nil || err != nil {
		t.Errorf("no result: %v, %v, want no warning", got, err)
	}
}

// The record type can go away, or fail to read, between the two reads of it.
func TestCheckRecordTypeSchemaRead(t *testing.T) {
	entity := step{scan: func(d []any) error { *d[0].(*uuid.UUID) = uuid.New(); return nil }}
	run := func(last step) (*checked, *scripted, error) {
		tx := &scripted{t: t, steps: []step{noRows(), entity, last}}
		c, err := (Store{}).check(context.Background(), tx, uuid.New(), "renewal", []byte(recordBodyJSON), false, true)
		return c, tx, err
	}
	_, tx, err := run(fail())
	wantDBError(t, "the schema can't be read", tx, err, "read trigger entity")
	c, _, err := run(noRows())
	if err != nil || len(c.fields) != 1 || c.fields[0] != (FieldError{"/trigger/entity", RuleUnknownEntity}) {
		t.Errorf("no schema: %+v, %v, want one unknown_entity", c, err)
	}
}

// A switch that fails at any step reports it, so the caller rolls it back.
func TestSetEnabledErrorPaths(t *testing.T) {
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	locked := step{scan: func(d []any) error {
		off := now.AddDate(0, 0, -2)
		*d[0].(*uuid.UUID), *d[1].(*bool), *d[2].(**time.Time), *d[3].(*time.Time) = uuid.New(), false, &off, now
		return nil
	}}
	for _, tc := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"lock", []step{fail()}, "lock definition"},
		{"switch", []step{locked, fail()}, "switch definition"},
		{"current version", []step{locked, ok(), fail()}, "read current version"},
	} {
		tx := &scripted{t: t, steps: tc.steps}
		changed, err := (Store{}).SetEnabled(context.Background(), tx, uuid.New(), "renewal", true, uuid.New())
		wantDBError(t, tc.name, tx, err, tc.want)
		if changed {
			t.Errorf("%s: changed beside the error", tc.name)
		}
	}
	if _, err := (Store{}).SetEnabled(context.Background(), &scripted{t: t}, uuid.New(), "renewal", true, uuid.Nil); !errors.Is(err, ErrNoPublisher) {
		t.Errorf("nobody: %v, want ErrNoPublisher", err)
	}

	off := now.AddDate(0, 0, -2)
	for _, tc := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"reset", []step{fail()}, "reset date sweep state"},
		{"chain", []step{ok(), fail()}, "ensure date sweep chain"},
	} {
		tx := &scripted{t: t, steps: tc.steps}
		wantDBError(t, tc.name, tx, resumeSweep(context.Background(), tx, uuid.New(), uuid.New(), &off, now, "UTC"), tc.want)
	}
	if err := resumeSweep(context.Background(), &scripted{t: t}, uuid.New(), uuid.New(), &off, now, "Mars/Olympus"); err == nil {
		t.Error("an unknown time zone is accepted")
	}
}

// Errors name places and rules, for the log. They never name a value.
func TestErrorTexts(t *testing.T) {
	err := &InvalidError{Fields: []FieldError{{"/steps/0/set/a", def.RuleRequired}, {"/trigger/entity", RuleUnknownEntity}}}
	if got, want := err.Error(), `workflowdefs: invalid definition at "/steps/0/set/a" `+def.RuleRequired+`, "/trigger/entity" `+RuleUnknownEntity; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got := versionChanged(context.Background(), &scripted{t: t}, uuid.New(), uuid.New(), 0); got.Error() != "workflowdefs: version 0 was published since" {
		t.Errorf("got %v", got)
	}
	tx := &scripted{t: t, steps: []step{fail()}}
	wantDBError(t, "who published it", tx, versionChanged(context.Background(), tx, uuid.New(), uuid.New(), 3), "read current version")
}

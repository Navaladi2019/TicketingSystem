package embeddingclients

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// These tests drive Store against a scripted transaction to pin the error
// paths a real database rarely produces (TICK-1278): every failure must come
// back as an error naming the step, never as a row or a silent success, and
// nothing after the failing step may run.

// fakeRow scans vals into the caller's destinations, or fails with err.
type fakeRow struct {
	vals []any
	err  error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != len(r.vals) {
		return fmt.Errorf("fakeRow: %d destinations, %d values", len(dest), len(r.vals))
	}
	for i, d := range dest {
		switch p := d.(type) {
		case *string:
			*p = r.vals[i].(string)
		case *uuid.UUID:
			*p = r.vals[i].(uuid.UUID)
		case *[]string:
			*p = r.vals[i].([]string)
		case *float64:
			*p = r.vals[i].(float64)
		case *int64:
			*p = r.vals[i].(int64)
		case *time.Time:
			*p = r.vals[i].(time.Time)
		default:
			return fmt.Errorf("fakeRow: unsupported destination %T", d)
		}
	}
	return nil
}

// scriptTx answers QueryRow and Exec from queues, in call order. A call past
// the end of a queue fails the test: the code went further than it should.
type scriptTx struct {
	pgx.Tx
	t       *testing.T
	rows    []fakeRow
	execs   []error
	queries []string
}

func (s *scriptTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	s.queries = append(s.queries, sql)
	if len(s.rows) == 0 {
		s.t.Fatalf("unexpected QueryRow: %s", sql)
	}
	r := s.rows[0]
	s.rows = s.rows[1:]
	return r
}

func (s *scriptTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	s.queries = append(s.queries, sql)
	if len(s.execs) == 0 {
		s.t.Fatalf("unexpected Exec: %s", sql)
	}
	err := s.execs[0]
	s.execs = s.execs[1:]
	return pgconn.CommandTag{}, err
}

// done fails the test when a scripted answer was never asked for.
func (s *scriptTx) done() {
	s.t.Helper()
	if len(s.rows) != 0 || len(s.execs) != 0 {
		s.t.Errorf("unused script: %d rows, %d execs; queries were %q", len(s.rows), len(s.execs), s.queries)
	}
}

var errDB = errors.New("connection reset")

func registry(state string) fakeRow { return fakeRow{vals: []any{state}} }

func rowAt(version int64) fakeRow {
	now := time.Now()
	return fakeRow{vals: []any{uuid.New(), "c", []string{"https://host.example.test"}, "enabled", 0.5, version, uuid.New(), now, now}}
}

func tenantRow(tenant uuid.UUID) fakeRow { return fakeRow{vals: []any{tenant.String()}} }

func wantErr(t *testing.T, err error, target error, msg string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("err = %v, want wrapping %v", err, target)
	}
	if msg != "" && (err == nil || !strings.Contains(err.Error(), msg)) {
		t.Errorf("err = %v, want it to name %q", err, msg)
	}
}

func TestRegistered(t *testing.T) {
	for _, tc := range []struct {
		name    string
		row     fakeRow
		want    bool
		wantErr error
	}{
		{"active", registry("active"), true, nil},
		{"retired", registry("retired"), false, nil},
		{"unknown", fakeRow{err: pgx.ErrNoRows}, false, nil},
		{"db error", fakeRow{err: errDB}, false, errDB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scriptTx{t: t, rows: []fakeRow{tc.row}}
			got, err := Store{}.Registered(t.Context(), tx, "c")
			if tc.wantErr != nil {
				wantErr(t, err, tc.wantErr, "read registry")
			} else if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Errorf("Registered = %v, want %v", got, tc.want)
			}
			tx.done()
		})
	}
}

func TestGetMapsNoRowsAndWrapsOtherErrors(t *testing.T) {
	tx := &scriptTx{t: t, rows: []fakeRow{{err: pgx.ErrNoRows}, {err: errDB}}}
	if _, err := (Store{}).Get(t.Context(), tx, uuid.New(), "c"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no rows: %v, want ErrNotFound", err)
	}
	r, err := Store{}.Get(t.Context(), tx, uuid.New(), "c")
	wantErr(t, err, errDB, "read row")
	if r != nil {
		t.Errorf("row %+v returned with an error", r)
	}
	tx.done()
}

func TestReadErrorPaths(t *testing.T) {
	tenant := uuid.New()
	for _, tc := range []struct {
		name   string
		rows   []fakeRow
		execs  []error
		target error
		msg    string
	}{
		{"registry fails", []fakeRow{{err: errDB}}, nil, errDB, "read registry"},
		{"retired client hides the row", []fakeRow{registry("retired")}, nil, ErrNotFound, ""},
		{"unknown client hides the row", []fakeRow{{err: pgx.ErrNoRows}}, nil, ErrNotFound, ""},
		{"no row", []fakeRow{registry("active"), {err: pgx.ErrNoRows}}, nil, ErrNotFound, ""},
		{"row read fails", []fakeRow{registry("active"), {err: errDB}}, nil, errDB, "read row"},
		{"tenant of the audit fails", []fakeRow{registry("active"), rowAt(3), {err: errDB}}, nil, errDB, "audit read"},
		{"audit insert fails", []fakeRow{registry("active"), rowAt(3), tenantRow(tenant)}, []error{errDB}, errDB, "audit read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scriptTx{t: t, rows: tc.rows, execs: tc.execs}
			r, err := Store{}.Read(t.Context(), tx, tenant, "c", uuid.New())
			wantErr(t, err, tc.target, tc.msg)
			if r != nil {
				t.Errorf("row %+v returned with an error", r)
			}
			tx.done()
		})
	}
}

func TestReadAuditsTheRowItReturns(t *testing.T) {
	tenant := uuid.New()
	tx := &scriptTx{t: t, rows: []fakeRow{registry("active"), rowAt(7), tenantRow(tenant)}, execs: []error{nil}}
	ctx := requestid.NewContext(t.Context(), requestid.New())
	r, err := Store{}.Read(ctx, tx, tenant, "c", uuid.New())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if r.Version != 7 {
		t.Errorf("version = %d, want 7", r.Version)
	}
	if last := tx.queries[len(tx.queries)-1]; !strings.Contains(last, "audit") {
		t.Errorf("last statement %q is not the audit insert", last)
	}
	tx.done()
}

func TestPutErrorPaths(t *testing.T) {
	tenant := uuid.New()
	share := 0.25
	base := PutInput{TenantID: tenant, ClientID: "c", State: "enabled", AllowedOrigins: []string{"https://host.example.test"}, By: uuid.New()}
	matching := base
	matching.HaveIfMatch, matching.ExpectedVersions, matching.Share = true, []int64{1, 3}, &share
	for _, tc := range []struct {
		name   string
		in     PutInput
		rows   []fakeRow
		execs  []error
		target error
		msg    string
	}{
		{"registry fails", base, []fakeRow{{err: errDB}}, nil, errDB, "read registry"},
		{"retired client", base, []fakeRow{registry("retired")}, nil, ErrNotRegistered, ""},
		{"unknown client", base, []fakeRow{{err: pgx.ErrNoRows}}, nil, ErrNotRegistered, ""},
		{"locking read fails", base, []fakeRow{registry("active"), {err: errDB}}, nil, errDB, "read row"},
		{"existing row without If-Match", base, []fakeRow{registry("active"), rowAt(3)}, nil, ErrIfMatchRequired, ""},
		{"update fails", matching, []fakeRow{registry("active"), rowAt(3)}, []error{errDB}, errDB, "update row"},
		{"re-read after update fails", matching, []fakeRow{registry("active"), rowAt(3), {err: errDB}}, []error{nil}, errDB, "read row"},
		{"audit of update fails", matching, []fakeRow{registry("active"), rowAt(3), rowAt(4), tenantRow(tenant)}, []error{nil, errDB}, errDB, "audit update"},
		{"re-read after insert fails", base, []fakeRow{registry("active"), {err: pgx.ErrNoRows}, {err: errDB}}, []error{nil}, errDB, "read row"},
		{"audit of create fails", base, []fakeRow{registry("active"), {err: pgx.ErrNoRows}, rowAt(1), {err: errDB}}, []error{nil}, errDB, "audit create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scriptTx{t: t, rows: tc.rows, execs: tc.execs}
			r, err := Store{}.Put(t.Context(), tx, tc.in)
			wantErr(t, err, tc.target, tc.msg)
			if r != nil {
				t.Errorf("row %+v returned with an error", r)
			}
			tx.done()
		})
	}
}

// An If-Match that names none of the row's versions is a conflict carrying the
// current version, and nothing is written.
func TestPutConflictReportsTheCurrentVersion(t *testing.T) {
	in := PutInput{TenantID: uuid.New(), ClientID: "c", State: "enabled", By: uuid.New(), HaveIfMatch: true, ExpectedVersions: []int64{1, 2}}
	tx := &scriptTx{t: t, rows: []fakeRow{registry("active"), rowAt(5)}}
	_, err := Store{}.Put(t.Context(), tx, in)
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Current != 5 {
		t.Fatalf("err = %v, want *ConflictError{Current: 5}", err)
	}
	if !strings.Contains(err.Error(), "version 5") {
		t.Errorf("message %q does not name the current version", err.Error())
	}
	tx.done()
}

func TestPutUpdatesAndCreatesWithAudit(t *testing.T) {
	tenant := uuid.New()
	share := 0.25
	upd := PutInput{TenantID: tenant, ClientID: "c", State: "disabled", By: uuid.New(), HaveIfMatch: true, ExpectedVersions: []int64{3}, Share: &share}
	tx := &scriptTx{t: t, rows: []fakeRow{registry("active"), rowAt(3), rowAt(4), tenantRow(tenant)}, execs: []error{nil, nil}}
	r, err := Store{}.Put(t.Context(), tx, upd)
	if err != nil || r.Version != 4 {
		t.Fatalf("update: row %+v, err %v; want version 4", r, err)
	}
	tx.done()

	create := PutInput{TenantID: tenant, ClientID: "c", State: "enabled", By: uuid.New(), Share: &share}
	tx = &scriptTx{t: t, rows: []fakeRow{registry("active"), {err: pgx.ErrNoRows}, rowAt(1), tenantRow(tenant)}, execs: []error{nil, nil}}
	r, err = Store{}.Put(t.Context(), tx, create)
	if err != nil || r.Version != 1 {
		t.Fatalf("create: row %+v, err %v; want version 1", r, err)
	}
	tx.done()
}

func TestDocumentEncodesNilOriginsAsEmpty(t *testing.T) {
	doc, err := (&Row{State: "enabled", Share: 0.5}).document()
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"allowed_origins":[],"state":"enabled","rate_limit_share":0.5}`; string(doc) != want {
		t.Errorf("document = %s, want %s", doc, want)
	}
}

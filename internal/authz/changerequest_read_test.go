package authz_test

// TICK-1422: the faults of the change request reads. Their results are tested
// against PostgreSQL in internal/server.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

var errRead = errors.New("injected database fault")

// readTx names a tenant and answers a query with queryErr or with one row
// that cannot be scanned.
type readTx struct {
	pgx.Tx
	tenantErr, queryErr, scanErr error
}

type scanFunc func(dest ...any) error

func (f scanFunc) Scan(dest ...any) error { return f(dest...) }

func (x readTx) QueryRow(context.Context, string, ...any) pgx.Row {
	return scanFunc(func(dest ...any) error {
		if x.tenantErr != nil {
			return x.tenantErr
		}
		*dest[0].(*string) = uuid.NewString()
		return nil
	})
}

func (x readTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	if x.queryErr != nil {
		return nil, x.queryErr
	}
	return &oneRow{err: x.scanErr}, nil
}

type oneRow struct {
	read bool
	err  error
}

func (*oneRow) Close()                                       {}
func (*oneRow) Err() error                                   { return nil }
func (*oneRow) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (*oneRow) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (*oneRow) Values() ([]any, error)                       { return nil, nil }
func (*oneRow) RawValues() [][]byte                          { return nil }
func (*oneRow) Conn() *pgx.Conn                              { return nil }
func (*oneRow) TypeMap() *pgtype.Map                         { return nil }
func (r *oneRow) Next() bool {
	first := !r.read
	r.read = true
	return first
}

// Scan leaves the reasons empty, which is not JSON.
func (r *oneRow) Scan(...any) error { return r.err }

func TestChangeRequestReadFaults(t *testing.T) {
	t.Parallel()
	filter := authz.ChangeRequestFilter{State: "pending", EntityKey: "job", Before: time.Now(), BeforeID: uuid.New(), Limit: 1}
	for name, tx := range map[string]readTx{
		"tenant": {tenantErr: errRead}, "query": {queryErr: errRead}, "scan": {scanErr: errRead}, "reasons": {},
	} {
		if _, err := authz.GetChangeRequest(t.Context(), tx, uuid.New()); err == nil {
			t.Errorf("get, %s: no error", name)
		}
		if _, err := authz.ListChangeRequests(t.Context(), tx, filter); err == nil {
			t.Errorf("list, %s: no error", name)
		}
	}
	bad := &authz.ChangeRequest{RulesJSON: []byte("{"), MasksJSON: []byte("[]")}
	if _, _, err := bad.Prepared(); err == nil {
		t.Error("prepared a policy that is not JSON")
	}
}

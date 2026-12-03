package promote_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/promote"
)

func valid() promote.Request {
	return promote.Request{
		Op: promote.OpPromote, Tenant: uuid.New(), TypeKey: "asset", FieldKey: "n1",
		Reason: "measured", Operator: "op-sub", Key: "k", Hash: []byte{1},
	}
}

// Run refuses a bad request before any query: tx is nil, so a query would
// panic. The reason and the operator are checked first, then the operation,
// tenant, key and hash.
func TestRunRefusesBeforeAnyQuery(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		edit func(*promote.Request)
		want error
	}{
		{"empty reason", func(r *promote.Request) { r.Reason = "" }, promote.ErrNoReason},
		{"blank reason", func(r *promote.Request) { r.Reason = " \t\n" }, promote.ErrNoReason},
		{"reason over 500 bytes", func(r *promote.Request) { r.Reason = strings.Repeat("r", promote.MaxReasonBytes+1) }, promote.ErrNoReason},
		{"reason not UTF-8", func(r *promote.Request) { r.Reason = "\xff" }, promote.ErrNoReason},
		{"no operator", func(r *promote.Request) { r.Operator = "" }, promote.ErrNoOperator},
		{"operator over 255 bytes", func(r *promote.Request) { r.Operator = strings.Repeat("o", 256) }, promote.ErrNoOperator},
		{"unknown operation", func(r *promote.Request) { r.Op = "swap" }, nil},
		{"nil tenant", func(r *promote.Request) { r.Tenant = uuid.Nil }, nil},
		{"no key", func(r *promote.Request) { r.Key = "" }, nil},
		{"no hash", func(r *promote.Request) { r.Hash = nil }, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := valid()
			c.edit(&r)
			_, err := promote.Run(context.Background(), nil, nil, r)
			if err == nil {
				t.Fatal("Run accepted the request")
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
	// A reason of exactly 500 bytes passes the reason check (and then needs
	// the database).
	r := valid()
	r.Reason = strings.Repeat("r", promote.MaxReasonBytes)
	r.Operator = ""
	if _, err := promote.Run(context.Background(), nil, nil, r); !errors.Is(err, promote.ErrNoOperator) {
		t.Errorf("500-byte reason: err = %v, want the operator check next", err)
	}
}

// An operator's idempotency principal is stable, differs per operator, and is
// never the nil uuid.
func TestOperatorPrincipal(t *testing.T) {
	t.Parallel()
	a, b := promote.OperatorPrincipal("op-a"), promote.OperatorPrincipal("op-b")
	if a != promote.OperatorPrincipal("op-a") || a == b || a == uuid.Nil {
		t.Errorf("OperatorPrincipal: a %s, b %s; want stable, distinct, not nil", a, b)
	}
}

func TestQuotaErrorNamesItsScope(t *testing.T) {
	t.Parallel()
	err := error(&promote.QuotaError{Scope: promote.QuotaTenant, Limit: 10})
	if !strings.Contains(err.Error(), "index_quota_exceeded") || !strings.Contains(err.Error(), "10") {
		t.Errorf("QuotaError = %q", err)
	}
}

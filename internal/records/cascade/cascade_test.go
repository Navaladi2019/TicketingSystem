package cascade_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// The claim against a real database (concurrency, RLS, the key) is tested
// in internal/records/pipeline's integration tests; these pin ClaimStart's
// refusals and error mapping on a scripted transaction.

var errBoom = errors.New("boom")

type rowFunc func(dest ...any) error

func (f rowFunc) Scan(dest ...any) error { return f(dest...) }

// claimTx answers the record lock with lock and the claim with claim.
type claimTx struct {
	pgx.Tx // nil: any method not overridden panics, which fails the test
	lock   rowFunc
	claim  rowFunc
	ran    []string
}

func (x *claimTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	// The lock names the transaction's tenant (TICK-480): tenancy.TenantOf
	// reads it first. It is not one of the statements under test.
	if strings.Contains(sql, "current_setting(") {
		return rowFunc(func(dest ...any) error { *dest[0].(*string) = txTenant; return nil })
	}
	x.ran = append(x.ran, sql)
	if strings.Contains(sql, "FOR UPDATE") {
		return x.lock
	}
	return x.claim
}

// txTenant is the tenant every claimTx is scoped to.
const txTenant = "0190a000-0000-7000-8000-00000000c0de"

func failWith(err error) rowFunc { return func(...any) error { return err } }

func recordRow(tenant uuid.UUID, origin *uuid.UUID, depth *int16) rowFunc {
	return func(dest ...any) error {
		*dest[0].(*uuid.UUID) = tenant
		*dest[1].(**uuid.UUID) = origin
		*dest[2].(**int16) = depth
		return nil
	}
}

func TestClaimStartRefusesAnIncompleteKey(t *testing.T) {
	for name, k := range map[string]cascade.Key{
		"no record":     {DefinitionID: uuid.New()},
		"no definition": {RecordID: uuid.New()},
	} {
		t.Run(name, func(t *testing.T) {
			// nil tx: a statement would panic.
			c, claimed, err := cascade.ClaimStart(t.Context(), nil, k)
			if !errors.Is(err, cascade.ErrInvalidKey) || claimed || c != (cascade.Claim{}) {
				t.Fatalf("ClaimStart = %+v, %v, %v; want ErrInvalidKey", c, claimed, err)
			}
		})
	}
}

func TestClaimStartErrors(t *testing.T) {
	tenant, origin := uuid.New(), uuid.New()
	depth := int16(2)
	k := cascade.Key{RecordID: uuid.New(), DefinitionID: uuid.New()}
	cases := []struct {
		name    string
		lock    rowFunc
		claim   rowFunc
		is      error
		message string
	}{
		// Another tenant's record is invisible under RLS: not found.
		{"record not found", failWith(pgx.ErrNoRows), nil, cascade.ErrRecordNotFound, "cascade: record not found"},
		{"lock fails", failWith(errBoom), nil, errBoom, "cascade: lock record: boom"},
		{"no origin", recordRow(tenant, nil, &depth), nil, cascade.ErrNoOrigin, "cascade: record has no causation origin"},
		{"nil origin", recordRow(tenant, &uuid.Nil, &depth), nil, cascade.ErrNoOrigin, "cascade: record has no causation origin"},
		{"no depth", recordRow(tenant, &origin, nil), nil, cascade.ErrNoOrigin, "cascade: record has no causation origin"},
		{"claim fails", recordRow(tenant, &origin, &depth), failWith(errBoom), errBoom, "cascade: claim start: boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx := &claimTx{lock: c.lock, claim: c.claim}
			got, claimed, err := cascade.ClaimStart(t.Context(), tx, k)
			if !errors.Is(err, c.is) || err.Error() != c.message {
				t.Fatalf("err = %v, want %q", err, c.message)
			}
			if claimed || got != (cascade.Claim{}) {
				t.Errorf("claim = %+v, %v; want none", got, claimed)
			}
			if c.claim == nil && len(tx.ran) != 1 {
				t.Errorf("statements after the refusal: %q", tx.ran[1:])
			}
		})
	}
}

// The origin, depth and tenant come from the record row, never the caller.
func TestClaimStartReadsTheKeyFromTheRecord(t *testing.T) {
	tenant, origin, outboxID := uuid.New(), uuid.New(), uuid.New()
	depth := int16(3)
	k := cascade.Key{RecordID: uuid.New(), DefinitionID: uuid.New()}

	tx := &claimTx{lock: recordRow(tenant, &origin, &depth), claim: func(dest ...any) error {
		*dest[0].(*uuid.UUID) = outboxID
		return nil
	}}
	c, claimed, err := cascade.ClaimStart(t.Context(), tx, k)
	if err != nil || !claimed || !c.Claimed() || c.OutboxID() != outboxID {
		t.Fatalf("ClaimStart = %+v, %v, %v; want claimed with the returned outbox id", c, claimed, err)
	}
	if o, d := c.Causation(); o != origin || d != depth || c.TenantID() != tenant || c.RecordID() != k.RecordID || c.DefinitionID() != k.DefinitionID {
		t.Errorf("claim = %+v, want the record's tenant, origin and depth", c)
	}

	// A repeat: the key exists, nothing is returned.
	tx = &claimTx{lock: recordRow(tenant, &origin, &depth), claim: failWith(pgx.ErrNoRows)}
	c, claimed, err = cascade.ClaimStart(t.Context(), tx, k)
	if err != nil || claimed || c.Claimed() || c.OutboxID() != uuid.Nil || c.TenantID() != tenant {
		t.Fatalf("repeat = %+v, %v, %v; want unclaimed, naming the tenant", c, claimed, err)
	}
}

// retryTx answers the statements of ClaimRetryStart in order.
type retryTx struct {
	pgx.Tx
	tenant  rowFunc
	answers []rowFunc
	agents  error // of the read of the run's agents, which finds none
}

func (x *retryTx) Query(context.Context, string, ...any) (pgx.Rows, error) { return noRows{}, x.agents }

// noRows is a result without rows.
type noRows struct{ pgx.Rows }

func (noRows) Next() bool                    { return false }
func (noRows) Close()                        {}
func (noRows) Err() error                    { return nil }
func (noRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }

func (x *retryTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if strings.Contains(sql, "current_setting(") {
		return x.tenant
	}
	a := x.answers[0] // a statement too many panics
	x.answers = x.answers[1:]
	return a
}

// A read that fails is an error of its own: never a refusal, which would tell the
// caller something about the run, and never a claim.
func TestClaimRetryStartErrors(t *testing.T) {
	inTenant := rowFunc(func(dest ...any) error { *dest[0].(*string) = txTenant; return nil })
	record := rowFunc(func(dest ...any) error { *dest[0].(*uuid.UUID) = uuid.New(); return nil })
	lock := recordRow(uuid.New(), nil, nil) // a retry needs no origin on the record
	retryable := rowFunc(func(dest ...any) error {
		for _, i := range []int{1, 2, 3} { // definition, version, failed step
			id := uuid.New()
			*dest[i].(**uuid.UUID) = &id
		}
		*dest[11].(*bool), *dest[14].(*bool) = true, true // failed, the workflow is on
		return nil
	})
	steps := rowFunc(func(...any) error { return nil }) // no copy, no version, no walk
	for name, tc := range map[string]struct {
		tenant  rowFunc
		answers []rowFunc
		want    error
		agents  error
	}{
		"the tenant":                  {failWith(errBoom), nil, errBoom, nil},
		"the run's record":            {inTenant, []rowFunc{failWith(errBoom)}, errBoom, nil},
		"the lock":                    {inTenant, []rowFunc{record, failWith(errBoom)}, errBoom, nil},
		"the record is gone":          {inTenant, []rowFunc{record, failWith(pgx.ErrNoRows)}, cascade.ErrRecordNotFound, nil},
		"the run":                     {inTenant, []rowFunc{record, lock, failWith(errBoom)}, errBoom, nil},
		"the run was purged":          {inTenant, []rowFunc{record, lock, failWith(pgx.ErrNoRows)}, cascade.ErrRecordNotFound, nil},
		"the run's steps":             {inTenant, []rowFunc{record, lock, retryable, failWith(errBoom)}, errBoom, nil},
		"the run's agents":            {inTenant, []rowFunc{record, lock, retryable, steps}, errBoom, errBoom},
		"the start key":               {inTenant, []rowFunc{record, lock, retryable, steps, failWith(errBoom)}, errBoom, nil},
		"control: nothing goes wrong": {inTenant, []rowFunc{record, lock, retryable, steps, record}, nil, nil},
	} {
		tx := &retryTx{tenant: tc.tenant, answers: tc.answers, agents: tc.agents}
		c, err := cascade.ClaimRetryStart(t.Context(), tx, uuid.New())
		if !errors.Is(err, tc.want) || c.Claimed() != (tc.want == nil) || len(tx.answers) != 0 {
			t.Errorf("%s: claimed %t, %v, %d statements left; want %v", name, c.Claimed(), err, len(tx.answers), tc.want)
		}
		if errors.Is(err, cascade.ErrNotRetryable) || errors.Is(err, cascade.ErrAlreadyRetried) {
			t.Errorf("%s reads as a refusal: %v", name, err)
		}
	}
	// A new origin's key that is held already is an error, and no claim.
	tx := &retryTx{tenant: inTenant, answers: []rowFunc{record, lock, retryable, steps, failWith(pgx.ErrNoRows)}}
	if c, err := cascade.ClaimRetryStart(t.Context(), tx, uuid.New()); err == nil || c.Claimed() {
		t.Errorf("the key is held: claimed %t, %v", c.Claimed(), err)
	}
	for name, tx := range map[string]*retryTx{
		"the tenant": {tenant: failWith(errBoom)},
		"the run":    {tenant: inTenant, answers: []rowFunc{failWith(errBoom)}},
	} {
		if r, err := cascade.RetryRefusal(t.Context(), tx, uuid.New()); !errors.Is(err, errBoom) || r != "" {
			t.Errorf("RetryRefusal, %s: %q, %v", name, r, err)
		}
	}
}

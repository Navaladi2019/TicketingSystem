//go:build integration

package externalaccess_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
)

// Lock and LockShared are two statements that must name one key: a change of
// a tenant's rules waits for a sign-in under way, and the other way round. Two
// sign-ins do not wait for each other, nor does another tenant.
func TestLockAndLockSharedExcludeEachOther(t *testing.T) {
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	begin := func() pgx.Tx {
		t.Helper()
		c, err := pgx.Connect(t.Context(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		tx, err := c.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "SET LOCAL lock_timeout = '300ms'"); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	type take func(context.Context, pgx.Tx, uuid.UUID) error
	var exclusive, shared take = externalaccess.Lock, externalaccess.LockShared
	for _, c := range []struct {
		name         string
		held, wanted take
		other        bool // the second is another tenant's
		waits        bool
	}{
		{"a change waits for a sign-in", shared, exclusive, false, true},
		{"a sign-in waits for a change", exclusive, shared, false, true},
		{"a change waits for a change", exclusive, exclusive, false, true},
		{"two sign-ins run together", shared, shared, false, false},
		{"another tenant does not wait", exclusive, exclusive, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			holder, waiter := begin(), begin()
			tenant := uuid.New()
			if err := c.held(t.Context(), holder, tenant); err != nil {
				t.Fatal(err)
			}
			if c.other {
				tenant = uuid.New()
			}
			err := c.wanted(t.Context(), waiter, tenant)
			var pe *pgconn.PgError
			timedOut := errors.As(err, &pe) && pe.Code == "55P03"
			if timedOut != c.waits || err != nil && !timedOut {
				t.Errorf("err = %v, want a wait: %v", err, c.waits)
			}
		})
	}
}

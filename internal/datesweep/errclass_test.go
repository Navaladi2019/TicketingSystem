package datesweep_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
)

// errClass is all a sweep or booking log line says about an error: a
// SQLSTATE, a sentinel's fixed text, or "error". A database message or an
// arbitrary error's text, which could carry a record's value, never reaches
// the log.
func TestErrClass(t *testing.T) {
	secret := "2027-03-31 Jane Doe"
	pg := &pgconn.PgError{Code: "23505", Message: "duplicate key " + secret, Detail: secret}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"database error":         {pg, "SQLSTATE 23505"},
		"wrapped database error": {fmt.Errorf("datesweep: lock head: %w", pg), "SQLSTATE 23505"},
		"head not found":         {fmt.Errorf("datesweep: %w", datesweep.ErrHeadNotFound), datesweep.ErrHeadNotFound.Error()},
		"no records port":        {datesweep.ErrNoRecords, datesweep.ErrNoRecords.Error()},
		"cancelled":              {fmt.Errorf("x: %w", context.Canceled), context.Canceled.Error()},
		"deadline":               {context.DeadlineExceeded, context.DeadlineExceeded.Error()},
		"anything else":          {errors.New("value " + secret), "error"},
	} {
		if got := datesweep.ErrClass(tc.err); got != tc.want {
			t.Errorf("%s: errClass = %q, want %q", name, got, tc.want)
		}
	}
}

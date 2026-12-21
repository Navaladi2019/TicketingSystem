package tenantsettings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// seqTx answers each QueryRow with the next scripted error (nil: a NULL zone).
type seqTx struct {
	pgx.Tx
	errs []error
	n    int
}

type errRow struct{ err error }

func (r errRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if d, ok := dest[0].(**string); ok {
		*d = nil
	}
	return nil
}

func (s *seqTx) QueryRow(context.Context, string, ...any) pgx.Row {
	e := s.errs[s.n]
	s.n++
	return errRow{e}
}

func nullETagDigests() []string {
	e, _ := PrincipalTimeZoneETag(nil)
	return []string{e[1 : len(e)-1]}
}

func principal() identity.Principal {
	return identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
}

func TestSetPrincipalTimeZoneRefusesABadZoneBeforeTheDatabase(t *testing.T) {
	t.Parallel()
	bad := "Mars/Olympus"
	_, err := Store{}.SetPrincipalTimeZone(t.Context(), &seqTx{}, principal(), &bad, nullETagDigests())
	if !errors.Is(err, ErrInvalidTimeZone) {
		t.Errorf("err = %v, want ErrInvalidTimeZone", err)
	}
}

func TestPrincipalTimeZoneReadErrorsAreWrapped(t *testing.T) {
	t.Parallel()
	if _, err := (Store{}).PrincipalTimeZone(t.Context(), &seqTx{errs: []error{errBoom}}, principal()); !errors.Is(err, errBoom) {
		t.Errorf("read err = %v, want errBoom", err)
	}
	z := "UTC"
	if _, err := (Store{}).SetPrincipalTimeZone(t.Context(), &seqTx{errs: []error{errBoom}}, principal(), &z, nullETagDigests()); !errors.Is(err, errBoom) {
		t.Errorf("set (read fails) err = %v, want errBoom", err)
	}
}

func TestSetPrincipalTimeZoneWriteErrors(t *testing.T) {
	t.Parallel()
	z := "UTC"
	// The read finds no row; the INSERT fails.
	if _, err := (Store{}).SetPrincipalTimeZone(t.Context(), &seqTx{errs: []error{pgx.ErrNoRows, errBoom}}, principal(), &z, nullETagDigests()); !errors.Is(err, errBoom) {
		t.Errorf("write err = %v, want errBoom", err)
	}
	// A foreign-key violation is ErrNotUserPrincipal, with the driver's text dropped.
	fk := &pgconn.PgError{Code: "23503", Detail: "row data"}
	_, err := (Store{}).SetPrincipalTimeZone(t.Context(), &seqTx{errs: []error{pgx.ErrNoRows, fk}}, principal(), &z, nullETagDigests())
	if !errors.Is(err, ErrNotUserPrincipal) {
		t.Errorf("fk err = %v, want ErrNotUserPrincipal", err)
	}
	// The write touches no row (a concurrent change): a ConflictError with the current ETag.
	var c *ConflictError
	_, err = (Store{}).SetPrincipalTimeZone(t.Context(), &seqTx{errs: []error{pgx.ErrNoRows, pgx.ErrNoRows, pgx.ErrNoRows}}, principal(), &z, nullETagDigests())
	if !errors.As(err, &c) || c.CurrentETag == "" {
		t.Errorf("race err = %v, want *ConflictError", err)
	}
	// ...and the re-read fails.
	if _, err = (Store{}).SetPrincipalTimeZone(t.Context(), &seqTx{errs: []error{pgx.ErrNoRows, pgx.ErrNoRows, errBoom}}, principal(), &z, nullETagDigests()); !errors.Is(err, errBoom) {
		t.Errorf("re-read err = %v, want errBoom", err)
	}
}

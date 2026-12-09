package tenantsettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var errBoom = errors.New("injected database fault")

// stubTx answers the two calls the store makes before the audit write. The
// write path through the audit entry runs against PostgreSQL in
// internal/server (tenantsettings_integration_test.go).
type stubTx struct {
	pgx.Tx
	zone    string
	rowErr  error
	execErr error
	rows    int64
	execs   int
}

func (s *stubTx) QueryRow(context.Context, string, ...any) pgx.Row {
	return zoneRow{s.zone, s.rowErr}
}

func (s *stubTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	s.execs++
	if s.execErr != nil {
		return pgconn.CommandTag{}, s.execErr
	}
	return pgconn.NewCommandTag("UPDATE " + string(rune('0'+s.rows))), nil
}

type zoneRow struct {
	zone string
	err  error
}

func (r zoneRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	switch d := dest[0].(type) {
	case *string:
		*d = r.zone
	case **string:
		z := r.zone
		*d = &z
	}
	return nil
}

func TestCheckTimeZone(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"UTC", "Europe/Berlin", "America/Argentina/Buenos_Aires", "Etc/GMT+5"} {
		if err := CheckTimeZone(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Local", " UTC", "UTC ", "Mars/Base", "../etc/passwd", strings.Repeat("A", 65)} {
		if err := CheckTimeZone(bad); !errors.Is(err, ErrInvalidTimeZone) {
			t.Errorf("%q = %v, want ErrInvalidTimeZone", bad, err)
		}
	}
}

func TestTimeZoneRead(t *testing.T) {
	t.Parallel()
	if got, err := (Store{}).TimeZone(t.Context(), &stubTx{zone: "Asia/Tokyo"}, uuid.New()); err != nil || got != "Asia/Tokyo" {
		t.Errorf("= %q, %v", got, err)
	}
	if _, err := (Store{}).TimeZone(t.Context(), &stubTx{rowErr: pgx.ErrNoRows}, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no row = %v", err)
	}
	if _, err := (Store{}).TimeZone(t.Context(), &stubTx{rowErr: errBoom}, uuid.New()); !errors.Is(err, errBoom) || errors.Is(err, ErrNotFound) {
		t.Errorf("fault = %v", err)
	}
}

func TestSetTimeZoneRefusals(t *testing.T) {
	t.Parallel()
	by := uuid.New()
	t.Run("no actor", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "UTC"}
		if _, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", uuid.Nil, matchFor(t, "UTC")); !errors.Is(err, ErrNoActor) || tx.execs != 0 {
			t.Errorf("err = %v, %d statements", err, tx.execs)
		}
	})
	t.Run("invalid name", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "UTC"}
		if _, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Mars/Base", by, matchFor(t, "UTC")); !errors.Is(err, ErrInvalidTimeZone) || tx.execs != 0 {
			t.Errorf("err = %v, %d statements", err, tx.execs)
		}
	})
	t.Run("read fails", func(t *testing.T) {
		t.Parallel()
		if _, err := (Store{}).SetTimeZone(t.Context(), &stubTx{rowErr: errBoom}, uuid.New(), "Asia/Tokyo", by, matchFor(t, "UTC")); !errors.Is(err, errBoom) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("same value writes nothing", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "Asia/Tokyo"}
		got, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", by, matchFor(t, "Asia/Tokyo"))
		if err != nil || got != "Asia/Tokyo" || tx.execs != 0 {
			t.Errorf("= %q, %v, %d statements", got, err, tx.execs)
		}
	})
	t.Run("update fails", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "UTC", execErr: errBoom}
		if _, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", by, matchFor(t, "UTC")); !errors.Is(err, errBoom) {
			t.Errorf("err = %v", err)
		}
	})
	// Under RLS another tenant's row is invisible: the locked read finds no
	// row, so the change is not found and nothing is written (TICK-896).
	t.Run("tenant row not visible", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{rowErr: pgx.ErrNoRows}
		if _, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", by, matchFor(t, "UTC")); !errors.Is(err, ErrNotFound) || tx.execs != 0 {
			t.Errorf("err = %v, %d statements", err, tx.execs)
		}
	})
	// A change is never kept without its audit entry: when the audit write
	// fails after the UPDATE (here the stub transaction has no tenant scope,
	// so audit.Append refuses the entry), SetTimeZone fails and the caller's
	// transaction rolls the UPDATE back.
	t.Run("audit write fails", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "UTC", rows: 1}
		got, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", by, matchFor(t, "UTC"))
		if err == nil || !strings.Contains(err.Error(), "tenantsettings: audit time_zone") || got != "" || tx.execs != 1 {
			t.Errorf("= %q, %v, %d statements; want the audit error after the UPDATE", got, err, tx.execs)
		}
	})
	t.Run("update matches no row", func(t *testing.T) {
		t.Parallel()
		tx := &stubTx{zone: "UTC", rows: 0}
		if _, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", by, matchFor(t, "UTC")); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}

// matchFor is the If-Match digest list of a time-zone value.
func matchFor(t *testing.T, zone string) []string {
	t.Helper()
	e, err := TimeZoneETag(zone)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := ParseIfMatch(&e)
	return d
}

func TestSetTimeZoneStaleETag(t *testing.T) {
	t.Parallel()
	tx := &stubTx{zone: "UTC"}
	_, err := (Store{}).SetTimeZone(t.Context(), tx, uuid.New(), "Asia/Tokyo", uuid.New(), matchFor(t, "Europe/Berlin"))
	var c *ConflictError
	if !errors.As(err, &c) || !errors.Is(err, ErrVersionConflict) || tx.execs != 0 {
		t.Fatalf("err = %v, %d statements; want ConflictError and no write", err, tx.execs)
	}
	if want, _ := TimeZoneETag("UTC"); c.CurrentETag != want {
		t.Errorf("current ETag = %s, want %s", c.CurrentETag, want)
	}
}

func TestParseIfMatch(t *testing.T) {
	t.Parallel()
	list := `W/"a", "b" ,c`
	for in, want := range map[string]int{list: 3, `"x"`: 1} {
		in := in
		if got, ok := ParseIfMatch(&in); !ok || len(got) != want {
			t.Errorf("%q = %v, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", " ", "*", " * "} {
		in := in
		if _, ok := ParseIfMatch(&in); ok {
			t.Errorf("%q is ok, want missing", in)
		}
	}
	if _, ok := ParseIfMatch(nil); ok {
		t.Error("nil is ok")
	}
}

func TestETagIsCanonicalDocDigest(t *testing.T) {
	t.Parallel()
	name := "Acme"
	e, _ := DisplayNameETag(&name)
	sum := sha256.Sum256([]byte(`{"display_name":"Acme"}`))
	if want := `"` + hex.EncodeToString(sum[:]) + `"`; e != want {
		t.Errorf("etag = %s, want %s", e, want)
	}
	null, _ := DisplayNameETag(nil)
	sum = sha256.Sum256([]byte(`{"display_name":null}`))
	if want := `"` + hex.EncodeToString(sum[:]) + `"`; null != want {
		t.Errorf("null etag = %s, want %s", null, want)
	}
}

func TestSetDisplayNameRefusals(t *testing.T) {
	t.Parallel()
	bad := "a@b"
	tx := &stubTx{}
	if _, err := (Store{}).SetDisplayName(t.Context(), tx, uuid.New(), &bad, uuid.New(), nil); !errors.Is(err, ErrInvalidDisplayName) || tx.execs != 0 {
		t.Errorf("err = %v", err)
	}
	if _, err := (Store{}).SetDisplayName(t.Context(), tx, uuid.New(), nil, uuid.Nil, nil); !errors.Is(err, ErrNoActor) {
		t.Errorf("err = %v", err)
	}
}

// E1-11b: the driver's error text holds the row, so nothing of it may reach
// the result: not the value, not pe.Message, not pe.Detail.
func TestWrapNoDetailNeverLeaksTheRow(t *testing.T) {
	t.Parallel()
	const value = "Zq9-secret-name"
	for _, tc := range []struct {
		name string
		err  error
		want error // nil: a fresh error
		code string
	}{
		{"check on display name", &pgconn.PgError{Code: "23514", ConstraintName: "tenants_display_name_check", Message: "new row violates " + value, Detail: "Failing row contains (" + value + ")"}, ErrDisplayNameCheck, ""},
		{"check on another constraint", &pgconn.PgError{Code: "23514", ConstraintName: "tenants_time_zone_check", Message: value, Detail: value}, nil, "23514"},
		{"other sqlstate", &pgconn.PgError{Code: "42501", Message: "denied " + value, Detail: value}, nil, "42501"},
		{"wrapped pg error", fmt.Errorf("exec: %w", &pgconn.PgError{Code: "23505", Message: value, Detail: value}), nil, "23505"},
	} {
		got := wrapNoDetail(tc.err)
		if tc.want != nil && !errors.Is(got, tc.want) {
			t.Errorf("%s: = %v, want %v", tc.name, got, tc.want)
		}
		if tc.code != "" && !strings.Contains(got.Error(), tc.code) {
			t.Errorf("%s: %q lacks the SQLSTATE %s", tc.name, got, tc.code)
		}
		if strings.Contains(got.Error(), value) || errors.Is(got, tc.err) {
			t.Errorf("%s: the result keeps the driver error or the value: %q", tc.name, got)
		}
		var pe *pgconn.PgError
		if errors.As(got, &pe) {
			t.Errorf("%s: the result still wraps a *pgconn.PgError", tc.name)
		}
	}
	plain := errors.New("not a pg error")
	if got := wrapNoDetail(plain); !errors.Is(got, plain) {
		t.Errorf("non-pg error = %v, want it unchanged", got)
	}
}

func TestConflictErrorText(t *testing.T) {
	t.Parallel()
	c := &ConflictError{CurrentETag: `"x"`}
	if c.Error() != ErrVersionConflict.Error() || !errors.Is(c, ErrVersionConflict) {
		t.Errorf("Error() = %q", c.Error())
	}
}

func TestDisplayNameRead(t *testing.T) {
	t.Parallel()
	got, err := (Store{}).DisplayName(t.Context(), &stubTx{zone: "Acme"}, uuid.New())
	if err != nil || got == nil || *got != "Acme" {
		t.Errorf("= %v, %v", got, err)
	}
	if _, err := (Store{}).DisplayName(t.Context(), &stubTx{rowErr: pgx.ErrNoRows}, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no row = %v", err)
	}
	if _, err := (Store{}).DisplayName(t.Context(), &stubTx{rowErr: errBoom}, uuid.New()); !errors.Is(err, errBoom) || errors.Is(err, ErrNotFound) {
		t.Errorf("fault = %v", err)
	}
}

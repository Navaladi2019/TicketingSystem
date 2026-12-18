package tenantsettings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// settingTx holds the two-person setting. The write path through the audit
// entry runs against PostgreSQL in internal/server.
type settingTx struct {
	pgx.Tx
	on               bool
	readErr, execErr error
	rows             string
}

type boolRow struct {
	v   bool
	err error
}

func (r boolRow) Scan(dest ...any) error {
	if r.err == nil {
		*dest[0].(*bool) = r.v
	}
	return r.err
}

func (s settingTx) QueryRow(context.Context, string, ...any) pgx.Row {
	return boolRow{s.on, s.readErr}
}

func (s settingTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("UPDATE " + s.rows), s.execErr
}

func TestAccessTwoPerson(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tx   settingTx
		want error
	}{
		"on":        {settingTx{on: true}, nil},
		"no tenant": {settingTx{readErr: pgx.ErrNoRows}, ErrNotFound},
		"fault":     {settingTx{readErr: errBoom}, errBoom},
	} {
		on, err := Store{}.AccessTwoPerson(t.Context(), c.tx, uuid.New())
		if !errors.Is(err, c.want) || on != c.tx.on {
			t.Errorf("%s: %v, %v", name, on, err)
		}
	}
}

func TestSetAccessTwoPersonRefusals(t *testing.T) {
	t.Parallel()
	etag := func(on bool) []string {
		d, err := accessTwoPersonDigest(on)
		if err != nil {
			t.Fatal(err)
		}
		return []string{d}
	}
	by := uuid.New()
	for name, c := range map[string]struct {
		tx    settingTx
		on    bool
		by    uuid.UUID
		match []string
		want  error
	}{
		"nobody":         {settingTx{}, true, uuid.Nil, etag(false), ErrNoActor},
		"no tenant":      {settingTx{readErr: pgx.ErrNoRows}, true, by, etag(false), ErrNotFound},
		"read fault":     {settingTx{readErr: errBoom}, true, by, etag(false), errBoom},
		"unchanged":      {settingTx{on: true}, true, by, etag(true), nil},
		"turning off":    {settingTx{on: true}, false, by, etag(true), ErrNeedsApproval},
		"write fault":    {settingTx{execErr: errBoom}, true, by, etag(false), errBoom},
		"no row written": {settingTx{rows: "0"}, true, by, etag(false), ErrNotFound},
	} {
		err := Store{}.SetAccessTwoPerson(t.Context(), c.tx, uuid.New(), c.on, c.by, c.match)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	var stale *ConflictError
	if err := (Store{}).SetAccessTwoPerson(t.Context(), settingTx{}, uuid.New(), true, by, etag(true)); !errors.As(err, &stale) {
		t.Errorf("stale ETag: %v", err)
	}
}

package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

type roleDB struct {
	role  string
	ok    bool
	err   error
	asked int
}

func (d *roleDB) QueryRow(context.Context, string, ...any) pgx.Row { d.asked++; return d }

func (d *roleDB) Scan(dest ...any) error {
	if d.err != nil {
		return d.err
	}
	*dest[0].(*string), *dest[1].(*bool) = d.role, d.ok
	return nil
}

// Nobody passes while the database is down or the role is wrong. Once the role
// is confirmed the database is not asked again.
func TestRoleGate(t *testing.T) {
	t.Parallel()
	db := &roleDB{err: errors.New("down")}
	g := &roleGate{db: db}
	if g.confirm(t.Context()) == nil {
		t.Error("passed with the database down")
	}
	db.err, db.role = nil, "postgres"
	for range 2 {
		if g.confirm(t.Context()) == nil {
			t.Error("passed as postgres")
		}
	}
	db.role, db.ok = "nava_portal", true
	for range 3 {
		if err := g.confirm(t.Context()); err != nil {
			t.Errorf("as nava_portal: %v", err)
		}
	}
	if db.asked != 4 {
		t.Errorf("asked the database %d times, want 4", db.asked)
	}
}

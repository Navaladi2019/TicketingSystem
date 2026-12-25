//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-817 (ADR-007 D5, PLAN-008 C5): audit_log.envelope_version and
// audit_log.via_client_id.

// envelopeV2Migration adds the columns; envelopeV2Before is the version just
// before it.
const (
	envelopeV2Migration = "20261204100000_audit_log_envelope_v2.sql"
	envelopeV2Before    = 20261204095959
)

// beforeEnvelopeV2 returns m and a without the two envelope v2 columns when
// fsys lacks the migration that adds them.
func beforeEnvelopeV2(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, envelopeV2Migration); err == nil {
		return m, a
	}
	return withoutLogColumns(m, a, "envelope_version", "via_client_id")
}

// The columns are added to a populated audit_log without a rewrite; every
// existing row reads envelope_version 1 and via_client_id NULL (the v1
// envelope it was sealed as); the CHECK refuses a client id on a v1 row, an
// empty one and an unknown version; the R11 guard refuses any UPDATE of
// either column, the superuser's included. Down drops the columns and the
// rows stay.
func TestTICK817EnvelopeV2Columns(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	ctx := context.Background()

	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, envelopeV2Before); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_attribute
		WHERE attrelid = 'audit_log'::regclass AND attname IN ('envelope_version', 'via_client_id')
		AND NOT attisdropped`); got != "0" {
		t.Fatalf("after down: %s envelope v2 columns still on audit_log", got)
	}

	const seed = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id,
		actor_system, source) SELECT $1, gen_random_uuid(), 'record', 'update', 'record', gen_random_uuid(),
		'system', 'system' FROM generate_series(1, 1000)`
	exec(t, super, seed, tenantA)
	const node = `SELECT relfilenode::text FROM pg_class WHERE oid = 'audit_log_default'::regclass`
	before := queryString(t, super, node)
	const total = `SELECT count(*)::text FROM audit_log WHERE tenant_id = $1`
	rows := queryString(t, super, total, tenantA)

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := queryString(t, super, node); got != before {
		t.Errorf("audit_log_default relfilenode %s -> %s: ADD COLUMN rewrote the partition", before, got)
	}
	if got := queryString(t, super, `SELECT count(*) FILTER (WHERE envelope_version = 1 AND via_client_id IS NULL)::text
		FROM audit_log WHERE tenant_id = $1`, tenantA); got != rows {
		t.Errorf("existing rows reading v1 = %s, want all %s", got, rows)
	}
	if got := queryString(t, super, `SELECT convalidated::text FROM pg_constraint
		WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_envelope_v2_check'`); got != "true" {
		t.Errorf("audit_log_envelope_v2_check validated = %s, want true", got)
	}

	// The CHECK: a row the sealer could not hash is refused at INSERT.
	const insert = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id,
		actor_system, source, envelope_version, via_client_id) VALUES ($1, gen_random_uuid(), 'record', 'update',
		'record', gen_random_uuid(), 'system', 'system', $2, $3)`
	for _, c := range []struct {
		name    string
		version int16
		via     *string
		state   string
	}{
		{"v2 with a client id", 2, new("host-app-x"), ""},
		{"v2 first-party", 2, nil, ""},
		{"v1 first-party", 1, nil, ""},
		{"v1 with a client id (downgrade)", 1, new("host-app-x"), "23514"},
		{"v2 with an empty client id", 2, new(""), "23514"},
		{"version 3", 3, nil, "23514"},
		{"version 0", 0, nil, "23514"},
	} {
		_, err := super.Exec(ctx, insert, tenantA, c.version, c.via)
		if c.state == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		wantSQLState(t, c.name, err, c.state)
	}

	// R11: nobody changes either column after the fact.
	id := queryString(t, super, `SELECT id::text FROM audit_log WHERE tenant_id = $1 AND envelope_version = 2
		AND via_client_id IS NOT NULL LIMIT 1`, tenantA)
	for _, set := range []string{"via_client_id = 'host-app-z'", "via_client_id = NULL", "envelope_version = 1"} {
		_, err := super.Exec(ctx, `UPDATE audit_log SET `+set+` WHERE tenant_id = $1 AND id = $2`, tenantA, id)
		wantSQLState(t, "superuser sets "+set, err, "42501")
	}

	// Down and up again: the drop keeps the rows.
	rows = queryString(t, super, total, tenantA)
	if _, err := p.DownTo(ctx, envelopeV2Before); err != nil {
		t.Fatalf("down with rows: %v", err)
	}
	if got := queryString(t, super, total, tenantA); got != rows {
		t.Errorf("rows after down = %s, want %s", got, rows)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

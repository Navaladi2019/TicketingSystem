//go:build integration

package dbtest

import (
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1803: rolling back removes the relay's retry index, and up again
// builds a valid one.
func TestTICK1803OutboxRetryingIndexDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	valid := func() string {
		return queryString(t, super, `SELECT coalesce((SELECT indisvalid::text FROM pg_index
			WHERE indexrelid = to_regclass('outbox_retrying_created')), 'no index')`)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if got := valid(); got != "true" {
		t.Fatalf("index after up: %s, want valid", got)
	}
	if _, err := p.DownTo(t.Context(), 20261226203311); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := valid(); got != "no index" {
		t.Errorf("index after down: %s, want none", got)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := valid(); got != "true" {
		t.Errorf("index after up again: %s, want valid", got)
	}
}

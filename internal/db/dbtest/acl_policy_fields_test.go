//go:build integration

package dbtest

import (
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1550 (ADR-010-A7 A7-5): acl_versions_rules_check accepts fields on a
// format-1 rule that grants write, and refuses every malformed list. The
// format-2 side, with its code and pointer, is in the shared fixtures
// (TestTICK940Format2Fixtures).
func TestTick1550ACLPolicyFields(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)
	app := asRole(t, "nava_app")

	version := 1
	insert := func(members string) error {
		version++
		_, err := execIn(app, tenantA, insertACLShape, tenantA, version, `[{"id": "r", `+members+`, "who": {"requester": true}}]`, `[]`)
		return err
	}
	for _, good := range []string{
		`"ops": ["write"], "fields": ["short_description"]`,
		`"ops": ["read", "write", "internal"], "fields": ["short_description", "description"]`,
		`"ops": ["read", "write"]`,
	} {
		if err := insert(good); err != nil {
			t.Errorf("format 1 %s: %v", good, err)
		}
	}
	for _, bad := range []string{
		`"ops": ["read"], "fields": ["a"]`,
		`"ops": ["read"], "fields": []`,
		`"ops": ["transition"], "to": ["in_progress"], "fields": ["a"]`,
		`"ops": ["write"], "fields": []`,
		`"ops": ["write"], "fields": null`,
		`"ops": ["write"], "fields": "a"`,
		`"ops": ["write"], "fields": {"a": true}`,
		`"ops": ["write"], "fields": ["a", 1]`,
		`"ops": ["write"], "fields": ["a", null]`,
		`"ops": ["write"], "fields": [["a"]]`,
		`"ops": ["write"], "fields": ["a", "b", "a"]`,
	} {
		err := insert(bad)
		if code, con := pgErrDetail(err); code != "23514" || con != "acl_versions_rules_check" {
			t.Errorf("format 1 %s: err = %v (constraint %q), want 23514 on acl_versions_rules_check", bad, err, con)
		}
	}
}

const policyFieldsBefore = 20261211070200 // the migration before 20261213080000_acl_policy_fields.sql

// Down makes fields an unknown key again and keeps every other rule; up
// accepts it again. The CHECK stays validated throughout.
func TestTick1550ACLPolicyFieldsDownAndUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string, fieldsOK bool) {
		t.Helper()
		for _, c := range []struct {
			rules string
			ok    bool
		}{
			{`[{"id": "r", "ops": ["write"], "fields": ["a"], "who": {"requester": true}}]`, fieldsOK},
			{`{"format": 2, "conditions": [], "policies": [{"name": "p", "ops": ["write"], "fields": ["a"], "when": {"shared": true}}]}`, fieldsOK},
			{`[{"id": "r", "ops": ["transition"], "to": ["new"], "who": {"requester": true}}]`, true},
			{`{"format": 2, "conditions": [], "policies": [{"name": "p", "ops": ["transition"], "to": ["new"], "when": {"shared": true}}]}`, true},
		} {
			tx, err := super.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			_, err = tx.Exec(t.Context(), insertACLShape, tenantA, 99, c.rules, `[]`)
			_ = tx.Rollback(t.Context())
			if code, _ := pgErrDetail(err); (err == nil) != c.ok || (err != nil && code != "23514") {
				t.Errorf("%s: %s: %v, want accepted %v", when, c.rules, err, c.ok)
			}
		}
		if got := queryString(t, super, `SELECT convalidated::text FROM pg_constraint WHERE conname = 'acl_versions_rules_check'`); got != "true" {
			t.Errorf("%s: convalidated = %s", when, got)
		}
	}
	check("up", true)
	if _, err := p.DownTo(t.Context(), policyFieldsBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	check("down", false)
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	check("up again", true)
}

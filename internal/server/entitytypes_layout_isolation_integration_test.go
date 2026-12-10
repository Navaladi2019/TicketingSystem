//go:build integration

// Adversarial tests of the form layout (TICK-1424, ADR-014): the two routes
// that publish one, and the column under row-level security.

package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// PUT access publishes a layout too, so it refuses what POST versions does:
// a user who is no admin, and the other tenant's admin, whatever the layout.
// covers: putEntityTypeAccess 403 404
func TestCoupledLayoutIsTenantAdminAndOwnTenantOnly(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	path := "/api/v1/entity-types/incident/access"
	etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
	body := func(layout string) string {
		return strings.Replace(layoutBody(etSchema, layout), "{",
			`{"rules":[{"id":"r1","ops":["read"],"who":{"groups":[`+uuidList(e.a.adminGroup)+`]}}],`, 1)
	}
	before := e.etWrites(t)
	acl, _ := e.aclCounts(t)
	var foreign [2]*httptest.ResponseRecorder
	for i, layout := range []string{etLayout, `{"format":1,"pinned":["nope"]}`} {
		k := string(rune('0' + i))
		for _, token := range []string{"user-a", "lookalike-a"} {
			wantProblem(t, e.access(t, http.MethodPut, path, token, "k-"+token+k, etag, body(layout)), http.StatusForbidden, problem.Forbidden)
		}
		rec := e.access(t, http.MethodPut, path, "admin-b", "k-b"+k, etag, body(layout))
		wantProblem(t, rec, http.StatusNotFound, problem.NotFound)
		foreign[i] = rec
	}
	// Another tenant's type and a type nobody has answer alike, and a bad
	// layout's 422 does not tell them apart.
	missing := e.access(t, http.MethodPut, "/api/v1/entity-types/nosuchtype/access", "admin-b", "k-none", etag, body(etLayout))
	for _, b := range foreign {
		if sameProblem(t, b) != sameProblem(t, missing) {
			t.Errorf("foreign type = %s, missing type = %s", b.Body, missing.Body)
		}
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("refused publishes wrote rows: %v -> %v", before, after)
	}
	if got, _ := e.aclCounts(t); got != acl {
		t.Errorf("refused publishes wrote an ACL version: %d -> %d", acl, got)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), "null")
}

// The database alone holds the line: as nava_app in tenant B's transaction,
// tenant A's layout is not visible, cannot be planted, and cannot be changed
// even in A's own.
func TestLayoutColumnIsBehindRLSAndImmutable(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout)); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	count := func(p etTenant) int {
		var n int
		if err := tenancy.InTenantTx(t.Context(), e.pool, p.id, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM entity_definition_versions WHERE layout IS NOT NULL`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(e.a); n != 1 {
		t.Errorf("tenant A sees %d layouts, want its 1", n)
	}
	if n := count(e.b); n != 0 {
		t.Errorf("tenant B sees %d layouts of tenant A", n)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_definition_versions WHERE layout IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Errorf("no tenant set: %d layouts (err %v), want 0", n, err)
	}
	denied := func(name string, p etTenant, sql string, args ...any) {
		t.Helper()
		err := tenancy.InTenantTx(t.Context(), e.pool, p.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), sql, args...)
			return err
		})
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s: err = %v, want 42501", name, err)
		}
	}
	const plant = `
INSERT INTO entity_definition_versions (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by, layout)
VALUES ($1, gen_random_uuid(), gen_random_uuid(), 9, '{}'::json, sha256('{}'), '{}', '{}', 'compatible', gen_random_uuid(), '{"format":1}')`
	denied("plant in A from B", e.b, plant, e.a.id)
	denied("update in A", e.a, `UPDATE entity_definition_versions SET layout = NULL`)
	denied("update from B", e.b, `UPDATE entity_definition_versions SET layout = NULL`)
	denied("delete in A", e.a, `DELETE FROM entity_definition_versions WHERE layout IS NOT NULL`)
}

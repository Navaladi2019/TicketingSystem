//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// S12 P3-50 (TICK-902): comments and record_links. Per tenant under FORCE
// RLS, insert-only for nava_app, nothing for any other role, composite
// foreign keys that hold the tenant, and an audit commit check on each: a
// row with no audit entry for its subject in its transaction fails at COMMIT.

const (
	// commentsLinksMigration creates both tables.
	commentsLinksMigration = "20261201120200_comments_record_links.sql"

	// bareComment: tenant $1, id $2, record $3, visibility $4, body $5,
	// author $6. No audit entry.
	bareComment = `INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id)
		VALUES ($1, $2, $3, $4, $5, $6)`
	// bareLink: tenant $1, id $2, source $3, target $4, type $5, creator $6.
	// No audit entry.
	bareLink = `INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)`
)

var commentLinkTables = []string{"comments", "record_links"} //nolint:gochecknoglobals // read-only test fixture, set once

// subjectEntry writes, for each row of the CTE r (tenant_id, id), the
// record-domain create entry of subject type subject (D-3-24), by the
// principal whose id is the tenant id (seedPipeline).
func subjectEntry(subject string) string {
	return ` INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_principal_id, source)
	SELECT tenant_id, gen_random_uuid(), 'record', 'create', '` + subject + `', id, tenant_id, 'user' FROM r`
}

// withComment and withLink are bareComment and bareLink with the audit entry
// their commit check requires.
var (
	withComment = "WITH r AS (" + bareComment + " RETURNING tenant_id, id)" + subjectEntry("comment")  //nolint:gochecknoglobals // read-only test fixture
	withLink    = "WITH r AS (" + bareLink + " RETURNING tenant_id, id)" + subjectEntry("record_link") //nolint:gochecknoglobals // read-only test fixture
)

// commentID and linkID are fixed per tenant and suffix: the tenant id's
// prefix with its last three digits replaced.
func commentID(tenant, n string) string { return tenant[:len(tenant)-3] + "c" + n }
func linkID(tenant, n string) string    { return tenant[:len(tenant)-3] + "e" + n }

// thirdRecord is a record of tenant no seeded link names.
func thirdRecord(tenant string) string { return tenant[:len(tenant)-3] + "777" }

// seedCommentsLinks writes, as the superuser, seedPipeline's rows for each
// tenant (records with the tenant id and pipelineRecord, and a principal
// whose id is the tenant id), a record thirdRecord, one public comment on
// the pipeline record and one link from the tenant-id record to it, each
// with its audit entry.
func seedCommentsLinks(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	seedPipeline(t, super, tenants...)
	for _, id := range tenants {
		exec(t, super, withRecordEntry("INSERT INTO records (tenant_id, id) VALUES ($1, $2)"), id, thirdRecord(id))
		exec(t, super, withComment, id, commentID(id, "01"), pipelineRecord(id), "public", "seed", id)
		exec(t, super, withLink, id, linkID(id, "01"), id, pipelineRecord(id), "relates_to", id)
	}
}

// Acceptance: nava_app may SELECT and INSERT both tables, and nothing more;
// no other role has any privilege on either. RLS is ENABLEd and FORCEd.
func TestTick902Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`)
	for _, must := range []string{"nava_app", "nava_worker", "nava_onboard", "nava_audit_reader"} {
		if !slices.Contains(strings.Split(roles, ","), must) {
			t.Fatalf("roles in the cluster = %s, want %s among them", roles, must)
		}
	}
	for _, table := range commentLinkTables {
		for _, role := range strings.Split(roles, ",") {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				want := role == "nava_app" && (priv == "SELECT" || priv == "INSERT")
				if got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, "public."+table, priv); got != want {
					t.Errorf("%s %s on %s = %v, want %v", role, priv, table, got, want)
				}
			}
		}
		if got := queryString(t, super, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class
			WHERE oid = $1::regclass`, table); got != "truetrue" {
			t.Errorf("%s RLS enabled and forced = %s, want truetrue", table, got)
		}
		// One policy per command, TO nava_app only.
		if got := queryString(t, super, `SELECT string_agg(cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY cmd)
			FROM pg_policies WHERE tablename = $1`, table); got != "INSERT:nava_app SELECT:nava_app" {
			t.Errorf("%s policies = %s, want INSERT:nava_app SELECT:nava_app", table, got)
		}
	}
}

// Acceptance (CI-1, CI-4): tenant A cannot read or insert tenant B's rows in
// either table; with no tenant or an empty one nava_app sees nothing; the
// composite foreign keys refuse tenant B's record and principal from tenant
// A's transaction, though the policy passes the row.
func TestTick902TenantIsolation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedCommentsLinks(t, super, tenantA, tenantB)

	app := asRole(t, "nava_app")
	for _, table := range commentLinkTables {
		for _, tenant := range []string{tenantA, "", "unset"} {
			var own, other int
			err := inTenantTx(app, "", func(tx pgx.Tx) error {
				if tenant != "unset" {
					if _, err := tx.Exec(context.Background(), "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
						return err
					}
				}
				return tx.QueryRow(context.Background(),
					"SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FILTER (WHERE tenant_id <> $1) FROM "+table,
					tenantA).Scan(&own, &other)
			})
			wantOwn := 0
			if tenant == tenantA {
				wantOwn = 1
			}
			if err != nil || own != wantOwn || other != 0 {
				t.Errorf("nava_app reads %s with tenant %q: own %d, other %d, %v; want %d, 0", table, tenant, own, other, err, wantOwn)
			}
		}
	}
	// The pipeline record has the same id in both tenants: a lookup by it
	// from tenant A reaches tenant A's rows only.
	var n int
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM comments WHERE record_id = $1)
			+ (SELECT count(*) FROM record_links WHERE target_record_id = $1)`, pipelineRecord(tenantA)).Scan(&n)
	}); err != nil || n != 2 {
		t.Errorf("tenant A's rows by the shared record id = %d, %v; want 2", n, err)
	}

	// Policy: a row for tenant B from tenant A's transaction, and a row with
	// no tenant set.
	_, err := execIn(app, tenantA, withComment, tenantB, commentID(tenantB, "02"), pipelineRecord(tenantB), "public", "x", tenantB)
	wantSQLState(t, "tenant A writes tenant B's comment", err, "42501")
	_, err = execIn(app, tenantA, withLink, tenantB, linkID(tenantB, "02"), pipelineRecord(tenantB), tenantB, "relates_to", tenantB)
	wantSQLState(t, "tenant A writes tenant B's link", err, "42501")
	_, err = execIn(app, "", withComment, tenantA, commentID(tenantA, "02"), tenantA, "public", "x", tenantA)
	wantSQLState(t, "a comment with no tenant set", err, "42501")

	// Composite foreign keys: tenant B's record (id = tenantB) and principal.
	_, err = execIn(app, tenantA, withComment, tenantA, commentID(tenantA, "03"), tenantB, "public", "x", tenantA)
	wantSQLState(t, "tenant A comments on tenant B's record", err, "23503")
	_, err = execIn(app, tenantA, withComment, tenantA, commentID(tenantA, "04"), tenantA, "public", "x", tenantB)
	wantSQLState(t, "tenant A comments as tenant B's principal", err, "23503")
	_, err = execIn(app, tenantA, withLink, tenantA, linkID(tenantA, "03"), tenantA, tenantB, "relates_to", tenantA)
	wantSQLState(t, "tenant A links to tenant B's record", err, "23503")
	_, err = execIn(app, tenantA, withLink, tenantA, linkID(tenantA, "04"), tenantB, tenantA, "relates_to", tenantA)
	wantSQLState(t, "tenant A links from tenant B's record", err, "23503")
	_, err = execIn(app, tenantA, withLink, tenantA, linkID(tenantA, "05"), thirdRecord(tenantA), tenantA, "relates_to", tenantB)
	wantSQLState(t, "tenant A links as tenant B's principal", err, "23503")

	if got := queryString(t, super, `SELECT (SELECT count(*) FROM comments) || ',' || (SELECT count(*) FROM record_links)`); got != "2,2" {
		t.Errorf("comments,record_links after the refused writes = %s, want 2,2", got)
	}
}

// Acceptance: UPDATE and DELETE fail for nava_app on both tables, and every
// other role is refused even a read.
func TestTick902InsertOnly(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedCommentsLinks(t, super, tenantA)

	app := asRole(t, "nava_app")
	for _, q := range []string{
		"UPDATE comments SET body = 'edited' WHERE tenant_id = $1",
		"DELETE FROM comments WHERE tenant_id = $1",
		"UPDATE record_links SET link_type = 'relates_to' WHERE tenant_id = $1",
		"DELETE FROM record_links WHERE tenant_id = $1",
	} {
		_, err := execIn(app, tenantA, q, tenantA)
		wantSQLState(t, "nava_app: "+q, err, "42501")
	}
	for _, role := range []string{"nava_worker", "nava_onboard", "nava_groupsync", "nava_relay", "nava_purge", "nava_audit_reader", "nava_erasure"} {
		for _, table := range commentLinkTables {
			_, err := execIn(asRole(t, role), tenantA, "SELECT count(*) FROM "+table)
			wantSQLState(t, role+" reads "+table, err, "42501")
		}
	}
}

// Acceptance (ADR-004 CI-A3): a comment or link with no audit entry for its
// subject in the same transaction fails at COMMIT; with one, it commits. An
// entry for another subject (the record, or the other type) does not count.
func TestTick902AuditCommitCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedCommentsLinks(t, super, tenantA)
	app := asRole(t, "nava_app")
	ctx := context.Background()

	wantCheck := func(what string, err error, constraint string) {
		t.Helper()
		if code, con := pgErrDetail(err); code != "23514" || con != constraint {
			t.Errorf("%s: err = %v (constraint %q), want 23514 from %s", what, err, con, constraint)
		}
	}
	_, err := execIn(app, tenantA, bareComment, tenantA, commentID(tenantA, "10"), tenantA, "internal", "note", tenantA)
	wantCheck("a comment with no audit entry", err, "comments_audit_commit_check")
	_, err = execIn(app, tenantA, bareLink, tenantA, linkID(tenantA, "10"), thirdRecord(tenantA), tenantA, "relates_to", tenantA)
	wantCheck("a link with no audit entry", err, "record_links_audit_commit_check")

	// An entry under the wrong subject type, with the right id, is not the
	// row's entry.
	err = inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, bareComment, tenantA, commentID(tenantA, "11"), tenantA, "public", "x", tenantA); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_principal_id, source)
			VALUES ($1, gen_random_uuid(), 'record', 'create', 'record_link', $2, $1, 'user')`, tenantA, commentID(tenantA, "11"))
		return err
	})
	wantCheck("a comment whose entry is a record_link entry", err, "comments_audit_commit_check")

	if _, err := execIn(app, tenantA, withComment, tenantA, commentID(tenantA, "12"), tenantA, "internal", "note", tenantA); err != nil {
		t.Errorf("a comment with its audit entry: %v", err)
	}
	if got := queryString(t, super, `SELECT string_agg(id::text, ',' ORDER BY id) FROM comments WHERE tenant_id = $1`, tenantA); got != commentID(tenantA, "01")+","+commentID(tenantA, "12") {
		t.Errorf("tenant A's comments = %s, want the seed's and c12 only", got)
	}

	// The same link, with its entry, commits.
	if _, err := execIn(app, tenantA, withLink, tenantA, linkID(tenantA, "13"), thirdRecord(tenantA), tenantA, "relates_to", tenantA); err != nil {
		t.Errorf("a link with its audit entry: %v", err)
	}
}

// Acceptance: the CHECKs refuse an empty body, a 65,537-character body,
// visibility secret, a self link and link type blocks; the unique index
// refuses A->B after B->A. Boundary values 1 and 65,536 characters (not
// bytes) pass.
func TestTick902Checks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedCommentsLinks(t, super, tenantA)
	app := asRole(t, "nava_app")
	rec := pipelineRecord(tenantA)

	for _, c := range []struct {
		what, id, visibility, body, constraint string
	}{
		{"an empty body", "20", "public", "", "comments_body_check"},
		{"a 65,537-character body", "21", "public", strings.Repeat("x", 65537), "comments_body_check"},
		{"visibility secret", "22", "secret", "x", "comments_visibility_check"},
	} {
		_, err := execIn(app, tenantA, withComment, tenantA, commentID(tenantA, c.id), rec, c.visibility, c.body, tenantA)
		if code, con := pgErrDetail(err); code != "23514" || con != c.constraint {
			t.Errorf("%s: err = %v (constraint %q), want 23514 on %s", c.what, err, con, c.constraint)
		}
	}
	for _, c := range []struct{ what, id, body string }{
		{"a 1-character body", "23", "x"},
		{"a 65,536-character multibyte body", "24", strings.Repeat("é", 65536)},
	} {
		if _, err := execIn(app, tenantA, withComment, tenantA, commentID(tenantA, c.id), rec, "internal", c.body, tenantA); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
	}

	for _, c := range []struct{ what, id, source, target, linkType, code, constraint string }{
		{"a self link", "20", rec, rec, "relates_to", "23514", "record_links_self_check"},
		{"link type blocks", "21", rec, tenantA, "blocks", "23514", "record_links_link_type_check"},
		// The seed links tenantA -> rec; this is rec -> tenantA.
		{"the reverse of an existing link", "22", rec, tenantA, "relates_to", "23505", "record_links_pair"},
		{"a repeat of an existing link", "23", tenantA, rec, "relates_to", "23505", "record_links_pair"},
	} {
		_, err := execIn(app, tenantA, withLink, tenantA, linkID(tenantA, c.id), c.source, c.target, c.linkType, tenantA)
		if code, con := pgErrDetail(err); code != c.code || con != c.constraint {
			t.Errorf("%s: err = %v (constraint %q), want %s on %s", c.what, err, con, c.code, c.constraint)
		}
	}
}

// The index set: each primary key, comments_record for the per-record list
// (oldest first, keyset), record_links_pair for the unordered-pair
// uniqueness, and record_links_source and _target, one probe per direction
// of a record's links. Every index is led by tenant_id.
func TestTick902IndexSet(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `SELECT string_agg(indexrelid::regclass::text || ' ' || pg_get_indexdef(indexrelid), E'\n' ORDER BY indexrelid::regclass::text)
		FROM pg_index WHERE indrelid IN ('comments'::regclass, 'record_links'::regclass)`)
	want := strings.Join([]string{
		"comments_pkey CREATE UNIQUE INDEX comments_pkey ON public.comments USING btree (tenant_id, id)",
		"comments_record CREATE INDEX comments_record ON public.comments USING btree (tenant_id, record_id, created_at, id)",
		"record_links_pair CREATE UNIQUE INDEX record_links_pair ON public.record_links USING btree (tenant_id, LEAST(source_record_id, target_record_id), GREATEST(source_record_id, target_record_id), link_type)",
		"record_links_pkey CREATE UNIQUE INDEX record_links_pkey ON public.record_links USING btree (tenant_id, id)",
		"record_links_source CREATE INDEX record_links_source ON public.record_links USING btree (tenant_id, source_record_id)",
		"record_links_target CREATE INDEX record_links_target ON public.record_links USING btree (tenant_id, target_record_id)",
	}, "\n")
	if got != want {
		t.Errorf("index set:\n%s\nwant:\n%s", got, want)
	}
}

// Acceptance: the audit CHECK accepts comment and record_link entries and
// still refuses an unknown subject type; it ends validated.
func TestTick902SubjectTypes(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	const entry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source)
		VALUES ($1, gen_random_uuid(), 'record', 'create', $2, gen_random_uuid(), 'system', 'system')`
	for _, s := range []string{"comment", "record_link"} {
		if _, err := super.Exec(context.Background(), entry, tenantA, s); err != nil {
			t.Errorf("audit entry with subject_type %s: %v", s, err)
		}
	}
	_, err := super.Exec(context.Background(), entry, tenantA, "comments")
	if code, con := pgErrDetail(err); code != "23514" || con != "audit_log_subject_type_check" {
		t.Errorf("audit entry with subject_type comments: %v (constraint %q), want 23514 on audit_log_subject_type_check", err, con)
	}
	if got := queryString(t, super, `SELECT convalidated::text FROM pg_constraint
		WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_subject_type_check'`); got != "true" {
		t.Errorf("audit_log_subject_type_check validated = %s, want true", got)
	}
}

// beforeCommentsLinks is m and a without comments and record_links when fsys
// stops before commentsLinksMigration. beforeNumberingMode calls it.
func beforeCommentsLinks(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, commentsLinksMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		tables := maps.Clone(r.Tables)
		for _, tbl := range commentLinkTables {
			delete(tables, tbl)
		}
		r.Tables = tables
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	for _, tbl := range commentLinkTables {
		delete(am.Audited, tbl)
	}
	return &gm, &am
}

// TICK-903 (folded into TICK-902; D-3-22): acl_versions_rules_check accepts
// the op internal in a format-1 rule and still refuses an unknown op. The
// format-2 side is in the shared fixtures (TestTICK940Format2Fixtures).
func TestTick902ACLOpInternal(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)
	app := asRole(t, "nava_app")

	ok := `[{"id": "desk", "ops": ["read", "write", "internal"], "who": {"requester": true}}, {"id": "notes", "ops": ["internal"], "who": {"requester": true}}]`
	if _, err := execIn(app, tenantA, insertACLShape, tenantA, 2, ok, `[]`); err != nil {
		t.Errorf("format 1 with internal: %v", err)
	}
	for i, bad := range []string{
		`[{"id": "r", "ops": ["internals"], "who": {"requester": true}}]`,
		`[{"id": "r", "ops": ["read", "Internal"], "who": {"requester": true}}]`,
	} {
		_, err := execIn(app, tenantA, insertACLShape, tenantA, 3+i, bad, `[]`)
		if code, con := pgErrDetail(err); code != "23514" || con != "acl_versions_rules_check" {
			t.Errorf("format 1 %s: err = %v (constraint %q), want 23514 on acl_versions_rules_check", bad, err, con)
		}
	}
}

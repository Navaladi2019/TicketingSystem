package platformtest

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// tenantWrite matches a statement that writes one of the five onboarding tables in a way
// T-A3-4's commit checks see (A3-11): an INSERT into any of them, a state
// UPDATE on tenants, a DELETE from tenant_email_domain.
var tenantWrite = regexp.MustCompile(`(?i)\binsert\s+into\s+(public\.)?(tenants|tenant_identity_binding|tenant_email_domain|tenant_admin_group|tenant_auditor_group)\b` +
	`|\bupdate\s+(public\.)?tenants\b.*\bset\b.*\bstate\b` +
	`|\bdelete\s+from\s+(public\.)?tenant_email_domain\b`)

// covered matches what makes a write line pass: a platformtest call, a
// package wrapper named execTenant/execTenants (which calls platformtest), an
// SQL fixture's own platform_audit_log entry, or an explicit
// "platform-entry: <reason>" marker (a write the test expects to be refused,
// or one whose transaction calls platformtest.Tenant further away).
var covered = regexp.MustCompile(`platformtest\.|\b[eE]xecTenants?\(|platform_audit_log|platform-entry:`)

// window is how many lines above a write may hold its cover.
const window = 4

// violations returns "line: text" for each tenant-table write in content
// with no cover on its line or the window lines above it.
func violations(content string) []string {
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	var out []string
	for i, l := range lines {
		if !tenantWrite.MatchString(l) {
			continue
		}
		ok := false
		for j := max(0, i-window); j <= i; j++ {
			if covered.MatchString(lines[j]) {
				ok = true
				break
			}
		}
		if !ok {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

// fixtureFile reports whether rel (slash-separated, from the repo root) is a
// fixture the guard covers: every _test.go, every SQL file under a testdata
// directory, the isolation harness, and the dev demo (compose-case) scripts.
func fixtureFile(rel string) bool {
	switch {
	case rel == "internal/audit/platform/platformtest/guard_test.go":
		return false
	case strings.HasSuffix(rel, "_test.go"):
		return true
	case strings.HasSuffix(rel, ".sql") && strings.Contains("/"+rel, "/testdata/"):
		return true
	case strings.HasPrefix(rel, "internal/tenancy/isolation/") && strings.HasSuffix(rel, ".go"):
		return true
	case strings.HasPrefix(rel, "scripts/dev/") && strings.HasSuffix(rel, ".sh"):
		return true
	}
	return false
}

// skipDir is the trees the guard never reads: docs and spikes, migrations
// (schema, not fixtures), and tool caches.
func skipDir(name string) bool {
	switch name {
	case ".git", "docs", "scratch", "node_modules", "vendor", "migrations", "bin":
		return true
	}
	return false
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "db", "migrations")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repository root (go.mod with db/migrations) not found")
		}
		dir = parent
	}
}

// TestFixturesWriteTenantTablesThroughHelper (ADR-004-A3 Task B, T-A3-3):
// once T-A3-4 attaches the commit checks, a fixture that writes a tenant
// table with no platform entry in the same transaction fails at COMMIT with
// 23514. Every such write goes through Tenant, ExecTenant or ExecTenants.
func TestFixturesWriteTenantTablesThroughHelper(t *testing.T) {
	root := repoRoot(t)
	checked := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir(d.Name()) && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !fixtureFile(rel) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		for _, v := range violations(string(b)) {
			t.Errorf("%s writes a tenant table without the platform entry helper (platformtest.Tenant/ExecTenant/ExecTenants): %s", rel, v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked %d fixture files, want the whole repository (>= 100): wrong root?", checked)
	}
}

// TestGuardCatchesDirectWrite: the guard is not vacuous. A fixture that
// writes tenants (or another tenant table) directly is a violation; the same
// write through the helper, with a marker, or in SQL with its own entry is
// not.
func TestGuardCatchesDirectWrite(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      int
	}{
		{"direct tenants insert", `exec(t, super, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`, 1},
		{"direct binding insert", "mustExec(t, c, `INSERT INTO public.tenant_identity_binding (tenant_id) VALUES ($1)`, id)", 1},
		{"direct pointer insert", `tx.Exec(ctx, "insert into tenant_admin_group (tenant_id, group_id) values ($1, $2)", a, g)`, 1},
		{"direct state update", `exec(t, super, "UPDATE tenants SET state = 'active' WHERE id = $1", id)`, 1},
		{"direct domain release", `exec(t, super, "DELETE FROM tenant_email_domain WHERE tenant_id = $1", id)`, 1},
		{"sql seed", "INSERT INTO tenants (id, state) VALUES ('a', 'active');", 1},
		{"through ExecTenant", "if _, err := platformtest.ExecTenant(ctx, super, platformtest.Create, id,\n\t\"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id); err != nil {", 0},
		{"through a package wrapper", `execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`, 0},
		{"marker", "// platform-entry: nava_app is refused (42501)\n_, err := execIn(app, a, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", a)", 0},
		{"sql with its entry", "SET LOCAL ROLE nava_onboard;\nINSERT INTO platform_audit_log (id) VALUES (gen_random_uuid());\nRESET ROLE;\nINSERT INTO tenants (id, state) VALUES ('a', 'active');", 0},
		{"cover too far above", "platformtest.Tenant(ctx, tx, platformtest.Create, id)\n\n\n\n\n\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)", 1},
		{"read only", `SELECT state FROM tenants WHERE id = $1`, 0},
		{"time zone update", `UPDATE tenants SET time_zone = $2 WHERE id = $1`, 0},
	} {
		if got := len(violations(tc.src)); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}

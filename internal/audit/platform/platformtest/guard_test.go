package platformtest

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// tenantWrite matches a statement that writes one of the five onboarding
// tables in a way T-A3-4's commit checks see (A3-11): an INSERT into any of
// them, a state UPDATE on tenants, a DELETE from tenant_email_domain or,
// since TICK-1522 (ADR-018 D9), from tenant_identity_binding.
var tenantWrite = regexp.MustCompile(`(?i)\binsert\s+into\s+(public\.)?(tenants|tenant_identity_binding|tenant_email_domain|tenant_admin_group|tenant_auditor_group)\b` +
	`|\bupdate\s+(public\.)?tenants\b.*\bset\b.*\bstate\b` +
	`|\bdelete\s+from\s+(public\.)?(tenant_email_domain|tenant_identity_binding)\b`)

// helperCall is a call that really writes the entry: one of this package's
// tenant helpers. platformtest.Count, Entries or a comment naming the
// package is not one.
var helperCall = regexp.MustCompile(`\bplatformtest\.(Tenant|ExecTenant|ExecTenants|TenantSQL)\(`)

// sqlEntry is an SQL fixture's own entry.
var sqlEntry = regexp.MustCompile(`(?i)\binsert\s+into\s+(public\.)?platform_audit_log\b`)

// marker is the one form an exemption takes. refused names a SQLSTATE (or
// "0 rows"); rolled back and none give the reason; entry above says the
// entry was written earlier in the same transaction and counts only when the
// file really writes one (a helper call or an SQL entry) above the write.
var (
	marker      = regexp.MustCompile(`platform-entry:`)
	validMarker = regexp.MustCompile(`platform-entry: (refused \((?:[0-9A-Z]{5}|0 rows)[^)]*\)|rolled back \([^)]+\)|none \([^)]+\)|entry above \([^)]+\))`)
	entryAbove  = regexp.MustCompile(`platform-entry: entry above \(`)
)

// constDef binds a name to an SQL literal: `const x = "..."`, `x = "..."` in
// a const block, `x := "..."`. A name bound to a tenant write makes every
// use of it in the package a write.
var constDef = regexp.MustCompile("^\\s*(?:const\\s+|var\\s+)?([A-Za-z_][A-Za-z0-9_]*)\\s*:?=\\s*[`\"]")

// funcDecl starts a Go function; a package wrapper is a function whose name
// says Tenant and whose body calls helperCall.
var funcDecl = regexp.MustCompile(`(?m)^func\s+(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*[\[(]`)

// window is how many lines above a write may hold its cover.
const window = 4

// fixture is one file of a package as the guard reads it.
type fixture struct {
	name    string
	content string
}

// pkgScope is what a package's files share: the wrappers that call a
// helper, and the names bound to a tenant-write literal. A top-level name is
// seen in every file of the package; a name declared inside a function only
// from its declaration to the function's closing brace (local names such as
// ins or insert are reused for other SQL elsewhere).
type pkgScope struct {
	wrapper *regexp.Regexp // nil when the package has none
	consts  *regexp.Regexp // top-level names; nil when the package has none
	defs    map[string]map[int]bool
	local   map[string][]localName
}

// localName is a function-local name bound to a tenant write, seen on
// lines (from, to] of its file.
type localName struct {
	re       *regexp.Regexp
	from, to int
}

func scopeOf(files []fixture) pkgScope {
	var wrappers, consts []string
	defs := map[string]map[int]bool{}
	local := map[string][]localName{}
	for _, f := range files {
		if !strings.HasSuffix(f.name, ".go") {
			continue
		}
		locs := funcDecl.FindAllStringSubmatchIndex(f.content, -1)
		for i, loc := range locs {
			end := len(f.content)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			name := f.content[loc[2]:loc[3]]
			if strings.Contains(name, "Tenant") && helperCall.MatchString(f.content[loc[1]:end]) {
				wrappers = append(wrappers, regexp.QuoteMeta(name))
			}
		}
		lines := splitLines(f.content)
		inBlock := false // inside a top-level const ( ... ) or var ( ... )
		for n, l := range lines {
			switch {
			case l == "const (" || l == "var (":
				inBlock = true
				continue
			case inBlock && l == ")":
				inBlock = false
				continue
			}
			m := constDef.FindStringSubmatch(l)
			if m == nil || !tenantWrite.MatchString(l) {
				continue
			}
			if defs[f.name] == nil {
				defs[f.name] = map[int]bool{}
			}
			defs[f.name][n] = true
			name := regexp.QuoteMeta(m[1])
			if inBlock || !strings.HasPrefix(l, "\t") && !strings.HasPrefix(l, " ") {
				consts = append(consts, name)
				continue
			}
			end := len(lines) - 1
			for k := n + 1; k < len(lines); k++ {
				if strings.HasPrefix(lines[k], "}") {
					end = k
					break
				}
			}
			local[f.name] = append(local[f.name], localName{regexp.MustCompile(`\b` + name + `\b`), n, end})
		}
	}
	s := pkgScope{defs: defs, local: local}
	if len(wrappers) > 0 {
		s.wrapper = regexp.MustCompile(`\b(` + strings.Join(wrappers, "|") + `)\(`)
	}
	if len(consts) > 0 {
		slices.Sort(consts)
		s.consts = regexp.MustCompile(`\b(` + strings.Join(slices.Compact(consts), "|") + `)\b`)
	}
	return s
}

// usesName reports whether line n of file names a constant bound to a
// tenant write that is in scope there.
func (s pkgScope) usesName(file string, n int, l string) bool {
	if s.consts != nil && s.consts.MatchString(l) {
		return true
	}
	for _, ln := range s.local[file] {
		if n > ln.from && n <= ln.to && ln.re.MatchString(l) {
			return true
		}
	}
	return false
}

func splitLines(content string) []string {
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

// comment reports whether a line is only a comment (Go, SQL or shell).
func comment(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "--") || strings.HasPrefix(t, "#")
}

// violations returns "file: problem: text" for each write in the package's
// files with no cover on its line or the window lines above it, and for
// each malformed marker. A write is a line holding a tenant-write literal
// (other than a constant's definition line) or naming a constant bound to
// one.
func violations(files []fixture) []string {
	s := scopeOf(files)
	var out []string
	for _, f := range files {
		lines := splitLines(f.content)
		real := func(l string) bool {
			return helperCall.MatchString(l) || sqlEntry.MatchString(l) || (s.wrapper != nil && s.wrapper.MatchString(l))
		}
		firstReal := -1
		for n, l := range lines {
			if real(l) && !comment(l) {
				firstReal = n
				break
			}
		}
		for n, l := range lines {
			if marker.MatchString(l) && !validMarker.MatchString(l) {
				out = append(out, f.name+": malformed platform-entry marker: "+strings.TrimSpace(l))
			}
			if comment(l) || s.defs[f.name][n] {
				continue
			}
			if !tenantWrite.MatchString(l) && !s.usesName(f.name, n, l) {
				continue
			}
			ok := false
			for j := max(0, n-window); j <= n && !ok; j++ {
				c := lines[j]
				switch {
				case real(c) && !comment(c):
					ok = true
				case validMarker.MatchString(c) && !entryAbove.MatchString(c):
					ok = true
				case entryAbove.MatchString(c) && firstReal >= 0 && firstReal < n:
					ok = true
				}
			}
			if !ok {
				out = append(out, f.name+": tenant-table write without its platform entry: "+strings.TrimSpace(l))
			}
		}
	}
	return out
}

// fixtureFile reports whether rel (slash-separated, from the repo root) is a
// fixture the guard covers: every _test.go, every SQL file under a testdata
// directory, every Go file of a test-support package (a directory named
// *test, such as dbtest or acltest), the isolation harness, and the dev demo
// (compose-case) scripts, and the acceptance guide's tools, which ten compose
// cases source (docs/acceptance/guide/tools/seed.sh; TICK-1289).
func fixtureFile(rel string) bool {
	switch {
	case rel == "internal/audit/platform/platformtest/guard_test.go",
		rel == "internal/audit/platform/platformtest/helpers_unit_test.go": // the helpers' own tests, on a fake tx
		return false
	case strings.HasSuffix(rel, "_test.go"):
		return true
	case strings.HasSuffix(rel, ".go") && strings.HasSuffix(path.Dir(rel), "test"):
		return true
	case strings.HasSuffix(rel, ".sql") && strings.Contains("/"+rel, "/testdata/"):
		return true
	case strings.HasPrefix(rel, "internal/tenancy/isolation/") && strings.HasSuffix(rel, ".go"):
		return true
	case strings.HasPrefix(rel, "scripts/dev/") && strings.HasSuffix(rel, ".sh"):
		return true
	case path.Dir(rel) == guideTools && strings.HasSuffix(rel, ".sh"):
		return true
	}
	return false
}

// guideTools holds the acceptance guide's scripts: the one tree under docs
// that compose cases run (TICK-1289), so the walk enters it.
const guideTools = "docs/acceptance/guide/tools"

// skipTree reports whether the walk skips the directory rel (slash-separated,
// from the repo root): a skipDir name, except the path down to guideTools.
func skipTree(rel string) bool {
	if rel == guideTools || strings.HasPrefix(guideTools, rel+"/") {
		return false
	}
	if strings.HasPrefix(rel, "docs/") {
		return true // a docs tree off the path to guideTools
	}
	return skipDir(path.Base(rel))
}

// skipDir is the trees the guard never reads: docs and spikes (except
// guideTools, see skipTree), migrations (schema, not fixtures), and tool
// caches.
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
// 23514. Every such write goes through Tenant, ExecTenant, ExecTenants or
// TenantSQL (or a package wrapper that calls one), or carries a marker.
func TestFixturesWriteTenantTablesThroughHelper(t *testing.T) {
	root := repoRoot(t)
	pkgs := map[string][]fixture{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && skipTree(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !fixtureFile(rel) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// Go files share a package scope (wrappers, constants); an SQL or
		// shell fixture stands alone.
		key := rel
		if strings.HasSuffix(rel, ".go") {
			key = path.Dir(rel)
		}
		pkgs[key] = append(pkgs[key], fixture{rel, string(b)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pkgs[guideTools+"/seed.sh"]; !ok {
		t.Errorf("the walk did not read %s/seed.sh", guideTools)
	}
	checked := 0
	for _, files := range pkgs {
		checked += len(files)
		for _, v := range violations(files) {
			t.Error(v)
		}
	}
	if checked < 100 {
		t.Fatalf("checked %d fixture files, want the whole repository (>= 100): wrong root?", checked)
	}
}

// TestGuardCatchesDirectWrite: the guard is not vacuous and not easy to
// bypass. Each case is one package of in-memory files.
func TestGuardCatchesDirectWrite(t *testing.T) {
	const wrapper = "func execTenant(t *testing.T, c *pgx.Conn, action string, key any, sql string, args ...any) {\n\tif _, err := platformtest.ExecTenant(context.Background(), c, action, key, sql, args...); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n"
	const fakeWrapper = "func execTenant(t *testing.T, c *pgx.Conn, action string, key any, sql string, args ...any) {\n\texec(t, c, sql, args...)\n}\n"
	for _, tc := range []struct {
		name  string
		files []fixture
		want  int
	}{
		// Direct writes.
		{"direct tenants insert", one(`exec(t, super, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`), 1},
		{"direct binding insert", one("mustExec(t, c, `INSERT INTO public.tenant_identity_binding (tenant_id) VALUES ($1)`, id)"), 1},
		{"direct pointer insert", one(`tx.Exec(ctx, "insert into tenant_admin_group (tenant_id, group_id) values ($1, $2)", a, g)`), 1},
		{"direct state update", one(`exec(t, super, "UPDATE tenants SET state = 'active' WHERE id = $1", id)`), 1},
		{"direct domain release", one(`exec(t, super, "DELETE FROM tenant_email_domain WHERE tenant_id = $1", id)`), 1},
		{"direct binding delete", one(`_, _ = super.Exec(ctx, "DELETE FROM tenant_identity_binding WHERE issuer = $1", iss)`), 1},
		{"sql seed", []fixture{{"testdata/seed.sql", "INSERT INTO tenants (id, state) VALUES ('a', 'active');"}}, 1},
		// Real cover.
		{"through ExecTenant", one("if _, err := platformtest.ExecTenant(ctx, super, platformtest.Create, id,\n\t\"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id); err != nil {"), 0},
		{"through Tenant in the tx", one("if err := platformtest.Tenant(ctx, tx, platformtest.Update, id); err != nil {\n\treturn err\n}\n_, err := tx.Exec(ctx, \"INSERT INTO tenant_admin_group (tenant_id, group_id) VALUES ($1, $2)\", id, g)"), 0},
		{"through TenantSQL", one("psql(t, platformtest.TenantSQL(platformtest.Create, id)+`\nINSERT INTO tenants (id, state) VALUES ('x', 'active');`)"), 0},
		{"through a package wrapper", []fixture{{"p/helpers_test.go", wrapper}, {"p/a_test.go", `execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`}}, 0},
		{"sql with its entry", []fixture{{"testdata/seed.sql", "SET LOCAL ROLE nava_onboard;\nINSERT INTO platform_audit_log (id) VALUES (gen_random_uuid());\nRESET ROLE;\nINSERT INTO tenants (id, state) VALUES ('a', 'active');"}}, 0},
		// C: loose cover no longer counts.
		{"wrapper name that writes no entry", []fixture{{"p/helpers_test.go", fakeWrapper}, {"p/a_test.go", `execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`}}, 1},
		{"platformtest.Count nearby", one("n, _ := platformtest.Count(ctx, super)\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 1},
		{"platformtest in a comment", one("// see platformtest.ExecTenant(\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 1},
		{"platform_audit_log read", one("queryString(t, super, \"SELECT count(*) FROM platform_audit_log\")\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 1},
		{"free-text marker", one("// platform-entry: trust me\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 2},
		{"refused with no SQLSTATE", one("// platform-entry: refused (it fails)\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 2},
		{"refused marker", one("// platform-entry: refused (42501)\n_, err := execIn(app, a, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", a)"), 0},
		{"rolled back marker", one("// platform-entry: rolled back (inTenant)\n_, err := tx.Exec(ctx, \"UPDATE tenants SET state = 'active' WHERE id = $1\", a)"), 0},
		{"none marker", one("// platform-entry: none (EXPLAIN only)\nexplain(t, \"INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES ($1, $2)\")"), 0},
		{"entry above with no entry", []fixture{{"testdata/seed.sql", "BEGIN;\n-- platform-entry: entry above (BEGIN block)\nINSERT INTO tenants (id, state) VALUES ('a', 'active');"}}, 1},
		{"entry above with the entry", []fixture{{"testdata/seed.sql", "BEGIN;\nSET LOCAL ROLE nava_onboard;\nINSERT INTO platform_audit_log (id) VALUES (gen_random_uuid());\nRESET ROLE;\n\n\n\n-- platform-entry: entry above (BEGIN block)\nINSERT INTO tenants (id, state) VALUES ('a', 'active');"}}, 0},
		{"cover too far above", one("platformtest.Tenant(ctx, tx, platformtest.Create, id)\n\n\n\n\n\nexec(t, super, \"INSERT INTO tenants (id, state) VALUES ($1, 'active')\", id)"), 1},
		// B: a constant bound to a write makes every use a write.
		{"marked constant, unmarked use", one("// platform-entry: refused (42501)\nconst insertDomain = \"INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, $2)\"\n\n\n\n\n\nfunc TestX(t *testing.T) {\n\texec(t, super, insertDomain, a, \"a.test\")\n}"), 1},
		{"constant used in another file", []fixture{{"p/a_test.go", "const insertAdminGroupRow = `INSERT INTO tenant_admin_group (tenant_id, group_id) VALUES ($1, $2)`"}, {"p/b_test.go", "exec(t, super, insertAdminGroupRow, a, a)"}}, 1},
		{"constant used through the helper", []fixture{{"p/a_test.go", "const insertAdminGroupRow = `INSERT INTO tenant_admin_group (tenant_id, group_id) VALUES ($1, $2)`"}, {"p/b_test.go", "platformtest.ExecTenant(ctx, super, platformtest.Update, a, insertAdminGroupRow, a, a)"}}, 0},
		{"short-declared constant", one("ins := \"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, $2, $3)\"\n\n\n\n\n_, err := tx.Exec(ctx, ins, a, iss, org)"), 1},
		{"local name, used in its function", one("func TestA(t *testing.T) {\n\tconst ins = \"INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES ($1, $2)\"\n\n\n\n\n\texec(t, super, ins, a, g)\n}"), 1},
		{"local name reused in another function", one("func TestA(t *testing.T) {\n\tconst ins = \"INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES ($1, $2)\"\n\t// platform-entry: refused (42501)\n\texec(t, super, ins, a, g)\n}\n\nfunc TestB(t *testing.T) {\n\tconst ins = \"INSERT INTO records (tenant_id, id) VALUES ($1, $2)\"\n\n\n\n\n\texec(t, super, ins, a, r)\n}"), 0},
		// Not writes.
		{"read only", one(`SELECT state FROM tenants WHERE id = $1`), 0},
		{"time zone update", one(`UPDATE tenants SET time_zone = $2 WHERE id = $1`), 0},
		{"commented-out write", one(`// exec(t, super, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)`), 0},
	} {
		if got := violations(tc.files); len(got) != tc.want {
			t.Errorf("%s: %d violations %q, want %d", tc.name, len(got), got, tc.want)
		}
	}
}

// TestGuardReadsGuideTools (TICK-1289): the acceptance guide's seed.sh, which
// ten compose cases source, is a fixture the guard reads, and the copy of it
// from before the A3 commit checks (testdata/seed-pre-a3.sh.txt: five direct
// writes to the onboarding tables, no platform entry) fails it once per write.
func TestGuardReadsGuideTools(t *testing.T) {
	for rel, want := range map[string]bool{
		guideTools + "/seed.sh":         true,
		guideTools + "/api-test.sh":     true,
		guideTools + "/sub/x.sh":        false,
		"docs/acceptance/s3/accept.sh":  false,
		guideTools + "/../build/b.sh":   false,
		"docs/acceptance/guide/seed.sh": false,
	} {
		if got := fixtureFile(path.Clean(rel)); got != want {
			t.Errorf("fixtureFile(%q) = %v, want %v", rel, got, want)
		}
	}
	for rel, want := range map[string]bool{
		"docs": false, "docs/acceptance": false, "docs/acceptance/guide": false, guideTools: false,
		"docs/adr": true, "docs/acceptance/s3-tenant-signin": true, "docs/acceptance/guide/build": true,
		"internal/x/node_modules": true, "internal/audit": false,
	} {
		if got := skipTree(rel); got != want {
			t.Errorf("skipTree(%q) = %v, want %v", rel, got, want)
		}
	}
	old, err := os.ReadFile(filepath.Join("testdata", "seed-pre-a3.sh.txt"))
	if err != nil {
		t.Fatal(err)
	}
	got := violations([]fixture{{guideTools + "/seed.sh", string(old)}})
	if len(got) != 5 {
		t.Errorf("pre-A3 seed.sh: %d violations %q, want 5 (tenants, binding, domain, admin and auditor pointers)", len(got), got)
	}
	now, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(guideTools), "seed.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if v := violations([]fixture{{guideTools + "/seed.sh", string(now)}}); len(v) != 0 {
		t.Errorf("seed.sh: %q", v)
	}
}

func one(src string) []fixture { return []fixture{{"p/a_test.go", src}} }

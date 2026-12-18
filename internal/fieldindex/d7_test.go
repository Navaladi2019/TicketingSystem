package fieldindex_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D7 (ADR-006): a side table is read only as a correlated EXISTS inside the
// single list statement that carries the compiled row ACL. This test walks
// every non-test Go and SQL file of the module and fails on any mention of an
// rfv_* table outside the places that may have one:
//
//   - internal/fieldindex/fieldindex.go: the table names themselves;
//   - internal/server/records_list_index.go, inside existsTerm: the EXISTS;
//   - the trigger and the removal/backfill (P7-02, P7-05, P7-07): their
//     files are listed below when they land, by the task that adds them;
//   - ADR-010-A5's two reads of rfv_text, by function (matchReaders): the
//     probe's capped match count and count driver F, each with its own
//     tenant_id predicate;
//   - the date sweep's page read (ADR-019 D11, TICK-1577): it finds due
//     records on a date field's index, rfv_ts or px_ts_1, as a platform read
//     with no caller ACL, and returns only (date, id) to Go;
//   - the isolation suite's attack-path fixture (allowedFiles);
//   - db/migrations, docs and the spike scripts: DDL and notes, not queries.
//
// A new reader of a side table (a count, a facet, a progress query) fails here.
func TestD7SideTablesAreReadOnlyInTheListEXISTS(t *testing.T) {
	root := filepath.Join("..", "..")
	// matchReaders are the only functions outside the list EXISTS that read a
	// side table (ADR-010-A5 A5-2, A5-4, A5-9).
	matchReaders := map[string]string{"internal/authz/shape.go": "filterCounts", "internal/authz/acl.go": "BindCountDrivers"}
	allowedFiles := map[string]bool{
		"internal/fieldindex/fieldindex.go": true,
		// The date sweep's page (ADR-019 D11: "ADR-006's date index finds
		// them: rfv_ts, or px_ts_1 if the field was promoted").
		"internal/datesweep/sweep.go": true,
		// The isolation suite's attack paths: adversarial SQL aimed at tenant
		// B's side rows, run only by the isolation tests.
		"internal/tenancy/isolation/fieldindex_paths.go": true,
		// The S21 attack rows (TICK-748): side rows forged, counted and
		// cleaned up by the isolation tests, never by a request.
		"internal/tenancy/isolation/fieldindex_attack_paths.go": true,
		// The S22/S29 attack rows (TICK-753): removal statements and writes
		// aimed at tenant B's side rows, run only by the isolation tests.
		"internal/tenancy/isolation/s22_s29_attack_paths.go": true,
		// The S10 attack paths' cleanup of the side rows of their own fixture.
		"internal/tenancy/isolation/acl_attack_paths.go": true,
	}
	skipDirs := map[string]bool{".git": true, "node_modules": true, "docs": true, "scratch": true, "sdk": true, "bench": true}
	var scanned, found int
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipDirs[d.Name()] || rel == "db/migrations" || strings.HasSuffix(rel, "/testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		isGo, isSQL := strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go"), strings.HasSuffix(p, ".sql")
		if !isGo && !isSQL {
			return nil
		}
		scanned++
		if isSQL {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(string(b)), "rfv_") {
				t.Errorf("%s reads or writes an rfv_* table; only the list EXISTS may (ADR-006 D7)", rel)
			}
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		var funcs []*ast.FuncDecl
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok {
				funcs = append(funcs, fd)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || !strings.Contains(strings.ToLower(lit.Value), "rfv_") {
				return true
			}
			found++
			if allowedFiles[rel] {
				return true
			}
			if name := matchReaders[rel]; name != "" && strings.Contains(lit.Value, "FROM rfv_text ") && strings.Contains(lit.Value, "tenant_id = ") {
				for _, fd := range funcs {
					if fd.Name.Name == name && lit.Pos() >= fd.Pos() && lit.End() <= fd.End() {
						return true
					}
				}
			}
			if rel == "internal/server/records_list_index.go" {
				for _, fd := range funcs {
					if fd.Name.Name == "existsTerm" && lit.Pos() >= fd.Pos() && lit.End() <= fd.End() {
						if !strings.Contains(lit.Value, "EXISTS (SELECT 1 FROM") && !strings.Contains(lit.Value, "rfv_") {
							t.Errorf("%s: unexpected literal %s", rel, lit.Value)
						}
						return true
					}
				}
			}
			t.Errorf("%s:%d names an rfv_* table outside the list EXISTS (ADR-006 D7): %s", rel, fset.Position(lit.Pos()).Line, lit.Value)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 100 || found == 0 {
		t.Fatalf("scanned %d files and found %d rfv_ literals: the walk is not reaching the module", scanned, found)
	}
}

// pxAllowed are the non-test Go files that may name a px_* column in a string
// literal (ADR-006-A3 A3-6, CI-A3-2): the slot table itself, the compiler of
// the list statement, the T4 promote/demote workflow and its sweep, the audit
// manifest of the derived columns, the date sweep's page (ADR-019 D11) and
// the isolation suite's attack paths. A
// reader of a slot anywhere else (a payload, an export, a log, a facet) fails
// TestSlotsAreReadOnlyByTheListCompiler.
var pxAllowed = map[string]bool{ //nolint:gochecknoglobals // fixed table
	"internal/fieldindex/fieldindex.go":                  true,
	"internal/records/store/list.go":                     true,
	"internal/db/audited/manifest.go":                    true,
	"internal/datesweep/sweep.go":                        true, // ADR-019 D11: the sweep's page on px_ts_1
	"internal/tenancy/isolation/s22_s29_attack_paths.go": true,
}

// TestSlotsAreReadOnlyByTheListCompiler is the widened D7 rule: side tables by
// EXISTS only (TestD7SideTablesAreReadOnlyInTheListEXISTS), slots by a column
// predicate only. No other file reads px_*, and no statement over records
// returns its whole row (r.*, SELECT *, to_jsonb(r), row_to_json(r)) to Go or a
// payload, which would carry the slots with it.
func TestSlotsAreReadOnlyByTheListCompiler(t *testing.T) {
	root := filepath.Join("..", "..")
	skipDirs := map[string]bool{".git": true, "node_modules": true, "docs": true, "scratch": true, "sdk": true, "bench": true, "testdata": true}
	var scanned, pxFound int
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipDirs[d.Name()] || rel == "db/migrations" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		scanned++
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v := strings.ToLower(lit.Value)
			at := fset.Position(lit.Pos()).Line
			if strings.Contains(v, "px_") {
				pxFound++
				if !pxAllowed[rel] && !strings.HasPrefix(rel, "internal/fieldindex/backfill/") && !strings.HasPrefix(rel, "internal/fieldindex/promote/") {
					t.Errorf("%s:%d names a px_* column outside the list compiler and the T4 workflow: %s", rel, at, lit.Value)
				}
			}
			// Limit: this matches inside one string literal only (a concatenated "SELECT r.*" + " FROM records" slips through); the select-list unit test in store is the proof, not this.
			// A whole-row read of records reaches Go or a payload with the slots.
			if strings.Contains(v, "records") {
				for _, bad := range []string{"r.*", "select *", "to_jsonb(r)", "row_to_json(r)", "to_jsonb(records)", "row_to_json(records)"} {
					if strings.Contains(v, bad) {
						t.Errorf("%s:%d reads a whole records row (%s), which carries px_*: %s", rel, at, bad, lit.Value)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 100 || pxFound == 0 {
		t.Fatalf("scanned %d files and found %d px_ literals: the walk is not reaching the module", scanned, pxFound)
	}
}

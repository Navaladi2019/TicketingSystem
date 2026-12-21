package cascade_test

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

// ADR-019 D11 (I9) and annex 2, "Also in the migration": only the date sweep
// begins a new cascade count. The check is static and runs in `task test`: it
// parses every non-test Go file of the root module and reports each use of a
// name ClaimRootStart, a call or a value passed on, outside the one file
// allowed. The cascade package declares it and is not a use.

// rootStartAllowed is the one file outside this package that may name
// ClaimRootStart: the sweep's per-record transaction.
const rootStartAllowed = "internal/datesweep/sweep.go"

// rootStartUses returns the position of every reference to ClaimRootStart in
// src, a file at rel: a selector x.ClaimRootStart, or the bare name inside
// package cascade other than its declaration.
func rootStartUses(t *testing.T, rel, src string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Recv == nil && x.Name.Name == "ClaimRootStart" {
				// The declaration's name is not a use; its body is still walked.
				if x.Body != nil {
					ast.Inspect(x.Body, func(m ast.Node) bool {
						if id, ok := m.(*ast.Ident); ok && id.Name == "ClaimRootStart" {
							out = append(out, fset.Position(id.Pos()).String())
						}
						return true
					})
				}
				return false
			}
		case *ast.SelectorExpr:
			if x.Sel.Name == "ClaimRootStart" {
				out = append(out, fset.Position(x.Pos()).String())
			}
			return false
		case *ast.Ident:
			if x.Name == "ClaimRootStart" {
				out = append(out, fset.Position(x.Pos()).String())
			}
		}
		return true
	})
	return out
}

func TestClaimRootStartOnlyInSweep(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("%s is not the module root: %v", root, err)
	}
	var bad []string
	allowedSeen := false
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (name == "testdata" || name == "vendor" || name == "node_modules" ||
				strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			if p != root {
				if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
					return filepath.SkipDir // another module
				}
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !strings.Contains(string(src), "ClaimRootStart") {
			return nil
		}
		uses := rootStartUses(t, rel, string(src))
		switch {
		case rel == rootStartAllowed:
			allowedSeen = len(uses) > 0
		case len(uses) > 0:
			bad = append(bad, uses...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Errorf("%s: only %s may use cascade.ClaimRootStart (ADR-019 D11, I9)", b, rootStartAllowed)
	}
	if !allowedSeen {
		t.Errorf("%s does not use cascade.ClaimRootStart: the check would pass on nothing", rootStartAllowed)
	}
}

// The check catches a call, and a value passed on, in any other file.
func TestClaimRootStartCheckCatchesOtherUses(t *testing.T) {
	for name, src := range map[string]string{
		"call": `package eventsink
import "x/cascade"
func f() { cascade.ClaimRootStart(nil, nil, cascade.Key{}) }`,
		"value": `package eventsink
import "x/cascade"
var claim = cascade.ClaimRootStart`,
		"inside cascade": `package cascade
func ClaimStart() { _ = ClaimRootStart }
func ClaimRootStart() {}`,
	} {
		if uses := rootStartUses(t, "internal/x/x.go", src); len(uses) != 1 {
			t.Errorf("%s: %d uses found, want 1", name, len(uses))
		}
	}
	if uses := rootStartUses(t, "internal/records/cascade/cascade.go", `package cascade
func ClaimRootStart() {}`); len(uses) != 0 {
		t.Errorf("the declaration counted as a use: %v", uses)
	}
}

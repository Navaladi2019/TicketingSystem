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

// ADR-019 D11 (I9) and annex 2, "Also in the migration", and ADR-024 D9: only the
// date sweep and a person's retry begin a new cascade count. The check is static
// and runs in `task test`: it parses every non-test Go file of the root module and
// reports each use of the name of such a claim, a call or a value passed on,
// outside the one file allowed. The cascade package declares it and is not a use.

const (
	// rootStartAllowed is the one file outside this package that may name
	// ClaimRootStart: the sweep's per-record transaction.
	rootStartAllowed = "internal/datesweep/sweep.go"
	// retryStartAllowed is the same for ClaimRetryStart: the retry route's handler.
	retryStartAllowed = "internal/server/workflowrunretry.go"
)

// claimUses returns the position of every reference to the claim called claim in
// src, a file at rel: a selector x.<claim>, or the bare name inside package
// cascade other than its declaration.
func claimUses(t *testing.T, claim, rel, src string) []string {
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
			if x.Recv == nil && x.Name.Name == claim {
				// The declaration's name is not a use; its body is still walked.
				if x.Body != nil {
					ast.Inspect(x.Body, func(m ast.Node) bool {
						if id, ok := m.(*ast.Ident); ok && id.Name == claim {
							out = append(out, fset.Position(id.Pos()).String())
						}
						return true
					})
				}
				return false
			}
		case *ast.SelectorExpr:
			if x.Sel.Name == claim {
				out = append(out, fset.Position(x.Pos()).String())
			}
			return false
		case *ast.Ident:
			if x.Name == claim {
				out = append(out, fset.Position(x.Pos()).String())
			}
		}
		return true
	})
	return out
}

func TestClaimRootStartOnlyInSweep(t *testing.T) {
	onlyUsedIn(t, "ClaimRootStart", rootStartAllowed)
}

func TestClaimRetryStartOnlyInItsRoute(t *testing.T) {
	onlyUsedIn(t, "ClaimRetryStart", retryStartAllowed)
}

func onlyUsedIn(t *testing.T, claim, allowed string) {
	t.Helper()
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
		if !strings.Contains(string(src), claim) {
			return nil
		}
		uses := claimUses(t, claim, rel, string(src))
		switch {
		case rel == allowed:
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
		t.Errorf("%s: only %s may use cascade.%s (ADR-019 D11, ADR-024 D9, I9)", b, allowed, claim)
	}
	if !allowedSeen {
		t.Errorf("%s does not use cascade.%s: the check would pass on nothing", allowed, claim)
	}
}

// The check catches a call, and a value passed on, in any other file.
func TestClaimStartChecksCatchOtherUses(t *testing.T) {
	for _, claim := range []string{"ClaimRootStart", "ClaimRetryStart"} {
		for name, src := range map[string]string{
			"call": `package eventsink
import "x/cascade"
func f() { cascade.CLAIM(nil, nil, cascade.Key{}) }`,
			"value": `package eventsink
import "x/cascade"
var claim = cascade.CLAIM`,
			"inside cascade": `package cascade
func ClaimStart() { _ = CLAIM }
func CLAIM() {}`,
		} {
			if uses := claimUses(t, claim, "internal/x/x.go", strings.ReplaceAll(src, "CLAIM", claim)); len(uses) != 1 {
				t.Errorf("%s, %s: %d uses found, want 1", claim, name, len(uses))
			}
		}
		if uses := claimUses(t, claim, "internal/records/cascade/cascade.go", "package cascade\nfunc "+claim+"() {}"); len(uses) != 0 {
			t.Errorf("the declaration counted as a use: %v", uses)
		}
	}
}

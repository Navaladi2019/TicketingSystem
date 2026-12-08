package verify_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The package stays pure (TICK-1316): no database, no network and no other
// platform package among its direct imports. crypto/x509 pulls net in
// transitively for its types; that is not a dependency on the network.
func TestPackageImportsArePure(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, imp := range af.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p == "net" || strings.HasPrefix(p, "net/") || strings.HasPrefix(p, "github.com/") ||
				strings.HasPrefix(p, "golang.org/") || p == "database/sql" || p == "log" || p == "log/slog" || p == "os" {
				t.Errorf("%s imports %q; verify must stay a pure standard-library package", f, p)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no source files checked")
	}
}

package webhooktest

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

const adapterPath = "/internal/adapter"

// allowedImports is the closed list of packages an adapter may import: none of
// them reaches the network, a file, a database, the clock, the server's time zone or random numbers. A
// non-nil value lists the only names that may be used from the package. An
// adapter that needs another pure package adds it here, in review.
func allowedImports() map[string][]string {
	module := modulePath()
	return map[string][]string{
		"bytes":           nil,
		"cmp":             nil,
		"embed":           nil,
		"encoding/base64": nil,
		"encoding/hex":    nil,
		"encoding/json":   nil,
		"errors":          nil,
		"fmt":             {"Errorf", "Sprint", "Sprintf", "Sprintln", "Stringer"},
		"maps":            nil,
		"net/http":        {"Header"},
		"regexp":          nil,
		"slices":          nil,
		"strconv":         nil,
		"strings":         nil,
		"time": {
			"Date", "Duration", "Month", "Parse", "ParseDuration", "RFC3339", "RFC3339Nano", "Time", "UTC",
			"Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour",
		},
		"unicode":                         nil,
		"unicode/utf8":                    nil,
		module + adapterPath:              nil,
		module + adapterPath + "/webhook": nil,
	}
}

func modulePath() string {
	return strings.TrimSuffix(reflect.TypeFor[adapter.Descriptor]().PkgPath(), adapterPath)
}

// sourceDir finds the source of the package that declares the adapter's type.
// go test runs in the tested package's directory, inside the module.
func sourceDir(a webhook.Adapter) (string, error) {
	t := reflect.TypeOf(a)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	rel, ok := strings.CutPrefix(t.PkgPath(), modulePath()+"/")
	if !ok {
		return "", fmt.Errorf("%s is not declared in this module", t)
	}
	root, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return filepath.Join(root, filepath.FromSlash(rel)), nil
		}
		parent := filepath.Dir(root)
		if parent == root {
			return "", errors.New("go.mod not found above the working directory")
		}
		root = parent
	}
}

// checkSource reads every Go file of the package except its tests, whatever
// system or build tag the file is for.
func checkSource(dir string) []violation {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return []violation{{ruleSource, err.Error()}}
	}
	files = slices.DeleteFunc(files, func(f string) bool { return strings.HasSuffix(f, "_test.go") })
	if len(files) == 0 {
		return []violation{{ruleSource, "no source files in " + dir}}
	}
	var vs []violation
	for _, pattern := range []string{"*.s", "*.syso"} {
		native, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return []violation{{ruleSource, err.Error()}}
		}
		for _, name := range native {
			vs = append(vs, violation{ruleSource, name + ": only Go source is allowed"})
		}
	}
	for _, name := range files {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			vs = append(vs, violation{ruleSource, err.Error()})
			continue
		}
		report := func(n ast.Node, msg string) {
			vs = append(vs, violation{ruleSource, fmt.Sprintf("%s: %s", fset.Position(n.Pos()), msg)})
		}
		checkFile(f, report)
	}
	return vs
}

func checkFile(f *ast.File, report func(ast.Node, string)) {
	allowed := allowedImports()
	limited := map[string]string{} // name in this file -> import path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value) // the parser has checked it
		names, ok := allowed[p]
		if !ok {
			report(imp, fmt.Sprintf("import of %q is not allowed", p))
			continue
		}
		if names == nil {
			continue
		}
		local := path.Base(p)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		if local == "." {
			report(imp, fmt.Sprintf("dot import of %q hides which names are used", p))
			continue
		}
		limited[local] = p
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && (id.Name == "print" || id.Name == "println") {
				report(call, fmt.Sprintf("call of built-in %s is not allowed", id.Name))
			}
			return true
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "Local" { // time.Local and the method Time.Local
			report(sel, "Local depends on the server's time zone")
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if p, ok := limited[id.Name]; ok && !slices.Contains(allowed[p], sel.Sel.Name) {
			report(sel, fmt.Sprintf("use of %s.%s is not allowed", path.Base(p), sel.Sel.Name))
		}
		return true
	})
}

package registry_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	module      = "github.com/Navaladi2019/TicketingSystem/"
	interpPkg   = module + "internal/workflow/interp"
	stepTypePkg = module + "internal/workflow/steptype"
)

func goList(t *testing.T, args ...string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", append([]string{"list"}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %q: %v", args, err)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// banned reports a database package, or one of the records or entity types.
func banned(imp string) bool {
	for _, p := range []string{module + "internal/records", module + "internal/entitytypes", module + "internal/db", "github.com/jackc", "database/sql"} {
		if imp == p || strings.HasPrefix(imp, p+"/") {
			return true
		}
	}
	return false
}

// reached lists, as chains of packages, every banned package pkg reaches
// through this module's packages. It does not look into workerguard, the one
// package of the step types that may hold a database pool. It stops at other
// modules: they cannot reach our records, and uuid imports database/sql/driver.
func reached(pkg string, imports map[string][]string) (chains []string) {
	seen := map[string]bool{}
	var walk func(pkg, chain string)
	walk = func(pkg, chain string) {
		if seen[pkg] || pkg == module+"internal/workerguard" {
			return
		}
		seen[pkg] = true
		for _, imp := range imports[pkg] {
			switch {
			case banned(imp):
				chains = append(chains, chain+" -> "+imp)
			case strings.HasPrefix(imp, module):
				walk(imp, chain+" -> "+imp)
			}
		}
	}
	walk(pkg, pkg)
	return chains
}

// The step types reach no database or records package through another package of
// ours either.
func TestStepTypesReachNoDatabaseThroughAnotherPackage(t *testing.T) {
	imports := map[string][]string{}
	for _, line := range goList(t, "-deps", "-f", `{{.ImportPath}}|{{join .Imports " "}}`, stepTypePkg+"/...") {
		pkg, imps, _ := strings.Cut(line, "|")
		imports[pkg] = strings.Fields(imps)
	}
	n := 0
	for pkg := range imports {
		if pkg != stepTypePkg && !strings.HasPrefix(pkg, stepTypePkg+"/") {
			continue
		}
		n++
		for _, c := range reached(pkg, imports) {
			t.Error(c)
		}
	}
	if n != 9 {
		t.Errorf("%d step type packages, want steptype, registry, the six types and ai", n)
	}

	// The check finds what it looks for, through any number of packages, and
	// lets workerguard keep its pool.
	helper, deep, guard := module+"internal/helper", module+"internal/deep", module+"internal/workerguard"
	planted := map[string][]string{
		stepTypePkg: {"strings", helper, guard},
		helper:      {deep}, deep: {helper, module + "internal/records/store", "github.com/jackc/pgx/v5"},
		guard: {"github.com/jackc/pgx/v5"},
	}
	chain := stepTypePkg + " -> " + helper + " -> " + deep + " -> "
	if got, want := reached(stepTypePkg, planted), []string{chain + module + "internal/records/store", chain + "github.com/jackc/pgx/v5"}; !slices.Equal(got, want) {
		t.Errorf("planted chains %q, want %q", got, want)
	}
}

// ADR-024 D15: interp and the step types reach records only through interp's
// ports. They import no database package and nothing of the records or entity
// type packages, and the step types do not import interp.
func TestStepTypesAndInterpReachRecordsThroughPortsOnly(t *testing.T) {
	if !banned(module+"internal/records/pipeline") || !banned("github.com/jackc/pgx/v5") || banned(module+"internal/workerguard") {
		t.Fatal("the rule itself is wrong")
	}
	pkgs := goList(t, "-f", `{{.ImportPath}}|{{join .Imports " "}}|{{join .Deps " "}}`, interpPkg, stepTypePkg+"/...")
	if len(pkgs) != 10 {
		t.Errorf("%d packages, want interp, steptype, registry, the six types and ai", len(pkgs))
	}
	for _, line := range pkgs {
		part := strings.Split(line, "|")
		pkg := part[0]
		for _, imp := range strings.Fields(part[1]) {
			if banned(imp) {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
		for _, dep := range strings.Fields(part[2]) {
			if dep == interpPkg {
				t.Errorf("%s depends on interp", pkg)
			}
			// workerguard brings the pool and the cascade limit; no more.
			if dep == module+"internal/entitytypes" || (strings.HasPrefix(dep, module+"internal/records/") && dep != module+"internal/records/cascade") {
				t.Errorf("%s depends on %s", pkg, dep)
			}
		}
	}
}

// problems lists every range over a map and every reading of the clock in files.
func problems(fset *token.FileSet, files []*ast.File, imp types.Importer) ([]string, error) {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	if _, err := (&types.Config{Importer: imp}).Check("p", fset, files, info); err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.RangeStmt:
				if _, ok := info.TypeOf(n.X).Underlying().(*types.Map); ok {
					out = append(out, fset.Position(n.Pos()).String()+": ranges over a map")
				}
			case *ast.Ident:
				o := info.Uses[n]
				if o == nil || o.Pkg() == nil {
					break
				}
				switch name := o.Pkg().Path() + "." + o.Name(); name {
				case "time.Now", "time.Since", "time.Until", "maps.Keys", "maps.Values", "maps.All":
					out = append(out, fset.Position(n.Pos()).String()+": uses "+name)
				}
			}
			return true
		})
	}
	return out, nil
}

// The step types may run in or be read by workflow code, so none ranges over a
// map (its order is random and breaks replay) or reads the clock (ADR-024 D13).
// scripts/ci/workflowcheck.sh checks the workflow function itself.
func TestStepTypesAreDeterministic(t *testing.T) {
	exports := map[string]string{}
	for _, line := range goList(t, "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}", stepTypePkg+"/...") {
		if path, file, ok := strings.Cut(line, "\t"); ok && file != "" {
			exports[path] = file
		}
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	for _, line := range goList(t, "-f", "{{.Dir}}\t{{join .GoFiles \"\\t\"}}", stepTypePkg+"/...") {
		dir, names, _ := strings.Cut(line, "\t")
		var files []*ast.File
		for name := range strings.SplitSeq(names, "\t") {
			f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		got, err := problems(fset, files, imp)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range got {
			t.Error(p)
		}
	}

	// The check finds what it looks for.
	f, err := parser.ParseFile(fset, "planted.go", `package p
import "time"
type set map[string]int
func bad(s set) (n int) { for range s { n++ }; _, _, _ = time.Now(), time.Since(time.Time{}), time.Until(time.Time{}); return n }`, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := problems(fset, []*ast.File{f}, imp)
	if err != nil || len(got) != 4 || !slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "map") }) {
		t.Errorf("planted map range and three readings of the clock: %q, %v", got, err)
	}
}

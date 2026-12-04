// Package platformaudit defines an analyzer that reports the table name
// platform_audit_log in a Go string constant outside the packages allowed to
// reach the platform audit sink (ADR-004-A3 A3-8, TICK-1267).
//
// The table is written and read only by nava_onboard. Only cmd/nava-onboard
// holds a nava_onboard pool, behind ResolveOperator; internal/audit/platform
// is its one writer, and internal/db/catalog pins its policies and triggers.
// Any other package that names the table, a tenant reader or exporter above
// all (internal/audit/read, internal/audit/export), is a path that should not
// exist. The database grants are the control; this is defence in depth that
// keeps the code honest before a grant is ever tested.
//
// Allowed, with their tests:
//   - internal/audit/platform, the writer, and exactly one subpackage,
//     internal/audit/platform/platformtest, the fixture helper that seeds
//     entries as nava_onboard (TICK-1266). Any other subpackage, a future
//     reader above all, is reported;
//   - cmd/nava-onboard;
//   - internal/db/catalog.
//
// The _test.go files of internal/db/dbtest are also exempt, as for setconfig:
// they are the migration's own schema tests (PA-1 to PA-3, PA-10), which must
// name the table to prove its grants, guards and policies. Its non-test files
// are not, nor is any other package named dbtest.
//
// The name is matched case-insensitively as a whole SQL identifier: preceded
// and followed by a character that cannot continue one, so
// public.platform_audit_log and "platform_audit_log" are reported, while the
// constraint platform_audit_log_commit_key and the migration file
// 20261204120000_platform_audit_log.sql are not. Comments are not checked,
// nor are SQL and YAML files (A3-8). Constant expressions are folded, so
// "platform_" + "audit_log" is caught; a string built at run time is not.
package platformaudit

import (
	"go/ast"
	"go/constant"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"
)

const module = "github.com/Navaladi2019/TicketingSystem/"

// Table is the table name the analyzer reports.
const Table = "platform_audit_log"

// The allowed packages (A3-8).
const (
	PlatformPkg     = module + "internal/audit/platform"
	PlatformTestPkg = PlatformPkg + "/platformtest"
	OnboardPkg      = module + "cmd/nava-onboard"
	CatalogPkg      = module + "internal/db/catalog"
)

// SchemaTestPkg is the package whose _test.go files may name the table.
const SchemaTestPkg = module + "internal/db/dbtest"

// tableName matches Table as a whole identifier: a letter, digit, "_" or "$"
// on either side would make it part of another one.
var tableName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_$])` + Table + `(?:$|[^a-z0-9_$])`)

// Analyzer reports Table in string constants outside the allowed packages.
var Analyzer = &analysis.Analyzer{
	Name: "platformaudit",
	Doc:  "reports platform_audit_log outside internal/audit/platform, cmd/nava-onboard and internal/db/catalog (ADR-004-A3 A3-8); write entries with platform.AppendPlatform",
	Run:  run,
}

// Allowed reports whether the package at path (an external test package's
// _test suffix removed) may name the table in every file.
func Allowed(path string) bool {
	switch path {
	case PlatformPkg, PlatformTestPkg, OnboardPkg, CatalogPkg:
		return true
	}
	return false
}

func run(pass *analysis.Pass) (any, error) {
	path := strings.TrimSuffix(pass.Pkg.Path(), "_test")
	if Allowed(path) {
		return nil, nil
	}
	for _, f := range pass.Files {
		if path == SchemaTestPkg && strings.HasSuffix(pass.Fset.File(f.Pos()).Name(), "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			switch e.(type) {
			case *ast.BasicLit, *ast.BinaryExpr, *ast.ParenExpr:
			default:
				return true
			}
			tv, ok := pass.TypesInfo.Types[e]
			if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
				return true
			}
			if tableName.MatchString(constant.StringVal(tv.Value)) {
				pass.Reportf(e.Pos(), "%s outside internal/audit/platform, cmd/nava-onboard and internal/db/catalog (ADR-004-A3 A3-8): write entries with platform.AppendPlatform", Table)
			}
			// The outermost constant is reported once.
			return false
		})
	}
	return nil, nil
}

package platformaudit_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/Navaladi2019/TicketingSystem/tools/navalint/platformaudit"
)

const module = "github.com/Navaladi2019/TicketingSystem/"

// TestFixturePackageIsReported: a package outside the allowed set that names
// the table in a constant, any spelling, fails; other identifiers that only
// contain the name, and comments, do not (the `// want` comments in
// testdata/src/a).
func TestFixturePackageIsReported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), platformaudit.Analyzer, "a")
}

// TestAllowedPackagesPass: the three allowed packages and their tests, and
// T-A3-1's fixture helper (internal/audit/platform/platformtest), may name
// the table.
func TestAllowedPackagesPass(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), platformaudit.Analyzer,
		platformaudit.PlatformPkg, platformaudit.PlatformTestPkg,
		platformaudit.OnboardPkg, platformaudit.CatalogPkg)
}

// TestTenantReaderIsReported: internal/audit/read (and so export) stays
// audit_log-only, in its tests too; a package that only shares the
// allowed package's prefix, and a sibling subpackage of
// internal/audit/platform other than platformtest, are not allowed.
func TestTenantReaderIsReported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), platformaudit.Analyzer,
		module+"internal/audit/read", module+"internal/audit/platformx", platformaudit.PlatformPkg+"/other")
}

// TestSchemaTestsAreAllowed: the _test.go files of internal/db/dbtest may
// name the table; its non-test files and another package named dbtest may
// not.
func TestSchemaTestsAreAllowed(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), platformaudit.Analyzer,
		platformaudit.SchemaTestPkg, "other/dbtest")
}

func TestAllowed(t *testing.T) {
	for path, want := range map[string]bool{
		platformaudit.PlatformPkg:              true,
		platformaudit.PlatformTestPkg:          true,
		platformaudit.OnboardPkg:               true,
		platformaudit.CatalogPkg:               true,
		platformaudit.PlatformPkg + "x":        false,
		platformaudit.PlatformPkg + "/other":   false,
		platformaudit.PlatformTestPkg + "/sub": false,
		platformaudit.SchemaTestPkg:            false,
		module + "internal/audit/read":         false,
		module + "internal/audit/export":       false,
		module + "internal/server":             false,
		module + "cmd/nava-core":               false,
	} {
		if got := platformaudit.Allowed(path); got != want {
			t.Errorf("Allowed(%s) = %v, want %v", path, got, want)
		}
	}
}

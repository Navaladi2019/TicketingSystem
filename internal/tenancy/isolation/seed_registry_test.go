package isolation

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TICK-814 (TICK-810 security review): every tenant can read
// embedding_client_registry.display_name, so the seed's host apps carry
// neutral labels: no tenant name, and no tenant-derived id or alias.
func TestSeedRegistryDisplayNamesNameNoTenant(t *testing.T) {
	b, err := os.ReadFile("testdata/seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ReplaceAll(string(b), "\r\n", "\n")
	_, rest, ok := strings.Cut(sql, "INSERT INTO embedding_client_registry")
	if !ok {
		t.Fatal("seed has no embedding_client_registry insert")
	}
	block, _, _ := strings.Cut(rest, ";")
	rows := regexp.MustCompile(`\('([^']*)', '([^']*)', '(?:browser|integration)'`).FindAllStringSubmatch(block, -1)
	if len(rows) == 0 {
		t.Fatal("no registry rows parsed from the seed")
	}
	uuidLike := regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	for _, r := range rows {
		name := strings.ToLower(r[2])
		if strings.Contains(name, "tenant") || uuidLike.MatchString(name) || strings.Contains(name, "idp-") {
			t.Errorf("registry row %s has display_name %q: it names a tenant", r[1], r[2])
		}
	}
}

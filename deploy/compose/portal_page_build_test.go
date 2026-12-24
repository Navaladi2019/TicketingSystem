package compose

// TICK-1538 (ADR-017 D6): the support page is built into nava-portal.

import (
	"os"
	"strings"
	"testing"
)

func TestSupportPageBuildWiring(t *testing.T) {
	t.Parallel()
	for path, wants := range map[string][]string{
		"nava-portal/Dockerfile": {
			"npm run build",
			"COPY --from=page /src/portal/dist/ ./internal/portalbundle/assets/",
			`grep -q 'property="csp-nonce"' internal/portalbundle/assets/index.html`,
		},
		"../../make/stack.mk": {"$(MAKE) --no-print-directory portal-embed"},
		"../../make/console.mk": {
			"go run ./tools/ci/consoleembed -dist portal/dist -out internal/portalbundle/assets",
		},
		"../../Taskfile.yml": {
			"portal:embed:",
			"go run ./tools/ci/consoleembed -dist portal/dist -out internal/portalbundle/assets",
		},
		"../../.gitignore": {"/portal/dist/", "/internal/portalbundle/assets/*", "!/internal/portalbundle/assets/index.html"},
	} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s does not hold %q", path, want)
			}
		}
	}
}

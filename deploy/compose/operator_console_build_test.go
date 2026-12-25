package compose

// ADR-016 D11 (TICK-1498): the operator web app is built into nava-onboard
// only, and every stack that runs beside another moves its published port.

import (
	"os"
	"strings"
	"testing"
)

func TestOperatorConsoleBuildWiring(t *testing.T) {
	t.Parallel()
	for path, wants := range map[string][]string{
		"nava-onboard/Dockerfile": {
			"npm run build -w @nava/operator-console",
			"COPY --from=operator-console /src/operator-console/dist/ ./internal/consolebundle/operatorbundle/assets/",
			`grep -q 'property="csp-nonce"' internal/consolebundle/operatorbundle/assets/index.html`,
		},
		"../../make/stack.mk": {"$(MAKE) --no-print-directory operator-console-embed", "NAVA_OPERATOR_PORT=0"},
		"../../make/console.mk": {
			"go run ./tools/ci/consoleembed -dist operator-console/dist -out internal/consolebundle/operatorbundle/assets",
		},
		"../../Taskfile.yml": {
			"operator-console:embed:",
			"go run ./tools/ci/consoleembed -dist operator-console/dist -out internal/consolebundle/operatorbundle/assets",
		},
		"../../scripts/ci/ci-isolated.sh":     {"NAVA_OPERATOR_PORT=${NAVA_OPERATOR_PORT:-$((base + 4))}", "export NAVA_OPERATOR_PORT"},
		"../../scripts/ci/self-hosted-env.sh": {`echo "NAVA_OPERATOR_PORT=$((base + 14))"`},
		"../../.gitignore": {
			"/operator-console/dist/",
			"/internal/consolebundle/operatorbundle/assets/*",
			"!/internal/consolebundle/operatorbundle/assets/index.html",
		},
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

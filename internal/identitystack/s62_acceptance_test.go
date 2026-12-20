//go:build identitystack && acceptance

package identitystack

// Story S62 acceptance, step 2 (TICK-1476): the tenant that `nava-operator
// tenant create` made. The command onboards a tenant through the operator
// tunnel (NAVA_OPERATOR_API_URL, from docs/acceptance/guide/tools/tunnels.sh);
// the IdP is repointed at a test realm as in S4 (pointIdPAt); the invited
// admin signs in through it and GET /api/v1/me names only that tenant.
// Not a CI test: scripts/acceptance/s62.sh runs it once on a fresh stack and
// requires "--- PASS: TestS62Acceptance" in the output (a skip is not a pass).
//
//	NAVA_OPERATOR_API_URL=http://127.0.0.1:18082 \
//	  go test -tags 'identitystack acceptance' -count=1 -v -run '^TestS62Acceptance$' ./internal/identitystack

import (
	"bytes"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestS62Acceptance(t *testing.T) {
	api := os.Getenv("NAVA_OPERATOR_API_URL")
	if api == "" {
		t.Skip("NAVA_OPERATOR_API_URL is not set (the operator tunnel of tunnels.sh)")
	}
	stopGroupsync(t)
	f := s4NewTenant(t)

	bin := filepath.Join(t.TempDir(), "nava-operator")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./cmd/nava-operator")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build nava-operator: %v\n%s", err, out)
	}

	// The command takes the request body from standard input; secrets come
	// from the environment, as an operator's script would.
	cmd := exec.CommandContext(t.Context(), bin, "tenant", "create", "--file", "-", "--idempotency-key", f.key, "--output", "json")
	cmd.Stdin = bytes.NewReader(f.body)
	cmd.Env = append(os.Environ(),
		"NAVA_OPERATOR_API_URL="+api, "NAVA_OPERATOR_ISSUER_URL="+operatorIssuerURL(t),
		"NAVA_OPERATOR_USERNAME=operator@nava.test", "NAVA_OPERATOR_PASSWORD="+operatorPass,
		"NAVA_OPERATOR_TOTP="+totpNow(operatorTOTPSecret, time.Now()))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("nava-operator tenant create: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), f.tenant.String()) || !strings.Contains(stdout.String(), `"result":"created"`) {
		t.Fatalf("the command did not report the tenant %s as created: %s", f.tenant, stdout.String())
	}

	// The API accepts only public https IdP hosts, so the IdP is repointed
	// at a test realm after onboarding, exactly as the S4 harness does.
	pointIdPAt(t, f.idpAlias, f.realm)

	tok := brokeredSignIn(t, f.idpAlias, f.admin, f.pass)
	org, _ := claims(t, tok)["organization"].(map[string]any)
	if _, ok := org[f.alias]; !ok || len(org) != 1 {
		t.Errorf("the token's organization claim = %v, want exactly %s", org, f.alias)
	}
	groupsyncOnce(t)
	code, m, raw := getMe(t, tok, "", nil)
	if code != http.StatusOK || m.TenantID != f.tenant || m.IdPAlias != f.idpAlias {
		t.Fatalf("/me = %d tenant %s idp %s, want 200 %s %s: %s", code, m.TenantID, m.IdPAlias, f.tenant, f.idpAlias, raw)
	}
	// Naming another tenant changes nothing.
	other := uuid.New()
	code, m, raw = getMe(t, tok, "", http.Header{"X-Tenant-Id": {other.String()}})
	if code != http.StatusOK || m.TenantID != f.tenant {
		t.Errorf("/me naming %s = %d tenant %s, want 200 %s: %s", other, code, m.TenantID, f.tenant, raw)
	}
	if !f.placed(t, f.admin) || inviteState(t, f.tenant, f.admin) != "consumed" {
		t.Errorf("%s is not in /t/%s/ or the invite is not consumed", f.admin, f.tenant)
	}
}

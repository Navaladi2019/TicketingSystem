//go:build identitystack

package identitystack

// Adversarial guard for TICK-1495 (ADR-016 D4, D10, D12): the routes that
// suspend and reactivate a tenant and read its history must refuse a genuine
// realm-nava token shaped like an operator's (audience nava-operator-api,
// realm role nava-operator). Someone who can write to the customers' realm
// (a stolen nava-platform or nava-onboarding secret, AR-030) can mint such a
// token; it must not suspend another customer or read that customer's
// history. The control, a real operator token, shows the routes are mounted,
// so a refusal is the issuer check and not a 404.

import (
	"bytes"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/google/uuid"
)

// onboardCallNC sends one request to nava-onboard from inside its container,
// through busybox nc (wget has no PUT). The token goes through the
// environment, never argv.
func onboardCallNC(t *testing.T, token, method, path, ifMatch, body string) (int, []byte) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "docker", "compose", "exec", "-T", "-e", "NAVA_OPERATOR_TOKEN", "nava-onboard", "sh", "-c",
		`{ printf '%s %s HTTP/1.1\r\nHost: 127.0.0.1\r\nAuthorization: Bearer %s\r\nIf-Match: %s\r\n`+
			`Content-Type: application/json\r\nContent-Length: %s\r\nConnection: close\r\n\r\n%s' "$1" "$2" "$NAVA_OPERATOR_TOKEN" "$3" "${#4}" "$4"; sleep 15; } | nc -w 20 127.0.0.1 8081`,
		"sh", method, path, ifMatch, body)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "NAVA_OPERATOR_TOKEN="+token)
	out, _ := cmd.Output()
	head, rest, _ := bytes.Cut(out, []byte("\r\n\r\n"))
	m := statusLine.FindSubmatch(head)
	if m == nil {
		t.Fatalf("no HTTP response from nava-onboard: %.400s", out)
	}
	code, _ := strconv.Atoi(string(m[1]))
	return code, rest
}

func TestNavaTokenShapedLikeAnOperatorCannotChangeOrReadTenantState(t *testing.T) {
	// Any tenant id: an accepted token would reach the lookup and answer 404,
	// so 401 or 403 can only come from the token check.
	tenant := uuid.NewString()
	statePath := "/api/v1/operator/tenants/" + tenant + "/state"
	auditPath := "/api/v1/operator/tenants/" + tenant + "/audit"
	suspend := `{"state":"suspended","confirm_domain":"` + tenant + `","reason_code":"security"}`

	// Control: the genuine operator reaches both routes (404 unknown tenant).
	op := operatorRealmToken(t)
	if code, b := onboardCallNC(t, op, http.MethodPut, statePath, `"1"`, suspend); code != http.StatusNotFound {
		t.Fatalf("control: operator PUT state = %d %.300s, want 404", code, b)
	}
	if code, b := onboardCallNC(t, op, http.MethodGet, auditPath, `"1"`, ""); code != http.StatusNotFound {
		t.Fatalf("control: operator GET audit = %d %.300s, want 404", code, b)
	}

	forged := navaOperatorShapedToken(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, statePath, suspend},
		{http.MethodGet, auditPath, ""},
	} {
		code, b := onboardCallNC(t, forged, c.method, c.path, `"1"`, c.body)
		if code != http.StatusUnauthorized && code != http.StatusForbidden {
			t.Errorf("%s %s with a realm-nava operator-shaped token = %d %.300s, want 401 or 403", c.method, c.path, code, b)
		}
		if bytes.Contains(b, []byte(tenant)) {
			t.Errorf("%s %s: the refusal names the tenant: %.300s", c.method, c.path, b)
		}
	}
}

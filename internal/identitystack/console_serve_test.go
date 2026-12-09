//go:build identitystack

package identitystack

// The console served by the running nava-core (ADR-013 D4, TICK-1376).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// reply is what coreGet read: the body is already closed.
type reply struct {
	StatusCode int
	Header     http.Header
}

func coreGet(t *testing.T, path string) (reply, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, coreURL()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return reply{res.StatusCode, res.Header}, string(b)
}

func TestConsoleIsServedByNavaCore(t *testing.T) {
	res, index := coreGet(t, "/")
	if res.StatusCode != http.StatusOK || !strings.Contains(index, `<meta property="csp-nonce"`) {
		t.Fatalf("GET /: %d %q", res.StatusCode, index)
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "default-src 'none'; script-src 'self';") || strings.Contains(csp, "unsafe-") {
		t.Errorf("CSP = %q", csp)
	}
	if res.Header.Get("Cache-Control") != "no-cache" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers = %v", res.Header)
	}

	res, body := coreGet(t, "/console/config.json")
	var cfg struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		BuildID  string `json:"build_id"`
	}
	if err := json.Unmarshal([]byte(body), &cfg); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("config.json: %d %q %v", res.StatusCode, body, err)
	}
	if cfg.ClientID != "nava-web" || !strings.HasSuffix(cfg.Issuer, "/realms/nava") || res.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("config = %+v, Cache-Control %q", cfg, res.Header.Get("Cache-Control"))
	}
	// The issuer in the CSP is the one the console signs in against.
	origin := strings.TrimSuffix(cfg.Issuer, "/realms/nava")
	if !strings.Contains(csp, "connect-src 'self' "+origin+";") {
		t.Errorf("CSP %q lacks connect-src for %s", csp, origin)
	}

	// An asset, when the bundle has one (the placeholder has none).
	if m := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindStringSubmatch(index); m != nil {
		res, _ := coreGet(t, m[1])
		if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("GET %s: %d, Cache-Control %q", m[1], res.StatusCode, res.Header.Get("Cache-Control"))
		}
	}
	// The API keeps its own 404, not the shell.
	res, body = coreGet(t, "/api/v1/unknown")
	if res.StatusCode == http.StatusOK || strings.Contains(body, "csp-nonce") {
		t.Errorf("/api/v1/unknown: %d %q", res.StatusCode, body)
	}
}

package consolebundle_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
)

const (
	issuer = "https://id.example.test:8443/realms/nava"
	// wantCSP is ADR-013 D4, character for character, with the issuer origin.
	wantCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
		"connect-src 'self' https://id.example.test:8443; form-action 'self' https://id.example.test:8443; " +
		"frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
	indexHTML = `<!doctype html><html><head><meta property="csp-nonce"></head><body>shell</body></html>`
)

func bundle() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                {Data: []byte(indexHTML)},
		"assets/index-4f3a9c1b.js":  {Data: []byte("console.log(1)")},
		"assets/index-4f3a9c1b.css": {Data: []byte("a{}")},
		"favicon.ico":               {Data: []byte("ico")},
	}
}

func handler(t *testing.T, fsys fstest.MapFS) http.Handler {
	t.Helper()
	h, err := consolebundle.Handler(fsys, consolebundle.Config{Issuer: issuer, BuildID: "abc123"})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return rec
}

func TestCSPIsExact(t *testing.T) {
	t.Parallel()
	got, err := consolebundle.CSP(issuer)
	if err != nil || got != wantCSP {
		t.Fatalf("CSP = %q, %v\nwant %q", got, err, wantCSP)
	}
}

// CI-C6: one assertion per directive group, so a change to any one fails by name.
func TestCSPDirectiveGroups(t *testing.T) {
	t.Parallel()
	csp, _ := consolebundle.CSP(issuer)
	has := map[string]string{
		"default-src deny":      "default-src 'none'",
		"script-src self only":  "script-src 'self';",
		"style-src self only":   "style-src 'self';",
		"img-src self and data": "img-src 'self' data:;",
		"font-src self":         "font-src 'self';",
		"connect-src issuer":    "connect-src 'self' https://id.example.test:8443;",
		"form-action issuer":    "form-action 'self' https://id.example.test:8443;",
		"frame-ancestors none":  "frame-ancestors 'none'",
		"base-uri none":         "base-uri 'none'",
		"object-src none":       "object-src 'none'",
	}
	for name, want := range has {
		if !strings.Contains(csp, want) {
			t.Errorf("%s: %q missing from %q", name, want, csp)
		}
	}
	for _, bad := range []string{"unsafe-inline", "unsafe-eval", "nonce-", "*", "http:", "https: "} {
		if strings.Contains(csp, bad) {
			t.Errorf("CSP must not contain %q: %q", bad, csp)
		}
	}
	if strings.Contains(csp, "/realms") {
		t.Errorf("only the issuer origin belongs in the CSP, got a path: %q", csp)
	}
}

func TestCSPRejectsBadIssuer(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"", "not a url", "ftp://x", "https://", "https://user:pw@id.test/realms/x", "javascript:alert(1)",
		"https://*.example.com/realms/nava", "https://x.test;/r", "https://a b.test/r", "https://x.test:80a/r", "https://x.test:/r", "https://-x.test/r", "https://x..test/r", "https://[::1/r", "https://x.test,evil.test/r"} {
		if _, err := consolebundle.CSP(in); err == nil {
			t.Errorf("CSP(%q) = nil error, want an error", in)
		}
	}
}

func TestEveryResponseCarriesSecurityHeaders(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	for _, target := range []string{"/", "/index.html", "/assets/index-4f3a9c1b.js", "/console/config.json", "/some/route", "/assets/gone-00000000.js", "/api/v1/x"} {
		rec := do(h, http.MethodGet, target)
		for k, want := range map[string]string{
			"Content-Security-Policy":    wantCSP,
			"X-Content-Type-Options":     "nosniff",
			"Referrer-Policy":            "no-referrer",
			"Cross-Origin-Opener-Policy": "same-origin",
		} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("%s %s = %q, want %q", target, k, got, want)
			}
		}
	}
}

func TestIndexIsNoCacheAndCarriesTheMeta(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	for _, target := range []string{"/", "/index.html", "/tickets/42"} {
		rec := do(h, http.MethodGet, target)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d, Cache-Control %q", target, rec.Code, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), `<meta property="csp-nonce">`) {
			t.Errorf("%s: no csp-nonce meta in %q", target, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type %q", target, ct)
		}
	}
}

func TestHashedAssetsAreImmutable(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	for target, ct := range map[string]string{"/assets/index-4f3a9c1b.js": "text/javascript", "/assets/index-4f3a9c1b.css": "text/css; charset=utf-8"} {
		rec := do(h, http.MethodGet, target)
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Errorf("%s Cache-Control = %q", target, got)
		}
		if rec.Header().Get("Content-Type") != ct {
			t.Errorf("%s Content-Type = %q, want %q", target, rec.Header().Get("Content-Type"), ct)
		}
	}
	// Vite's real hash shape: 8 base64url characters, which may include - and _.
	// A long unhashed name is not a hash and must not be cached for a year.
	fsys := bundle()
	for _, name := range []string{"assets/index-Dk3_aB-z.js", "assets/Inter-BxQ9c_Lw.woff2", "assets/my-component.js", "assets/my-componentname.js", "assets/index-4f3a9c1.js", "assets/index-4f3a9c1bd.js"} {
		fsys[name] = &fstest.MapFile{Data: []byte("x")}
	}
	h = handler(t, fsys)
	for name, want := range map[string]string{
		"/assets/index-Dk3_aB-z.js":    "public, max-age=31536000, immutable",
		"/assets/Inter-BxQ9c_Lw.woff2": "public, max-age=31536000, immutable",
		"/assets/my-component.js":      "no-cache",
		"/assets/my-componentname.js":  "no-cache",
		"/assets/index-4f3a9c1.js":     "no-cache",
		"/assets/index-4f3a9c1bd.js":   "no-cache",
	} {
		if got := do(h, http.MethodGet, name).Header().Get("Cache-Control"); got != want {
			t.Errorf("%s Cache-Control = %q, want %q", name, got, want)
		}
	}
	// An unhashed file must not be cached for a year.
	if got := do(h, http.MethodGet, "/favicon.ico").Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("favicon Cache-Control = %q, want no-cache", got)
	}
}

func TestConfigJSON(t *testing.T) {
	t.Parallel()
	rec := do(handler(t, bundle()), http.MethodGet, "/console/config.json")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"issuer": issuer, "client_id": "nava-web", "build_id": "abc123"}
	if len(got) != len(want) || got["issuer"] != want["issuer"] || got["client_id"] != want["client_id"] || got["build_id"] != want["build_id"] {
		t.Errorf("config = %v, want %v", got, want)
	}
}

func TestFallbackAndMissingFiles(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	if rec := do(h, http.MethodGet, "/tickets/42/edit"); rec.Code != 200 || rec.Body.String() != indexHTML {
		t.Errorf("deep route: %d %q", rec.Code, rec.Body.String())
	}
	// A gone chunk is a 404, not the shell: the router reloads once on it (T10).
	if rec := do(h, http.MethodGet, "/assets/old-deadbeef.js"); rec.Code != 404 {
		t.Errorf("missing chunk: %d", rec.Code)
	}
	// Traversal never leaves the bundle.
	for _, target := range []string{"/../go.mod", "/assets/../../go.mod", "/%2e%2e/go.mod"} {
		rec := do(h, http.MethodGet, target)
		if strings.Contains(rec.Body.String(), "module ") {
			t.Errorf("%s leaked a file", target)
		}
	}
}

func TestMethods(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	if rec := do(h, http.MethodHead, "/"); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if rec := do(h, m, "/"); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s: %d Allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

// The handler itself refuses reserved prefixes, as a second line behind the mount.
func TestReservedPrefixesAreNeverTheShell(t *testing.T) {
	t.Parallel()
	h := handler(t, bundle())
	for _, p := range []string{"/api/v1/unknown", "/api/", "/embed/v1/x.js", "/healthz", "/readyz", "/metrics"} {
		if !consolebundle.IsReserved(p) {
			t.Errorf("%s not reserved", p)
		}
		rec := do(h, http.MethodGet, p)
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "shell") {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Body.String())
		}
	}
	for _, p := range []string{"/", "/apix", "/embedded", "/console/config.json", "/tickets/api/x"} {
		if consolebundle.IsReserved(p) {
			t.Errorf("%s must not be reserved", p)
		}
	}
}

// A missing or malformed bundle is a start-up error, never an empty site.
func TestHandlerFailsWithoutAValidBundle(t *testing.T) {
	t.Parallel()
	cfg := consolebundle.Config{Issuer: issuer}
	cases := map[string]fstest.MapFS{
		"empty":         {},
		"no index":      {"assets/a-12345678.js": {Data: []byte("x")}},
		"no meta":       {"index.html": {Data: []byte("<html></html>")}},
		"meta w/ value": {"index.html": {Data: []byte(`<meta property="csp-nonce" content="x">`)}},
		// TICK-1379 (ADR-013 D5): the e2e canary build is never served.
		"canary route": {
			"index.html":               {Data: []byte(`<meta property="csp-nonce">`)},
			"assets/index-1234abcd.js": {Data: []byte(`const r="` + consolebundle.CanaryRouteMarker + `"`)},
		},
		// TICK-1453 (S57 review item 1): the drafts build is never served.
		"draft screens": {
			"index.html":                  {Data: []byte(`<meta property="csp-nonce">`)},
			"assets/drafts/a-1234abcd.js": {Data: []byte(`createElement("span",{"data-nava-draft":"x"})`)},
		},
	}
	for name, fsys := range cases {
		if _, err := consolebundle.Handler(fsys, cfg); err == nil {
			t.Errorf("%s: Handler = nil error", name)
		}
		if err := consolebundle.Check(fsys); err == nil {
			t.Errorf("%s: Check = nil error", name)
		}
	}
	if _, err := consolebundle.Handler(bundle(), consolebundle.Config{Issuer: "nope"}); err == nil {
		t.Error("bad issuer: Handler = nil error")
	}
}

// The bundle compiled into the binary must pass the same check the build runs.
func TestEmbeddedBundleIsValid(t *testing.T) {
	t.Parallel()
	if err := consolebundle.Check(consolebundle.Embedded()); err != nil {
		t.Fatal(err)
	}
	rec := do(func() http.Handler {
		h, err := consolebundle.Handler(consolebundle.Embedded(), consolebundle.Config{Issuer: issuer})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}(), http.MethodGet, "/")
	b, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || !strings.Contains(string(b), `<meta property="csp-nonce"`) {
		t.Errorf("embedded /: %d", rec.Code)
	}
}

func TestOriginLowercasesAndAcceptsLiterals(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://ID.Example.TEST/realms/nava": "https://id.example.test",
		"http://localhost:18081/realms/nava":  "http://localhost:18081",
		"http://127.0.0.1:8080/r":             "http://127.0.0.1:8080",
		"https://[::1]:8443/r":                "https://[::1]:8443",
		"https://[2001:DB8::1]/r":             "https://[2001:db8::1]",
	} {
		if got, err := consolebundle.Origin(in); err != nil || got != want {
			t.Errorf("Origin(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestOriginRejectsMoreBadHosts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 64)
	for _, in := range []string{
		"https://[1.2.3.4]/r", "https://[fe80::1%25eth0]/r", "https://" + long + ".test/r",
		"https://" + strings.Repeat("a.", 130) + "test/r",
		"https://x.test:/r", "https://x.test:99999x/r",
	} {
		if got, err := consolebundle.Origin(in); err == nil {
			t.Errorf("Origin(%q) = %q, want an error", in, got)
		}
	}
}

func TestContentTypes(t *testing.T) {
	t.Parallel()
	b := fstest.MapFS{"index.html": {Data: []byte(indexHTML)}}
	for name, want := range map[string]string{
		"a.mjs": "text/javascript", "a.json": "application/json", "a.map": "application/json", "a.svg": "image/svg+xml",
		"a.png": "image/png", "a.woff2": "font/woff2", "a.woff": "font/woff", "favicon.ico": "image/x-icon", "a.bin": "application/octet-stream",
	} {
		b[name] = &fstest.MapFile{Data: []byte("x")}
		if got := do(handler(t, b), http.MethodGet, "/"+name).Header().Get("Content-Type"); got != want {
			t.Errorf("%s Content-Type = %q, want %q", name, got, want)
		}
	}
}

// An index.html that is a directory has no bytes to serve: Check refuses it.
func TestHandlerRefusesUnreadableIndex(t *testing.T) {
	t.Parallel()
	if _, err := consolebundle.Handler(fstest.MapFS{"index.html/x": {Data: []byte("x")}}, consolebundle.Config{Issuer: issuer}); err == nil {
		t.Error("index.html as a directory: err = nil")
	}
}

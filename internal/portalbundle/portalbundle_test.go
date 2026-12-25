package portalbundle_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/portalbundle"
)

// wantCSP allows the page's own address and nothing else (ADR-017 D6).
const wantCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; worker-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

const indexHTML = `<!doctype html><html><head><meta property="csp-nonce" /></head><body>shell</body></html>`

func bundle() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                  {Data: []byte(indexHTML)},
		"assets/index-4f3a9c1b.js":    {Data: []byte("js")},
		"assets/index-4f3a9c1b.css":   {Data: []byte("css")},
		"assets/puzzle-4f3a9c1b.js":   {Data: []byte("worker")},
		"assets/inter-4f3a9c1b.woff2": {Data: []byte("font")},
		"assets/plain.bin":            {Data: []byte("bin")},
		"a.json":                      {Data: []byte("{}")},
		"a.svg":                       {Data: []byte("svg")},
		"a.png":                       {Data: []byte("png")},
	}
}

func do(t *testing.T, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := portalbundle.Handler(bundle())
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return rec
}

func TestHandlerServes(t *testing.T) {
	t.Parallel()
	const immutable = "public, max-age=31536000, immutable"
	for _, tc := range []struct {
		path, body, contentType, cache string
		status                         int
	}{
		{"/portal/", indexHTML, "text/html; charset=utf-8", "no-store", 200},
		{"/portal/index.html", indexHTML, "text/html; charset=utf-8", "no-store", 200},
		{"/portal/raise/incident", indexHTML, "text/html; charset=utf-8", "no-store", 200},
		{"/portal/tickets/incident/0198", indexHTML, "text/html; charset=utf-8", "no-store", 200},
		{"/portal/assets/index-4f3a9c1b.js", "js", "text/javascript", immutable, 200},
		{"/portal/assets/index-4f3a9c1b.css", "css", "text/css; charset=utf-8", immutable, 200},
		{"/portal/assets/puzzle-4f3a9c1b.js", "worker", "text/javascript", immutable, 200},
		{"/portal/assets/inter-4f3a9c1b.woff2", "font", "font/woff2", immutable, 200},
		{"/portal/assets/plain.bin", "bin", "application/octet-stream", "no-store", 200},
		{"/portal/assets/gone-4f3a9c1b.js", "", "", "", 404},
		{"/portal/assets", indexHTML, "text/html; charset=utf-8", "no-store", 200},
		{"/portal/a.json", "{}", "application/json", "no-store", 200},
		{"/portal/a.svg", "svg", "image/svg+xml", "no-store", 200},
		{"/portal/a.png", "png", "image/png", "no-store", 200},
		{"/elsewhere", "", "", "", 404},
	} {
		rec := do(t, http.MethodGet, tc.path)
		if rec.Code != tc.status {
			t.Errorf("GET %s = %d, want %d", tc.path, rec.Code, tc.status)
			continue
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != wantCSP {
			t.Errorf("GET %s: CSP = %q", tc.path, got)
		}
		for name, want := range map[string]string{
			"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cross-Origin-Opener-Policy": "same-origin",
		} {
			if got := rec.Header().Get(name); got != want {
				t.Errorf("GET %s: %s = %q, want %q", tc.path, name, got, want)
			}
		}
		if tc.status != 200 {
			continue
		}
		body, _ := io.ReadAll(rec.Body)
		if string(body) != tc.body || rec.Header().Get("Content-Type") != tc.contentType || rec.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("GET %s = %q, %q, %q", tc.path, body, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
	}
}

func TestHandlerMethods(t *testing.T) {
	t.Parallel()
	head := do(t, http.MethodHead, "/portal/")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") == "" {
		t.Errorf("HEAD = %d, %d bytes, length %q", head.Code, head.Body.Len(), head.Header().Get("Content-Length"))
	}
	post := do(t, http.MethodPost, "/portal/")
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d, Allow %q", post.Code, post.Header().Get("Allow"))
	}
}

// A missing or unsafe bundle is an error, never an empty site.
func TestHandlerRefusesABadBundle(t *testing.T) {
	t.Parallel()
	for name, fsys := range map[string]fstest.MapFS{
		"no index":      {},
		"no nonce meta": {"index.html": {Data: []byte("<html></html>")}},
	} {
		if _, err := portalbundle.Handler(fsys); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestEmbeddedServes(t *testing.T) {
	t.Parallel()
	if _, err := portalbundle.Handler(portalbundle.Embedded()); err != nil {
		t.Fatal(err)
	}
}

package embedbundle_test

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
)

const js100 = "export const v=1;"

func newHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := embedbundle.Handler(fstest.MapFS{
		"nava-records.1.0.0.js":         {Data: []byte(js100)},
		"nava-records.1.1.0-alpha.2.js": {Data: []byte("export const v=2;")},
		"README.md":                     {Data: []byte("not a bundle")},
		"nava-records.1.0.0.js.map":     {Data: []byte("{}")},
	})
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

func TestBundleHeaders(t *testing.T) {
	t.Parallel()
	rec := do(newHandler(t), http.MethodGet, "/embed/v1/nava-records.1.0.0.js")
	if rec.Code != 200 || rec.Body.String() != js100 {
		t.Fatalf("code %d body %q", rec.Code, rec.Body.String())
	}
	for k, want := range map[string]string{
		"Content-Type":                 "text/javascript",
		"Cache-Control":                "public, max-age=31536000, immutable",
		"Cross-Origin-Resource-Policy": "cross-origin",
		"Access-Control-Allow-Origin":  "*",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if c := rec.Header().Get("Access-Control-Allow-Credentials"); c != "" {
		t.Errorf("credentials header %q on a public file", c)
	}
}

func TestManifestHashEqualsServedBytes(t *testing.T) {
	t.Parallel()
	h := newHandler(t)
	rec := do(h, http.MethodGet, "/embed/v1/manifest.json")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("manifest: %d %v", rec.Code, rec.Header())
	}
	var m struct {
		Versions []embedbundle.Version `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Versions) != 2 || m.Versions[0].Version != "1.0.0" || m.Versions[1].Version != "1.1.0-alpha.2" {
		t.Fatalf("versions = %+v", m.Versions)
	}
	for _, v := range m.Versions {
		served, _ := io.ReadAll(do(h, http.MethodGet, "/embed/v1/"+v.File).Result().Body)
		sum := sha512.Sum384(served)
		if want := "sha384-" + base64.StdEncoding.EncodeToString(sum[:]); v.Integrity != want {
			t.Errorf("%s integrity %s, served bytes hash to %s", v.File, v.Integrity, want)
		}
	}
}

func TestEmptyBundleHasEmptyManifest(t *testing.T) {
	t.Parallel()
	h, err := embedbundle.Handler(fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	if got := do(h, http.MethodGet, "/embed/v1/manifest.json").Body.String(); got != `{"versions":[]}` {
		t.Fatalf("manifest = %q", got)
	}
}

func TestUnknownAndTraversalAre404(t *testing.T) {
	t.Parallel()
	h := newHandler(t)
	for _, p := range []string{
		"/embed/v1/nava-records.9.9.9.js",
		"/embed/v1/nava-records.1.0.0.js.map",
		"/embed/v1/README.md",
		"/embed/v1/",
		"/embed/v1/..",
		"/embed/v1/../nava-records.1.0.0.js",
		"/embed/v1/%2e%2e/nava-records.1.0.0.js",
		"/embed/v1/..%2fnava-records.1.0.0.js",
		"/embed/v1/%2E%2E%2F%2E%2E%2Fetc%2Fpasswd",
		"/embed/v1/sub/nava-records.1.0.0.js",
		"/embed/v1/nava-records.1.0.0.js/",
		"/embed/v1/nava-records..js",
		"/embed/v1/nava-records.../x.js",
		"/embed/v1/nava-records.1.0.0.js%00",
		"/embed/v1/nava-records.1.0.0.js\\",
	} {
		if rec := do(h, http.MethodGet, p); rec.Code != 404 {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestMethods(t *testing.T) {
	t.Parallel()
	h := newHandler(t)
	if rec := do(h, http.MethodHead, "/embed/v1/nava-records.1.0.0.js"); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD = %d, %d body bytes", rec.Code, rec.Body.Len())
	}
	if rec := do(h, http.MethodOptions, "/embed/v1/nava-records.1.0.0.js"); rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("OPTIONS = %d %v", rec.Code, rec.Header())
	}
	if rec := do(h, http.MethodPost, "/embed/v1/nava-records.1.0.0.js"); rec.Code != 405 {
		t.Errorf("POST = %d, want 405", rec.Code)
	}
}

// failFS fails ReadDir (dir) or ReadFile of the one bundle it lists (file).
type failFS struct{ dir, file bool }

func (f failFS) Open(name string) (fs.File, error) {
	if name == "." && f.dir || name != "." && f.file {
		return nil, errors.New("disk on fire")
	}
	return fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte("x")}}.Open(name)
}

func (f failFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if f.dir {
		return nil, errors.New("disk on fire")
	}
	return fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte("x")}}.ReadDir(name)
}

func TestHandlerReportsUnreadableBundle(t *testing.T) {
	t.Parallel()
	if _, err := embedbundle.Handler(failFS{dir: true}); err == nil {
		t.Error("ReadDir failure: no error")
	}
	if _, err := embedbundle.Handler(failFS{file: true}); err == nil {
		t.Error("ReadFile failure: no error")
	}
}

func TestV2ServedNextToV1(t *testing.T) {
	t.Parallel()
	const js2 = "export const v=2;"
	h, err := embedbundle.Handler(fstest.MapFS{
		"nava-records.1.0.0.js":        {Data: []byte(js100)},
		"nava-widget.2.0.0-alpha.1.js": {Data: []byte(js2)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(h, http.MethodGet, "/embed/v1/nava-records.1.0.0.js"); rec.Code != 200 || rec.Body.String() != js100 {
		t.Fatalf("v1 changed: %d %q", rec.Code, rec.Body.String())
	}
	rec := do(h, http.MethodGet, "/embed/v2/nava-widget.2.0.0-alpha.1.js")
	if rec.Code != 200 || rec.Body.String() != js2 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("v2 file: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	var m struct {
		Versions []embedbundle.Version `json:"versions"`
	}
	if err := json.Unmarshal(do(h, http.MethodGet, "/embed/v2/manifest.json").Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum384([]byte(js2))
	if len(m.Versions) != 1 || m.Versions[0].Integrity != "sha384-"+base64.StdEncoding.EncodeToString(sum[:]) {
		t.Fatalf("v2 manifest = %+v", m.Versions)
	}
	// A file never answers under the other major's path.
	for _, p := range []string{"/embed/v1/nava-widget.2.0.0-alpha.1.js", "/embed/v2/nava-records.1.0.0.js", "/embed/v2/../v1/nava-records.1.0.0.js"} {
		if rec := do(h, http.MethodGet, p); rec.Code != 404 {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
	if !embedbundle.Owns("/embed/v2/x") || !embedbundle.Owns("/embed/v1/x") || embedbundle.Owns("/embed/v3/x") {
		t.Error("Owns")
	}
}

func TestRouteIsOneFixedLabelPerMajor(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/embed/v1/nava-records.1.0.0.js": embedbundle.Prefix,
		"/embed/v1/anything/else":         embedbundle.Prefix,
		"/embed/v2/nava-widget.2.0.0.js":  embedbundle.PrefixV2,
		"/embed/v2/x/y/z":                 embedbundle.PrefixV2,
	} {
		if got := embedbundle.Route(path); got != want {
			t.Errorf("Route(%q) = %q, want %q", path, got, want)
		}
	}
}

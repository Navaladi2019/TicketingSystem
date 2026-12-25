package portal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// The page takes every read under /portal that is not one of the API's paths,
// and nothing else: a wrong method on an API path stays the API's to refuse.
func TestWithPage(t *testing.T) {
	t.Parallel()
	answer := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Served-By", name) })
	}
	spec := &openapi3.T{Paths: openapi3.NewPaths(
		openapi3.WithPath("/portal/config", &openapi3.PathItem{}),
		openapi3.WithPath("/portal/code", &openapi3.PathItem{}),
	)}
	h := withPage(answer("api"), answer("page"), spec)
	for _, tc := range []struct{ method, path, want string }{
		{http.MethodGet, "/portal", "page"},
		{http.MethodGet, "/portal/", "page"},
		{http.MethodHead, "/portal/", "page"},
		{http.MethodGet, "/portal/raise/incident", "page"},
		{http.MethodGet, "/portal/assets/a.js", "page"},
		{http.MethodGet, "/portal/config", "api"},
		{http.MethodGet, "/portal/code", "api"},
		{http.MethodPost, "/portal/raise", "api"},
		{http.MethodGet, "/portal/../api/v1/records", "api"},
		{http.MethodGet, "/api/v1/records", "api"},
		{http.MethodGet, "/portalx", "api"},
	} {
		r := httptest.NewRequestWithContext(context.Background(), tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		served := rec.Header().Get("Served-By")
		if tc.path == "/portal" {
			if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/portal/" {
				t.Errorf("GET /portal = %d to %q, want a redirect to /portal/", rec.Code, rec.Header().Get("Location"))
			}
			continue
		}
		if served != tc.want {
			t.Errorf("%s %s served by %q, want %q", tc.method, tc.path, served, tc.want)
		}
		// The access log names the route, never the path.
		if tc.want == "page" && r.Pattern != "GET /portal/" {
			t.Errorf("%s %s: pattern %q", tc.method, tc.path, r.Pattern)
		}
	}
	bare := answer("api")
	r := httptest.NewRecorder()
	withPage(bare, nil, spec).ServeHTTP(r, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/", nil))
	if got := r.Header().Get("Served-By"); got != "api" {
		t.Errorf("without a page: %q", got)
	}
}

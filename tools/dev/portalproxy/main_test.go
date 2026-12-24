package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxy(t *testing.T) {
	t.Parallel()
	echo := func(name string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, strings.Join([]string{name, r.Host, strings.Join(r.Header.Values("X-Real-IP"), "+"), r.Header.Get("X-Forwarded-For"), r.Header.Get("Origin")}, "|"))
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	h, err := newProxy(echo("portal"), echo("core"))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/portal": "portal", "/portal/config": "portal", "/portal/": "portal",
		"/": "core", "/api/v1/me": "core", "/portals": "core",
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		r.Host, r.RemoteAddr = "acme.portal.localhost:18083", "172.18.0.1:5000"
		r.Header["X-Real-Ip"] = []string{"203.0.113.9", "203.0.113.10"}
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		r.Header.Set("Origin", "http://acme.portal.localhost:18083")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Body.String(); got != want+"|acme.portal.localhost:18083|172.18.0.1||http://acme.portal.localhost:18083" {
			t.Errorf("%s = %q, want it at %s with the visitor's own address", path, got, want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/-/healthz", nil))
	if w.Code != http.StatusOK || w.Body.String() != "ok\n" {
		t.Errorf("healthz = %d %q, want the proxy's own answer", w.Code, w.Body)
	}
	for _, bad := range [][2]string{{"nava-portal", "http://nava-core"}, {"http://nava-portal", "nava-core"}} {
		if _, err := newProxy(bad[0], bad[1]); err == nil {
			t.Errorf("%v: a target without a scheme is accepted", bad)
		}
	}
}

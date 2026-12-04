package cors_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/cors"
)

func serve(t *testing.T, method, origin string, hdr map[string]string, status int) (*httptest.ResponseRecorder, *bool) {
	t.Helper()
	called := new(bool)
	h := cors.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*called = true
		w.WriteHeader(status)
	}))
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/me", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, called
}

func TestPreflightIsAnsweredWithoutCallingNext(t *testing.T) {
	t.Parallel()
	rec, called := serve(t, http.MethodOptions, "https://host.example", map[string]string{"Access-Control-Request-Method": "POST"}, 500)
	if *called || rec.Code != http.StatusNoContent {
		t.Fatalf("called=%v code=%d, want next not called and 204", *called, rec.Code)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":   "https://host.example",
		"Access-Control-Allow-Methods":  "GET, POST, PUT, PATCH, DELETE",
		"Access-Control-Allow-Headers":  "Authorization, Content-Type, Idempotency-Key, If-Match, Nava-SDK",
		"Access-Control-Max-Age":        "7200",
		"Access-Control-Expose-Headers": "ETag, Location, Retry-After",
		"Vary":                          "Origin",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if _, ok := rec.Header()["Access-Control-Allow-Credentials"]; ok {
		t.Error("Allow-Credentials set")
	}
}

func TestOptionsWithoutRequestMethodIsNotAPreflight(t *testing.T) {
	t.Parallel()
	rec, called := serve(t, http.MethodOptions, "https://h.example", nil, http.StatusMethodNotAllowed)
	if !*called || rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("called=%v code=%d", *called, rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Methods") != "" || rec.Header().Get("Access-Control-Allow-Origin") != "https://h.example" {
		t.Errorf("headers: %v", rec.Header())
	}
}

func TestNoOriginNoCORSHeaders(t *testing.T) {
	t.Parallel()
	rec, called := serve(t, http.MethodGet, "", nil, 200)
	if !*called {
		t.Fatal("next not called")
	}
	for k := range rec.Header() {
		if len(k) > 14 && k[:14] == "Access-Control" || k == "Vary" {
			t.Errorf("unexpected header %s", k)
		}
	}
	rec, _ = serve(t, http.MethodOptions, "", map[string]string{"Access-Control-Request-Method": "POST"}, 200)
	if rec.Code != 200 {
		t.Errorf("preflight without Origin = %d, want passed through", rec.Code)
	}
}

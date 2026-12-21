package apihttp_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestActionMux(t *testing.T) {
	t.Parallel()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	m := apihttp.NewActionMux(mux, reg)
	answer := func(what string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(what + " " + r.PathValue("id"))) }
	}
	m.HandleFunc("GET /things/{id}", answer("get"))
	m.HandleFunc("POST /things/{id}:approve", answer("approve"))
	m.HandleFunc("POST /things/{id}:reject", answer("reject"))
	m.HandleFunc("POST /jobs/{id}:run", answer("run"))
	for _, c := range []struct {
		method, path string
		status       int
		body, allow  string
	}{
		{http.MethodGet, "/things/7", 200, "get 7", ""},
		{http.MethodPost, "/things/7:approve", 200, "approve 7", ""},
		{http.MethodPost, "/things/a:b:reject", 200, "reject a:b", ""},
		{http.MethodPost, "/things/7:other", 404, "", ""},
		{http.MethodPost, "/things/7", 405, "", "GET, HEAD"},
		{http.MethodPost, "/jobs/7:run", 200, "run 7", ""},
		{http.MethodPost, "/jobs/7", 404, "", ""},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), c.method, c.path, nil))
		if rec.Code != c.status || rec.Header().Get("Allow") != c.allow || (c.body != "" && rec.Body.String() != c.body) {
			t.Errorf("%s %s = %d, Allow %q, %s", c.method, c.path, rec.Code, rec.Header().Get("Allow"), rec.Body)
		}
	}
}

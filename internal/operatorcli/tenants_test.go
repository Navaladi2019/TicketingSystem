package operatorcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	tenantA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	tenantB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	tenantC = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func fixedNow() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }

func sampleTenants() []map[string]any {
	return []map[string]any{
		{"id": tenantC, "display_name": nil, "state": "provisioning", "state_version": 1, "domains": []string{"half.example"}, "created_at": "2026-12-20T09:00:00Z"},
		{"id": tenantB, "display_name": "Beta", "state": "active", "state_version": 2, "domains": []string{"beta.example", "beta.test"}, "created_at": "2026-12-19T09:00:00Z"},
		{"id": tenantA, "display_name": "Acme", "state": "suspended", "state_version": 3, "domains": []string{"acme.example"}, "created_at": "2026-12-18T09:00:00Z"},
	}
}

// listFake serves the list and lookup routes from a fixed set, in pages.
type listFake struct {
	*httptest.Server
	mu      sync.Mutex
	queries []string
	auth    []string
	tenants []map[string]any
	status  int // when set, every call answers it as a problem
	code    string
}

func newListFake(t *testing.T, tenants []map[string]any) *listFake {
	t.Helper()
	f := &listFake{tenants: tenants}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/operator/tenants", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.queries = append(f.queries, r.URL.RawQuery)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if f.status != 0 {
			problemJSON(w, f.status, f.code, "refused")
			return
		}
		q := r.URL.Query()
		limit := 50
		if v := q.Get("limit"); v != "" {
			_, _ = fmt.Sscan(v, &limit)
		}
		start := 0
		if a := q.Get("after"); a != "" {
			start = len(f.tenants)
			for i, tn := range f.tenants {
				if tn["id"] == a {
					start = i + 1
				}
			}
		}
		var page []map[string]any
		for _, tn := range f.tenants[start:] {
			if s := q.Get("state"); s != "" && tn["state"] != s {
				continue
			}
			if d := q.Get("domain"); d != "" && !strings.Contains(fmt.Sprint(tn["domains"]), d) {
				continue
			}
			page = append(page, tn)
		}
		out := map[string]any{}
		if len(page) > limit {
			page = page[:limit]
			out["next_after"] = page[limit-1]["id"]
		}
		if page == nil {
			page = []map[string]any{}
		}
		out["tenants"] = page
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /api/v1/operator/tenants/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if f.status != 0 {
			problemJSON(w, f.status, f.code, "refused")
			return
		}
		for _, tn := range f.tenants {
			if tn["id"] == r.PathValue("id") {
				w.Header().Set("ETag", `"1"`)
				_ = json.NewEncoder(w).Encode(tn)
				return
			}
		}
		problemJSON(w, http.StatusNotFound, "not_found", "Not found")
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func runList(t *testing.T, f *listFake, env map[string]string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	e := Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return env[k] },
		Term:   &fakeTerm{}, HTTP: testDoer(t), Now: fixedNow,
	}
	full := append(append([]string{}, args[:2]...), "--api-url", f.URL)
	full = append(full, args[2:]...)
	code := Run(context.Background(), full, e)
	return result{code, out.String(), errb.String()}
}

func tokenEnv1() map[string]string { return map[string]string{"NAVA_OPERATOR_TOKEN": testToken} }

func TestTenantListTable(t *testing.T) {
	f := newListFake(t, sampleTenants())
	r := runList(t, f, tokenEnv1(), "tenant", "list")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"ID", "NAME", "STATE", "DOMAINS", "CREATED", tenantA, "Acme", "suspended", "beta.example,beta.test", "2026-12-19 09:00", "provisioning (3h)"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("table lacks %q:\n%s", want, r.stdout)
		}
	}
	// Newest first, as the server sent them.
	if strings.Index(r.stdout, tenantC) > strings.Index(r.stdout, tenantA) {
		t.Errorf("order changed:\n%s", r.stdout)
	}
	if got := f.auth[0]; got != "Bearer "+testToken {
		t.Errorf("Authorization = %q", got)
	}
	if strings.Contains(r.stdout+r.stderr, testToken) {
		t.Error("the token is printed")
	}
}

func TestTenantListFilters(t *testing.T) {
	f := newListFake(t, sampleTenants())
	r := runList(t, f, tokenEnv1(), "tenant", "list", "--state", "provisioning", "--domain", "Half.Example", "--limit", "7")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	q := f.queries[0]
	for _, want := range []string{"state=provisioning", "domain=Half.Example", "limit=7"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q lacks %q", q, want)
		}
	}
	if strings.Contains(r.stdout, tenantA) {
		t.Errorf("a filtered-out tenant is shown:\n%s", r.stdout)
	}
}

func TestTenantListPagingAll(t *testing.T) {
	f := newListFake(t, sampleTenants())
	r := runList(t, f, tokenEnv1(), "tenant", "list", "--all", "--limit", "1", "--output", "json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if len(f.queries) != 3 {
		t.Fatalf("calls = %v, want 3 pages", f.queries)
	}
	var out struct {
		Tenants   []map[string]any `json:"tenants"`
		NextAfter string           `json:"next_after"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, r.stdout)
	}
	if len(out.Tenants) != 3 || out.NextAfter != "" || out.Tenants[0]["id"] != tenantC || out.Tenants[2]["id"] != tenantA {
		t.Errorf("merged = %+v", out)
	}
	// Without --all one page and a hint.
	f2 := newListFake(t, sampleTenants())
	r = runList(t, f2, tokenEnv1(), "tenant", "list", "--limit", "1")
	if len(f2.queries) != 1 || !strings.Contains(r.stderr, "--all") {
		t.Errorf("one page expected with a hint: %v %q", f2.queries, r.stderr)
	}
}

func TestTenantListEmptyAndJSON(t *testing.T) {
	f := newListFake(t, sampleTenants())
	r := runList(t, f, tokenEnv1(), "tenant", "list", "--domain", "nobody.example")
	if r.code != ExitOK || !strings.Contains(r.stdout, "No tenants.") {
		t.Errorf("empty: %d %q", r.code, r.stdout)
	}
	r = runList(t, f, tokenEnv1(), "tenant", "list", "--output", "json")
	var out struct {
		Tenants []tenantSummary `json:"tenants"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || len(out.Tenants) != 3 || out.Tenants[0].DisplayName != nil || out.Tenants[1].StateVersion != 2 {
		t.Errorf("json = %v %s", err, r.stdout)
	}
}

func TestTenantListControlCharactersInNames(t *testing.T) {
	ts := sampleTenants()
	evil := "Evil\x1b[31mRED\x07\u202e\r\nfake row"
	ts[0]["display_name"] = evil
	ts[0]["domains"] = []string{"a\x1b[2Jb.example"}
	f := newListFake(t, ts)
	r := runList(t, f, tokenEnv1(), "tenant", "list")
	if r.code != ExitOK {
		t.Fatal(r.stderr)
	}
	for _, bad := range []string{"\x1b", "\x07", "\u202e", "\r"} {
		if strings.Contains(r.stdout, bad) {
			t.Errorf("table carries %q:\n%q", bad, r.stdout)
		}
	}
	if strings.Count(r.stdout, "\n") != 4 { // header and three rows: the name cannot add a line
		t.Errorf("a name added a line:\n%q", r.stdout)
	}
	// JSON is the server's data, unchanged.
	r = runList(t, f, tokenEnv1(), "tenant", "list", "--output", "json")
	var out tenantPage
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Tenants[0].DisplayName == nil || *out.Tenants[0].DisplayName != evil {
		t.Errorf("json changed the name: %v %q", err, r.stdout)
	}
}

func TestTenantShow(t *testing.T) {
	f := newListFake(t, sampleTenants())
	r := runList(t, f, tokenEnv1(), "tenant", "show", tenantB)
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{tenantB, "Beta", "active", "beta.example,beta.test", "state version:  2"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("show lacks %q:\n%s", want, r.stdout)
		}
	}
	r = runList(t, f, tokenEnv1(), "tenant", "show", tenantC, "--output", "json")
	var got tenantSummary
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got.ID != tenantC || got.State != "provisioning" {
		t.Errorf("json = %v %s", err, r.stdout)
	}
	// The age of a half-finished tenant is shown here too.
	r = runList(t, f, tokenEnv1(), "tenant", "show", tenantC)
	if !strings.Contains(r.stdout, "provisioning (3h)") {
		t.Errorf("no age:\n%s", r.stdout)
	}
}

func TestTenantListAndShowErrors(t *testing.T) {
	f := newListFake(t, sampleTenants())
	cases := []struct {
		name string
		args []string
		want int
		msg  string
	}{
		{"bad state", []string{"tenant", "list", "--state", "gone"}, ExitUsage, "--state must be"},
		{"limit 0", []string{"tenant", "list", "--limit", "0"}, ExitUsage, "--limit must be"},
		{"limit 201", []string{"tenant", "list", "--limit", "201"}, ExitUsage, "--limit must be"},
		{"limit text", []string{"tenant", "list", "--limit", "many"}, ExitUsage, "invalid flag"},
		{"extra argument", []string{"tenant", "list", "x"}, ExitUsage, "unexpected argument"},
		{"show no id", []string{"tenant", "show"}, ExitUsage, "needs a tenant id"},
		{"show bad id", []string{"tenant", "show", "not-a-uuid"}, ExitUsage, "must be a UUID"},
		{"show unknown", []string{"tenant", "show", "dddddddd-dddd-4ddd-8ddd-dddddddddddd"}, ExitRefused, "HTTP 404"},
		{"bad output", []string{"tenant", "list", "--output", "xml"}, ExitUsage, "--output must be"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runList(t, f, tokenEnv1(), c.args...)
			if r.code != c.want || !strings.Contains(r.stderr, c.msg) {
				t.Errorf("exit %d, stderr %q; want %d with %q", r.code, r.stderr, c.want, c.msg)
			}
		})
	}
}

func TestTenantReadServerRefusals(t *testing.T) {
	for _, c := range []struct {
		status int
		code   string
		exit   int
		msg    string
	}{
		{400, "validation_failed", ExitRefused, "HTTP 400"},
		{400, "invalid_cursor", ExitRefused, "names no tenant"},
		{401, "invalid_token", ExitRefused, "Sign in again"},
		{403, "forbidden", ExitRefused, "nava-operator role"},
		{404, "not_found", ExitRefused, "No tenant has this id"},
		{429, "rate_limited", ExitRetry, "Too many requests"},
		{500, "internal_error", ExitRetry, "run it again"},
		{501, "not_implemented", ExitRefused, "nava-onboard address"},
	} {
		t.Run(fmt.Sprint(c.status, c.code), func(t *testing.T) {
			f := newListFake(t, nil)
			f.status, f.code = c.status, c.code
			for _, args := range [][]string{{"tenant", "list"}, {"tenant", "show", tenantA}} {
				r := runList(t, f, tokenEnv1(), args...)
				if r.code != c.exit || !strings.Contains(r.stderr, c.msg) {
					t.Errorf("%v: exit %d, stderr %q", args, r.code, r.stderr)
				}
				if r.stdout != "" {
					t.Errorf("%v: stdout %q", args, r.stdout)
				}
			}
			r := runList(t, f, tokenEnv1(), "tenant", "list", "--output", "json")
			var j map[string]any
			if err := json.Unmarshal([]byte(r.stdout), &j); err != nil || int(j["http_status"].(float64)) != c.status || int(j["exit_code"].(float64)) != c.exit {
				t.Errorf("json error = %v %q", err, r.stdout)
			}
		})
	}
}

func TestTenantListNetworkError(t *testing.T) {
	f := newListFake(t, nil)
	f.Close()
	r := runList(t, f, tokenEnv1(), "tenant", "list")
	if r.code != ExitRetry || !strings.Contains(r.stderr, "cannot reach") {
		t.Errorf("exit %d: %q", r.code, r.stderr)
	}
}

func TestTenantListSignsIn(t *testing.T) {
	s := newFake(t)
	l := newListFake(t, sampleTenants())
	env := baseEnv()
	var out, errb bytes.Buffer
	e := Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return env[k] }, Term: &fakeTerm{}, HTTP: testDoer(t), Now: fixedNow}
	code := Run(context.Background(), []string{"tenant", "list", "--api-url", l.URL, "--issuer-url", s.URL + "/realms/nava", "--username", "operator@nava.test"}, e)
	if code != ExitOK || s.tokenCalls.Load() != 1 || l.auth[0] != "Bearer "+testToken {
		t.Errorf("exit %d, sign-ins %d, auth %v, stderr %s", code, s.tokenCalls.Load(), l.auth, errb.String())
	}
	if strings.Contains(out.String()+errb.String(), testPassword) {
		t.Error("the password is printed")
	}
	// A refused sign-in is exit 1 and never reaches the API.
	env[passwordEnv] = "wrong"
	l.auth = nil
	out.Reset()
	errb.Reset()
	code = Run(context.Background(), []string{"tenant", "show", tenantA, "--api-url", l.URL, "--issuer-url", s.URL + "/realms/nava", "--username", "x"}, e)
	if code != ExitRefused || len(l.auth) != 0 || !strings.Contains(errb.String(), "sign-in refused") {
		t.Errorf("exit %d, auth %v, %q", code, l.auth, errb.String())
	}
}

func TestTenantUsageMentionsNewCommands(t *testing.T) {
	r := run(t, nil, nil, "", "tenant", "frobnicate")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "tenant create|list|show") || !strings.Contains(r.stderr, "tenant list") {
		t.Errorf("exit %d: %q", r.code, r.stderr)
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{30 * time.Second: "under 1m", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 47 * time.Hour: "47h", 49 * time.Hour: "2d"} {
		if got := age(d); got != want {
			t.Errorf("age(%v) = %q, want %q", d, got, want)
		}
	}
	_ = io.Discard
}

func TestTenantReadCommandEdgeCases(t *testing.T) {
	f := newListFake(t, sampleTenants())
	// --help prints the usage and succeeds, for both commands.
	for _, args := range [][]string{{"tenant", "list", "--help"}, {"tenant", "show", "--help"}} {
		var out, errb bytes.Buffer
		e := Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Getenv: func(string) string { return "" }, Term: &fakeTerm{}, HTTP: testDoer(t)}
		if code := Run(context.Background(), args, e); code != ExitOK || !strings.Contains(errb.String(), "tenant list") {
			t.Errorf("%v: exit %d %q", args, code, errb.String())
		}
	}
	// A missing --api-url, and a missing --issuer-url when there is no token.
	var errb bytes.Buffer
	e := Env{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: &errb, Getenv: func(string) string { return "" }, Term: &fakeTerm{}, HTTP: testDoer(t)}
	if code := Run(context.Background(), []string{"tenant", "list"}, e); code != ExitUsage || !strings.Contains(errb.String(), "--api-url is required") {
		t.Errorf("no api url: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := Run(context.Background(), []string{"tenant", "show", tenantA, "--api-url", f.URL}, e); code != ExitUsage || !strings.Contains(errb.String(), "--issuer-url is required") {
		t.Errorf("no issuer url: %d %q", code, errb.String())
	}
	// Two ids.
	r := runList(t, f, tokenEnv1(), "tenant", "show", tenantA, tenantB)
	if r.code != ExitUsage || !strings.Contains(r.stderr, "one tenant id") {
		t.Errorf("two ids: %d %q", r.code, r.stderr)
	}
	// A bad flag.
	r = runList(t, f, tokenEnv1(), "tenant", "show", "--nope")
	if r.code != ExitUsage {
		t.Errorf("bad flag: %d %q", r.code, r.stderr)
	}
}

func TestTenantReadServerOddities(t *testing.T) {
	serve := func(h http.HandlerFunc) *listFake {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return &listFake{Server: s}
	}
	// A redirect is refused, never followed.
	f := serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/x", http.StatusFound)
	})
	if r := runList(t, f, tokenEnv1(), "tenant", "list"); r.code != ExitRefused || !strings.Contains(r.stderr, "redirect") {
		t.Errorf("redirect: %d %q", r.code, r.stderr)
	}
	// A 200 with an unreadable body.
	f = serve(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "not json") })
	if r := runList(t, f, tokenEnv1(), "tenant", "list"); r.code != ExitRetry || !strings.Contains(r.stderr, "unreadable") {
		t.Errorf("unreadable: %d %q", r.code, r.stderr)
	}
	// A next_after that is not an id stops --all.
	f = serve(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"tenants":[],"next_after":"zzz"}`)
	})
	if r := runList(t, f, tokenEnv1(), "tenant", "list", "--all"); r.code != ExitRefused || !strings.Contains(r.stderr, "not an id") {
		t.Errorf("bad marker: %d %q", r.code, r.stderr)
	}
	// A server that never ends its pages: stopped at the cap.
	f = serve(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"tenants":[],"next_after":"`+tenantA+`"}`)
	})
	if r := runList(t, f, tokenEnv1(), "tenant", "list", "--all"); r.code != ExitRefused || !strings.Contains(r.stderr, "stopped") {
		t.Errorf("endless pages: %d %q", r.code, r.stderr)
	}
	// A 200 with an unreadable body on show; a non-JSON error body.
	f = serve(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "<html>")
	})
	if r := runList(t, f, tokenEnv1(), "tenant", "show", tenantA); r.code != ExitRetry {
		t.Errorf("502: %d %q", r.code, r.stderr)
	}
	// A 429 shows when to try again.
	f = serve(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		problemJSON(w, http.StatusTooManyRequests, "rate_limited", "Too many requests")
	})
	if r := runList(t, f, tokenEnv1(), "tenant", "list"); r.code != ExitRetry || !strings.Contains(r.stderr, "Retry-After: 30") {
		t.Errorf("429: %d %q", r.code, r.stderr)
	}
	// Dates that are not times are shown as sent, with no age.
	ts := sampleTenants()
	ts[0]["created_at"] = "yesterday"
	lf := newListFake(t, ts)
	if r := runList(t, lf, tokenEnv1(), "tenant", "list"); r.code != ExitOK || !strings.Contains(r.stdout, "yesterday") || strings.Contains(r.stdout, "provisioning (") {
		t.Errorf("odd date: %d %q", r.code, r.stdout)
	}
	// An empty name and no domains show a dash.
	ts = sampleTenants()
	ts[1]["display_name"], ts[1]["domains"] = "", []string{}
	lf = newListFake(t, ts)
	if r := runList(t, lf, tokenEnv1(), "tenant", "show", tenantB); !strings.Contains(r.stdout, "name:") || strings.Count(r.stdout, "  -\n") != 2 {
		t.Errorf("dash: %q", r.stdout)
	}
}

// The one-time code and the password are hidden in every command's output,
// including list and show, which sign in without create's secrets list.
func TestListAndShowNeverPrintTheCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"`+testToken+`"}`)
	})
	echo := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"urn:nava:problem:bad_request","title":"echo `+testTOTP+` and `+testPassword+`","status":400,"code":"bad_request","detail":"echo `+testTOTP+` and `+testPassword+`","instance":"urn:nava:request:r"}`)
	}
	mux.HandleFunc("GET /api/v1/operator/tenants", echo)
	mux.HandleFunc("GET /api/v1/operator/tenants/{id}", echo)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for _, args := range [][]string{{"tenant", "list"}, {"tenant", "show", tenantA}} {
		r := run(t, baseEnv(), nil, "", append(args, "--api-url", srv.URL, "--issuer-url", srv.URL+"/realms/nava", "--username", "o")...)
		if r.code == ExitOK {
			t.Fatalf("%v: expected the echoing server to fail", args)
		}
		noSecrets(t, r)
	}
}

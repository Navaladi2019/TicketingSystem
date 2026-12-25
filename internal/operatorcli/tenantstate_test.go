package operatorcli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// stateFake serves GET tenant (with an ETag), PUT state and GET audit for one
// tenant, and records what the command sent.
type stateFake struct {
	*httptest.Server
	mu      sync.Mutex
	tenant  map[string]any
	puts    []string // bodies
	ifMatch []string
	auth    []string
	audit   []map[string]any
	putCode int      // when set, PUT answers this as a problem
	putProb string   // its code
	posts   []string // bodies of POST abandon; putCode and putProb refuse it too
	queries []string
}

func newStateFake(t *testing.T, state string, domains []string) *stateFake {
	t.Helper()
	f := &stateFake{tenant: map[string]any{
		"id": tenantA, "display_name": "Acme", "state": state, "state_version": 2, "domains": domains, "created_at": "2026-12-18T09:00:00Z",
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/operator/tenants/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if r.PathValue("id") != tenantA {
			problemJSON(w, http.StatusNotFound, "not_found", "Not found")
			return
		}
		w.Header().Set("ETag", `"2"`)
		_ = json.NewEncoder(w).Encode(f.tenant)
	})
	mux.HandleFunc("PUT /api/v1/operator/tenants/{id}/state", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		f.puts = append(f.puts, string(b))
		f.ifMatch = append(f.ifMatch, r.Header.Get("If-Match"))
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if f.putCode != 0 {
			problemJSON(w, f.putCode, f.putProb, "refused", "/confirm_domain")
			return
		}
		var in struct{ State string }
		_ = json.Unmarshal(b, &in)
		w.Header().Set("ETag", `"3"`)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": tenantA, "state": in.State, "state_version": 3})
	})
	mux.HandleFunc("POST /api/v1/operator/tenants/{id}/abandon", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		f.posts = append(f.posts, string(b))
		if f.putCode != 0 {
			problemJSON(w, f.putCode, f.putProb, "refused", "/confirm_domain")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": tenantA, "state": "abandoned", "state_version": 2})
	})
	mux.HandleFunc("GET /api/v1/operator/tenants/{id}/audit", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.queries = append(f.queries, r.URL.RawQuery)
		if f.putCode != 0 {
			problemJSON(w, f.putCode, f.putProb, "refused")
			return
		}
		entries, next := f.audit, ""
		if r.URL.Query().Get("limit") == "1" {
			start := 0
			if a := r.URL.Query().Get("after"); a != "" {
				for i, e := range f.audit {
					if e["id"] == a {
						start = i + 1
					}
				}
			}
			entries = f.audit[start : start+1]
			if start+1 < len(f.audit) {
				next = f.audit[start]["id"].(string)
			}
		}
		out := map[string]any{"entries": entries}
		if next != "" {
			out["next_after"] = next
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func sampleAudit() []map[string]any {
	return []map[string]any{
		{"id": "00000000-0000-4000-8000-000000000003", "occurred_at": "2026-12-20T11:00:00Z", "action": "state_change", "actor": "operator:op-2", "before_state": "suspended", "after_state": "active", "reason_code": "payment_received"},
		{"id": "00000000-0000-4000-8000-000000000002", "occurred_at": "2026-12-20T10:00:00Z", "action": "state_change", "actor": "operator:op-1", "before_state": "active", "after_state": "suspended", "reason_code": "nonpayment", "reference": "TICK-9"},
		{"id": "00000000-0000-4000-8000-000000000001", "occurred_at": "2026-12-18T09:00:00Z", "action": "create", "actor": "onboarding", "after_state": "provisioning"},
	}
}

func runState(t *testing.T, f *stateFake, env map[string]string, term *fakeTerm, stdin string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	if term == nil {
		term = &fakeTerm{}
	}
	e := Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return env[k] },
		Term:   term, HTTP: testDoer(t), Now: fixedNow,
	}
	full := append(append([]string{}, args[:2]...), "--api-url", f.URL)
	full = append(full, args[2:]...)
	code := Run(context.Background(), full, e)
	return result{code, out.String(), errb.String()}
}

func TestSuspendWithTerminalAsksForTheDomain(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.example", "acme.test"})
	r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "acme.test\n", "tenant", "suspend", tenantA, "--reason", "nonpayment", "--reference", "TICK-9")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s%s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{"Acme", "active", "acme.example,acme.test"} {
		if !strings.Contains(r.stdout+r.stderr, want) {
			t.Errorf("the tenant is not shown (%q):\n%s%s", want, r.stdout, r.stderr)
		}
	}
	if !strings.Contains(r.stderr, "email domain") {
		t.Errorf("no question about the domain: %q", r.stderr)
	}
	if len(f.puts) != 1 || f.ifMatch[0] != `"2"` {
		t.Fatalf("puts = %v, If-Match %v", f.puts, f.ifMatch)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(f.puts[0]), &sent)
	if sent["state"] != "suspended" || sent["confirm_domain"] != "acme.test" || sent["reason_code"] != "nonpayment" || sent["reference"] != "TICK-9" || len(sent) != 4 {
		t.Errorf("sent = %v", sent)
	}
	if !strings.Contains(r.stdout, "suspended") {
		t.Errorf("no result line: %q", r.stdout)
	}
	if strings.Contains(r.stdout+r.stderr, testToken) {
		t.Error("the token is printed")
	}
}

func TestSuspendWithNoTerminalNeedsConfirmDomain(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "security")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "--confirm-domain") || len(f.puts) != 0 {
		t.Fatalf("exit %d, puts %v: %s", r.code, f.puts, r.stderr)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "security", "--confirm-domain", "Acme.Test")
	if r.code != ExitOK || len(f.puts) != 1 || !strings.Contains(f.puts[0], `"confirm_domain":"Acme.Test"`) {
		t.Fatalf("exit %d, puts %v: %s", r.code, f.puts, r.stderr)
	}
}

func TestSuspendTenantWithNoDomainAsksForItsID(t *testing.T) {
	f := newStateFake(t, "active", []string{})
	r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, tenantA+"\n", "tenant", "suspend", tenantA, "--reason", "other")
	if r.code != ExitOK || !strings.Contains(r.stderr, "tenant id") || !strings.Contains(f.puts[0], `"confirm_domain":"`+tenantA+`"`) {
		t.Fatalf("exit %d: %s | %v", r.code, r.stderr, f.puts)
	}
}

func TestSuspendUsageErrors(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"no id", []string{"tenant", "suspend", "--reason", "other"}, "tenant id"},
		{"id not a uuid", []string{"tenant", "suspend", "nope", "--reason", "other"}, "UUID"},
		{"two ids", []string{"tenant", "suspend", tenantA, tenantB, "--reason", "other"}, "one tenant id"},
		{"no reason", []string{"tenant", "suspend", tenantA}, "--reason"},
		{"reactivate reason", []string{"tenant", "suspend", tenantA, "--reason", "payment_received"}, "--reason"},
		{"bad reference", []string{"tenant", "suspend", tenantA, "--reason", "other", "--reference", "has space"}, "--reference"},
		{"long reference", []string{"tenant", "suspend", tenantA, "--reason", "other", "--reference", strings.Repeat("a", 65)}, "--reference"},
		{"bad output", []string{"tenant", "suspend", tenantA, "--reason", "other", "--output", "xml"}, "--output"},
		{"yes does not belong", []string{"tenant", "suspend", tenantA, "--reason", "other", "--yes"}, "invalid flag"},
	} {
		r := runState(t, f, tokenEnv1(), nil, "", c.args...)
		if r.code != ExitUsage || !strings.Contains(r.stderr, c.want) {
			t.Errorf("%s: exit %d: %s", c.name, r.code, r.stderr)
		}
	}
	if len(f.puts) != 0 {
		t.Errorf("a usage error sent a change: %v", f.puts)
	}
}

func TestSuspendWrongDomainTypedIsRefused(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	f.putCode, f.putProb = http.StatusUnprocessableEntity, "invalid_tenant_state_change"
	r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "beta.test\n", "tenant", "suspend", tenantA, "--reason", "other")
	if r.code != ExitRefused || !strings.Contains(r.stderr, "/confirm_domain") || !strings.Contains(r.stderr, "domain") {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
}

func TestStateErrors(t *testing.T) {
	for _, c := range []struct {
		name         string
		status       int
		code         string
		wantExit     int
		wantInStderr string
	}{
		{"someone else changed it", 412, "version_conflict", ExitRefused, "someone else changed this tenant"},
		{"still provisioning", 409, "tenant_provisioning", ExitRefused, "still being set up"},
		{"not an operator", 403, "forbidden", ExitRefused, "nava-operator role"},
		{"no token", 401, "invalid_token", ExitRefused, "Sign in again"},
		{"wrong address", 501, "not_implemented", ExitRefused, "nava-onboard address"},
		{"server error", 500, "internal_error", ExitRetry, "tenant history"},
		{"rate limited", 429, "rate_limited", ExitRetry, "tenant history"},
	} {
		f := newStateFake(t, "active", []string{"acme.test"})
		f.putCode, f.putProb = c.status, c.code
		r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test")
		if r.code != c.wantExit || !strings.Contains(strings.ToLower(r.stderr), strings.ToLower(c.wantInStderr)) {
			t.Errorf("%s: exit %d (want %d): %s", c.name, r.code, c.wantExit, r.stderr)
		}
	}
}

func TestStateErrorsInJSON(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	f.putCode, f.putProb = 412, "version_conflict"
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json")
	var out map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, r.stdout)
	}
	if out["result"] != "refused" || out["code"] != "version_conflict" || out["http_status"] != float64(412) || out["exit_code"] != float64(1) {
		t.Errorf("out = %v", out)
	}
}

func TestSuspendJSONSuccess(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json")
	var out map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || r.code != ExitOK {
		t.Fatalf("exit %d, %v: %s", r.code, err, r.stdout)
	}
	if out["result"] != "suspended" || out["tenant_id"] != tenantA || out["state"] != "suspended" || out["state_version"] != float64(3) {
		t.Errorf("out = %v", out)
	}
}

func TestSuspendAlreadySuspendedDoesNothing(t *testing.T) {
	f := newStateFake(t, "suspended", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test")
	if r.code != ExitOK || len(f.puts) != 0 || !strings.Contains(r.stdout, "already suspended") {
		t.Fatalf("exit %d, puts %v: %s%s", r.code, f.puts, r.stdout, r.stderr)
	}
}

func TestSuspendUnknownTenant(t *testing.T) {
	f := newStateFake(t, "active", nil)
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantB, "--reason", "other", "--confirm-domain", "x.test")
	if r.code != ExitRefused || !strings.Contains(r.stderr, "No tenant has this id") || len(f.puts) != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
}

func TestReactivateWarnsAndAsksYesOrNo(t *testing.T) {
	const warning = "Timers and deadlines kept running. Overdue steps will all fire now."
	f := newStateFake(t, "suspended", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "no\n", "tenant", "reactivate", tenantA, "--reason", "payment_received")
	if r.code != ExitRefused || len(f.puts) != 0 || !strings.Contains(r.stdout+r.stderr, warning) {
		t.Fatalf("a no: exit %d, puts %v: %s%s", r.code, f.puts, r.stdout, r.stderr)
	}
	for _, answer := range []string{"yes\n", "y\n", "YES\n"} {
		f = newStateFake(t, "suspended", []string{"acme.test"})
		r = runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, answer, "tenant", "reactivate", tenantA, "--reason", "incident_resolved", "--reference", "INC-4")
		if r.code != ExitOK || len(f.puts) != 1 || f.ifMatch[0] != `"2"` {
			t.Fatalf("%q: exit %d, puts %v: %s%s", answer, r.code, f.puts, r.stdout, r.stderr)
		}
		var sent map[string]any
		_ = json.Unmarshal([]byte(f.puts[0]), &sent)
		if sent["state"] != "active" || sent["reason_code"] != "incident_resolved" || sent["reference"] != "INC-4" || len(sent) != 3 {
			t.Errorf("sent = %v", sent)
		}
	}
	// An empty answer is a no.
	f = newStateFake(t, "suspended", nil)
	r = runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "\n", "tenant", "reactivate", tenantA, "--reason", "other")
	if r.code != ExitRefused || len(f.puts) != 0 {
		t.Errorf("empty answer: exit %d, puts %v", r.code, f.puts)
	}
}

func TestReactivateWithNoTerminalNeedsYes(t *testing.T) {
	f := newStateFake(t, "suspended", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "reactivate", tenantA, "--reason", "other")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "--yes") || len(f.puts) != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "reactivate", tenantA, "--reason", "other", "--yes")
	if r.code != ExitOK || len(f.puts) != 1 || !strings.Contains(r.stdout+r.stderr, "Overdue steps will all fire now.") {
		t.Fatalf("exit %d, puts %v: %s%s", r.code, f.puts, r.stdout, r.stderr)
	}
}

func TestReactivateUsageAndAlreadyActive(t *testing.T) {
	f := newStateFake(t, "active", nil)
	for _, args := range [][]string{
		{"tenant", "reactivate", tenantA},
		{"tenant", "reactivate", tenantA, "--reason", "nonpayment"},
		{"tenant", "reactivate", tenantA, "--reason", "other", "--confirm-domain", "x.test"},
	} {
		if r := runState(t, f, tokenEnv1(), nil, "", args...); r.code != ExitUsage {
			t.Errorf("%v: exit %d: %s", args, r.code, r.stderr)
		}
	}
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "reactivate", tenantA, "--reason", "other", "--yes")
	if r.code != ExitOK || len(f.puts) != 0 || !strings.Contains(r.stdout, "already active") {
		t.Fatalf("exit %d, puts %v: %s", r.code, f.puts, r.stdout)
	}
}

func TestHistoryTable(t *testing.T) {
	f := newStateFake(t, "active", nil)
	f.audit = sampleAudit()
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA)
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"WHEN", "ACTION", "BY", "CHANGE", "REASON", "REFERENCE",
		"2026-12-20 10:00", "operator:op-1", "active -> suspended", "nonpayment", "TICK-9",
		"suspended -> active", "payment_received", "operator:op-2", "onboarding", "-> provisioning"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("history lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Index(r.stdout, "operator:op-2") > strings.Index(r.stdout, "operator:op-1") {
		t.Errorf("order changed (newest first):\n%s", r.stdout)
	}
}

func TestHistoryAllJSONAndEmpty(t *testing.T) {
	f := newStateFake(t, "active", nil)
	f.audit = sampleAudit()
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA, "--all", "--limit", "1", "--output", "json")
	var out struct {
		Entries   []map[string]any `json:"entries"`
		NextAfter string           `json:"next_after"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || r.code != ExitOK {
		t.Fatalf("exit %d, %v: %s", r.code, err, r.stdout)
	}
	if len(out.Entries) != 3 || out.NextAfter != "" || len(f.queries) != 3 {
		t.Errorf("entries %d, next %q, queries %v", len(out.Entries), out.NextAfter, f.queries)
	}
	f = newStateFake(t, "active", nil)
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA)
	if r.code != ExitOK || !strings.Contains(r.stdout, "No history") {
		t.Errorf("empty: exit %d: %s", r.code, r.stdout)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "history")
	if r.code != ExitUsage {
		t.Errorf("no id: exit %d", r.code)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA, "--limit", "0")
	if r.code != ExitUsage {
		t.Errorf("limit 0: exit %d", r.code)
	}
}

func TestHistoryErrors(t *testing.T) {
	f := newStateFake(t, "active", nil)
	f.putCode, f.putProb = 403, "forbidden"
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA)
	if r.code != ExitRefused || !strings.Contains(r.stderr, "nava-operator role") {
		t.Errorf("403: exit %d: %s", r.code, r.stderr)
	}
	f.putCode, f.putProb = 500, "internal_error"
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA)
	if r.code != ExitRetry || !strings.Contains(r.stderr, "run it again") {
		t.Errorf("500: exit %d: %s", r.code, r.stderr)
	}
}

// Whatever the server sends is cleaned: no escape sequence reaches the
// terminal, and the operator's token and password never appear.
func TestHistoryOutputIsCleaned(t *testing.T) {
	f := newStateFake(t, "active", nil)
	f.audit = []map[string]any{{"id": "00000000-0000-4000-8000-000000000001", "occurred_at": "2026-12-20T10:00:00Z", "action": "state_change",
		"actor": "operator:\x1b[31mred", "before_state": "active", "after_state": "suspended", "reason_code": "other", "reference": "x" + testToken}}
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "history", tenantA)
	if strings.Contains(r.stdout, "\x1b") || strings.Contains(r.stdout+r.stderr, testToken) {
		t.Errorf("output not cleaned: %q", r.stdout)
	}
}

func TestSignInPromptsForSuspendWithoutToken(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	r := runState(t, f, map[string]string{}, nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "NAVA_OPERATOR_ISSUER_URL") || len(f.puts) != 0 {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestStateCommandsRefuseAProvisioningTenant(t *testing.T) {
	f := newStateFake(t, "provisioning", []string{"half.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "half.test")
	if r.code != ExitRefused || len(f.puts) != 0 || !strings.Contains(r.stderr, "provisioning") {
		t.Errorf("suspend: exit %d, puts %v: %s", r.code, f.puts, r.stderr)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "reactivate", tenantA, "--reason", "other", "--yes")
	if r.code != ExitRefused || len(f.puts) != 0 || !strings.Contains(r.stderr, "provisioning") {
		t.Errorf("reactivate: exit %d, puts %v: %s", r.code, f.puts, r.stderr)
	}
}

// putAnswer serves the tenant read, then answers the state change with put.
func putAnswer(t *testing.T, state string, put http.HandlerFunc) *stateFake {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/operator/tenants/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"2"`)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": tenantA, "display_name": "Acme", "state": state, "state_version": 2, "domains": []string{"acme.test"}})
	})
	mux.HandleFunc("PUT /api/v1/operator/tenants/{id}/state", put)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return &stateFake{Server: s}
}

// After the change is sent, an answer the command cannot read leaves the
// change unknown: it says how to check and exits "retry", never OK. A redirect
// is refused and not followed.
func TestStateChangeUnreadableAnswers(t *testing.T) {
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Add(1) }))
	t.Cleanup(target.Close)
	check := "nava-operator tenant history " + tenantA
	for _, c := range []struct {
		name   string
		put    http.HandlerFunc
		exit   int
		stderr string
		result string
	}{
		{"connection lost", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, ExitRetry, check, "network_error"},
		{"200 that is not JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }, ExitRetry, check, "unreadable_response"},
		{"200 with no tenant id", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"state":"suspended"}`) }, ExitRetry, check, "unreadable_response"},
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
		}, ExitRefused, "redirect", "redirect_refused"},
	} {
		for _, cmd := range []struct {
			state string
			args  []string
		}{
			{"active", []string{"tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test"}},
			{"suspended", []string{"tenant", "reactivate", tenantA, "--reason", "other", "--yes"}},
		} {
			f := putAnswer(t, cmd.state, c.put)
			r := runState(t, f, tokenEnv1(), nil, "", append(cmd.args, "--output", "json")...)
			var out struct{ Result string }
			if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
				t.Errorf("%s, %s: stdout is not JSON: %q", c.name, cmd.args[1], r.stdout)
			}
			if r.code != c.exit || out.Result != c.result || !strings.Contains(r.stderr, c.stderr) {
				t.Errorf("%s, %s: exit %d, result %q, want %d %q: %s", c.name, cmd.args[1], r.code, out.Result, c.exit, c.result, r.stderr)
			}
			if strings.Contains(r.stdout+r.stderr, testToken) {
				t.Errorf("%s, %s: the token is printed", c.name, cmd.args[1])
			}
		}
	}
	if n := followed.Load(); n != 0 {
		t.Errorf("the redirect was followed %d times", n)
	}
}

// A server that is down at the first read: retry, and no change was sent.
func TestStateChangeServerDown(t *testing.T) {
	f := newStateFake(t, "suspended", nil)
	f.Close()
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "reactivate", tenantA, "--reason", "other", "--yes")
	if r.code != ExitRetry || len(f.puts) != 0 {
		t.Errorf("exit %d, puts %v: %s", r.code, f.puts, r.stderr)
	}
}

// The terminal closes at the question: nothing is sent.
func TestStateChangeNoAnswerSendsNothing(t *testing.T) {
	for state, args := range map[string][]string{
		"active":    {"tenant", "suspend", tenantA, "--reason", "other"},
		"suspended": {"tenant", "reactivate", tenantA, "--reason", "other"},
	} {
		f := newStateFake(t, state, []string{"acme.test"})
		r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "", args...)
		if r.code != ExitUsage || len(f.puts) != 0 || !strings.Contains(r.stderr, "no answer") {
			t.Errorf("%s: exit %d, puts %v: %s", args[1], r.code, f.puts, r.stderr)
		}
	}
}

// Refused before anything is sent: a bad --output, and no way to sign in.
func TestReactivateAndHistoryRefuseBeforeSending(t *testing.T) {
	f := newStateFake(t, "suspended", []string{"acme.test"})
	for _, c := range []struct {
		env  map[string]string
		args []string
		want string
	}{
		{tokenEnv1(), []string{"tenant", "reactivate", tenantA, "--reason", "other", "--yes", "--output", "xml"}, "--output"},
		{nil, []string{"tenant", "reactivate", tenantA, "--reason", "other", "--yes"}, "NAVA_OPERATOR_ISSUER_URL"},
		{nil, []string{"tenant", "history", tenantA}, "NAVA_OPERATOR_ISSUER_URL"},
	} {
		r := runState(t, f, c.env, nil, "", c.args...)
		if r.code != ExitUsage || !strings.Contains(r.stderr, c.want) || len(f.puts)+len(f.queries)+len(f.auth) != 0 {
			t.Errorf("%v: exit %d, puts %v, queries %v: %s", c.args, r.code, f.puts, f.queries, r.stderr)
		}
	}
}

// A next page is announced, a marker that is not an id is refused, and a
// server that never ends its pages is stopped at the cap.
func TestHistoryNextPage(t *testing.T) {
	entry := `{"id":"00000000-0000-4000-8000-000000000001","occurred_at":"2026-12-20T10:00:00Z","action":"create","actor":"onboarding","after_state":"provisioning"}`
	for _, c := range []struct {
		name, body string
		all        bool
		exit       int
		stderr     string
	}{
		{"more entries", `{"entries":[` + entry + `],"next_after":"` + tenantA + `"}`, false, ExitOK, "More entries follow"},
		{"marker is not an id", `{"entries":[],"next_after":"zzz"}`, true, ExitRefused, "not an id"},
		{"endless pages", `{"entries":[],"next_after":"` + tenantA + `"}`, true, ExitRefused, "stopped"},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) }))
		t.Cleanup(s.Close)
		args := []string{"tenant", "history", tenantA}
		if c.all {
			args = append(args, "--all")
		}
		r := runState(t, &stateFake{Server: s}, tokenEnv1(), nil, "", args...)
		if r.code != c.exit || !strings.Contains(r.stderr, c.stderr) {
			t.Errorf("%s: exit %d: %s", c.name, r.code, r.stderr)
		}
	}
}

func TestStateChangeOutputHoldsNoSecret(t *testing.T) {
	f := newStateFake(t, "active", []string{"acme.test"})
	env := map[string]string{"NAVA_OPERATOR_TOKEN": testToken, "NAVA_OPERATOR_PASSWORD": "pw-secret-value", "NAVA_OPERATOR_TOTP": "123456"}
	for _, args := range [][]string{
		{"tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--verbose"},
		{"tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json"},
		{"tenant", "history", tenantA, "--verbose"},
	} {
		r := runState(t, f, env, nil, "", args...)
		for _, secret := range []string{testToken, "pw-secret-value", "123456"} {
			if strings.Contains(r.stdout+r.stderr, secret) {
				t.Errorf("%v prints a secret %q: %s%s", args, secret, r.stdout, r.stderr)
			}
		}
	}
}

func TestChangeFormatting(t *testing.T) {
	if got := change(auditEntry{}); got != "-" {
		t.Errorf("empty change = %q", got)
	}
}

package operatorcli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TICK-1525 (S75 P18-04; ADR-018 D2): nava-operator tenant abandon, against a
// fake server.

func TestAbandonWithTerminalShowsAndAsks(t *testing.T) {
	f := newStateFake(t, "provisioning", []string{"acme.example", "acme.test"})
	r := runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, "acme.test\n", "tenant", "abandon", tenantA, "--reason", "wrong_details", "--reference", "TICK-9")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s%s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{"Acme", "provisioning", "acme.example,acme.test", "cannot be undone"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("%q is not shown before the question:\n%s", want, r.stdout)
		}
	}
	if !strings.Contains(r.stderr, "email domain") {
		t.Errorf("no question about the domain: %q", r.stderr)
	}
	var sent map[string]any
	if len(f.posts) != 1 || json.Unmarshal([]byte(f.posts[0]), &sent) != nil ||
		sent["confirm_domain"] != "acme.test" || sent["reason_code"] != "wrong_details" || sent["reference"] != "TICK-9" || len(sent) != 3 {
		t.Errorf("sent = %v", f.posts)
	}
	if !strings.Contains(r.stdout, "cancelled") {
		t.Errorf("no result line: %q", r.stdout)
	}
	if strings.Contains(r.stdout+r.stderr, testToken) {
		t.Error("the token is printed")
	}
}

func TestAbandonWithNoTerminalNeedsConfirmDomain(t *testing.T) {
	f := newStateFake(t, "provisioning", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantA, "--reason", "other")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "--confirm-domain") || len(f.posts) != 0 {
		t.Fatalf("exit %d, posts %v: %s", r.code, f.posts, r.stderr)
	}
	r = runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantA, "--reason", "other", "--confirm-domain", "Acme.Test")
	if r.code != ExitOK || len(f.posts) != 1 || f.posts[0] != `{"confirm_domain":"Acme.Test","reason_code":"other"}` {
		t.Fatalf("exit %d, posts %v: %s", r.code, f.posts, r.stderr)
	}
	// A terminal that answers nothing sends nothing.
	f = newStateFake(t, "provisioning", []string{"acme.test"})
	for _, answer := range []string{"", "\n"} {
		r = runState(t, f, tokenEnv1(), &fakeTerm{interactive: true}, answer, "tenant", "abandon", tenantA, "--reason", "other")
		if r.code != ExitUsage || len(f.posts) != 0 {
			t.Errorf("answer %q: exit %d, posts %v", answer, r.code, f.posts)
		}
	}
}

// Repeating on an abandoned tenant asks nothing, with a terminal or not, and
// sends the tenant's id as the domain.
func TestAbandonRepeatAsksNothing(t *testing.T) {
	for _, term := range []*fakeTerm{nil, {interactive: true}} {
		f := newStateFake(t, "abandoned", []string{"acme.test"})
		r := runState(t, f, tokenEnv1(), term, "", "tenant", "abandon", tenantA, "--reason", "other")
		if r.code != ExitOK || len(f.posts) != 1 || f.posts[0] != `{"confirm_domain":"`+tenantA+`","reason_code":"other"}` || strings.Contains(r.stderr, "Type") {
			t.Errorf("exit %d, posts %v: %s", r.code, f.posts, r.stderr)
		}
	}
}

func TestAbandonLiveTenantIsRefusedBeforeAnythingIsSent(t *testing.T) {
	for _, state := range []string{"active", "suspended"} {
		f := newStateFake(t, state, []string{"acme.test"})
		r := runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json")
		var out map[string]any
		if r.code != ExitRefused || len(f.posts) != 0 || !strings.Contains(r.stderr, state) ||
			json.Unmarshal([]byte(r.stdout), &out) != nil || out["code"] != "tenant_not_abandonable" {
			t.Errorf("%s: exit %d, posts %v: %s%s", state, r.code, f.posts, r.stdout, r.stderr)
		}
	}
}

func TestAbandonUsageErrors(t *testing.T) {
	f := newStateFake(t, "provisioning", []string{"acme.test"})
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"no id", []string{"tenant", "abandon", "--reason", "other"}, "tenant id"},
		{"id not a uuid", []string{"tenant", "abandon", "nope", "--reason", "other"}, "UUID"},
		{"no reason", []string{"tenant", "abandon", tenantA}, "wrong_details, customer_withdrew, duplicate, other"},
		{"suspend reason", []string{"tenant", "abandon", tenantA, "--reason", "nonpayment"}, "--reason"},
		{"bad reference", []string{"tenant", "abandon", tenantA, "--reason", "other", "--reference", "has space"}, "--reference"},
		{"bad output", []string{"tenant", "abandon", tenantA, "--reason", "other", "--output", "xml"}, "--output"},
	} {
		r := runState(t, f, tokenEnv1(), nil, "", c.args...)
		if r.code != ExitUsage || !strings.Contains(r.stderr, c.want) {
			t.Errorf("%s: exit %d: %s", c.name, r.code, r.stderr)
		}
	}
	if len(f.posts)+len(f.auth) != 0 {
		t.Error("a usage error called the server")
	}
}

func TestAbandonErrors(t *testing.T) {
	for _, c := range []struct {
		status   int
		code     string
		wantExit int
		want     string
	}{
		{503, "abandon_incomplete", ExitRetry, "run the same command again"},
		{503, "retry_later", ExitRetry, "run the same command again"},
		{409, "tenant_busy", ExitRefused, "run the same command again"},
		{409, "abandon_conflict", ExitRefused, "docs/operator/onboarding.md"},
		{409, "tenant_not_abandonable", ExitRefused, "live"},
		{422, "invalid_abandon_request", ExitRefused, "not one of this tenant's email domains"},
		{404, "not_found", ExitRefused, "No tenant has this id"},
		{403, "forbidden", ExitRefused, "nava-operator role"},
		{501, "not_implemented", ExitRefused, "nava-onboard address"},
		{500, "internal_error", ExitRetry, "run the same command again"},
	} {
		f := newStateFake(t, "provisioning", []string{"acme.test"})
		f.putCode, f.putProb = c.status, c.code
		r := runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json")
		var out map[string]any
		if json.Unmarshal([]byte(r.stdout), &out) != nil || r.code != c.wantExit || !strings.Contains(r.stderr, c.want) ||
			out["code"] != c.code || out["http_status"] != float64(c.status) || out["exit_code"] != float64(c.wantExit) {
			t.Errorf("%s: exit %d (want %d): %s%s", c.code, r.code, c.wantExit, r.stdout, r.stderr)
		}
	}
	f := newStateFake(t, "provisioning", []string{"acme.test"})
	if r := runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantB, "--reason", "other", "--confirm-domain", "x.test"); r.code != ExitRefused || len(f.posts) != 0 {
		t.Errorf("unknown tenant: exit %d, posts %v", r.code, f.posts)
	}
}

func TestAbandonJSONSuccess(t *testing.T) {
	f := newStateFake(t, "provisioning", []string{"acme.test"})
	r := runState(t, f, tokenEnv1(), nil, "", "tenant", "abandon", tenantA, "--reason", "other", "--confirm-domain", "acme.test", "--output", "json")
	var out map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || r.code != ExitOK || out["result"] != "cancelled" ||
		out["tenant_id"] != tenantA || out["state"] != "abandoned" || out["state_version"] != float64(2) {
		t.Errorf("exit %d, %v: %s", r.code, err, r.stdout)
	}
}

// Suspending or reactivating a cancelled tenant says why it cannot be done.
func TestStateChangeOfAnAbandonedTenant(t *testing.T) {
	for _, args := range [][]string{
		{"tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test"},
		{"tenant", "reactivate", tenantA, "--reason", "other", "--yes"},
	} {
		f := newStateFake(t, "abandoned", []string{})
		r := runState(t, f, tokenEnv1(), nil, "", append(args, "--output", "json")...)
		if r.code != ExitRefused || len(f.puts) != 0 || !strings.Contains(r.stderr, "cancelled") || !strings.Contains(r.stdout, "tenant_abandoned") {
			t.Errorf("%s: exit %d: %s%s", args[1], r.code, r.stdout, r.stderr)
		}
	}
	f := newStateFake(t, "active", []string{"acme.test"})
	f.putCode, f.putProb = http.StatusConflict, "tenant_abandoned"
	if r := runState(t, f, tokenEnv1(), nil, "", "tenant", "suspend", tenantA, "--reason", "other", "--confirm-domain", "acme.test"); r.code != ExitRefused || !strings.Contains(r.stderr, "cancelled") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

// The state cell says when a cancel still has to be repeated.
func TestStateCellOfAnAbandonedTenant(t *testing.T) {
	c := &cmd{}
	for pending, want := range map[bool]string{true: "abandoned (clean-up pending)", false: "abandoned"} {
		if got := c.stateCell(tenantSummary{State: "abandoned", CleanupPending: pending}); got != want {
			t.Errorf("cell = %q, want %q", got, want)
		}
	}
}

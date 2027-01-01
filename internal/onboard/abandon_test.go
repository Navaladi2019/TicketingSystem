package onboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

// TICK-1524 (ADR-018 D5, D6): a running setup notices that it was cancelled or
// lost its lock, the old request key of a cancelled setup is refused, and
// check 4 runs before the admin is invited. Fake Keycloak and database; the
// real ones are in internal/db/dbtest and internal/identitystack.

// logBuf is a JSON slog sink safe for concurrent writes.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// lines are the decoded log lines at level.
func (l *logBuf) lines(t *testing.T, level string) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(l.b.String()), "\n") {
		if raw == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("log line %q: %v", raw, err)
		}
		if m["level"] == level {
			out = append(out, m)
		}
	}
	return out
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newSvcLog(t *testing.T) (*Service, *fakeStore, *fakeDir, *logBuf) {
	t.Helper()
	st := newStore()
	specs := NewSpecs()
	dir := &fakeDir{orgs: map[uuid.UUID]string{}, specs: specs}
	logs := &logBuf{}
	svc, err := New(Options{Store: st, Directory: dir, Finder: dir, Domains: st, ACL: &fakeACL{}, Actions: &fakeActions{}, Index: noIndex{}, Specs: specs, Resolver: okResolver,
		Issuer: "https://kc/realms/nava", Log: slog.New(slog.NewJSONHandler(logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return svc, st, dir, logs
}

// D5: the old key of an abandoned tenant is ErrAbandoned, with no Keycloak
// call, whatever the body.
func TestOnboardOldKeyOfAbandonedTenantIsRefused(t *testing.T) {
	svc, st, dir := newSvc(t)
	tenant := TenantID(op1.PrincipalID, "k1")
	st.rows[tenant] = []byte("h")
	st.abandoned[tenant] = true
	for _, hash := range []string{"h", "corrected"} {
		if _, err := svc.Onboard(t.Context(), op1, "k1", []byte(hash), validReq()); !errors.Is(err, ErrAbandoned) {
			t.Fatalf("hash %q: err = %v, want ErrAbandoned", hash, err)
		}
	}
	if dir.finds != 0 || dir.creates != 0 || len(dir.searches) != 0 || len(dir.invites) != 0 {
		t.Errorf("Keycloak was called: %d finds, %d creates, %d searches, %d invites", dir.finds, dir.creates, len(dir.searches), len(dir.invites))
	}
}

// D6: Held runs before FindTenantOrg and again right before CreateTenantOrg;
// a lost lock stops the setup before any further Keycloak call, with an
// ordinary wrapped error, and a repeat finishes.
func TestOnboardStopsWhenTheLockIsLost(t *testing.T) {
	lost := errors.New("conn closed")
	for _, c := range []struct {
		name               string
		failCall           int
		wantFinds, wantNew int
	}{
		{"before FindTenantOrg", 1, 0, 0},
		{"between FindTenantOrg and CreateTenantOrg", 2, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, st, dir := newSvc(t)
			st.held = func(call int) error {
				if call == c.failCall {
					return lost
				}
				return nil
			}
			_, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq())
			if !errors.Is(err, lost) {
				t.Fatalf("err = %v, want the lost lock's error wrapped", err)
			}
			for _, sentinel := range []error{ErrConflict, ErrDomainClaimed, ErrAbandoned, ErrInvalid} {
				if errors.Is(err, sentinel) {
					t.Fatalf("err = %v is %v: a lost lock is an ordinary failure (500)", err, sentinel)
				}
			}
			if dir.finds != c.wantFinds || dir.creates != c.wantNew || st.binds != 0 || len(dir.invites) != 0 {
				t.Fatalf("after the lost lock: %d finds, %d creates, %d binds, %d invites", dir.finds, dir.creates, st.binds, len(dir.invites))
			}
			st.held = nil
			if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); err != nil {
				t.Fatalf("repeat: %v", err)
			}
			if dir.creates != 1 || st.completes != 1 {
				t.Fatalf("repeat: %d creates, %d activations", dir.creates, st.completes)
			}
		})
	}
}

// Without a Finder, Held still runs before CreateTenantOrg.
func TestOnboardChecksTheLockWithoutAFinder(t *testing.T) {
	st := newStore()
	specs := NewSpecs()
	dir := &fakeDir{orgs: map[uuid.UUID]string{}, specs: specs}
	svc, err := New(Options{Store: st, Directory: dir, Domains: st, ACL: &fakeACL{}, Actions: &fakeActions{}, Index: noIndex{}, Specs: specs, Resolver: okResolver,
		Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	lost := errors.New("conn closed")
	st.held = func(int) error { return lost }
	if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); !errors.Is(err, lost) || dir.creates != 0 {
		t.Fatalf("err = %v, %d creates", err, dir.creates)
	}
}

// D6, Bind: ErrAbandoned after this run created the organization deletes it
// (and its IdP, in the adapter), on a context that outlives the request, and
// answers ErrAbandoned.
func TestOnboardAbandonedAtBindCleansUpWhatThisRunCreated(t *testing.T) {
	svc, st, dir, logs := newSvcLog(t)
	tenant := TenantID(op1.PrincipalID, "k1")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st.onBind = func() {
		st.abandoned[tenant] = true
		cancel() // the request is cancelled meanwhile
	}
	_, err := svc.Onboard(ctx, op1, "k1", []byte("h"), validReq())
	if !errors.Is(err, ErrAbandoned) {
		t.Fatalf("err = %v, want ErrAbandoned", err)
	}
	if want := "org-" + tenant.String(); len(dir.deleted) != 1 || dir.deleted[0] != want {
		t.Fatalf("deleted %v, want [%s]", dir.deleted, want)
	}
	if dir.deleteCtxErr != nil {
		t.Errorf("the clean-up ran on the cancelled request's context: %v", dir.deleteCtxErr)
	}
	if st.completes != 0 || len(dir.invites) != 0 {
		t.Errorf("setup went on: %d activations, %d invites", st.completes, len(dir.invites))
	}
	if strings.Contains(logs.String(), "acme.test") {
		t.Errorf("a log line names the domain: %s", logs)
	}
}

// A failed clean-up is logged and the answer is still ErrAbandoned.
func TestOnboardAbandonedAtBindFailedCleanUpStillAbandoned(t *testing.T) {
	svc, st, dir, logs := newSvcLog(t)
	tenant := TenantID(op1.PrincipalID, "k1")
	st.onBind = func() { st.abandoned[tenant] = true }
	dir.deleteErr = errors.New("keycloak down")
	if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); !errors.Is(err, ErrAbandoned) {
		t.Fatalf("err = %v, want ErrAbandoned", err)
	}
	var found bool
	for _, l := range logs.lines(t, "ERROR") {
		if l["tenant_id"] == tenant.String() && l["org_id"] == "org-"+tenant.String() {
			found = true
		}
	}
	if !found {
		t.Fatalf("no ERROR line with the tenant and organization ids: %s", logs)
	}
}

// An organization FindTenantOrg found is not this run's: nothing is deleted.
func TestOnboardAbandonedAtBindKeepsAFoundOrganization(t *testing.T) {
	svc, st, dir := newSvc(t)
	tenant := TenantID(op1.PrincipalID, "k1")
	dir.orgs[tenant] = "org-" + tenant.String()
	dir.orgDomains = map[string][]string{"org-" + tenant.String(): {"acme.test"}}
	st.onBind = func() { st.abandoned[tenant] = true }
	if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); !errors.Is(err, ErrAbandoned) {
		t.Fatalf("err = %v, want ErrAbandoned", err)
	}
	if len(dir.deleted) != 0 || dir.creates != 0 {
		t.Fatalf("deleted %v (%d creates): a found organization is not this run's", dir.deleted, dir.creates)
	}
}

// ErrNotProvisioning from Bind (the tenant is active: another run uses the
// organization) deletes nothing.
func TestOnboardNotProvisioningAtBindDeletesNothing(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.failOnce = ErrNotProvisioning
	if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); !errors.Is(err, ErrNotProvisioning) {
		t.Fatalf("err = %v, want ErrNotProvisioning", err)
	}
	if len(dir.deleted) != 0 {
		t.Fatalf("deleted %v", dir.deleted)
	}
}

// Check 4: before the invite, each requested domain's search must return this
// tenant's organization and no other.
func TestOnboardCheck4(t *testing.T) {
	two := validReq()
	two.EmailDomains = []string{"acme.test", "acme2.test"}
	searchErr := errors.New("search down")
	for _, c := range []struct {
		name    string
		req     Request
		search  func(own keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error)
		wantErr func(error) bool
		// wantAlias is the holder alias the WARN line names, "" for a line
		// without one, "-" for no line.
		wantAlias string
	}{
		{"holds its domain", validReq(), func(own keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error) {
			return func(string) ([]keycloak.TenantOrg, error) { return []keycloak.TenantOrg{own}, nil }
		}, func(err error) bool { return err == nil }, "-"},
		{"no domain", validReq(), func(keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error) {
			return func(string) ([]keycloak.TenantOrg, error) { return nil, nil }
		}, func(err error) bool { return errors.Is(err, ErrDomainClaimed) }, ""},
		{"one of two domains", two, func(own keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error) {
			return func(d string) ([]keycloak.TenantOrg, error) {
				if d == "acme.test" {
					return []keycloak.TenantOrg{own}, nil
				}
				return []keycloak.TenantOrg{{ID: "org-x", Alias: "t-holder"}}, nil
			}
		}, func(err error) bool { return errors.Is(err, ErrDomainClaimed) }, "t-holder"},
		{"another organization in the answer", validReq(), func(own keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error) {
			return func(string) ([]keycloak.TenantOrg, error) {
				return []keycloak.TenantOrg{own, {ID: "org-x", Alias: "t-holder"}}, nil
			}
		}, func(err error) bool { return errors.Is(err, ErrDomainClaimed) }, "t-holder"},
		{"an error in the search", validReq(), func(keycloak.TenantOrg) func(string) ([]keycloak.TenantOrg, error) {
			return func(string) ([]keycloak.TenantOrg, error) { return nil, searchErr }
		}, func(err error) bool { return errors.Is(err, searchErr) && !errors.Is(err, ErrDomainClaimed) }, "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, st, dir, logs := newSvcLog(t)
			tenant := TenantID(op1.PrincipalID, "k1")
			dir.search = c.search(keycloak.TenantOrg{ID: "org-" + tenant.String(), Alias: Alias(tenant)})
			_, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), c.req)
			if !c.wantErr(err) {
				t.Fatalf("err = %v", err)
			}
			if err != nil && (len(dir.invites) != 0 || st.completes != 0) {
				t.Fatalf("check 4 failed but setup went on: %d invites, %d activations", len(dir.invites), st.completes)
			}
			if err == nil && len(dir.searches) != len(c.req.EmailDomains) {
				t.Fatalf("searches %v, want one per domain", dir.searches)
			}
			checkHolderLog(t, logs, tenant, c.wantAlias)
		})
	}
}

// checkHolderLog checks the WARN line of a domain_claimed from Keycloak:
// the tenant id, the holder's alias (or none), never a domain.
func checkHolderLog(t *testing.T, logs *logBuf, tenant uuid.UUID, wantAlias string) {
	t.Helper()
	warns := logs.lines(t, "WARN")
	if wantAlias == "-" {
		if len(warns) != 0 {
			t.Fatalf("WARN lines %v, want none", warns)
		}
		return
	}
	if len(warns) != 1 {
		t.Fatalf("WARN lines %v, want one", warns)
	}
	w := warns[0]
	if w["tenant_id"] != tenant.String() {
		t.Errorf("WARN tenant_id = %v, want %s", w["tenant_id"], tenant)
	}
	alias, has := w["holder_alias"]
	switch {
	case wantAlias == "" && has:
		t.Errorf("WARN names holder %v, want no alias", alias)
	case wantAlias != "" && alias != wantAlias:
		t.Errorf("WARN holder_alias = %v, want %s", alias, wantAlias)
	}
	if s := logs.String(); strings.Contains(s, "acme.test") || strings.Contains(s, "acme2.test") {
		t.Errorf("a log line names the domain: %s", s)
	}
}

// A refused create (Keycloak's refusal, or the read-back: both arrive as
// keycloak.ErrDomainLinked) logs the holder found by the same search.
func TestOnboardDomainLinkedLogsTheHolder(t *testing.T) {
	two := validReq()
	two.EmailDomains = []string{"acme.test", "acme2.test"}
	for _, c := range []struct {
		name   string
		req    Request
		search func(string) ([]keycloak.TenantOrg, error)
		want   []string // aliases, one WARN line each; [""] is one line without
	}{
		{"holder found", validReq(), func(string) ([]keycloak.TenantOrg, error) {
			return []keycloak.TenantOrg{{ID: "org-x", Alias: "t-holder"}}, nil
		}, []string{"t-holder"}},
		{"one line per held domain", two, func(d string) ([]keycloak.TenantOrg, error) {
			return []keycloak.TenantOrg{{ID: "org-" + d, Alias: "t-" + strings.TrimSuffix(d, ".test")}}, nil
		}, []string{"t-acme", "t-acme2"}},
		{"the search fails", validReq(), func(string) ([]keycloak.TenantOrg, error) {
			return nil, errors.New("search down")
		}, []string{""}},
		{"no holder", validReq(), func(string) ([]keycloak.TenantOrg, error) { return nil, nil }, []string{""}},
		// Build step 7: a failed search writes its own line, without the
		// alias, even when another domain's holder was already logged.
		{"one holder found, one search failed", two, func(d string) ([]keycloak.TenantOrg, error) {
			if d == "acme2.test" {
				return nil, errors.New("search down")
			}
			return []keycloak.TenantOrg{{ID: "org-x", Alias: "t-holder"}}, nil
		}, []string{"t-holder", ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, st, dir, logs := newSvcLog(t)
			tenant := TenantID(op1.PrincipalID, "k1")
			dir.createErr = keycloak.ErrDomainLinked
			dir.search = c.search
			if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), c.req); !errors.Is(err, ErrDomainClaimed) {
				t.Fatalf("err = %v, want ErrDomainClaimed", err)
			}
			if st.binds != 0 {
				t.Fatalf("bound after a refused create")
			}
			warns := logs.lines(t, "WARN")
			if len(warns) != len(c.want) {
				t.Fatalf("WARN lines %v, want %d", warns, len(c.want))
			}
			for i, w := range warns {
				if w["tenant_id"] != tenant.String() {
					t.Errorf("line %d tenant_id = %v", i, w["tenant_id"])
				}
				alias, has := w["holder_alias"]
				if c.want[i] == "" && has || c.want[i] != "" && alias != c.want[i] {
					t.Errorf("line %d holder_alias = %v (present %v), want %q", i, alias, has, c.want[i])
				}
			}
			if s := logs.String(); strings.Contains(s, "acme.test") || strings.Contains(s, "acme2.test") {
				t.Errorf("a log line names the domain: %s", s)
			}
		})
	}
}

// The service's own organization is never reported as the holder.
func TestOnboardDomainLinkedIgnoresItsOwnAlias(t *testing.T) {
	svc, _, dir, logs := newSvcLog(t)
	tenant := TenantID(op1.PrincipalID, "k1")
	dir.createErr = keycloak.ErrDomainLinked
	dir.search = func(string) ([]keycloak.TenantOrg, error) {
		return []keycloak.TenantOrg{{ID: "o", Alias: Alias(tenant)}}, nil
	}
	if _, err := svc.Onboard(t.Context(), op1, "k1", []byte("h"), validReq()); !errors.Is(err, ErrDomainClaimed) {
		t.Fatalf("err = %v", err)
	}
	checkHolderLog(t, logs, tenant, "")
}

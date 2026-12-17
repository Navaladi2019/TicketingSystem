//go:build integration

// TICK-1550 (ADR-010-A7 A7-8): nava-onboard reconcile-default-acl limits the
// requester's write rule of a default that onboarding itself published, once,
// and changes no other tenant's access rules.

package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// newReconcileEnv is an environment whose two tenants have the incident type,
// changed by mutate, and no ACL.
func newReconcileEnv(t *testing.T, mutate func(*metadata.Definition)) *etEnv {
	t.Helper()
	e := newETEnv(t)
	e.noTestACL = true
	for _, tok := range []string{"admin-a", "admin-b"} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tok, "rwf-"+tok, trIncidentBody(t, mutate)); rec.Code != http.StatusCreated {
			t.Fatalf("seed the incident type = %d: %s", rec.Code, rec.Body)
		}
	}
	return e
}

// oldDefault is the default incident ACL as it was before ADR-010-A7.
func (e *etEnv) oldDefault() []authz.Rule {
	rules := onboard.DefaultIncidentRules(e.a.adminGroup, []uuid.UUID{e.a.lookalikeGroup})
	for i := range rules {
		rules[i].Fields = nil
	}
	return rules
}

// publishAs stores rules as tenant A's next incident ACL version, in format 1.
func (e *etEnv) publishAs(t *testing.T, have int, by authz.Publisher, rules []authz.Rule) {
	t.Helper()
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := authz.PolicyStore{}.Publish(t.Context(), tx, "incident", have, by, rules, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *etEnv) newestACL(t *testing.T) *authz.Published {
	t.Helper()
	var p *authz.Published
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		var err error
		p, err = authz.PolicyStore{}.Newest(t.Context(), tx, "incident")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *etEnv) reconcile(t *testing.T, want onboard.ACLReconcileSummary) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(t.Output(), nil))
	sum, err := onboard.ReconcileDefaultACLs(t.Context(), onboard.ACLStore{Pool: e.pool}, log, []uuid.UUID{e.a.id})
	if err != nil || sum != want {
		t.Fatalf("reconcile = %+v, %v, want %+v and no error", sum, err, want)
	}
}

var asOnboarding = authz.Publisher{System: "onboarding", Source: audit.SourceOnboarding} //nolint:gochecknoglobals // a test constant

// A default onboarding published before ADR-010-A7, in either stored format,
// is upgraded once: the same document with the two fields on the requester's
// write rule, and its audit entry. A re-run changes nothing.
func TestReconcileLimitsTheRequesterOnOnboardingsOwnDefault(t *testing.T) {
	for name, publish := range map[string]func(*testing.T, *etEnv){
		"stored as format 2": func(t *testing.T, e *etEnv) {
			if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
				_, err := authz.PolicyStore{}.PublishIfNone(t.Context(), tx, "incident", asOnboarding, e.oldDefault(), nil)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		},
		"stored as format 1": func(t *testing.T, e *etEnv) { e.publishAs(t, 0, asOnboarding, e.oldDefault()) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newReconcileEnv(t, nil)
			publish(t, e)
			// On, as for a real tenant: the limit only narrows, so the two-person
			// gate lets onboarding publish it (TICK-1420).
			if _, err := e.super.Exec(t.Context(), "UPDATE tenants SET access_two_person = true WHERE id = $1", e.a.id); err != nil {
				t.Fatal(err)
			}
			v1 := e.newestACL(t)
			e.reconcile(t, onboard.ACLReconcileSummary{Upgraded: 1})
			v2 := e.newestACL(t)
			if v2.Version != 2 || v2.PublishedBy != nil {
				t.Errorf("version %d published by %v, want 2 by the system", v2.Version, v2.PublishedBy)
			}
			want := slices.Clone(v1.Document.Policies)
			for i := range want {
				want[i].LegacyID = "" // format 1 only; the new version is format 2
				if want[i].Name == "default_requester_new" {
					want[i].Fields = []string{"short_description", "description"}
				}
			}
			if !reflect.DeepEqual(v2.Document.Policies, want) {
				t.Errorf("policies = %+v\nwant       %+v", v2.Document.Policies, want)
			}
			e.reconcile(t, onboard.ACLReconcileSummary{Unchanged: 1})
			if v, n := e.defaultACLRows(t, e.a.id); v != 2 || n != 2 {
				t.Errorf("%d versions and %d audit entries after the re-run, want 2 of each", v, n)
			}
			// The limit holds on the route.
			e.refusedWrite(t, "POST with priority", http.StatusUnprocessableEntity, "field_not_writable", []string{"priority"}, func() *httptest.ResponseRecorder {
				return e.createRec(t, "user-a", "incident", "rwf-1", `{"short_description": "x", "priority": 1}`)
			})
			e.mustCreateRec(t, "user-a", "incident", "rwf-2", `{"short_description": "x"}`)
		})
	}
}

// Every version onboarding did not publish itself stays as it is, and so does
// one whose rule already has its fields or is gone.
func TestReconcileLeavesEveryOtherVersionAlone(t *testing.T) {
	for name, publish := range map[string]func(*testing.T, *etEnv){
		"an admin's version": func(t *testing.T, e *etEnv) {
			e.publishAs(t, 0, asOnboarding, e.oldDefault())
			admin := e.a.admin.PrincipalID
			e.publishAs(t, 1, authz.Publisher{Principal: &admin, Source: audit.SourceUser}, e.oldDefault())
		},
		// published_by is NULL here too: only the audit entry tells them apart.
		"another system publisher's version": func(t *testing.T, e *etEnv) { e.publishACL(t, e.a.id, "incident", e.oldDefault()...) },
		"another publisher's version over onboarding's": func(t *testing.T, e *etEnv) {
			e.publishAs(t, 0, asOnboarding, e.oldDefault())
			e.publishACL(t, e.a.id, "incident", e.oldDefault()...)
		},
		"the new default": func(t *testing.T, e *etEnv) {
			e.publishAs(t, 0, asOnboarding, onboard.DefaultIncidentRules(e.a.adminGroup, nil))
		},
		"no such rule": func(t *testing.T, e *etEnv) { e.publishAs(t, 0, asOnboarding, e.oldDefault()[:1]) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newReconcileEnv(t, nil)
			publish(t, e)
			before := e.newestACL(t)
			versions, entries := e.defaultACLRows(t, e.a.id)
			e.reconcile(t, onboard.ACLReconcileSummary{Unchanged: 1})
			if after := e.newestACL(t); after.Version != before.Version || !bytes.Equal(after.RulesJSON, before.RulesJSON) {
				t.Errorf("version %d %s -> %d %s", before.Version, before.RulesJSON, after.Version, after.RulesJSON)
			}
			if v, n := e.defaultACLRows(t, e.a.id); v != versions || n != entries {
				t.Errorf("versions %d -> %d, audit entries %d -> %d", versions, v, entries, n)
			}
		})
	}
}

// A schema with one of the two fields gets a list of that one; a schema with
// neither keeps its version, as a list of nothing would be refused.
func TestReconcileListsOnlyTheFieldsTheSchemaHas(t *testing.T) {
	without := func(fields ...string) func(*metadata.Definition) {
		return func(d *metadata.Definition) {
			var schema map[string]any
			if err := json.Unmarshal(d.Schema, &schema); err != nil {
				t.Fatal(err)
			}
			props, _ := schema["properties"].(map[string]any)
			required, _ := schema["required"].([]any)
			for _, f := range fields {
				delete(props, f)
				required = slices.DeleteFunc(required, func(r any) bool { return r == f })
			}
			schema["required"] = required
			b, err := json.Marshal(schema)
			if err != nil {
				t.Fatal(err)
			}
			d.Schema = b
		}
	}
	for _, c := range []struct {
		name   string
		mutate func(*metadata.Definition)
		want   onboard.ACLReconcileSummary
		rules  string
	}{
		{"no description", without("description"), onboard.ACLReconcileSummary{Upgraded: 1}, `"fields": ["short_description"]`},
		{"neither", without("description", "short_description"), onboard.ACLReconcileSummary{Unchanged: 1}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newReconcileEnv(t, c.mutate)
			e.publishAs(t, 0, asOnboarding, e.oldDefault())
			e.reconcile(t, c.want)
			got := strings.ReplaceAll(string(e.newestACL(t).RulesJSON), `":[`, `": [`)
			if c.rules != "" && !strings.Contains(got, c.rules) || c.rules == "" && strings.Contains(got, `"fields"`) {
				t.Errorf("rules = %s, want %q", got, c.rules)
			}
		})
	}
}

// The upgrade holds the definition's lock before it reads the version, so an
// admin's publish that is under way finishes first and is left alone.
func TestReconcileWaitsForAnAdminsPublish(t *testing.T) {
	e := newReconcileEnv(t, nil)
	e.publishAs(t, 0, asOnboarding, e.oldDefault())
	admin := e.a.admin.PrincipalID
	type result struct {
		upgraded bool
		err      error
	}
	done := make(chan result, 1)
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		if _, err := (authz.PolicyStore{}).Publish(t.Context(), tx, "incident", 1, authz.Publisher{Principal: &admin, Source: audit.SourceUser}, e.oldDefault(), nil); err != nil {
			return err
		}
		go func() {
			up, err := onboard.ACLStore{Pool: e.pool}.LimitRequesterFields(t.Context(), e.a.id)
			done <- result{up, err}
		}()
		// Commit only once the upgrade waits for this transaction's lock.
		for {
			var waiting bool
			if err := e.super.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database() AND usename = 'nava_app' AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
				return err
			}
			select {
			case r := <-done:
				return errors.Join(errors.New("the upgrade did not wait for the open publish"), r.err)
			default:
			}
			if waiting {
				return nil
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.upgraded || r.err != nil {
		t.Errorf("the upgrade = %v, %v, want nothing done", r.upgraded, r.err)
	}
	if v, n := e.defaultACLRows(t, e.a.id); v != 2 || n != 2 {
		t.Errorf("%d versions and %d audit entries, want the admin's 2", v, n)
	}
}

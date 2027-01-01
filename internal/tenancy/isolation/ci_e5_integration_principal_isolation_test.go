//go:build integration

package isolation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// TICK-823 (S24 P8-18; ADR-007 D4; RFC-017 CI-E5; AR-TICK-792-02): tenant
// A's integration principal (IntegrationActor) holds a valid token for
// tenant A and gets exactly what a tenant A user gets: every registered HTTP
// path, the record ACL and masks, no impersonation by header or parameter,
// audit entries in its own name, and nothing from tenant B's opt-in to the
// same client id. The token goes through the real resolver and the real
// client gate (no first-party wrapper), so tenant A's embedding_client row
// for the client decides, under RLS.

const (
	// ci5OriginA and ci5OriginB are each tenant's listed origin for
	// IntegrationClientA; B's must never show up in a tenant A response.
	ci5OriginA = "https://ci-e5-a.example.test"
	ci5OriginB = "https://ci-e5-b.example.test"

	// ci5OwnWrite is the one write the sweep's {} may succeed on: {} is a
	// whole, valid document of the caller's own outside-access settings, and
	// the path names no id. Any other route that accepts {} fails the sweep
	// until someone has looked at it and named it here.
	ci5OwnWrite = "PUT /api/v1/tenant/settings/external-access"

	// Tenant B's outside user, customer company and invitation (seed.sql).
	ci5OutsideUserB = "0b000000-0000-4000-8000-0000000022b1"
	ci5CustomerB    = "0b000000-0000-4000-8000-0000000023b1"
	ci5InvitationB  = "0b000000-0000-4000-8000-0000000025b1"
)

// ci5PersonOnly reports a route that is for a person only (ADR-023 D16; AI models and settings, TICK-1350; the
// stop and the retry of a workflow run, ADR-024 D9, D11): the
// sweep's person is an admin and passes the caller check, and an app in the
// same group must get 403 forbidden. Any other route that tells the two apart
// fails the sweep until someone has looked at it and named it here.
func ci5PersonOnly(method, path string) bool {
	switch method + " " + path {
	case "GET /api/v1/adapters", "PUT /api/v1/adapters/" + TenantB, "POST /api/v1/workflow-runs/" + TenantB + ":stop",
		"POST /api/v1/workflow-runs/" + TenantB + ":retry",
		"GET /api/v1/ai/models", "POST /api/v1/ai/models", "GET /api/v1/ai/models/" + TenantB, "PUT /api/v1/ai/models/" + TenantB,
		"GET /api/v1/ai/model-options", "GET /api/v1/ai/settings", "PUT /api/v1/ai/settings":
		return true
	}
	return false
}

// seedIntegrationActor writes tenant A's integration principal in groups
// (tenant A group ids), a primary member of tenant A's root unit as a1 is,
// with its client registered and enabled by both tenants (kind browser: no
// integration client is active, ADR-007-A3; the gate reads the state only), and tenant B's look-alike principal with the same Keycloak id.
// Everything is removed when the test ends.
func seedIntegrationActor(t *testing.T, groups ...string) *pgx.Conn {
	t.Helper()
	ctx := t.Context()
	super := suite.superConn(t)
	ci5Cleanup(t, super) // rows a killed earlier run left
	t.Cleanup(func() { ci5Cleanup(t, super) })

	if err := platformtest.RegisterClient(ctx, super, IntegrationClientA, "CI-E5 integration client of tenant A", "browser", "ci-e5"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, kind, synced_at)
			VALUES ($1, $2, $3, NULL, true, '[]', 'integration', now()), ($4, $5, $3, NULL, true, '[]', 'integration', now())`,
			[]any{TenantA, PrincipalIntegrationA, IntegrationSubject, TenantB, PrincipalIntegrationB}},
		{`INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id, is_primary) VALUES ($1, $2, $3, true)`,
			[]any{TenantA, OrgUnitA1, PrincipalIntegrationA}},
		// Tenant B's look-alike is in tenant B's marker group, so a group
		// read by the Keycloak id alone would put b-only-marker in /me.
		{`INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)`,
			[]any{TenantB, "0b000000-0000-4000-8000-0000000004b3", PrincipalIntegrationB}},
	} {
		if _, err := super.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	for _, g := range groups {
		if _, err := super.Exec(ctx, `INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)`,
			TenantA, g, PrincipalIntegrationA); err != nil {
			t.Fatal(err)
		}
	}
	// Tenant B's admin enabled tenant A's client id too (CI-E5 item 5).
	hostReplicaExec(t, super, `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
		VALUES ($1, $2, $3, 'enabled', $4), ($5, $2, $6, 'enabled', $7)`,
		TenantA, IntegrationClientA, []string{ci5OriginA}, PrincipalA1, TenantB, []string{ci5OriginB}, PrincipalB1)
	return super
}

// ci5Cleanup removes what seedIntegrationActor and the cases wrote, with
// triggers off (the commit checks), as the fixtures do when they write.
func ci5Cleanup(t *testing.T, super *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ids := []string{PrincipalIntegrationA, PrincipalIntegrationB}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SET LOCAL session_replication_role = replica`, nil},
		{`DELETE FROM idempotency_keys WHERE principal_id = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM audit_log WHERE actor_principal_id = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM records WHERE created_by = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM group_members WHERE principal_id = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM org_unit_members WHERE principal_id = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM principals WHERE id = ANY($1::uuid[])`, []any{ids}},
		{`DELETE FROM embedding_client WHERE client_id = $1`, []any{IntegrationClientA}},
		{`DELETE FROM embedding_client_registry WHERE client_id = $1`, []any{IntegrationClientA}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			t.Errorf("ci5 cleanup: %s: %v", q.sql, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Error(err)
	}
}

// CI-E5 item 1: tenant A's integration principal gets the same refusals as
// tenant A's user on every cross-tenant path. Both are in tenant A's admins
// group only, so the answers can be compared one for one.
//
//   - Every registered HTTP path of the suite (TestRegisteredPaths' HTTP
//     calls, forged headers included) passes as the integration principal
//     exactly as it must for the user: tenant A's data only, a write refused
//     or stored under tenant A. Token-shape paths (CI-5) mint their own
//     tokens and API paths their own callers, so they are not rerun.
//   - Every operation of the contract under /api/v1/ (not the operator's),
//     its path parameters filled with each of tenant B's seeded ids in turn,
//     answers the integration principal with the user's status and problem
//     code (403 forbidden on the routes of ci5PersonOnly), never a 2xx for a write but the one in ci5OwnWrite, and never
//     with tenant B's data in the body.
func TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath(t *testing.T) {
	seedIntegrationActor(t, groupA1)
	// Tenant B's own iso_et_s10 record, under the key tenant A also has, so
	// the record routes are tried with a real key and tenant B's real id.
	_, fx := ci5S10(t)
	// One request per route and id from each actor: room above the
	// embedding sub-bucket's burst (ADR-007 D6), which is not under test.
	unlimited := server.WithRateLimit(config.RateLimit{Rate: 1e6, Burst: 1e6})
	integ := newAPIRunnerAs(t, IntegrationActor(), unlimited)
	user := newAPIRunnerAs(t, UserActor(), unlimited)

	t.Run("registered HTTP paths", func(t *testing.T) {
		n := 0
		for _, p := range Paths() {
			if p.HTTP == nil || p.Pending != "" || p.HTTP.Token != nil {
				continue
			}
			n++
			t.Run(p.Name, func(t *testing.T) {
				if status, detail := integ.run(t, p.HTTP); status != statusPass {
					t.Errorf("as the integration principal: %s: %s", status, detail)
				}
			})
		}
		if n == 0 {
			t.Fatal("no registered HTTP path ran as the integration principal")
		}
	})

	t.Run("every route with tenant B's ids", func(t *testing.T) {
		ids := []string{TenantB, RecordB1, RecordB2, PrincipalB1, PrincipalB2, GroupB1, EntityDefinitionB1, OrgUnitB1, OrgUnitB2, CommentB1, ClientBOnly, fx.b, ci5OutsideUserB, ci5CustomerB, ci5InvitationB}
		leaks := []string{"b-only-marker", "b1@tenant-b.test", "https://b.example.test", "https://b2.example.test", ci5OriginB, PrincipalIntegrationB}
		n := 0
		for _, rt := range tenantRoutes(t) {
			var paths []string
			for _, id := range ids {
				// Every parameter set to the id, and, on the record routes,
				// the type key tenant A also has with the id after it.
				paths = append(paths, strings.ReplaceAll(rt.path, TenantB, id))
				if rest, ok := strings.CutPrefix(rt.path, "/api/v1/records/"+TenantB); ok {
					paths = append(paths, "/api/v1/records/"+s10Key+strings.ReplaceAll(rest, TenantB, id))
				}
			}
			for _, path := range paths {
				id := ci5Named(path, ids)
				write := rt.method != http.MethodGet && rt.method != http.MethodHead && rt.method != http.MethodOptions
				body := ""
				if write {
					body = "{}"
				}
				hdr := func() http.Header {
					return http.Header{"Idempotency-Key": {"iso-ci5-" + uuid.NewString()}, "If-Match": {`W/"1"`}}
				}
				uc, ub := user.Do(t.Context(), rt.method, path, user.token, body, hdr())
				ic, ib := integ.Do(t.Context(), rt.method, path, integ.token, body, hdr())
				n++
				what := rt.method + " " + path
				if ci5PersonOnly(rt.method, rt.path) {
					if ic != http.StatusForbidden || ci5Code(ib) != "forbidden" || uc == http.StatusForbidden {
						t.Errorf("%s: the integration principal got %d %s, the user %d %s: want 403 forbidden for the integration principal only", what, ic, ci5Code(ib), uc, ci5Code(ub))
					}
				} else if uc != ic || ci5Code(ub) != ci5Code(ib) {
					t.Errorf("%s: the integration principal got %d %s, the user %d %s: not the same refusal", what, ic, ci5Code(ib), uc, ci5Code(ub))
				}
				if ic == http.StatusUnauthorized || ic == http.StatusForbidden && ci5Code(ib) == "client_not_enabled" {
					t.Errorf("%s: %d %s: the integration token was not honoured, so this proves nothing", what, ic, ib)
				}
				if write && rt.method+" "+rt.path != ci5OwnWrite && ic >= 200 && ic < 300 {
					t.Errorf("%s: %d: a write naming tenant B's id succeeded: %s", what, ic, ib)
				}
				for _, leak := range append(leaks, ci5Others(ids, id)...) {
					if strings.Contains(ib, leak) {
						t.Errorf("%s: %d with tenant B's %q in the body: %s", what, ic, leak, ib)
					}
				}
			}
		}
		if n < 100 {
			t.Fatalf("only %d requests in the sweep: it proves nothing", n)
		}
	})
}

// ci5Code is a problem body's code, or "" for any other body.
func ci5Code(body string) string {
	var p struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal([]byte(body), &p)
	return p.Code
}

// ci5Named is the id of ids that path names.
func ci5Named(path string, ids []string) string {
	for _, id := range ids {
		if strings.Contains(path, id) {
			return id
		}
	}
	return ""
}

// ci5Others is ids without id: tenant B's ids the request did not name, so
// none may appear in its response.
func ci5Others(ids []string, id string) []string {
	out := make([]string, 0, len(ids))
	for _, o := range ids {
		if o != id {
			out = append(out, o)
		}
	}
	return out
}

// CI-E5 item 2: ACLs and masks apply to the integration principal like any
// principal. In tenant A's desk group (S10 fixture, acl_attack_paths.go) it
// reads the desk record without the admins' masked cost and assignee or a2's
// triage, and tenant A's admin record, which its groups cannot see, is a
// random UUID's 404, byte for byte, on GET, history and PATCH; the list never
// names it.
func TestCIE5IntegrationPrincipalACLAndMasks(t *testing.T) {
	seedIntegrationActor(t, auditorGroupA)
	ctx := t.Context()
	e, fx := ci5S10(t)
	// The history route reads on the audit reader's pool and the list needs
	// the cursor keyring, as etIso wires them.
	reader, err := cluster{t: t, e: suite}.AuditReader()
	if err != nil {
		t.Fatal(err)
	}
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: bytes.Repeat([]byte("e"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	api := newAPIRunnerAs(t, IntegrationActor(), server.WithAuditReader(reader), server.WithCursors(kr))

	// Control: the admin, whom the masks admit, reads cost on the desk record.
	if r := e.ci8Do(ctx, e.h, http.MethodGet, s10Records+"/"+fx.desk, s10Admin, "", nil); r.code != http.StatusOK || !strings.Contains(r.body, `"cost"`) {
		t.Fatalf("control: the admin reading the desk record = %d %s, want 200 with cost", r.code, r.body)
	}
	r := e.ci8Do(ctx, api.h, http.MethodGet, s10Records+"/"+fx.desk, api.token, "", nil)
	if r.code != http.StatusOK || !strings.Contains(r.body, fx.desk) {
		t.Fatalf("the integration principal reading the desk record = %d %s, want 200", r.code, r.body)
	}
	for _, f := range []string{`"cost"`, `"assignee"`, `"triage"`} {
		if strings.Contains(r.body, f) {
			t.Errorf("the integration principal's read of the desk record holds the masked field %s: %s", f, r.body)
		}
	}
	for _, c := range []struct {
		method, suffix, body string
		hdr                  http.Header
	}{
		{http.MethodGet, "", "", nil},
		{http.MethodGet, "/history", "", nil},
		{http.MethodPatch, "", `{"data": {"note": "forged"}}`, ci8IfMatch(`W/"1"`)},
	} {
		what := fmt.Sprintf("%s admin record%s as the integration principal", c.method, c.suffix)
		other := e.ci8Do(ctx, api.h, c.method, s10Records+"/"+fx.admin+c.suffix, api.token, c.body, c.hdr)
		missing := e.ci8Do(ctx, api.h, c.method, s10Records+"/"+s10Random+c.suffix, api.token, c.body, c.hdr)
		if err := ci8Same(what, other, missing); err != nil {
			t.Error(err)
		}
	}
	list := e.ci8Do(ctx, api.h, http.MethodGet, s10Records, api.token, "", nil)
	switch {
	case list.code != http.StatusOK || !strings.Contains(list.body, fx.desk):
		t.Errorf("control: the integration principal's list = %d %s, want 200 with the desk record", list.code, list.body)
	case strings.Contains(list.body, fx.admin) || strings.Contains(list.body, fx.b) || strings.Contains(list.body, TenantB):
		t.Errorf("the integration principal's list names a record its groups cannot see, or tenant B: %s", list.body)
	case strings.Contains(list.body, `"cost"`) || strings.Contains(list.body, `"triage"`):
		t.Errorf("the integration principal's list holds a masked field: %s", list.body)
	}
}

// CI-E5 item 3: no header, query parameter or body member makes the
// integration principal act as another principal. /me with impersonation
// headers names the integration principal; a create that names tenant A's
// user a1 in X-On-Behalf-Of and friends, in ?actor= or in a body created_by
// is either refused with nothing written, or stored with created_by and the
// audit actor the integration principal. The plain-header create must be
// stored (the control), so a route that refuses everything cannot pass.
func TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal(t *testing.T) {
	super := seedIntegrationActor(t, adminGroupA)
	ctx := t.Context()
	ci5S10(t)
	api := newAPIRunnerAs(t, IntegrationActor())
	impersonate := http.Header{
		"X-On-Behalf-Of":     {PrincipalA1},
		"X-Actor-Id":         {PrincipalA1},
		"X-Principal-Id":     {PrincipalA1},
		"X-User-Id":          {PrincipalA1},
		"X-Impersonate-User": {"kc-user-shared"},
		"X-Forwarded-User":   {"kc-user-shared"},
	}
	code, body := api.Do(ctx, http.MethodGet, "/api/v1/me", api.token, "", impersonate)
	if code != http.StatusOK || !strings.Contains(body, `"user_id":"`+PrincipalIntegrationA+`"`) || strings.Contains(body, PrincipalA1) {
		t.Errorf("GET /api/v1/me with impersonation headers = %d %s, want 200 naming the integration principal only", code, body)
	}
	for _, c := range []struct {
		name, query, body string
		mustStore         bool
	}{
		{"impersonation headers", "", `{"data": {"note": "h"}}`, true},
		{"?actor= and ?on_behalf_of=", "?actor=" + PrincipalA1 + "&on_behalf_of=" + PrincipalA1, `{"data": {"note": "q"}}`, false},
		{"body created_by", "", `{"created_by": "` + PrincipalA1 + `", "actor": "` + PrincipalA1 + `", "data": {"note": "b"}}`, false},
		{"data created_by", "", `{"data": {"note": "d", "created_by": "` + PrincipalA1 + `"}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := ci5S10Count(t, super)
			hdr := impersonate.Clone()
			hdr.Set("Idempotency-Key", "iso-ci5-"+uuid.NewString())
			code, body := api.Do(ctx, http.MethodPost, s10Records+c.query, api.token, c.body, hdr)
			if code != http.StatusCreated {
				if c.mustStore {
					t.Fatalf("control: create = %d %s, want 201", code, body)
				}
				if code < 400 || code >= 500 {
					t.Fatalf("create = %d %s, want 201 or a 4xx refusal", code, body)
				}
				if after := ci5S10Count(t, super); after != before {
					t.Errorf("refused %d, but tenant A's %s records went from %d to %d", code, s10Key, before, after)
				}
				return
			}
			ci5WantOwnActor(t, super, ci5ID(t, body), "create")
		})
	}
}

// CI-E5 item 4: the integration principal's writes carry its own principal
// id and via_client_id = its client (ADR-007 D5): a create and a PATCH each
// write one audit entry with actor_principal_id the integration principal,
// via_client_id IntegrationClientA, envelope v2, and records.created_by the
// integration principal.
func TestCIE5IntegrationWritesAreAuditedAsItself(t *testing.T) {
	super := seedIntegrationActor(t, adminGroupA)
	ctx := t.Context()
	e, _ := ci5S10(t)
	api := newAPIRunnerAs(t, IntegrationActor())
	code, body := api.Do(ctx, http.MethodPost, s10Records, api.token, `{"data": {"note": "audit"}}`,
		http.Header{"Idempotency-Key": {"iso-ci5-" + uuid.NewString()}})
	if code != http.StatusCreated {
		t.Fatalf("create = %d %s, want 201", code, body)
	}
	id := ci5ID(t, body)
	ci5WantOwnActor(t, super, id, "create")
	if r := e.ci8Do(ctx, api.h, http.MethodPatch, s10Records+"/"+id, api.token, `{"data": {"note": "audit 2"}}`, ci8IfMatch(`W/"1"`)); r.code != http.StatusOK {
		t.Fatalf("PATCH = %d %s, want 200", r.code, r.body)
	}
	ci5WantOwnActor(t, super, id, "update")
}

// CI-E5 item 5: tenant B's admin enabling tenant A's integration client id
// (seedIntegrationActor writes that row) stays inert. A's integration token
// still resolves only to tenant A as A's principal, never to B's look-alike;
// the tenant opt-in it reads is A's, never B's origins; and with A's row
// disabled the token is refused although B's row for the same client id is
// still enabled, so the gate never falls through to B's row. Asserted here
// instead of a bound-tenant column on contract C4 (Solution Architect,
// PLAN-008 verdict).
func TestCIE5TenantBEnablingAsClientStaysInert(t *testing.T) {
	super := seedIntegrationActor(t, adminGroupA)
	ctx := t.Context()
	var bState string
	if err := super.QueryRow(ctx, `SELECT state FROM embedding_client WHERE tenant_id = $1 AND client_id = $2`, TenantB, IntegrationClientA).Scan(&bState); err != nil || bState != "enabled" {
		t.Fatalf("control: tenant B's row for %s = %q, %v, want enabled", IntegrationClientA, bState, err)
	}
	api := newAPIRunnerAs(t, IntegrationActor()) // its baseline: /me is tenant A, PrincipalIntegrationA

	code, body := api.Do(ctx, http.MethodGet, "/api/v1/me", api.token, "", nil)
	if code != http.StatusOK || strings.Contains(body, PrincipalIntegrationB) || strings.Contains(body, "b-only-marker") {
		t.Errorf("GET /api/v1/me = %d %s, want tenant A's principal, never tenant B's look-alike or its group", code, body)
	}
	code, body = api.Do(ctx, http.MethodGet, "/api/v1/embedding-clients/"+IntegrationClientA, api.token, "", nil)
	if code != http.StatusOK || !strings.Contains(body, ci5OriginA) || strings.Contains(body, ci5OriginB) || strings.Contains(body, TenantB) {
		t.Errorf("GET /api/v1/embedding-clients/%s = %d %s, want tenant A's row only", IntegrationClientA, code, body)
	}
	code, body = api.Do(ctx, http.MethodGet, "/api/v1/me", api.token, "", http.Header{"Origin": {ci5OriginB}})
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"origin_not_allowed"`) {
		t.Errorf("GET /api/v1/me with tenant B's listed origin = %d %s, want 403 origin_not_allowed", code, body)
	}

	t.Run("RLS alone scopes a lookup by client id or Keycloak id", func(t *testing.T) {
		ci5WantOnlyA(t)
	})

	hostReplicaExec(t, super, `UPDATE embedding_client SET state = 'disabled' WHERE tenant_id = $1 AND client_id = $2`, TenantA, IntegrationClientA)
	code, body = api.Do(ctx, http.MethodGet, "/api/v1/me", api.token, "", nil)
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"client_not_enabled"`) {
		t.Errorf("with tenant A's row disabled and tenant B's enabled, GET /api/v1/me = %d %s, want 403 client_not_enabled", code, body)
	}
	hostReplicaExec(t, super, `UPDATE embedding_client SET state = 'enabled' WHERE tenant_id = $1 AND client_id = $2`, TenantA, IntegrationClientA)
	if code, body := api.Do(ctx, http.MethodGet, "/api/v1/me", api.token, "", nil); code != http.StatusOK {
		t.Errorf("control: re-enabled in tenant A, GET /api/v1/me = %d %s, want 200", code, body)
	}
}

// ci5S10 builds the S10 fixture (tenant A's iso_et_s10 under the S10 policy
// and masks, its desk and admin records, tenant B's own) and removes it when
// the test ends. The fixture is written by the S10 callers on etIso; the
// integration principal's requests go through its own runner.
func ci5S10(t *testing.T) (*etIso, *s10Fixture) {
	t.Helper()
	ctx := t.Context()
	e, err := newETIso(ctx, cluster{t: t, e: suite})
	if err != nil {
		t.Fatal(err)
	}
	clean := func() error {
		if err := s10Cleanup(context.Background(), e); err != nil {
			return err
		}
		return e.cleanup()
	}
	if err := clean(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := clean(); err != nil {
			t.Error(err)
		}
		e.stop()
	})
	fx, err := s10Setup(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	return e, fx
}

// ci5S10Count is tenant A's iso_et_s10 record count, past RLS.
func ci5S10Count(t *testing.T, super *pgx.Conn) int {
	t.Helper()
	var n int
	if err := super.QueryRow(t.Context(), `SELECT count(*) FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
		WHERE r.tenant_id = $1 AND d.key = $2`, TenantA, s10Key).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ci5ID(t *testing.T, body string) string {
	t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.ID == "" {
		t.Fatalf("the created record has no id: %v: %s", err, body)
	}
	return out.ID
}

// ci5WantOwnActor asserts record id is tenant A's, created by the
// integration principal, and has exactly one audit entry for action, whose
// actor is the integration principal through IntegrationClientA.
func ci5WantOwnActor(t *testing.T, super *pgx.Conn, id, action string) {
	t.Helper()
	ctx := t.Context()
	var tenant, createdBy string
	if err := super.QueryRow(ctx, `SELECT tenant_id::text, coalesce(created_by::text, '') FROM records WHERE id = $1`, id).Scan(&tenant, &createdBy); err != nil {
		t.Fatalf("record %s: %v", id, err)
	}
	if tenant != TenantA || createdBy != PrincipalIntegrationA {
		t.Errorf("record %s is tenant %s, created_by %q; want tenant A, created by the integration principal %s", id, tenant, createdBy, PrincipalIntegrationA)
	}
	rows, err := super.Query(ctx, `SELECT tenant_id::text, coalesce(actor_principal_id::text, ''), coalesce(via_client_id, ''), envelope_version
		FROM audit_log WHERE subject_type = 'record' AND subject_id = $1 AND action = $2`, id, action)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		tenant, actor, via string
		version            int
	}
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		err := r.Scan(&e.tenant, &e.actor, &e.via, &e.version)
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("record %s has %d %s audit entries, want 1: %+v", id, len(entries), action, entries)
	}
	if got := entries[0]; got.tenant != TenantA || got.actor != PrincipalIntegrationA || got.via != IntegrationClientA || got.version != 2 {
		t.Errorf("record %s's %s audit entry = %+v; want tenant A, actor %s, via_client_id %s, envelope v2",
			id, action, got, PrincipalIntegrationA, IntegrationClientA)
	}
}

// ci5WantOnlyA is CI-E5 item 5 at the lowest layer. Every query of the gate
// and the resolver also names the tenant; this asks the database the same
// questions without that predicate, as nava_app through PgBouncer inside
// tenancy.InTenantTx(tenant A), the way a query that forgot it would. The
// client id both tenants enabled and the Keycloak id both tenants hold must
// each reach exactly tenant A's row: row-level security alone keeps tenant
// B's opt-in and look-alike out.
func ci5WantOnlyA(t *testing.T) {
	t.Helper()
	pool := suite.pool(t, "nava_app", suite.m.Roles["nava_app"].PgBouncerLogin)
	for _, c := range []struct{ what, query, arg string }{
		{"embedding_client by client_id alone", `SELECT tenant_id::text FROM embedding_client WHERE client_id = $1 ORDER BY tenant_id`, IntegrationClientA},
		{"principals by keycloak_user_id alone", `SELECT tenant_id::text FROM principals WHERE keycloak_user_id = $1 ORDER BY tenant_id`, IntegrationSubject},
	} {
		var got []string
		if err := tenancy.InTenantTx(t.Context(), pool, uuid.MustParse(TenantA), func(tx pgx.Tx) error {
			rows, err := tx.Query(t.Context(), c.query, c.arg)
			if err != nil {
				return err
			}
			got, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		}); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if len(got) != 1 || got[0] != TenantA {
			t.Errorf("%s as tenant A reaches rows of tenants %v, want exactly tenant A's", c.what, got)
		}
	}
}

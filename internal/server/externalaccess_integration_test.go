//go:build integration

// TICK-1537 (S70 P17-11; ADR-017 D6, D7, D13, D14, E1-6, E1-7, E2-2): the
// administrator's outside-access routes, through the real handler and a real
// PostgreSQL. Helpers are in entitytypes_integration_test.go,
// numberformats_integration_test.go and refusals_integration_test.go.

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	oaSettings    = "/api/v1/tenant/settings/external-access"
	oaCustomers   = "/api/v1/external-customers"
	oaInvitations = "/api/v1/external-invitations"
	oaUsers       = "/api/v1/external-users"
)

type oaCustomer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Enabled bool     `json:"enabled"`
	Domains []string `json:"domains"`
	Version int64    `json:"version"`
}

type oaInvitation struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	CustomerID  *string   `json:"customer_id"`
	State       string    `json:"state"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	UsedAt      *string   `json:"used_at"`
	WithdrawnAt *string   `json:"withdrawn_at"`
}

type oaPerson struct {
	ID         string  `json:"id"`
	Email      *string `json:"email"`
	Enabled    bool    `json:"enabled"`
	Identities []struct {
		Method string `json:"method"`
		State  string `json:"state"`
	} `json:"identities"`
}

type oaSettingsBody struct {
	Settings map[string]any `json:"settings"`
	Warnings []struct {
		Code   string   `json:"code"`
		Type   string   `json:"type"`
		Fields []string `json:"fields"`
	} `json:"warnings"`
}

func oaDecode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var v T
	if rec.Code != status {
		t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, status)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body: %v: %s", err, rec.Body)
	}
	return v
}

// oaWrite sends a write as the admin with a fresh Idempotency-Key.
func (e *etEnv) oaWrite(t *testing.T, method, path, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.doIf(t, method, path, "admin-a", uuid.NewString(), ifMatch, body)
}

// oaPut sets tenant A's settings from the version they are at.
func (e *etEnv) oaPut(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	got := e.do(t, http.MethodGet, oaSettings, "admin-a", "", "")
	return e.oaWrite(t, http.MethodPut, oaSettings, got.Header().Get("ETag"), body)
}

func (e *etEnv) oaMustPut(t *testing.T, body string) oaSettingsBody {
	t.Helper()
	return oaDecode[oaSettingsBody](t, e.oaPut(t, body), http.StatusOK)
}

func (e *etEnv) oaAddCustomer(t *testing.T, name string, domains ...string) oaCustomer {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"name": name, "domains": append([]string{}, domains...)})
	return oaDecode[oaCustomer](t, e.oaWrite(t, http.MethodPost, oaCustomers, "", string(b)), http.StatusCreated)
}

func (e *etEnv) oaSetDomains(t *testing.T, c oaCustomer, domains ...string) oaCustomer {
	t.Helper()
	if domains == nil {
		domains = []string{}
	}
	b, _ := json.Marshal(map[string]any{"name": c.Name, "domains": domains})
	return oaDecode[oaCustomer](t, e.oaWrite(t, http.MethodPut, oaCustomers+"/"+c.ID, fmt.Sprintf(`W/"%d"`, c.Version), string(b)), http.StatusOK)
}

func (e *etEnv) oaInvite(t *testing.T, email string) oaInvitation {
	t.Helper()
	return oaDecode[oaInvitation](t, e.oaWrite(t, http.MethodPost, oaInvitations, "", `{"email":"`+email+`"}`), http.StatusCreated)
}

// oaInviteTo invites email to a customer.
func (e *etEnv) oaInviteTo(t *testing.T, email string, c oaCustomer) oaInvitation {
	t.Helper()
	return oaDecode[oaInvitation](t, e.oaWrite(t, http.MethodPost, oaInvitations, "", `{"email":"`+email+`","customer_id":"`+c.ID+`"}`), http.StatusCreated)
}

// oaSeedPersonOf is oaSeedPerson for someone who counts as the customer's.
func (e *etEnv) oaSeedPersonOf(t *testing.T, tenant uuid.UUID, customer, email, state string) uuid.UUID {
	t.Helper()
	x := e.oaSeedPerson(t, tenant, email, state)
	e.superExec(t, "UPDATE external_identity SET customer_id = $2 WHERE principal_id = $1", x, customer)
	return x
}

// oaWantCompany checks which customer a person counts as; "" is none.
func (e *etEnv) oaWantCompany(t *testing.T, who string, person uuid.UUID, want string) {
	t.Helper()
	var got string
	if err := e.super.QueryRow(t.Context(), `SELECT coalesce(customer_id::text, '') FROM external_identity WHERE principal_id = $1`, person).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s: company %q, want %q", who, got, want)
	}
}

// oaShown is the after side of the customer's entry at a version, by path.
func (e *etEnv) oaShown(t *testing.T, c oaCustomer) map[string]string {
	t.Helper()
	var diff string
	if err := e.super.QueryRow(t.Context(), `SELECT diff::text FROM audit_log WHERE subject_type = 'external_customer' AND subject_id = $1 AND version_after = $2`, c.ID, c.Version).Scan(&diff); err != nil {
		t.Fatal(err)
	}
	var ops []struct {
		Path  string          `json:"path"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(diff), &ops); err != nil {
		t.Fatal(err)
	}
	shown := map[string]string{}
	for _, op := range ops {
		shown[op.Path] = string(op.Value)
	}
	return shown
}

// oaSeedPerson inserts an outside user who signs in by email, as nava-portal
// does, with one session.
func (e *etEnv) oaSeedPerson(t *testing.T, tenant uuid.UUID, email, state string) uuid.UUID {
	t.Helper()
	x, id := uuid.New(), uuid.New()
	_, domain, _ := strings.Cut(email, "@")
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, $3, true, now())`, []any{tenant, x, email}},
		{`INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, email_domain, state) VALUES ($1, $2, $3, 'email', $4, $5, $6)`, []any{tenant, id, x, email, domain, state}},
		{`INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at) VALUES ($1, sha256(convert_to($2::text, 'UTF8')), $3, now() + interval '1 day', now() + interval '1 hour')`, []any{tenant, uuid.NewString(), id}},
	} {
		if _, err := e.super.Exec(t.Context(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

// oaState is "<identity state> <enabled> <sessions>" of a person.
func (e *etEnv) oaState(t *testing.T, person uuid.UUID) (s string) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), `SELECT i.state || ' ' || p.enabled || ' ' ||
		(SELECT count(*) FROM external_session s WHERE s.tenant_id = i.tenant_id AND s.identity_id = i.id)
		FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
		WHERE i.principal_id = $1`, person).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *etEnv) oaWantState(t *testing.T, who string, person uuid.UUID, want string) {
	t.Helper()
	if got := e.oaState(t, person); got != want {
		t.Errorf("%s = %q (state, enabled, sessions), want %q", who, got, want)
	}
}

// oaEntries is "<subject type> <action> <subject id>" of every outside-access
// entry of tenant A, oldest first. It fails on an entry whose actor is not tenant A's
// admin, and on one that holds an address, a name or a free text of a test.
func (e *etEnv) oaEntries(t *testing.T) []string {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT subject_type || ' ' || action || ' ' || subject_id, actor_principal_id, audit_log::text || coalesce(diff::text, '')
		FROM audit_log WHERE tenant_id = $1 AND subject_type LIKE 'external\_%' ORDER BY id`, e.a.id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var (
			line, whole string
			actor       *uuid.UUID
		)
		if err := rows.Scan(&line, &actor, &whole); err != nil {
			t.Fatal(err)
		}
		if actor == nil || *actor != e.a.admin.PrincipalID {
			t.Errorf("%s: actor %v, want the admin who called", line, actor)
		}
		for _, private := range []string{"zelda", "@", "Personal Name", "hush"} {
			if strings.Contains(whole, private) {
				t.Errorf("%s holds %q: %s", line, private, whole)
			}
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// oaWantEntries checks the entries written since before.
func (e *etEnv) oaWantEntries(t *testing.T, what string, before []string, want ...string) []string {
	t.Helper()
	after := e.oaEntries(t)
	if got := after[len(before):]; !slices.Equal(got, want) {
		t.Errorf("%s wrote %q, want %q", what, got, want)
	}
	return after
}

// oaOps is every operation, against a customer, an invitation and a pending
// person of tenant A, each allowed as written.
type oaOp struct {
	id, method, path, ifMatch, body string
	want                            int
	table                           string // renamed for the 500
}

func (e *etEnv) oaOps(t *testing.T) []oaOp {
	t.Helper()
	c := e.oaAddCustomer(t, "Acme", "acme.example")
	v := e.oaInvite(t, "live@acme.example")
	p := e.oaSeedPerson(t, e.a.id, "waiting@acme.example", "pending").String()
	return []oaOp{
		{"getExternalAccessSettings", http.MethodGet, oaSettings, "", "", 200, "external_access_settings"},
		{"putExternalAccessSettings", http.MethodPut, oaSettings, `W/"0"`, `{"enabled":true}`, 200, "external_access_settings"},
		{"listExternalCustomers", http.MethodGet, oaCustomers, "", "", 200, "external_customer"},
		{"createExternalCustomer", http.MethodPost, oaCustomers, "", `{"name":"Beta","domains":["beta.example"]}`, 201, "external_customer"},
		{"getExternalCustomer", http.MethodGet, oaCustomers + "/" + c.ID, "", "", 200, "external_customer"},
		{"putExternalCustomer", http.MethodPut, oaCustomers + "/" + c.ID, `W/"1"`, `{"name":"Acme 2","domains":[]}`, 200, "external_customer"},
		{"listExternalInvitations", http.MethodGet, oaInvitations, "", "", 200, "external_invitation"},
		{"createExternalInvitation", http.MethodPost, oaInvitations, "", `{"email":"new@beta.example"}`, 201, "external_invitation"},
		{"withdrawExternalInvitation", http.MethodDelete, oaInvitations + "/" + v.ID, "", "", 204, "external_invitation"},
		{"listExternalUsers", http.MethodGet, oaUsers, "", "", 200, "external_identity"},
		{"approveExternalUser", http.MethodPost, oaUsers + "/" + p + ":approve", "", "", 200, "external_identity"},
		{"disableExternalUser", http.MethodPost, oaUsers + "/" + p + ":disable", "", "", 200, "external_identity"},
		{"enableExternalUser", http.MethodPost, oaUsers + "/" + p + ":enable", "", "", 200, "external_identity"},
	}
}

func (e *etEnv) oaSend(t *testing.T, op oaOp, token, key string) *httptest.ResponseRecorder {
	t.Helper()
	if op.method == http.MethodGet {
		key = ""
	}
	return e.doIf(t, op.method, op.path, token, key, op.ifMatch, op.body)
}

// Each refusal answers every operation alike and writes nothing; then every
// operation is sent allowed, so the refusals were not of a bad request. A
// replay of the allowed write gives the same answer and writes nothing.
//
// covers: getExternalAccessSettings 200 401 403 429 500
// covers: putExternalAccessSettings 200 400 401 403 429 500
// covers: listExternalCustomers 200 401 403 429 500
// covers: createExternalCustomer 201 400 401 403 429 500
// covers: getExternalCustomer 200 401 403 429 500
// covers: putExternalCustomer 200 400 401 403 429 500
// covers: listExternalInvitations 200 401 403 429 500
// covers: createExternalInvitation 201 400 401 403 429 500
// covers: withdrawExternalInvitation 204 400 401 403 429 500
// covers: listExternalUsers 200 401 403 429 500
// covers: approveExternalUser 200 400 401 403 429 500
// covers: disableExternalUser 200 400 401 403 429 500
// covers: enableExternalUser 200 400 401 403 429 500
func TestOutsideAccessOperationsRefusedAllowedAndReplayed(t *testing.T) {
	e := newETEnv(t)
	e.addOutsideToken(t)
	ops := e.oaOps(t)
	refuse := func(op oaOp, token, key string, status int, code problem.Code) {
		t.Helper()
		before := withoutIdempotencyKeys(e.rowCounts(t))
		rec := e.oaSend(t, op, token, key)
		if rec.Code != status || problemCode(rec) != code {
			t.Errorf("%s = %d %s, want %d %s", op.id, rec.Code, rec.Body, status, code)
		}
		if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
			t.Errorf("%s refused with %d changed rows:\nbefore %v\nafter  %v", op.id, status, before, after)
		}
	}
	for _, op := range ops {
		refuse(op, "", uuid.NewString(), http.StatusUnauthorized, problem.InvalidToken)
		for _, tok := range []string{"user-a", "lookalike-a"} {
			refuse(op, tok, uuid.NewString(), http.StatusForbidden, problem.Forbidden)
		}
		refuse(op, "outside-a", uuid.NewString(), http.StatusForbidden, problem.ExternalNotAllowed)
		if op.method != http.MethodGet {
			refuse(op, "admin-a", "", http.StatusBadRequest, problem.ValidationFailed)
		}
		e.lim.reset(false)
		refuse(op, "admin-a", uuid.NewString(), http.StatusTooManyRequests, problem.RateLimited)
		e.lim.reset(true)
		e.superExec(t, "ALTER TABLE "+op.table+" RENAME TO broken")
		rec := e.oaSend(t, op, "admin-a", uuid.NewString())
		e.superExec(t, "ALTER TABLE broken RENAME TO "+op.table)
		wantProblem(t, rec, http.StatusInternalServerError, problem.InternalError)
	}
	for _, op := range ops {
		key := uuid.NewString()
		first := e.oaSend(t, op, "admin-a", key)
		if first.Code != op.want {
			t.Fatalf("%s allowed = %d %s, want %d", op.id, first.Code, first.Body, op.want)
		}
		if op.method == http.MethodGet {
			continue
		}
		before := e.rowCounts(t)
		again := e.oaSend(t, op, "admin-a", key)
		if again.Code != first.Code || again.Body.String() != first.Body.String() || again.Header().Get("ETag") != first.Header().Get("ETag") {
			t.Errorf("%s replay = %d %s, want %d %s", op.id, again.Code, again.Body, first.Code, first.Body)
		}
		if after := e.rowCounts(t); !slices.Equal(before, after) {
			t.Errorf("%s replay changed rows:\nbefore %v\nafter  %v", op.id, before, after)
		}
	}
}

// CI-X22, routes: every action leaves exactly one entry naming the caller,
// and none holds an address, a name or a free text (oaEntries).
//
// covers: putExternalAccessSettings 200
// covers: approveExternalUser 200
func TestOutsideAccessWritesOneEntryEach(t *testing.T) {
	e := newETEnv(t)
	p := e.oaSeedPerson(t, e.a.id, "zelda.pending@acme.example", "pending").String()
	step := e.oaEntries(t)
	e.oaMustPut(t, `{"enabled":true,"support":{"name":"Personal Name","contact":"zelda@help.example"},"banner":"hush","consent":{"version":"hush","text":"hush"}}`)
	step = e.oaWantEntries(t, "settings", step, "external_access_settings create "+e.a.id.String())
	e.oaMustPut(t, `{"enabled":true,"support":{"name":"Personal Name 2"}}`)
	step = e.oaWantEntries(t, "settings again", step, "external_access_settings update "+e.a.id.String())
	e.oaMustPut(t, `{"enabled":true,"support":{"name":"Personal Name 2"}}`)
	step = e.oaWantEntries(t, "unchanged settings", step)
	c := e.oaAddCustomer(t, "Acme", "acme.example")
	step = e.oaWantEntries(t, "a customer", step, "external_customer create "+c.ID)
	c = e.oaSetDomains(t, c, "acme.example", "acme2.example")
	step = e.oaWantEntries(t, "a domain added", step, "external_customer update "+c.ID)
	if same := e.oaSetDomains(t, c, "acme2.example", "ACME.example"); same.Version != c.Version {
		t.Errorf("an unchanged customer went from version %d to %d", c.Version, same.Version)
	}
	step = e.oaWantEntries(t, "unchanged customer", step)
	v := e.oaInvite(t, "zelda.other@acme.example")
	step = e.oaWantEntries(t, "an invitation", step, "external_invitation create "+v.ID)
	for range 2 { // the second changes nothing
		if rec := e.oaWrite(t, http.MethodDelete, oaInvitations+"/"+v.ID, "", ""); rec.Code != http.StatusNoContent {
			t.Fatalf("withdraw = %d %s", rec.Code, rec.Body)
		}
	}
	step = e.oaWantEntries(t, "withdrawing twice", step, "external_invitation update "+v.ID)
	for _, a := range []struct {
		verb  string
		wrote []string
	}{
		{"approve", []string{"external_user state_change " + p}},
		{"disable", []string{"external_user disable " + p}},
		{"disable", nil},
		{"enable", []string{"external_user enable " + p}},
		{"enable", nil},
	} {
		oaDecode[oaPerson](t, e.oaWrite(t, http.MethodPost, oaUsers+"/"+p+":"+a.verb, "", ""), http.StatusOK)
		step = e.oaWantEntries(t, a.verb, step, a.wrote...)
	}
}

// CI-X22: if the entry fails, so does the change.
//
// covers: putExternalCustomer 500
// covers: disableExternalUser 500
func TestOutsideAccessChangeFailsWithItsEntry(t *testing.T) {
	e := newETEnv(t)
	person := e.oaSeedPerson(t, e.a.id, "zelda@gone.example", "active")
	for _, op := range e.oaOps(t) {
		if op.method == http.MethodGet {
			continue
		}
		before := withoutIdempotencyKeys(e.rowCounts(t))
		e.superExec(t, "ALTER TABLE audit_log RENAME TO broken")
		rec := e.oaSend(t, op, "admin-a", uuid.NewString())
		e.superExec(t, "ALTER TABLE broken RENAME TO audit_log")
		if op.id == "enableExternalUser" { // already enabled: nothing to write, nothing to fail
			continue
		}
		wantProblem(t, rec, http.StatusInternalServerError, problem.InternalError)
		if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
			t.Errorf("%s without its entry changed rows:\nbefore %v\nafter  %v", op.id, before, after)
		}
	}
	e.superExec(t, "ALTER TABLE audit_log RENAME TO broken")
	e.oaWrite(t, http.MethodPost, oaUsers+"/"+person.String()+":disable", "", "")
	e.superExec(t, "ALTER TABLE broken RENAME TO audit_log")
	e.oaWantState(t, "a person whose disable failed", person, "active true 1")
}

// The defaults, the version, and the refusals of a document. A refused one
// writes nothing.
//
// covers: getExternalAccessSettings 200
// covers: putExternalAccessSettings 200 412 422 428
func TestOutsideAccessSettingsDocument(t *testing.T) {
	e := newETEnvWith(t, server.WithPortalNewCodesPerDay(100))
	got := e.do(t, http.MethodGet, oaSettings, "admin-a", "", "")
	b := oaDecode[oaSettingsBody](t, got, http.StatusOK)
	if got.Header().Get("ETag") != `W/"0"` || b.Settings["enabled"] != false || b.Settings["registration"] != "invite_only" || len(b.Settings) != 13 || len(b.Warnings) != 0 {
		t.Errorf("defaults = %s %s", got.Header().Get("ETag"), got.Body)
	}
	before := withoutIdempotencyKeys(e.rowCounts(t))
	for _, im := range []string{"", "*"} {
		wantProblem(t, e.oaWrite(t, http.MethodPut, oaSettings, im, `{"nope":1}`), http.StatusPreconditionRequired, problem.IfMatchRequired)
	}
	stale := e.oaWrite(t, http.MethodPut, oaSettings, `W/"7"`, `{}`)
	wantProblem(t, stale, http.StatusPreconditionFailed, problem.VersionConflict)
	if stale.Header().Get("ETag") != `W/"0"` {
		t.Errorf("412 ETag = %q", stale.Header().Get("ETag"))
	}
	wantProblem(t, e.oaWrite(t, http.MethodPut, oaSettings, "garbage", `{}`), http.StatusPreconditionFailed, problem.VersionConflict)
	groupB := e.b.adminGroup.String()
	for body, want := range map[string]struct {
		code    problem.Code
		pointer string
	}{
		`{"methods":{"guest":true}}`:                     {problem.MethodNotAvailable, "/methods/guest"},
		`{"unknown":1}`:                                  {problem.InvalidExternalAccess, ""},
		`{"enabled":true,"enabled":true}`:                {problem.InvalidExternalAccess, ""},
		`{"registration":"anyone"}`:                      {problem.InvalidExternalAccess, "/registration"},
		`{"new_codes_per_day":101}`:                      {problem.InvalidExternalAccess, "/new_codes_per_day"},
		`{"types":{"nothing":{}}}`:                       {problem.InvalidExternalAccess, "/types/nothing"},
		`{"types":{"no\u0000\u002fthing":{}}}`:           {problem.InvalidExternalAccess, "/types"},
		`{"registration_notice_group":"` + groupB + `"}`: {problem.InvalidExternalAccess, "/registration_notice_group"},
	} {
		p := wantProblem(t, e.oaPut(t, body), http.StatusUnprocessableEntity, want.code)
		if len(p.Errors) != 1 || !strings.HasPrefix(p.Errors[0].Pointer, want.pointer) {
			t.Errorf("%s: errors = %+v, want one at %q", body, p.Errors, want.pointer)
		}
	}
	if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
		t.Errorf("refused settings changed rows:\nbefore %v\nafter  %v", before, after)
	}
	rec := e.oaPut(t, `{"enabled":true,"registration":"open","new_codes_per_day":100,"registration_notice_group":"`+e.a.adminGroup.String()+`"}`)
	b = oaDecode[oaSettingsBody](t, rec, http.StatusOK)
	if rec.Header().Get("ETag") != `W/"1"` || b.Settings["registration"] != "open" || b.Settings["public_domains"] != false ||
		len(b.Warnings) != 1 || b.Warnings[0].Code != "no_method" {
		t.Errorf("put = %s %s", rec.Header().Get("ETag"), rec.Body)
	}
	if again := e.do(t, http.MethodGet, oaSettings, "admin-a", "", ""); again.Body.String() != rec.Body.String() {
		t.Errorf("get after put = %s, want %s", again.Body, rec.Body)
	}
	// Tenant B still has its defaults.
	if other := e.do(t, http.MethodGet, oaSettings, "admin-b", "", ""); other.Header().Get("ETag") != `W/"0"` {
		t.Errorf("tenant B = %s", other.Body)
	}
}

// Company sign-in can be switched on, alone: somebody can sign in, so there is
// no no_method warning. Tenant B's settings do not change.
//
// covers: getExternalAccessSettings 200
// covers: putExternalAccessSettings 200
func TestOutsideAccessCompanySignInSwitchesOn(t *testing.T) {
	e := newETEnv(t)
	otherBefore := e.do(t, http.MethodGet, oaSettings, "admin-b", "", "")
	put := e.oaPut(t, `{"enabled":true,"methods":{"oidc":true}}`)
	b := oaDecode[oaSettingsBody](t, put, http.StatusOK)
	methods, _ := b.Settings["methods"].(map[string]any)
	if put.Header().Get("ETag") != `W/"1"` || methods["oidc"] != true || methods["email"] != false || methods["guest"] != false || len(b.Warnings) != 0 {
		t.Errorf("put = %s %s", put.Header().Get("ETag"), put.Body)
	}
	got := e.do(t, http.MethodGet, oaSettings, "admin-a", "", "")
	if got.Code != http.StatusOK || got.Body.String() != put.Body.String() {
		t.Errorf("get after put = %d %s, want %s", got.Code, got.Body, put.Body)
	}
	other := e.do(t, http.MethodGet, oaSettings, "admin-b", "", "")
	if other.Code != http.StatusOK || other.Header().Get("ETag") != `W/"0"` || other.Body.String() != otherBefore.Body.String() {
		t.Errorf("tenant B = %d %s %s, want %s", other.Code, other.Header().Get("ETag"), other.Body, otherBefore.Body)
	}
	if n := ecCount(t, e, "SELECT count(*) FROM external_access_settings"); n != 1 {
		t.Errorf("settings rows = %d, want 1 (tenant A's)", n)
	}
}

// S69's shorter document still loads, with the defaults for the rest.
//
// covers: getExternalAccessSettings 200
func TestOutsideAccessShortDocumentLoads(t *testing.T) {
	e := newETEnv(t)
	etSetSettings(t, e, e.a.id, `{"enabled":true,"types":{"incident":{"read":["note"]}}}`)
	rec := e.do(t, http.MethodGet, oaSettings, "admin-a", "", "")
	b := oaDecode[oaSettingsBody](t, rec, http.StatusOK)
	if rec.Header().Get("ETag") != `W/"1"` || b.Settings["registration"] != "invite_only" || len(b.Settings) != 13 || !strings.Contains(rec.Body.String(), `"write":[]`) {
		t.Errorf("short document = %s %s", rec.Header().Get("ETag"), rec.Body)
	}
}

// CI-X13, settings part: exposing a type with a writable unique field, or
// with no requester column, is refused and writes nothing, access on or off.
//
// covers: putExternalAccessSettings 422
func TestOutsideAccessSettingsRefuseWhatAPublishRefuses(t *testing.T) {
	e := newETEnv(t)
	etCreateWithRequester(t, e, etSerial)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-plain", etBody("plain", "PLN")); rec.Code != http.StatusCreated {
		t.Fatalf("plain type = %d %s", rec.Code, rec.Body)
	}
	before := e.oaEntries(t)
	for _, enabled := range []string{"true", "false"} {
		p := wantProblem(t, e.oaPut(t, `{"enabled":`+enabled+`,"types":{"incident":{"read":["serial"],"write":["note","serial"]}}}`), http.StatusUnprocessableEntity, problem.ExternalUniqueField)
		if got := pointers(p); !slices.Equal(got, []string{"/types/incident/write/1"}) {
			t.Errorf("unique field pointers = %v", got)
		}
		p = wantProblem(t, e.oaPut(t, `{"enabled":`+enabled+`,"types":{"plain":{"read":["note"]}}}`), http.StatusUnprocessableEntity, problem.ExternalRequesterMissing)
		if got := pointers(p); !slices.Equal(got, []string{"/types/plain"}) {
			t.Errorf("requester pointers = %v", got)
		}
	}
	p := wantProblem(t, e.oaPut(t, `{"types":{"incident":{"read":["note","nope"]}}}`), http.StatusUnprocessableEntity, problem.InvalidExternalAccess)
	if got := pointers(p); !slices.Equal(got, []string{"/types/incident/read/1"}) {
		t.Errorf("unknown field pointers = %v", got)
	}
	e.oaWantEntries(t, "refused settings", before)
	if n := ecCount(t, e, "SELECT count(*) FROM external_access_settings"); n != 0 {
		t.Errorf("settings rows = %d, want 0", n)
	}
	// Readable only is allowed; short_description is required and unlisted,
	// so outside users could not create one, and the state has a default.
	b := e.oaMustPut(t, `{"enabled":true,"methods":{"email":true},"types":{"incident":{"read":["serial"],"write":["note"]}}}`)
	if len(b.Warnings) != 2 || b.Warnings[0].Code != "no_org_unit" || b.Warnings[1].Code != "required_field_not_listed" ||
		b.Warnings[1].Type != "incident" || !slices.Equal(b.Warnings[1].Fields, []string{"short_description"}) {
		t.Errorf("warnings = %+v", b.Warnings)
	}
	// Listed as readable only, the required field still cannot be filled.
	b = e.oaMustPut(t, `{"enabled":true,"methods":{"email":true},"types":{"incident":{"read":["short_description"],"write":["note"]}}}`)
	if len(b.Warnings) != 2 || b.Warnings[1].Code != "required_field_not_writable" || !slices.Equal(b.Warnings[1].Fields, []string{"short_description"}) {
		t.Errorf("warnings of a read-only required field = %+v", b.Warnings)
	}
}

// Lock order: a publish locks its type's row, then takes the outside-access
// lock. The settings write takes the lock and only reads the type, so it
// finishes while the type's row is locked, and waits while the lock is held.
//
// covers: putExternalAccessSettings 200
func TestOutsideAccessSettingsNeverLockATypesRow(t *testing.T) {
	e := newETEnv(t)
	etCreateWithRequester(t, e, "")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	hold := func(sql string, args ...any) pgx.Tx {
		t.Helper()
		tx, err := e.super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	put := func(version int, name string) <-chan int {
		done := make(chan int, 1)
		go func() {
			req := httptest.NewRequestWithContext(ctx, http.MethodPut, oaSettings, strings.NewReader(`{"types":{"incident":{"read":["note"]}},"banner":"`+name+`"}`))
			req.Header.Set("Authorization", "Bearer admin-a")
			req.Header.Set("Idempotency-Key", "lock-"+name)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("If-Match", fmt.Sprintf(`W/"%d"`, version))
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, req)
			done <- rec.Code
		}()
		return done
	}
	wait := func(done <-chan int) int {
		select {
		case code := <-done:
			return code
		case <-time.After(10 * time.Second):
			return 0
		}
	}
	row := hold(`SELECT 1 FROM entity_definitions WHERE tenant_id = $1 FOR UPDATE`, e.a.id)
	code := wait(put(0, "one"))
	if err := row.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusOK {
		t.Fatalf("settings while a publish holds the type's row = %d, want 200 without waiting (0 is a wait)", code)
	}
	lock := hold(`SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))`, e.a.id)
	done := put(1, "two")
	select {
	case code := <-done:
		t.Errorf("settings while the lock is held = %d, want it to wait", code)
		done = nil
	case <-time.After(500 * time.Millisecond):
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if done != nil {
		if code := wait(done); code != http.StatusOK {
			t.Errorf("settings after the lock is free = %d, want 200", code)
		}
	}
}

// Rule 1: every outside-access write takes the tenant's lock, so none can pass
// a sign-in that holds it (P17-10). Each waits while the lock is held, and
// succeeds once it is free.
//
// covers: putExternalCustomer 200
// covers: createExternalInvitation 201
// covers: withdrawExternalInvitation 204
func TestOutsideAccessWritesWaitForTheLock(t *testing.T) {
	e := newETEnv(t)
	n := 0
	for _, op := range e.oaOps(t) {
		if op.method == http.MethodGet {
			continue
		}
		n++
		lock, err := e.super.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lock.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))`, e.a.id); err != nil {
			t.Fatal(err)
		}
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- e.oaSend(t, op, "admin-a", "wait-"+op.id) }()
		var early *httptest.ResponseRecorder
		select {
		case early = <-done:
			t.Errorf("%s while the lock is held = %d, want it to wait", op.id, early.Code)
		case <-time.After(300 * time.Millisecond):
		}
		if err := lock.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		if early != nil {
			continue
		}
		select {
		case rec := <-done:
			if rec.Code != op.want {
				t.Errorf("%s after the lock is free = %d %s, want %d", op.id, rec.Code, rec.Body, op.want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not finish after the lock is free", op.id)
		}
	}
	if n != 8 {
		t.Errorf("%d writes checked, want 8", n)
	}
}

// CI-X13: the settings race the create of a type they may not expose. A
// unique field can only be added at create, so that is the publish that
// conflicts. Whatever the order, the two never both succeed, and neither is a
// deadlock.
//
// covers: putExternalAccessSettings 422
func TestOutsideAccessSettingsRaceAPublish(t *testing.T) {
	e := newETEnv(t)
	e.noTestACL = true
	const doc = `{"types":{"incident":{"write":["serial"]}}}`
	var wg sync.WaitGroup
	var create, put *httptest.ResponseRecorder
	wg.Add(2)
	go func() {
		defer wg.Done()
		create = e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "race-create", etCreateBody(etSerial))
	}()
	go func() {
		defer wg.Done()
		put = e.doIf(t, http.MethodPut, oaSettings, "admin-a", "race-put", `W/"0"`, doc)
	}()
	wg.Wait()
	if create.Code != http.StatusCreated || put.Code != http.StatusUnprocessableEntity {
		t.Errorf("create = %d %s, settings = %d %s; want 201 and 422", create.Code, create.Body, put.Code, put.Body)
	}
	// Many at once, each with the type and the lock: all finish, none fails.
	publishes, settings := make(chan int, 8), make(chan int, 8)
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			extra := etSerial + fmt.Sprintf(`"extra%d": {"type": "string"}, `, i)
			publishes <- e.do(t, http.MethodPost, etVersionsPath, "admin-a", fmt.Sprintf("race-v%d", i), etReqPublish(t, extra)).Code
		}()
		go func() {
			defer wg.Done()
			settings <- e.doIf(t, http.MethodPut, oaSettings, "admin-a", fmt.Sprintf("race-p%d", i), `W/"0"`, `{"types":{"incident":{"read":["serial"]}}}`).Code
		}()
	}
	wg.Wait()
	for what, r := range map[string]struct {
		codes chan int
		ok    int
	}{"publish": {publishes, http.StatusCreated}, "settings write": {settings, http.StatusOK}} {
		close(r.codes)
		succeeded := 0
		for code := range r.codes {
			if code >= http.StatusInternalServerError {
				t.Errorf("a racing %s = %d", what, code)
			}
			if code == r.ok {
				succeeded++
			}
		}
		if succeeded == 0 {
			t.Errorf("no racing %s succeeded, so nothing raced", what)
		}
	}
}

// Customers: another customer's domain, a public domain, a stale version,
// paging, and another tenant's id.
//
// covers: listExternalCustomers 200 400
// covers: createExternalCustomer 201 409 422
// covers: getExternalCustomer 200 400 404
// covers: putExternalCustomer 200 404 409 412 422 428
func TestExternalCustomers(t *testing.T) {
	e := newETEnv(t)
	acme, beta := e.oaAddCustomer(t, "Acme", "Acme.Example", "a.example"), e.oaAddCustomer(t, "Beta", "beta.example")
	if !acme.Enabled || acme.Version != 1 || !slices.Equal(acme.Domains, []string{"a.example", "acme.example"}) {
		t.Errorf("created = %+v", acme)
	}
	at := oaCustomers + "/" + acme.ID
	before := withoutIdempotencyKeys(e.rowCounts(t))
	wantProblem(t, e.oaWrite(t, http.MethodPost, oaCustomers, "", `{"name":"C","domains":["beta.example"]}`), http.StatusConflict, problem.DomainTaken)
	wantProblem(t, e.oaWrite(t, http.MethodPost, oaCustomers, "", `{"name":"C","domains":["gmail.com"]}`), http.StatusUnprocessableEntity, problem.PublicDomain)
	secret := e.oaWrite(t, http.MethodPost, oaCustomers, "", `{"name":"AKIA`+strings.Repeat("A", 16)+`"}`)
	wantProblem(t, secret, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
	if strings.Contains(secret.Body.String(), "AKIA") {
		t.Errorf("the refusal repeats the secret: %s", secret.Body)
	}
	wantProblem(t, e.oaWrite(t, http.MethodPost, oaCustomers, "", `{"name":""}`), http.StatusUnprocessableEntity, problem.InvalidExternalAccess)
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, `W/"1"`, `{"name":"Acme","domains":["beta.example"]}`), http.StatusConflict, problem.DomainTaken)
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, `W/"1"`, `{"name":"Acme","domains":["acme.example","gmail.com"]}`), http.StatusUnprocessableEntity, problem.PublicDomain)
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, `W/"1"`, `{"name":"Acme","domains":["x"]}`), http.StatusUnprocessableEntity, problem.InvalidExternalAccess)
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, "", `{"name":"Acme"}`), http.StatusPreconditionRequired, problem.IfMatchRequired)
	if stale := e.oaWrite(t, http.MethodPut, at, `W/"2"`, `{"name":"Acme"}`); stale.Header().Get("ETag") != `W/"1"` {
		t.Errorf("stale = %d %s", stale.Code, stale.Body)
	} else {
		wantProblem(t, stale, http.StatusPreconditionFailed, problem.VersionConflict)
	}
	for _, id := range []string{acme.ID, uuid.NewString()} { // B sees A's customer as one that does not exist
		wantProblem(t, e.do(t, http.MethodGet, oaCustomers+"/"+id, "admin-b", "", ""), http.StatusNotFound, problem.NotFound)
		wantProblem(t, e.doIf(t, http.MethodPut, oaCustomers+"/"+id, "admin-b", uuid.NewString(), `W/"1"`, `{"name":"Mine"}`), http.StatusNotFound, problem.NotFound)
	}
	wantProblem(t, e.do(t, http.MethodGet, oaCustomers+"/not-a-uuid", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.do(t, http.MethodGet, oaCustomers+"?limit=0", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
		t.Errorf("refused writes changed rows:\nbefore %v\nafter  %v", before, after)
	}

	type page struct {
		Items     []oaCustomer `json:"items"`
		NextAfter string       `json:"next_after"`
	}
	one := oaDecode[page](t, e.do(t, http.MethodGet, oaCustomers+"?limit=1", "admin-a", "", ""), http.StatusOK)
	two := oaDecode[page](t, e.do(t, http.MethodGet, oaCustomers+"?limit=1&after="+one.NextAfter, "admin-a", "", ""), http.StatusOK)
	if len(one.Items) != 1 || one.Items[0].ID != beta.ID || len(two.Items) != 1 || two.Items[0].ID != acme.ID || two.NextAfter != "" {
		t.Errorf("pages = %+v, %+v; want newest first, one each", one, two)
	}
	if none := oaDecode[page](t, e.do(t, http.MethodGet, oaCustomers, "admin-b", "", ""), http.StatusOK); len(none.Items) != 0 {
		t.Errorf("tenant B lists %+v", none.Items)
	}

	// public_domains controls accepting a public domain, and nothing else.
	e.oaMustPut(t, `{"public_domains":true,"registration":"open"}`)
	acme = e.oaSetDomains(t, acme, "acme.example", "gmail.com")
	// Off again, the domain accepted before does not block another change.
	e.oaMustPut(t, `{"public_domains":false,"registration":"open"}`)
	if acme = e.oaSetDomains(t, acme, "gmail.com"); !slices.Equal(acme.Domains, []string{"gmail.com"}) {
		t.Errorf("domains = %v", acme.Domains)
	}
	// The same domain in another tenant is not taken.
	if rec := e.do(t, http.MethodPost, oaCustomers, "admin-b", "b-beta", `{"name":"Beta","domains":["beta.example"]}`); rec.Code != http.StatusCreated {
		t.Errorf("tenant B's customer = %d %s", rec.Code, rec.Body)
	}
}

// covers: listExternalInvitations 200 400
// covers: createExternalInvitation 201 409 422
// covers: withdrawExternalInvitation 204 404
func TestExternalInvitations(t *testing.T) {
	e := newETEnv(t)
	c := e.oaAddCustomer(t, "Acme")
	v := oaDecode[oaInvitation](t, e.oaWrite(t, http.MethodPost, oaInvitations, "", `{"email":"New@Acme.example","customer_id":"`+c.ID+`"}`), http.StatusCreated)
	if v.Email != "new@acme.example" || v.State != "live" || v.CustomerID == nil || *v.CustomerID != c.ID || v.ExpiresAt.Sub(v.CreatedAt).Round(time.Minute) != 14*24*time.Hour {
		t.Errorf("invitation = %+v, want live for 14 days", v)
	}
	entries := e.oaEntries(t)
	wantProblem(t, e.oaWrite(t, http.MethodPost, oaInvitations, "", `{"email":"new@acme.example"}`), http.StatusConflict, problem.AlreadyInvited)
	inB := oaDecode[oaCustomer](t, e.do(t, http.MethodPost, oaCustomers, "admin-b", "b-c", `{"name":"B"}`), http.StatusCreated)
	for body, pointer := range map[string]string{
		`{"email":"nobody"}`: "/email",
		`{"email":"x@acme.example","customer_id":"` + inB.ID + `"}`:      "/customer_id",
		`{"email":"x@acme.example","expires_at":"2020-01-01T00:00:00Z"}`: "/expires_at",
	} {
		p := wantProblem(t, e.oaWrite(t, http.MethodPost, oaInvitations, "", body), http.StatusUnprocessableEntity, problem.InvalidExternalAccess)
		if got := pointers(p); !slices.Equal(got, []string{pointer}) {
			t.Errorf("%s: pointers = %v", body, got)
		}
	}
	for _, id := range []string{v.ID, uuid.NewString()} {
		wantProblem(t, e.do(t, http.MethodDelete, oaInvitations+"/"+id, "admin-b", uuid.NewString(), ""), http.StatusNotFound, problem.NotFound)
	}
	wantProblem(t, e.do(t, http.MethodGet, oaInvitations+"?limit=201", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	if n := ecCount(t, e, "SELECT count(*) FROM external_invitation"); n != 1 {
		t.Errorf("invitations = %d, want 1: a refusal writes nothing", n)
	}

	// Expired: inviting again withdraws the old one first, with its entry.
	e.superExec(t, "UPDATE external_invitation SET expires_at = now() - interval '1 hour' WHERE id = $1", v.ID)
	if n := len(e.oaEntries(t)) - len(entries); n != 0 {
		t.Errorf("%d entries of refused invitations, want 0", n)
	}
	second := e.oaInvite(t, "new@acme.example")
	e.oaWantEntries(t, "inviting again after expiry", entries, "external_invitation update "+v.ID, "external_invitation create "+second.ID)
	list := oaDecode[struct{ Items []oaInvitation }](t, e.do(t, http.MethodGet, oaInvitations, "admin-a", "", ""), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].ID != second.ID || list.Items[0].State != "live" || list.Items[1].State != "withdrawn" {
		t.Errorf("invitations = %+v, want the new one live and the old one withdrawn", list.Items)
	}
}

// Inviting someone who already signs in with exactly that address uses the
// invitation at once and approves them if they wait. It never enables anyone.
//
// covers: createExternalInvitation 201
func TestInvitingAPendingPerson(t *testing.T) {
	e := newETEnv(t)
	seed := func(email, state string) uuid.UUID { return e.oaSeedPerson(t, e.a.id, email, state) }
	exact, base, disabled := seed("one@acme.example", "pending"), seed("two@acme.example", "pending"), seed("three@acme.example", "pending")
	there := e.oaSeedPerson(t, e.b.id, "one@acme.example", "pending")
	e.superExec(t, "UPDATE principals SET enabled = false WHERE id = $1", disabled)

	before := e.oaEntries(t)
	v := e.oaInvite(t, "One@acme.example")
	if v.State != "used" || v.UsedAt == nil {
		t.Errorf("invitation = %+v, want used at once", v)
	}
	before = e.oaWantEntries(t, "inviting a pending person", before, "external_invitation create "+v.ID, "external_user state_change "+exact.String())
	e.oaWantState(t, "the invited person", exact, "active true 1")
	e.oaWantState(t, "tenant B's person with the address", there, "pending true 1")

	if v = e.oaInvite(t, "two+tag@acme.example"); v.State != "live" {
		t.Errorf("invitation of a tagged address = %+v, want live", v)
	}
	before = e.oaWantEntries(t, "inviting a tagged address", before, "external_invitation create "+v.ID)
	e.oaWantState(t, "the person at the address with no tag", base, "pending true 1")

	v = e.oaInvite(t, "three@acme.example")
	before = e.oaWantEntries(t, "inviting a disabled person", before, "external_invitation create "+v.ID, "external_user state_change "+disabled.String())
	e.oaWantState(t, "the disabled person", disabled, "active false 1")

	v = e.oaInvite(t, "one@acme.example") // the used one does not count as live
	e.oaWantEntries(t, "inviting an active person", before, "external_invitation create "+v.ID)
}

// People: the list, the actions, and that a staff id and another tenant's id
// do not exist here.
//
// covers: listExternalUsers 200 400
// covers: approveExternalUser 200 404 409
// covers: disableExternalUser 200 404
// covers: enableExternalUser 200 404
func TestExternalUsers(t *testing.T) {
	e := newETEnv(t)
	p, q := e.oaSeedPerson(t, e.a.id, "p@acme.example", "pending"), e.oaSeedPerson(t, e.a.id, "q@acme.example", "active")
	there := e.oaSeedPerson(t, e.b.id, "p@acme.example", "pending")
	act := func(id uuid.UUID, verb string) *httptest.ResponseRecorder {
		return e.oaWrite(t, http.MethodPost, oaUsers+"/"+id.String()+":"+verb, "", "")
	}
	before := e.oaEntries(t)
	for _, verb := range []string{"approve", "disable", "enable"} {
		for who, id := range map[string]uuid.UUID{"staff": e.a.user.PrincipalID, "tenant B's person": there, "nobody": uuid.New()} {
			if rec := act(id, verb); rec.Code != http.StatusNotFound || problemCode(rec) != problem.NotFound {
				t.Errorf("%s %s = %d %s, want 404", verb, who, rec.Code, rec.Body)
			}
		}
		wantProblem(t, e.oaWrite(t, http.MethodPost, oaUsers+"/not-a-uuid:"+verb, "", ""), http.StatusBadRequest, problem.ValidationFailed)
	}
	if n := ecCount(t, e, "SELECT count(*) FROM principals WHERE NOT enabled"); n != 0 {
		t.Errorf("%d principals disabled by a refused action", n)
	}
	wantProblem(t, act(q, "approve"), http.StatusConflict, problem.NotPending)
	e.oaWantEntries(t, "refused actions", before)

	if got := oaDecode[oaPerson](t, act(p, "disable"), http.StatusOK); got.Enabled || got.Identities[0].State != "pending" {
		t.Errorf("disabled = %+v", got)
	}
	e.oaWantState(t, "the disabled person", p, "pending false 0")
	e.oaWantState(t, "another person", q, "active true 1")
	e.oaWantState(t, "tenant B's person", there, "pending true 1")
	if got := oaDecode[oaPerson](t, act(p, "approve"), http.StatusOK); got.Enabled || got.Identities[0].State != "active" {
		t.Errorf("approved while disabled = %+v, want active and still disabled", got)
	}
	if got := oaDecode[oaPerson](t, act(p, "enable"), http.StatusOK); !got.Enabled {
		t.Errorf("enabled = %+v", got)
	}

	wantProblem(t, e.do(t, http.MethodGet, oaUsers+"?limit=0", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	type page struct {
		Items     []oaPerson `json:"items"`
		NextAfter string     `json:"next_after"`
	}
	got, after := []string{}, ""
	for range 3 {
		path := oaUsers + "?limit=1"
		if after != "" {
			path += "&after=" + after
		}
		pg := oaDecode[page](t, e.do(t, http.MethodGet, path, "admin-a", "", ""), http.StatusOK)
		for _, i := range pg.Items {
			got = append(got, i.ID)
		}
		if after = pg.NextAfter; after == "" {
			break
		}
	}
	want := []string{p.String(), q.String()}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("listed %v, want exactly the tenant's two outside users %v", got, want)
	}
}

// Sessions, rule 3: newly blocking a domain ends the sessions of everyone at
// it, and no other's, in this tenant only.
//
// covers: putExternalAccessSettings 200
func TestBlockingADomainEndsItsSessions(t *testing.T) {
	e := newETEnv(t)
	at := e.oaSeedPerson(t, e.a.id, "p@bad.example", "active")
	invited := e.oaSeedPerson(t, e.a.id, "i@bad.example", "active")
	sub := e.oaSeedPerson(t, e.a.id, "p@sub.bad.example", "active")
	there := e.oaSeedPerson(t, e.b.id, "p@bad.example", "active")
	e.oaInvite(t, "i@bad.example")
	e.oaMustPut(t, `{"enabled":true,"blocked_domains":["bad.example"]}`)
	e.oaWantState(t, "a person at the blocked domain", at, "active true 0")
	e.oaWantState(t, "an invited person at the blocked domain", invited, "active true 0")
	e.oaWantState(t, "a person at a subdomain", sub, "active true 1")
	e.oaWantState(t, "tenant B's person", there, "active true 1")
}

// Removed domain: without a personal invitation, or with one withdrawn or
// expired unused, a person goes back to pending and loses their sessions; a
// live or used one keeps both. Whoever counted as the company no longer does,
// unless such an invitation names it (TICK-1918). The same in every
// registration mode. Accepting the domain again, or approving the person,
// gives nobody the company back. One entry, with the counts and no name.
//
// covers: putExternalCustomer 200
func TestRemovingADomainMovesPeopleBackToPending(t *testing.T) {
	for _, mode := range []string{"invite_only", "approval", "open"} {
		t.Run(mode, func(t *testing.T) {
			e := newETEnv(t)
			e.oaMustPut(t, `{"enabled":true,"registration":"`+mode+`"}`)
			c, other := e.oaAddCustomer(t, "Acme", "acme.example", "kept.example"), e.oaAddCustomer(t, "Globex", "globex.example")
			seed := func(email, state string) uuid.UUID { return e.oaSeedPersonOf(t, e.a.id, c.ID, email, state) }
			withdrawn, expired, used := e.oaInviteTo(t, "withdrawn@acme.example", c), e.oaInviteTo(t, "expired@acme.example", c), e.oaInviteTo(t, "used@acme.example", c)
			e.oaInviteTo(t, "live@acme.example", c)
			e.oaInviteTo(t, "elsewhere@acme.example", other)
			e.oaInvite(t, "nowhere@acme.example")
			if rec := e.oaWrite(t, http.MethodDelete, oaInvitations+"/"+withdrawn.ID, "", ""); rec.Code != http.StatusNoContent {
				t.Fatalf("withdraw = %d %s", rec.Code, rec.Body)
			}
			e.superExec(t, "UPDATE external_invitation SET expires_at = now() - interval '1 hour' WHERE id = $1", expired.ID)
			e.superExec(t, "UPDATE external_invitation SET used_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE id = $1", used.ID)
			there := oaDecode[oaCustomer](t, e.do(t, http.MethodPost, oaCustomers, "admin-b", "b-acme", `{"name":"Acme","domains":["acme.example"]}`), http.StatusCreated)
			none := seed("none@acme.example", "active")
			people := []struct {
				who     string
				id      uuid.UUID
				before  string
				after   string
				company string // after
			}{
				{"no invitation", none, "active true 1", "pending true 0", ""},
				{"a tag of an invited address", seed("live+tag@acme.example", "active"), "active true 1", "pending true 0", ""},
				{"withdrawn invitation", seed("withdrawn@acme.example", "active"), "active true 1", "pending true 0", ""},
				{"expired unused invitation", seed("expired@acme.example", "active"), "active true 1", "pending true 0", ""},
				{"live invitation", seed("live@acme.example", "active"), "active true 1", "active true 1", c.ID},
				{"used invitation", seed("used@acme.example", "active"), "active true 1", "active true 1", c.ID},
				{"live invitation to another company", seed("elsewhere@acme.example", "active"), "active true 1", "active true 1", ""},
				{"live invitation to no company", seed("nowhere@acme.example", "active"), "active true 1", "active true 1", ""},
				{"already pending", seed("waiting@acme.example", "pending"), "pending true 1", "pending true 0", ""},
				{"another domain", seed("none@kept.example", "active"), "active true 1", "active true 1", c.ID},
				{"another company", e.oaSeedPersonOf(t, e.a.id, other.ID, "globex@acme.example", "active"), "active true 1", "pending true 0", other.ID},
				{"tenant B, same address", e.oaSeedPersonOf(t, e.b.id, there.ID, "none@acme.example", "active"), "active true 1", "active true 1", there.ID},
			}
			for _, p := range people {
				e.oaWantState(t, "before: "+p.who, p.id, p.before)
			}
			step := e.oaEntries(t)
			c = e.oaSetDomains(t, c, "kept.example")
			step = e.oaWantEntries(t, "removing a domain", step, "external_customer update "+c.ID)
			shown := e.oaShown(t, c)
			if shown["/people_moved_to_pending"] != "5" || shown["/people_company_cleared"] != "7" || shown["/removed_domains"] != `["acme.example"]` {
				t.Errorf("entry = %v, want 5 people moved to pending, 7 cleared and acme.example removed", shown)
			}
			for _, p := range people {
				e.oaWantState(t, p.who, p.id, p.after)
				e.oaWantCompany(t, p.who, p.id, p.company)
			}
			c = e.oaSetDomains(t, c, "acme.example", "kept.example")
			step = e.oaWantEntries(t, "accepting the domain again", step, "external_customer update "+c.ID)
			if _, ok := e.oaShown(t, c)["/people_company_cleared"]; ok {
				t.Error("an entry that removed no domain shows people_company_cleared")
			}
			for _, p := range people {
				e.oaWantState(t, "after accepting again: "+p.who, p.id, p.after)
				e.oaWantCompany(t, "after accepting again: "+p.who, p.id, p.company)
			}
			if rec := e.oaWrite(t, http.MethodPost, oaUsers+"/"+none.String()+":approve", "", ""); rec.Code != http.StatusOK {
				t.Fatalf("approve = %d %s", rec.Code, rec.Body)
			}
			e.oaWantEntries(t, "approving", step, "external_user state_change "+none.String())
			e.oaWantState(t, "approved", none, "active true 0")
			e.oaWantCompany(t, "approved", none, "")
		})
	}
}

// Two domains removed in one request, with people who sign in through the
// company's own connection: they are matched by the address the company gave,
// in lower case. A refused request clears nobody, and a replay writes once.
//
// covers: putExternalCustomer 200 404 412 422
func TestRemovingDomainsClearsTheCompany(t *testing.T) {
	e := newETEnv(t)
	c := e.oaAddCustomer(t, "Acme", "one.example", "two.example", "kept.example", "empty.example")
	e.oaInviteTo(t, "invited@two.example", c)
	connection := uuid.New()
	e.superExec(t, "SET session_replication_role = replica") // no operator's entry for the bare connection
	e.superExec(t, `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id) VALUES ($1, $2, $3, 'Acme staff', 'https://idp.one.example', 'nava')`, e.a.id, connection, c.ID)
	e.superExec(t, "RESET session_replication_role")
	viaCompany := func(email string) uuid.UUID {
		x := e.oaSeedPersonOf(t, e.a.id, c.ID, email, "active")
		e.superExec(t, "UPDATE external_identity SET method = 'oidc', connection_id = $2, subject = 'sub-' || id, email_domain = lower(email_domain) WHERE principal_id = $1", x, connection)
		return x
	}
	one, two := e.oaSeedPersonOf(t, e.a.id, c.ID, "p@one.example", "active"), viaCompany("Q@Two.example")
	invited, kept := viaCompany("Invited@Two.example"), e.oaSeedPersonOf(t, e.a.id, c.ID, "p@kept.example", "active")
	want := func(when, removed string) {
		t.Helper()
		for who, p := range map[string]struct {
			id      uuid.UUID
			company string
		}{"at the first domain": {one, removed}, "through the connection": {two, removed}, "invited, through the connection": {invited, c.ID}, "at a kept domain": {kept, c.ID}} {
			e.oaWantCompany(t, when+": "+who, p.id, p.company)
		}
	}

	at, before := oaCustomers+"/"+c.ID, e.oaEntries(t)
	const both = `{"name":"Acme","domains":["kept.example","empty.example"]}`
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, `W/"2"`, both), http.StatusPreconditionFailed, problem.VersionConflict)
	wantProblem(t, e.doIf(t, http.MethodPut, at, "admin-b", uuid.NewString(), `W/"1"`, both), http.StatusNotFound, problem.NotFound)
	wantProblem(t, e.oaWrite(t, http.MethodPut, at, `W/"1"`, `{"name":"Acme","domains":["kept.example","gmail.com"]}`), http.StatusUnprocessableEntity, problem.PublicDomain)
	want("after refusals", c.ID)
	before = e.oaWantEntries(t, "refused removals", before)

	first := e.doIf(t, http.MethodPut, at, "admin-a", "remove-both", `W/"1"`, both)
	c = oaDecode[oaCustomer](t, first, http.StatusOK)
	if again := e.doIf(t, http.MethodPut, at, "admin-a", "remove-both", `W/"1"`, both); again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("replay = %d %s, want the first answer %s", again.Code, again.Body, first.Body)
	}
	before = e.oaWantEntries(t, "removing two domains, sent twice", before, "external_customer update "+c.ID)
	if shown := e.oaShown(t, c); shown["/people_moved_to_pending"] != "2" || shown["/people_company_cleared"] != "2" || shown["/removed_domains"] != `["one.example","two.example"]` {
		t.Errorf("entry = %v, want 2 moved, 2 cleared and both domains", shown)
	}
	want("after the removal", "")

	c = e.oaSetDomains(t, c, "kept.example")
	e.oaWantEntries(t, "removing a domain nobody is at", before, "external_customer update "+c.ID)
	if shown := e.oaShown(t, c); shown["/people_company_cleared"] != "0" {
		t.Errorf("entry = %v, want people_company_cleared 0", shown)
	}
}

// A first sign-in that commits just before the removal: the removal waits for
// its lock and then clears the new person. The other order is
// TestRemovedDomainRacingAFirstSignIn in internal/portal.
//
// covers: putExternalCustomer 200
func TestRemovedDomainClearsASignInThatWentFirst(t *testing.T) {
	e := newETEnv(t)
	c := e.oaAddCustomer(t, "Acme", "acme.example")
	signIn, err := e.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = signIn.Rollback(context.Background()) }()
	if err := externalaccess.LockShared(t.Context(), signIn, e.a.id); err != nil {
		t.Fatal(err)
	}
	person := uuid.New()
	if _, err := signIn.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, $2, 'external', 'new@acme.example', true, now())`, e.a.id, person); err != nil {
		t.Fatal(err)
	}
	if _, err := signIn.Exec(t.Context(), `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
		VALUES ($1, gen_random_uuid(), $2, 'email', 'new@acme.example', $3, 'acme.example', 'active')`, e.a.id, person, c.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- e.doIf(t, http.MethodPut, oaCustomers+"/"+c.ID, "admin-a", "race-removal", `W/"1"`, `{"name":"Acme","domains":[]}`)
	}()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waits bool
		if err := signIn.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND pg_backend_pid() = ANY (pg_blocking_pids(pid)))").Scan(&waits); err != nil {
			t.Fatal(err)
		}
		if waits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the removal never waited for the sign-in")
		}
	}
	if err := signIn.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rec := <-done; rec.Code != http.StatusOK {
		t.Fatalf("removal = %d %s", rec.Code, rec.Body)
	}
	e.oaWantCompany(t, "who signed in first", person, "")
	e.oaWantState(t, "who signed in first", person, "pending true 0")
}

// Rule 6 and E1-7: staff read as the support name; and when staff move a
// ticket from one outside person to another, the first one's reply reads as
// another person's, never as support's, with no id and no name.
//
// covers: listRecordComments 200
// covers: patchRecord 200
func TestOutsideLabelsAfterATicketMoves(t *testing.T) {
	e, first := newPortalEnv(t)
	second := e.oaSeedPerson(t, e.a.id, "second@other.example", "active")
	e.tokens["outside-2"] = identity.Principal{TenantID: e.a.id, PrincipalID: second, Kind: identity.PrincipalKindExternal, ExternalMethod: "email"}
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		authz.Rule{ID: "outside", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{first, second}}})
	e.oaMustPut(t, strings.Replace(portalOpen, `{"enabled": true,`, `{"enabled": true, "support": {"name": "Acme Care"},`, 1))

	ticket := e.mustCreateRec(t, "outside-a", "portal", "xm-own", `{"short_description": "mine"}`)
	path := "/api/v1/records/portal/" + ticket.ID + "/comments"
	for token, body := range map[string]string{"outside-a": "from the first", "user-a": "from support"} {
		if rec := e.do(t, http.MethodPost, path, token, "xm-"+token, `{"visibility": "public", "body": "`+body+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("%s comment = %d %s", token, rec.Code, rec.Body)
		}
	}
	if rec := e.patch(t, "user-a", "portal", ticket.ID, `W/"1"`, fmt.Sprintf(`{"data": {"requester": %q}}`, second)); rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body)
	}
	rec := e.do(t, http.MethodGet, path, "outside-2", "", "")
	page := oaDecode[struct{ Items []commentAnswer }](t, rec, http.StatusOK)
	got := map[string]string{}
	for _, c := range page.Items {
		if c.AuthorID != nil || c.AuthorLabel == nil {
			t.Errorf("%q: id %v label %v, want no id and a label", c.Body, c.AuthorID, c.AuthorLabel)
			continue
		}
		got[c.Body] = *c.AuthorLabel
	}
	if got["from support"] != "Acme Care" || got["from the first"] != "Another person" {
		t.Errorf("labels = %v, want Acme Care for staff and Another person for the first requester", got)
	}
	if strings.Contains(rec.Body.String(), first.String()) {
		t.Errorf("the answer names the first requester: %s", rec.Body)
	}
}

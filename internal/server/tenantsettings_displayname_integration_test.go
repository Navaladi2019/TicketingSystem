//go:build integration

// TICK-1393 (ADR-013-E1): the tenant display-name route, If-Match on the
// time-zone route, and Me.tenant_display_name, against a real PostgreSQL
// through the real handlers. Helpers are in entitytypes_integration_test.go
// and tenantsettings_integration_test.go.

package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const dnPath = "/api/v1/tenant/settings/display-name"

// rn builds a string from code points, so this file holds no invisible
// characters.
func rn(rs ...rune) string { return string(rs) }

func dnETag(doc string) string {
	sum := sha256.Sum256([]byte(doc))
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func dnOf(t *testing.T, e *etEnv, tenant uuid.UUID) (v *string) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), "SELECT display_name FROM tenants WHERE id = $1", tenant).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func dnWant(t *testing.T, e *etEnv, tenant uuid.UUID, want *string) {
	t.Helper()
	got := dnOf(t, e, tenant)
	if (got == nil) != (want == nil) || (got != nil && *got != *want) {
		t.Errorf("stored display_name = %v, want %v", deref(got), deref(want))
	}
}

func deref(p *string) string {
	if p == nil {
		return "<null>"
	}
	return fmt.Sprintf("%q", *p)
}

func dnBodyOf(t *testing.T, rec *httptest.ResponseRecorder) *string {
	t.Helper()
	var v struct {
		DisplayName *string `json:"display_name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	return v.DisplayName
}

func dnETagOf(t *testing.T, e *etEnv, token string) string {
	t.Helper()
	r := e.do(t, http.MethodGet, dnPath, token, "", "")
	if r.Code != http.StatusOK {
		t.Fatalf("get = %d %s", r.Code, r.Body)
	}
	return r.Header().Get("ETag")
}

// putDN sets the name with the current ETag, as a client does.
func (e *etEnv) putDN(t *testing.T, token, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	etag := ""
	if g := e.do(t, http.MethodGet, dnPath, token, "", ""); g.Code == http.StatusOK {
		etag = g.Header().Get("ETag")
	}
	return e.doIfMatch(t, http.MethodPut, dnPath, token, key, etag, body)
}

func meOf(t *testing.T, e *etEnv, token string) (tenantName, name *string) {
	t.Helper()
	r := e.do(t, http.MethodGet, "/api/v1/me", token, "", "")
	if r.Code != http.StatusOK {
		t.Fatalf("me = %d %s", r.Code, r.Body)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(r.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["tenant_display_name"]; !ok {
		t.Fatalf("me has no tenant_display_name key: %s", r.Body)
	}
	var v struct {
		T *string `json:"tenant_display_name"`
		N *string `json:"display_name"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.T, v.N
}

// covers: getTenantDisplayName 200
// covers: putTenantDisplayName 200
func TestTenantDisplayNameSetChangeClear(t *testing.T) {
	e := newETEnv(t)
	g := e.do(t, http.MethodGet, dnPath, "admin-a", "", "")
	if g.Code != 200 || dnBodyOf(t, g) != nil || g.Header().Get("ETag") != dnETag(`{"display_name":null}`) {
		t.Fatalf("new tenant get = %d %s etag %s", g.Code, g.Body, g.Header().Get("ETag"))
	}
	// Set. The ETag is the sha256 of the canonical document {"display_name":v}.
	r := e.putDN(t, "admin-a", "d1", `{"display_name":"Acme Corp"}`)
	if r.Code != 200 || r.Header().Get("ETag") != dnETag(`{"display_name":"Acme Corp"}`) {
		t.Fatalf("set = %d %s etag %s", r.Code, r.Body, r.Header().Get("ETag"))
	}
	dnWant(t, e, e.a.id, ptr("Acme Corp"))
	if g := e.do(t, http.MethodGet, dnPath, "admin-a", "", ""); g.Code != 200 || *dnBodyOf(t, g) != "Acme Corp" || g.Header().Get("ETag") != r.Header().Get("ETag") {
		t.Errorf("read back = %d %s", g.Code, g.Body)
	}
	// A second PUT with the returned ETag succeeds. NFD input is stored NFC.
	r2 := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "d2", r.Header().Get("ETag"), `{"display_name":"  Cafe`+rn(0x301)+` "}`)
	if r2.Code != 200 || *dnBodyOf(t, r2) != "Caf"+rn(0xE9) {
		t.Fatalf("change = %d %s", r2.Code, r2.Body)
	}
	dnWant(t, e, e.a.id, ptr("Caf"+rn(0xE9)))
	// Clear with null.
	r3 := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "d3", r2.Header().Get("ETag"), `{"display_name":null}`)
	if r3.Code != 200 || dnBodyOf(t, r3) != nil || r3.Header().Get("ETag") != dnETag(`{"display_name":null}`) {
		t.Fatalf("clear = %d %s", r3.Code, r3.Body)
	}
	dnWant(t, e, e.a.id, nil)
	if n := tzAudit(t, e, e.a.id); n != 3 {
		t.Errorf("%d audit entries for three changes, want 3", n)
	}
	// Unchanged value: 200, the current ETag, no write and no audit entry.
	r4 := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "d4", r3.Header().Get("ETag"), `{"display_name":null}`)
	if r4.Code != 200 || r4.Header().Get("ETag") != r3.Header().Get("ETag") {
		t.Errorf("unchanged = %d %s", r4.Code, r4.Body)
	}
	if n := tzAudit(t, e, e.a.id); n != 3 {
		t.Errorf("an unchanged value audited: %d entries, want 3", n)
	}
	// A name change writes no outbox row (E1-11a).
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM outbox WHERE tenant_id = $1", e.a.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("outbox rows = %d, %v; want 0", n, err)
	}
}

func ptr(s string) *string { return &s }

// covers: putTenantDisplayName 428
// covers: putTenantDisplayName 412
func TestTenantDisplayNameIfMatch(t *testing.T) {
	e := newETEnv(t)
	for i, im := range []string{"", "*", " * "} {
		r := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", fmt.Sprintf("m%d", i), im, `{"display_name":"X"}`)
		nfProblem(t, r, 428, "if_match_required")
	}
	dnWant(t, e, e.a.id, nil)

	cur := dnETagOf(t, e, "admin-a")
	if r := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "s1", cur, `{"display_name":"First"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	before := tzAudit(t, e, e.a.id)
	stale := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "s2", cur, `{"display_name":"Second"}`)
	nfProblem(t, stale, 412, "version_conflict")
	if got, want := stale.Header().Get("ETag"), dnETag(`{"display_name":"First"}`); got != want {
		t.Errorf("412 ETag = %s, want the current %s", got, want)
	}
	dnWant(t, e, e.a.id, ptr("First"))
	if n := tzAudit(t, e, e.a.id); n != before {
		t.Errorf("a stale PUT audited: %d entries, want %d", n, before)
	}
	// A list and weak forms match any member.
	if r := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "s3", `"nope", W/`+dnETag(`{"display_name":"First"}`), `{"display_name":"Third"}`); r.Code != 200 {
		t.Errorf("list If-Match = %d %s", r.Code, r.Body)
	}
	// 412 outranks "unchanged": a stale ETag with the stored value is still 412.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "s4", cur, `{"display_name":"Third"}`), 412, "version_conflict")
	// 422 outranks 412: an invalid body with a stale ETag is 422.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "s5", cur, `{"display_name":"a@b"}`), 422, "invalid_display_name")
}

// covers: putTenantDisplayName 422
func TestTenantDisplayNameRefusals(t *testing.T) {
	e := newETEnv(t)
	if r := e.putDN(t, "admin-a", "ok", `{"display_name":"Keep"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	before := tzAudit(t, e, e.a.id)
	secret := "Zq9Unique"
	bodies := map[string]string{
		"at sign":        `{"display_name":"` + secret + `@b"}`,
		"fullwidth at":   `{"display_name":"` + secret + rn(0xFF20) + `y"}`,
		"small at":       `{"display_name":"` + secret + rn(0xFE6B) + `y"}`,
		"empty":          `{"display_name":""}`,
		"only trim set":  `{"display_name":"` + rn(0x200B, 0x20, 0x85, 0xFEFF) + `"}`,
		"c1":             `{"display_name":"` + secret + rn(0x9F) + `"}`,
		"soft hyphen":    `{"display_name":"` + secret + rn(0xAD) + `x"}`,
		"line sep":       `{"display_name":"` + secret + rn(0x2028) + `x"}`,
		"rlo":            `{"display_name":"` + secret + rn(0x202E) + `x"}`,
		"isolate":        `{"display_name":"` + secret + rn(0x2066) + `x"}`,
		"bom inside":     `{"display_name":"` + secret + rn(0xFEFF) + `x"}`,
		"private use":    `{"display_name":"` + secret + rn(0xE000) + `x"}`,
		"129 code pts":   `{"display_name":"` + secret + strings.Repeat("a", 120) + `"}`,
		"control escape": `{"display_name":"` + secret + `\u0007x"}`,
		"missing key":    `{}`,
		"other key":      `{"name":"` + secret + `"}`,
		"number":         `{"display_name":5}`,
		"bool":           `{"display_name":true}`,
		"array":          `{"display_name":["` + secret + `"]}`,
	}
	i := 0
	for name, body := range bodies {
		i++
		etag := dnETagOf(t, e, "admin-a")
		r := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", fmt.Sprintf("r-%d", i), etag, body)
		nfProblem(t, r, 422, "invalid_display_name")
		if strings.Contains(r.Body.String(), secret) {
			t.Errorf("%s: the 422 body echoes the value: %s", name, r.Body)
		}
		if !strings.Contains(r.Body.String(), "/display_name") {
			t.Errorf("%s: the 422 does not name /display_name: %s", name, r.Body)
		}
	}
	dnWant(t, e, e.a.id, ptr("Keep"))
	if n := tzAudit(t, e, e.a.id); n != before {
		t.Errorf("a refused value audited: %d entries, want %d", n, before)
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Error("a log line contains the display name")
	}
}

// covers: getTenantDisplayName 401
// covers: getTenantDisplayName 403
// covers: putTenantDisplayName 401
// covers: putTenantDisplayName 403
func TestTenantDisplayNameAccess(t *testing.T) {
	e := newETEnv(t)
	cur := dnETag(`{"display_name":null}`)
	nfProblem(t, e.do(t, http.MethodGet, dnPath, "", "", ""), 401, "invalid_token")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "", "n1", cur, `{"display_name":"X"}`), 401, "invalid_token")
	nfProblem(t, e.do(t, http.MethodGet, dnPath, "user-a", "", ""), 403, "forbidden")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "user-a", "n2", cur, `{"display_name":"X"}`), 403, "forbidden")
	// A non-admin without If-Match gets 403, not 428.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "user-a", "n3", "", `{"display_name":"X"}`), 403, "forbidden")
	dnWant(t, e, e.a.id, nil)
	if n := tzAudit(t, e, e.a.id); n != 0 {
		t.Errorf("a refused write audited: %d entries", n)
	}
}

// An idempotent replay returns the stored 200 and writes once, though its
// If-Match is now stale.
func TestTenantDisplayNameIdempotentReplay(t *testing.T) {
	e := newETEnv(t)
	etag := dnETagOf(t, e, "admin-a")
	first := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "same", etag, `{"display_name":"Once"}`)
	again := e.doIfMatch(t, http.MethodPut, dnPath, "admin-a", "same", etag, `{"display_name":"Once"}`)
	if first.Code != 200 || again.Code != 200 || first.Body.String() != again.Body.String() {
		t.Fatalf("replay = %d %s vs %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if n := tzAudit(t, e, e.a.id); n != 1 {
		t.Errorf("%d audit entries after a replay, want 1", n)
	}
}

// covers: putTenantTimeZone 428
// covers: putTenantTimeZone 412
func TestTenantTimeZoneIfMatch(t *testing.T) {
	e := newETEnv(t)
	g := e.do(t, http.MethodGet, tzPath, "admin-a", "", "")
	if g.Header().Get("ETag") != dnETag(`{"time_zone":"UTC"}`) {
		t.Errorf("get ETag = %s", g.Header().Get("ETag"))
	}
	for i, im := range []string{"", "*"} {
		nfProblem(t, e.doIfMatch(t, http.MethodPut, tzPath, "admin-a", fmt.Sprintf("z1-%d", i), im, `{"time_zone":"Asia/Tokyo"}`), 428, "if_match_required")
	}
	r := e.doIfMatch(t, http.MethodPut, tzPath, "admin-a", "z2", g.Header().Get("ETag"), `{"time_zone":"Asia/Tokyo"}`)
	if r.Code != 200 || r.Header().Get("ETag") != dnETag(`{"time_zone":"Asia/Tokyo"}`) {
		t.Fatalf("put = %d %s etag %s", r.Code, r.Body, r.Header().Get("ETag"))
	}
	stale := e.doIfMatch(t, http.MethodPut, tzPath, "admin-a", "z3", g.Header().Get("ETag"), `{"time_zone":"Europe/Berlin"}`)
	nfProblem(t, stale, 412, "version_conflict")
	if stale.Header().Get("ETag") != r.Header().Get("ETag") {
		t.Errorf("412 ETag = %s, want %s", stale.Header().Get("ETag"), r.Header().Get("ETag"))
	}
	if tzOf(t, e, e.a.id) != "Asia/Tokyo" || tzAudit(t, e, e.a.id) != 1 {
		t.Errorf("a refused PUT changed the row or the audit")
	}
	// A non-admin without If-Match is 403; an invalid zone with a stale ETag is 422.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, tzPath, "user-a", "z4", "", `{"time_zone":"Asia/Tokyo"}`), 403, "forbidden")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, tzPath, "admin-a", "z5", g.Header().Get("ETag"), `{"time_zone":"Mars/Base"}`), 422, "invalid_time_zone")
}

// covers: getMe 200
func TestMeTenantDisplayName(t *testing.T) {
	e := newETEnv(t)
	if tn, _ := meOf(t, e, "user-a"); tn != nil {
		t.Errorf("tenant_display_name = %v before a name is set, want null", deref(tn))
	}
	if r := e.putDN(t, "admin-a", "me1", `{"display_name":"Cafe`+rn(0x301)+`"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	// Every member sees it, a non-admin included; tenant B does not.
	for _, tok := range []string{"admin-a", "user-a"} {
		if tn, _ := meOf(t, e, tok); tn == nil || *tn != "Caf"+rn(0xE9) {
			t.Errorf("%s: tenant_display_name = %v, want the NFC value", tok, deref(tn))
		}
	}
	if tn, _ := meOf(t, e, "admin-b"); tn != nil {
		t.Errorf("tenant B sees %v", deref(tn))
	}
}

// /me reads both names with one statement, in the one transaction it already
// opens: no extra round trip (E1-10).
func TestMeReadsBothNamesInOneStatement(t *testing.T) {
	e := newETEnv(t)
	pc := e.pool.Config()
	tr := &sqlLog{}
	pc.ConnConfig.Tracer = sqlRecorder{tr}
	traced, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, e.tokens, stubPaths{},
		server.WithLimiter(e.lim), server.WithPool(traced), server.WithAllocatorPool(etAllocPool(t, traced)),
		server.WithAuditReader(etAuditReader(t, traced)), server.WithCursors(kr))
	if err != nil {
		t.Fatal(err)
	}
	tr.reset()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer user-a")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	var reads int
	for _, q := range tr.all() {
		if strings.Contains(q, "FROM tenants") && strings.Contains(q, "FROM principals") {
			reads++
		} else if strings.Contains(q, "display_name") {
			t.Errorf("a separate display-name statement: %s", q)
		}
	}
	if reads != 1 {
		t.Errorf("%d statements read both names, want 1", reads)
	}
}

// Security 1: the database layer. Inside tenant A's transaction nava_app
// cannot change tenant B's display name (0 rows), with no tenant context it
// changes nothing, and it cannot set state together with display_name (42501).
func TestTenantDisplayNameIsolationDatabaseLayer(t *testing.T) {
	e := newETEnv(t)
	ctx := t.Context()
	err := tenancy.InTenantTx(ctx, e.pool, e.a.id, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tenants SET display_name = 'Hijack' WHERE id = $1`, e.b.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			return fmt.Errorf("tenant A's transaction updated %d of tenant B's rows", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dnWant(t, e, e.b.id, nil)
	// No tenant context: the policy matches nothing.
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tag, err := conn.Exec(ctx, `UPDATE tenants SET display_name = 'Hijack'`)
	if err != nil || tag.RowsAffected() != 0 {
		t.Errorf("no tenant context: %d rows, %v; want 0, nil", tag.RowsAffected(), err)
	}
	err = tenancy.InTenantTx(ctx, e.pool, e.a.id, func(tx pgx.Tx) error {
		// platform-entry: refused (42501)
		_, err := tx.Exec(ctx, `UPDATE tenants SET state = 'provisioning', display_name = 'X' WHERE id = $1`, e.a.id)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Errorf("state with display_name: err = %v, want 42501", err)
	}
	dnWant(t, e, e.a.id, nil)
	dnWant(t, e, e.b.id, nil)
}

// Security 2: tenant B's admin reusing tenant A's Idempotency-Key gets its
// own write, never A's stored response.
func TestTenantDisplayNameIsolationIdempotencyKeyIsPerTenant(t *testing.T) {
	e := newETEnv(t)
	a := e.putDN(t, "admin-a", "shared", `{"display_name":"Alpha"}`)
	b := e.putDN(t, "admin-b", "shared", `{"display_name":"Beta"}`)
	if a.Code != 200 || b.Code != 200 || *dnBodyOf(t, b) != "Beta" {
		t.Fatalf("puts = %d %s / %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	dnWant(t, e, e.a.id, ptr("Alpha"))
	dnWant(t, e, e.b.id, ptr("Beta"))
}

// Security 3: the audit actor comes only from the principal.
func TestTenantDisplayNameIsolationAuditActorFromPrincipalOnly(t *testing.T) {
	e := newETEnv(t)
	body := fmt.Sprintf(`{"display_name":"Named","tenant_id":%q,"actor":{"principal_id":%q,"system":"importer"},"actor_principal_id":%q,"source":"system"}`,
		e.b.id, e.b.admin.PrincipalID, e.a.user.PrincipalID)
	if r := e.putDN(t, "admin-a", "au", body); r.Code != 200 {
		t.Fatalf("put = %d %s", r.Code, r.Body)
	}
	var actor, source string
	var system *string
	if err := e.super.QueryRow(t.Context(), `SELECT actor_principal_id::text, actor_system, source FROM audit_log
		WHERE tenant_id = $1 AND subject_type = 'tenant_setting'`, e.a.id).Scan(&actor, &system, &source); err != nil {
		t.Fatal(err)
	}
	if actor != e.a.admin.PrincipalID.String() || system != nil || source != "user" {
		t.Errorf("audit actor=%s system=%v source=%s", actor, system, source)
	}
	dnWant(t, e, e.b.id, nil)
	if n := tzAudit(t, e, e.b.id); n != 0 {
		t.Errorf("tenant B has %d audit entries", n)
	}
}

// Security 4: a path naming tenant B answers byte for byte like one naming no
// tenant.
func TestTenantDisplayNameIsolationTenantPathIsNoOracle(t *testing.T) {
	e := newETEnv(t)
	existing := e.doIfMatch(t, http.MethodPut, "/api/v1/tenant/"+e.b.id.String()+"/settings/display-name", "admin-a", "p1", dnETag(`{"display_name":null}`), `{"display_name":"X"}`)
	unknown := e.doIfMatch(t, http.MethodPut, "/api/v1/tenant/00000000-0000-4000-8000-000000000000/settings/display-name", "admin-a", "p2", dnETag(`{"display_name":null}`), `{"display_name":"X"}`)
	if existing.Code != http.StatusNotFound || existing.Code != unknown.Code {
		t.Fatalf("codes = %d, %d; want 404, 404", existing.Code, unknown.Code)
	}
	strip := func(s string) string {
		if i := strings.Index(s, `"instance"`); i >= 0 {
			return s[:i]
		}
		return s
	}
	if strip(existing.Body.String()) != strip(unknown.Body.String()) {
		t.Errorf("bodies differ:\n%s\n%s", existing.Body, unknown.Body)
	}
	dnWant(t, e, e.b.id, nil)
}

// Security 5: a non-admin member of A gets the name from /me and 403 on GET
// and PUT; A's row and audit are unchanged.
func TestTenantDisplayNameIsolationNonAdminMember(t *testing.T) {
	e := newETEnv(t)
	if r := e.putDN(t, "admin-a", "na", `{"display_name":"Visible"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	before := tzAudit(t, e, e.a.id)
	if tn, _ := meOf(t, e, "user-a"); tn == nil || *tn != "Visible" {
		t.Errorf("member /me = %v", deref(tn))
	}
	nfProblem(t, e.do(t, http.MethodGet, dnPath, "user-a", "", ""), 403, "forbidden")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, dnPath, "user-a", "na2", dnETag(`{"display_name":"Visible"}`), `{"display_name":null}`), 403, "forbidden")
	dnWant(t, e, e.a.id, ptr("Visible"))
	if n := tzAudit(t, e, e.a.id); n != before {
		t.Errorf("audit entries = %d, want %d", n, before)
	}
}

// sqlLog records the statements a traced pool runs.
type sqlLog struct {
	mu sync.Mutex
	q  []string
}

func (l *sqlLog) reset() { l.mu.Lock(); l.q = nil; l.mu.Unlock() }
func (l *sqlLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.q...)
}

type sqlRecorder struct{ l *sqlLog }

func (r sqlRecorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	r.l.mu.Lock()
	r.l.q = append(r.l.q, d.SQL)
	r.l.mu.Unlock()
	return ctx
}

func (sqlRecorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// meTZ reads Me.tenant_time_zone and tenant_id for token.
func meTZ(t *testing.T, e *etEnv, path, token string, hdr map[string]string) (tz, tenantID string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	var v struct {
		TZ *string `json:"tenant_time_zone"`
		ID string  `json:"tenant_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.TZ == nil {
		t.Fatalf("me body %s: %v", rec.Body, err)
	}
	return *v.TZ, v.ID
}

// ADR-013-E2 E2-1, E2-4: every role reads the zone from /me; a PUT shows up.
// Tokens by role: user-a is the requester, lookalike-a the fulfiller (a member
// of a group that only looks like admins), admin-a the tenant admin.
func TestMeTenantTimeZoneEveryRoleAndAfterPut(t *testing.T) {
	e := newETEnv(t)
	for _, tok := range []string{"user-a", "lookalike-a", "admin-a"} {
		if tz, _ := meTZ(t, e, "/api/v1/me", tok, nil); tz != "UTC" {
			t.Errorf("%s: tenant_time_zone = %q, want UTC", tok, tz)
		}
	}
	if r := e.putTZ(t, "admin-a", "me1", `{"time_zone":"Europe/Berlin"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	for _, tok := range []string{"user-a", "lookalike-a", "admin-a"} {
		if tz, _ := meTZ(t, e, "/api/v1/me", tok, nil); tz != "Europe/Berlin" {
			t.Errorf("%s after PUT: tenant_time_zone = %q, want Europe/Berlin", tok, tz)
		}
	}
	// The settings route stays admin-only for writes (E2-4).
	nfProblem(t, e.doIfMatch(t, http.MethodPut, tzPath, "user-a", "me2", "", `{"time_zone":"Asia/Tokyo"}`), 403, "forbidden")
}

// ADR-013-E2 I1, I2: each tenant reads only its own zone, and a client-named
// tenant is ignored.
func TestMeTenantTimeZoneCrossTenant(t *testing.T) {
	e := newETEnv(t)
	for _, c := range []struct{ tok, zone string }{{"admin-a", "Asia/Kolkata"}, {"admin-b", "America/New_York"}} {
		if r := e.putTZ(t, c.tok, "x-"+c.tok, `{"time_zone":"`+c.zone+`"}`); r.Code != 200 {
			t.Fatal(r.Body)
		}
	}
	for _, c := range []struct {
		tok, zone string
		own       uuid.UUID
	}{{"user-a", "Asia/Kolkata", e.a.id}, {"user-b", "America/New_York", e.b.id}} {
		tz, id := meTZ(t, e, "/api/v1/me", c.tok, nil)
		if tz != c.zone || id != c.own.String() {
			t.Errorf("%s: zone %q tenant %s, want %q %s", c.tok, tz, id, c.zone, c.own)
		}
	}
	// Client-override probe: A's token naming B in the query and a header.
	tz, id := meTZ(t, e, "/api/v1/me?tenant_id="+e.b.id.String(), "user-a", map[string]string{"X-Tenant-Id": e.b.id.String()})
	if tz != "Asia/Kolkata" || id != e.a.id.String() {
		t.Errorf("override probe: zone %q tenant %s, want A's", tz, id)
	}
}

// ADR-013-E2 E2-3: a caller whose tenant row is not visible gets a 500, never
// "UTC". The stub resolver hands /me a principal whose tenant has no row,
// which the real resolver would reject first.
func TestMeTenantTimeZoneNullIs500(t *testing.T) {
	e := newETEnv(t)
	ghost := uuid.New()
	e.tokens["ghost"] = identity.Principal{TenantID: ghost, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	e.level.Set(slog.LevelError)
	rec := e.do(t, http.MethodGet, "/api/v1/me", "ghost", "", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("me = %d %s, want 500", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "UTC") || strings.Contains(rec.Body.String(), "tenant_time_zone") {
		t.Errorf("500 body carries a zone: %s", rec.Body)
	}
	logs := e.logs.String()
	// The named-error branch ran: its message is logged with tenant_id only.
	if !strings.Contains(logs, "tenant time zone not visible") || !strings.Contains(logs, "tenant_id="+ghost.String()) || strings.Contains(logs, "UTC") {
		t.Errorf("log line = %q, want the named-error message and tenant_id, no row data", logs)
	}
	// Handler level against the real pool: the named error itself, not any scan error.
	missing, err := server.CallerTimeZoneErr(t.Context(), e.pool, identity.Principal{TenantID: ghost, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})
	if !missing {
		t.Errorf("callerNames error = %v, want errTenantTimeZoneMissing", err)
	}
}

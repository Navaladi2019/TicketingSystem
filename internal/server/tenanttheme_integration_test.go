//go:build integration

// TICK-1406 (ADR-007-A2 A2-5, § Theme): GET and PUT /api/v1/tenant/settings/theme
// against a real PostgreSQL through the real handlers. Helpers are in
// entitytypes_integration_test.go and numberformats_integration_test.go.

package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const thPath = "/api/v1/tenant/settings/theme"

func thETag(doc string) string {
	sum := sha256.Sum256([]byte(`{"tenant_theme":` + doc + `}`))
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func thETagOf(t *testing.T, e *etEnv, token string) string {
	t.Helper()
	r := e.do(t, http.MethodGet, thPath, token, "", "")
	if r.Code != http.StatusOK {
		t.Fatalf("get = %d %s", r.Code, r.Body)
	}
	return r.Header().Get("ETag")
}

// putTheme sets the theme with the current ETag, as a client does.
func (e *etEnv) putTheme(t *testing.T, token, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	etag := ""
	if g := e.do(t, http.MethodGet, thPath, token, "", ""); g.Code == http.StatusOK {
		etag = g.Header().Get("ETag")
	}
	return e.doIfMatch(t, http.MethodPut, thPath, token, key, etag, body)
}

func thRows(t *testing.T, e *etEnv, tenant uuid.UUID) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM tenant_theme WHERE tenant_id = $1", tenant).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type thProblem struct {
	Code   string `json:"code"`
	Errors []struct {
		Pointer  string  `json:"pointer"`
		Rule     string  `json:"rule"`
		Token    string  `json:"token"`
		Reason   string  `json:"reason"`
		Mode     string  `json:"mode"`
		Pair     string  `json:"pair"`
		Ratio    float64 `json:"ratio"`
		Required float64 `json:"required"`
	} `json:"errors"`
}

func thProblemOf(t *testing.T, r *httptest.ResponseRecorder, status int, code string) thProblem {
	t.Helper()
	nfProblem(t, r, status, code)
	var p thProblem
	if err := json.Unmarshal(r.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// covers: getTenantTheme 200
// covers: putTenantTheme 200
func TestTenantThemeSetAndRead(t *testing.T) {
	e := newETEnv(t)
	// Scenario 1: an unset tenant reads {light: {}} with the ETag of the empty theme.
	g := e.do(t, http.MethodGet, thPath, "admin-a", "", "")
	if g.Code != 200 || strings.TrimSpace(g.Body.String()) != `{"light":{}}` || g.Header().Get("ETag") != thETag(`{"light":{}}`) {
		t.Fatalf("unset get = %d %s etag %s", g.Code, g.Body, g.Header().Get("ETag"))
	}
	if n := thRows(t, e, e.a.id); n != 0 {
		t.Fatalf("a read created %d rows", n)
	}
	body := `{"light":{"color-accent":"#0B5CAD","color-on-accent":"#fff","radius-md":"10px","font-family-sans":"system-sans"}}`
	r := e.putTheme(t, "admin-a", "t1", body)
	want := `{"light":{"color-accent":"#0b5cad","color-on-accent":"#fff","font-family-sans":"system-sans","radius-md":"10px"}}`
	if r.Code != 200 || strings.TrimSpace(r.Body.String()) != want || r.Header().Get("ETag") != thETag(want) {
		t.Fatalf("set = %d %s etag %s", r.Code, r.Body, r.Header().Get("ETag"))
	}
	if g := e.do(t, http.MethodGet, thPath, "admin-a", "", ""); g.Code != 200 || strings.TrimSpace(g.Body.String()) != want || g.Header().Get("ETag") != r.Header().Get("ETag") {
		t.Errorf("read back = %d %s", g.Code, g.Body)
	}
	// A dark mode is kept apart; light values never fill it.
	dark := `{"light":{"color-accent":"#0b5cad"},"dark":{"color-accent":"#8ab4ff"}}`
	r2 := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "t2", r.Header().Get("ETag"), dark)
	if r2.Code != 200 || !strings.Contains(r2.Body.String(), `"dark":{"color-accent":"#8ab4ff"}`) {
		t.Fatalf("dark = %d %s", r2.Code, r2.Body)
	}
	if n := tzAudit(t, e, e.a.id); n != 2 {
		t.Errorf("%d audit entries for two changes, want 2", n)
	}
	// The value it already has: 200, the same ETag, no write, no audit entry.
	r3 := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "t3", r2.Header().Get("ETag"), dark)
	if r3.Code != 200 || r3.Header().Get("ETag") != r2.Header().Get("ETag") {
		t.Errorf("unchanged = %d %s", r3.Code, r3.Body)
	}
	if n := tzAudit(t, e, e.a.id); n != 2 {
		t.Errorf("an unchanged theme audited: %d entries, want 2", n)
	}
	var version int
	if err := e.super.QueryRow(t.Context(), "SELECT version FROM tenant_theme WHERE tenant_id = $1", e.a.id).Scan(&version); err != nil || version != 2 {
		t.Errorf("version = %d, %v; want 2", version, err)
	}
	// An empty theme clears it.
	r4 := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "t4", r3.Header().Get("ETag"), `{}`)
	if r4.Code != 200 || strings.TrimSpace(r4.Body.String()) != `{"light":{}}` {
		t.Errorf("clear = %d %s", r4.Code, r4.Body)
	}
}

// Scenario 2: a non-admin may read the theme but not write it, and nothing is written.
// covers: getTenantTheme 401
// covers: putTenantTheme 401
// covers: putTenantTheme 403
func TestTenantThemeAuth(t *testing.T) {
	e := newETEnv(t)
	cur := thETagOf(t, e, "admin-a")
	nfProblem(t, e.do(t, http.MethodGet, thPath, "", "", ""), 401, "invalid_token")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, thPath, "", "n1", cur, `{"light":{}}`), 401, "invalid_token")
	// GET is open to every signed-in user of the tenant (ADR-007-A2: the portal applies it for a requester).
	if r := e.putTheme(t, "admin-a", "n0", `{"light":{"color-accent":"#0b5cad"}}`); r.Code != 200 {
		t.Fatalf("set = %d %s", r.Code, r.Body)
	}
	cur = thETagOf(t, e, "admin-a")
	if g := e.do(t, http.MethodGet, thPath, "user-a", "", ""); g.Code != 200 || !strings.Contains(g.Body.String(), "#0b5cad") || g.Header().Get("ETag") != cur {
		t.Errorf("a tenant A non-admin reads %d %s", g.Code, g.Body)
	}
	// A tenant B non-admin never sees tenant A's theme.
	if g := e.do(t, http.MethodGet, thPath, "user-b", "", ""); g.Code != 200 || strings.TrimSpace(g.Body.String()) != `{"light":{}}` {
		t.Errorf("a tenant B non-admin reads %d %s", g.Code, g.Body)
	}
	nfProblem(t, e.doIfMatch(t, http.MethodPut, thPath, "user-a", "n2", cur, `{"light":{"color-accent":"#0b5cad"}}`), 403, "forbidden")
	// 403 outranks 428 and 422.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, thPath, "user-a", "n3", "", `{"light":{"color-accent":"red;}"}}`), 403, "forbidden")
	if n := tzAudit(t, e, e.a.id); n != 1 {
		t.Errorf("%d audit entries, want only the admin's one", n)
	}
	if g := e.do(t, http.MethodGet, thPath, "admin-a", "", ""); g.Header().Get("ETag") != cur {
		t.Errorf("a refused write changed the theme: %s", g.Body)
	}
}

// The embedding client gate fronts the read, as it does every tenant route: a
// host app that is not enabled for the tenant, or an origin it did not list,
// never reaches the theme (ADR-007-A2 section Security).
// covers: getTenantTheme 403
func TestClientGateFrontsTheThemeRead(t *testing.T) {
	e := newGateEnv(t)
	for _, token := range []string{"never-a", "bonly-a", "retired-a", "noclient-a"} {
		nfProblem(t, e.do(t, http.MethodGet, thPath, token, gateOrigin), 403, "client_not_enabled")
	}
	nfProblem(t, e.do(t, http.MethodGet, thPath, "host-a", "https://evil.example"), 403, "origin_not_allowed")
	if rec := e.do(t, http.MethodGet, thPath, "host-a", gateOrigin); rec.Code != http.StatusOK {
		t.Errorf("an enabled host app from a listed origin = %d: %s", rec.Code, rec.Body)
	}
}

// Scenario 3: every S3 corpus item is 422 theme_invalid and nothing is written.
// covers: putTenantTheme 422
func TestTenantThemeCorpusRefused(t *testing.T) {
	raw, err := os.ReadFile("../../tokens/test/theme-corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus []struct {
		Value  string `json:"value"`
		Token  string `json:"token"`
		Accept bool   `json:"accept"`
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	e := newETEnv(t)
	cur := thETagOf(t, e, "admin-a")
	var refused int
	for i, it := range corpus {
		if it.Accept {
			continue
		}
		b, _ := json.Marshal(map[string]map[string]string{"light": {it.Token: it.Value}})
		r := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "c"+string(rune('a'+i%26))+strings.Repeat("x", i/26), cur, string(b))
		p := thProblemOf(t, r, 422, "theme_invalid")
		if len(p.Errors) != 1 || p.Errors[0].Reason == "" || p.Errors[0].Mode != "light" {
			t.Errorf("corpus %q=%q: errors %+v", it.Token, it.Value, p.Errors)
		}
		if len(it.Value) >= 8 && strings.Contains(r.Body.String(), it.Value) {
			t.Errorf("corpus %q: the 422 echoes the value: %s", it.Token, r.Body)
		}
		refused++
	}
	if refused < 100 {
		t.Fatalf("only %d corpus items refused", refused)
	}
	if n := thRows(t, e, e.a.id); n != 0 {
		t.Errorf("%d rows after the corpus", n)
	}
	if n := tzAudit(t, e, e.a.id); n != 0 {
		t.Errorf("%d audit entries after the corpus", n)
	}
	// A token outside the allow-list, and a body member that is not a mode.
	p := thProblemOf(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "ok1", cur, `{"light":{"color-danger":"#ff0000"}}`), 422, "theme_invalid")
	if p.Errors[0].Token != "color-danger" || p.Errors[0].Reason != "unknown_token" || p.Errors[0].Pointer != "/light/color-danger" {
		t.Errorf("allow-list miss: %+v", p.Errors)
	}
	thProblemOf(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "ok2", cur, `{"light":{},"extra":{}}`), 422, "theme_invalid")
	// A duplicate member is refused at the request boundary.
	thProblemOf(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "ok3", cur, `{"light":{"color-accent":"#fff","color-accent":"#000"}}`), 422, "theme_invalid")
}

// Scenario 4: each failing contrast pair is 422 theme_contrast naming mode, pair and ratio.
func TestTenantThemeContrastPairs(t *testing.T) {
	e := newETEnv(t)
	cur := thETagOf(t, e, "admin-a")
	for i, c := range []struct{ body, mode, pair string }{
		{`{"light":{"color-accent":"#f0f0f0"}}`, "light", "on-accent/accent"},
		{`{"light":{"color-bg":"#191c1e"}}`, "light", "accent-text/bg"},
		{`{"light":{"color-surface":"#191c1e"}}`, "light", "accent-text/surface"},
		{`{"light":{"color-focus":"#eeeeee"}}`, "light", "focus/surface"},
		{`{"dark":{"color-surface":"#ffffff"}}`, "dark", "accent-text/surface"},
		{`{"light":{"color-accent-subtle":"#00479c"}}`, "light", "accent-text/accent-subtle"},
	} {
		p := thProblemOf(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "k"+string(rune('a'+i)), cur, c.body), 422, "theme_contrast")
		if len(p.Errors) != 1 || p.Errors[0].Mode != c.mode || p.Errors[0].Pair != c.pair || p.Errors[0].Ratio <= 0 || p.Errors[0].Required < 3 {
			t.Errorf("%s: errors %+v, want %s %s", c.body, p.Errors, c.mode, c.pair)
		}
	}
	// 422 outranks 412: a bad theme with a stale ETag is 422.
	thProblemOf(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "k9", `"stale"`, `{"light":{"color-accent":"#f0f0f0"}}`), 422, "theme_contrast")
	if n := thRows(t, e, e.a.id); n != 0 {
		t.Errorf("%d rows after contrast refusals", n)
	}
	if n := tzAudit(t, e, e.a.id); n != 0 {
		t.Errorf("%d audit entries after contrast refusals", n)
	}
}

// ADR-007-E2: a theme whose button text is unreadable on hover is refused and
// leaves the stored theme and its ETag as they were.
func TestTenantThemeHoverContrast(t *testing.T) {
	e := newETEnv(t)
	if r := e.putTheme(t, "admin-a", "h1", `{"light":{"color-accent":"#0b5cad"}}`); r.Code != http.StatusOK {
		t.Fatalf("seed put = %d %s", r.Code, r.Body)
	}
	before := e.do(t, http.MethodGet, thPath, "admin-a", "", "")
	p := thProblemOf(t, e.putTheme(t, "admin-a", "h2", `{"light":{"color-accent":"#ffd400","color-on-accent":"#000000"}}`), 422, "theme_contrast")
	if len(p.Errors) != 1 || p.Errors[0].Mode != "light" || p.Errors[0].Pair != "on-accent/accent-hover" || p.Errors[0].Ratio != 2.38 || p.Errors[0].Required != 4.5 {
		t.Errorf("errors %+v", p.Errors)
	}
	after := e.do(t, http.MethodGet, thPath, "admin-a", "", "")
	if after.Body.String() != before.Body.String() || after.Header().Get("ETag") != before.Header().Get("ETag") {
		t.Errorf("theme changed: %s etag %s, was %s etag %s", after.Body, after.Header().Get("ETag"), before.Body, before.Header().Get("ETag"))
	}
}

// Scenario 5: If-Match, then replay.
// covers: putTenantTheme 428
// covers: putTenantTheme 412
func TestTenantThemeIfMatchAndReplay(t *testing.T) {
	e := newETEnv(t)
	good := `{"light":{"color-accent":"#0b5cad"}}`
	for i, im := range []string{"", "*", "  "} {
		nfProblem(t, e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "m"+string(rune('a'+i)), im, good), 428, "if_match_required")
	}
	cur := thETagOf(t, e, "admin-a")
	first := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "same", cur, good)
	if first.Code != 200 {
		t.Fatalf("set = %d %s", first.Code, first.Body)
	}
	// 412 with the current ETag in the header; nothing is written.
	stale := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "late", cur, `{"light":{"color-accent":"#1f5fbf"}}`)
	nfProblem(t, stale, 412, "version_conflict")
	if stale.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Errorf("412 ETag = %s, want %s", stale.Header().Get("ETag"), first.Header().Get("ETag"))
	}
	// A replay with the same key returns the stored 200 and writes once.
	again := e.doIfMatch(t, http.MethodPut, thPath, "admin-a", "same", cur, good)
	if again.Code != 200 || again.Body.String() != first.Body.String() {
		t.Fatalf("replay = %d %s vs %s", again.Code, again.Body, first.Body)
	}
	if n := tzAudit(t, e, e.a.id); n != 1 {
		t.Errorf("%d audit entries after a replay, want 1", n)
	}
}

// Scenario 6: tenant A's theme is never returned to tenant B, and RLS hides the row.
func TestTenantThemeIsolation(t *testing.T) {
	e := newETEnv(t)
	if r := e.putTheme(t, "admin-a", "i1", `{"light":{"color-accent":"#0b5cad"}}`); r.Code != 200 {
		t.Fatalf("set A = %d %s", r.Code, r.Body)
	}
	g := e.do(t, http.MethodGet, thPath, "admin-b", "", "")
	if g.Code != 200 || strings.TrimSpace(g.Body.String()) != `{"light":{}}` || strings.Contains(g.Body.String(), "0b5cad") {
		t.Fatalf("tenant B reads %d %s", g.Code, g.Body)
	}
	// Tenant B's own write does not touch A's, and the audit entries stay in their own tenant.
	if r := e.putTheme(t, "admin-b", "i2", `{"light":{"color-accent":"#b3261e"}}`); r.Code != 200 {
		t.Fatalf("set B = %d %s", r.Code, r.Body)
	}
	if g := e.do(t, http.MethodGet, thPath, "admin-a", "", ""); !strings.Contains(g.Body.String(), "#0b5cad") || strings.Contains(g.Body.String(), "b3261e") {
		t.Errorf("tenant A reads %s", g.Body)
	}
	// A direct query under tenant B's role sees no row of tenant A.
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.b.id, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM tenant_theme WHERE tenant_id = $1", e.a.id).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("tenant B's role sees %d rows of tenant A", n)
		}
		var all int
		if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM tenant_theme").Scan(&all); err != nil {
			return err
		}
		if all != 1 {
			t.Errorf("tenant B's role sees %d rows, want its own 1", all)
		}
		// And cannot write tenant A's row.
		tag, err := tx.Exec(t.Context(), "UPDATE tenant_theme SET version = version + 1 WHERE tenant_id = $1", e.a.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant B's role updated %d rows of tenant A", tag.RowsAffected())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Tenant B's role cannot insert a row that carries tenant A's id: RLS refuses the statement itself.
func TestTenantThemeIsolationInsertForAnotherTenant(t *testing.T) {
	e := newETEnv(t)
	var insErr error
	_ = tenancy.InTenantTx(t.Context(), e.pool, e.b.id, func(tx pgx.Tx) error {
		_, insErr = tx.Exec(t.Context(), `INSERT INTO tenant_theme (tenant_id, body) VALUES ($1, '{"light":{}}')`, e.a.id)
		return errors.New("roll back")
	})
	var pg *pgconn.PgError
	if !errors.As(insErr, &pg) || pg.Code != "42501" || !strings.Contains(pg.Message, "row-level security") {
		t.Errorf("insert as tenant B for tenant A: %v, want 42501 from row-level security", insErr)
	}
	if n := thRows(t, e, e.a.id); n != 0 {
		t.Errorf("%d rows of tenant A after a refused insert", n)
	}
}

// The commit check: a raw write to tenant_theme without its audit entry fails at COMMIT.
func TestTenantThemeWriteNeedsAuditEntry(t *testing.T) {
	e := newETEnv(t)
	err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO tenant_theme (tenant_id, body) VALUES ($1, '{"light":{}}')`, e.a.id)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "audit") {
		t.Fatalf("an unaudited theme write committed: %v", err)
	}
}

// Two PUTs from one ETag: one wins, the rest are 412, and one audit entry is written.
func TestTenantThemeConcurrentChangesFromOneETag(t *testing.T) {
	e := newETEnv(t)
	etag := thETagOf(t, e, "admin-a")
	accents := []string{"#0b5cad", "#1f5fbf", "#00479c", "#2a6fd0"}
	codes := make(chan int, len(accents))
	for i, a := range accents {
		go func() {
			codes <- e.doIfMatch(t, http.MethodPut, thPath, "admin-a", fmt.Sprintf("race%d", i), etag, `{"light":{"color-accent":"`+a+`"}}`).Code
		}()
	}
	var ok, stale int
	for range accents {
		switch c := <-codes; c {
		case http.StatusOK:
			ok++
		case http.StatusPreconditionFailed:
			stale++
		default:
			t.Errorf("put = %d", c)
		}
	}
	if ok != 1 || stale != len(accents)-1 {
		t.Errorf("%d x 200, %d x 412; want 1 and %d", ok, stale, len(accents)-1)
	}
	if n := tzAudit(t, e, e.a.id); n != 1 {
		t.Errorf("%d audit entries for one change, want 1", n)
	}
}

//go:build integration

// TICK-1451 (ADR-013-A1): GET and PUT /api/v1/me/time-zone and Me.time_zone,
// against a real PostgreSQL through the real handlers. Helpers are in
// entitytypes_integration_test.go.

package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const mtzPath = "/api/v1/me/time-zone"

// mtzETag is the ETag of {"principal_time_zone": v}; v is "null" or a quoted string.
func mtzETag(v string) string {
	sum := sha256.Sum256([]byte(`{"principal_time_zone":` + v + `}`))
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func (e *etEnv) mtzGet(t *testing.T, token string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodGet, mtzPath, token, "", "")
}

func mtzBody(t *testing.T, rec *httptest.ResponseRecorder) *string {
	t.Helper()
	var v struct {
		TimeZone *string `json:"time_zone"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	return v.TimeZone
}

// mtzStored reads the row as the superuser: the zone, and whether a row exists.
func mtzStored(t *testing.T, e *etEnv, tenant, principal uuid.UUID) (zone *string, row bool) {
	t.Helper()
	err := e.super.QueryRow(t.Context(),
		"SELECT time_zone FROM principal_preferences WHERE tenant_id = $1 AND principal_id = $2", tenant, principal).Scan(&zone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return zone, true
}

func mtzWant(t *testing.T, e *etEnv, tenant, principal uuid.UUID, want *string) {
	t.Helper()
	if got, _ := mtzStored(t, e, tenant, principal); deref(got) != deref(want) {
		t.Errorf("stored time_zone = %s, want %s", deref(got), deref(want))
	}
}

func mtzMe(t *testing.T, e *etEnv, token string) *string {
	t.Helper()
	r := e.do(t, http.MethodGet, "/api/v1/me", token, "", "")
	if r.Code != 200 {
		t.Fatalf("me = %d %s", r.Code, r.Body)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(r.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["time_zone"]; !ok {
		t.Fatalf("me has no time_zone key: %s", r.Body)
	}
	return mtzBody(t, r)
}

// covers: getMyTimeZone 200
// covers: getMyTimeZone 401
// covers: putMyTimeZone 200
// covers: putMyTimeZone 401
func TestMyTimeZoneSetClearAndRead(t *testing.T) {
	e := newETEnv(t)
	u := e.a.user
	if mtzMe(t, e, "user-a") != nil {
		t.Fatal("fulfiller with no row: Me.time_zone is not null")
	}
	g := e.mtzGet(t, "user-a")
	if g.Code != 200 || mtzBody(t, g) != nil || g.Header().Get("ETag") != mtzETag("null") {
		t.Fatalf("get with no row = %d %s etag %s", g.Code, g.Body, g.Header().Get("ETag"))
	}
	if g.Header().Get("ETag") == dnETag(`{"time_zone":null}`) {
		t.Error("the ETag matches a tenant-settings digest")
	}
	r := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "k1", g.Header().Get("ETag"), `{"time_zone":"Europe/Berlin"}`)
	if r.Code != 200 || r.Header().Get("ETag") != mtzETag(`"Europe/Berlin"`) || *mtzBody(t, r) != "Europe/Berlin" {
		t.Fatalf("set = %d %s etag %s", r.Code, r.Body, r.Header().Get("ETag"))
	}
	if got := mtzMe(t, e, "user-a"); got == nil || *got != "Europe/Berlin" {
		t.Errorf("Me.time_zone = %s", deref(got))
	}
	if g := e.mtzGet(t, "user-a"); g.Header().Get("ETag") != r.Header().Get("ETag") {
		t.Errorf("get ETag %s != put ETag %s", g.Header().Get("ETag"), r.Header().Get("ETag"))
	}
	// Clear: the row stays with NULL, and its ETag is the no-row ETag.
	c := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "k2", r.Header().Get("ETag"), `{"time_zone":null}`)
	if c.Code != 200 || mtzBody(t, c) != nil || c.Header().Get("ETag") != mtzETag("null") {
		t.Fatalf("clear = %d %s", c.Code, c.Body)
	}
	if z, row := mtzStored(t, e, e.a.id, u.PrincipalID); z != nil || !row {
		t.Errorf("after clear: zone %s, row %v; want NULL row kept", deref(z), row)
	}
	if mtzMe(t, e, "user-a") != nil {
		t.Error("Me.time_zone not null after clear")
	}
	// Any member, an admin too, has their own; the tenant zone is untouched.
	if r := e.doIfMatch(t, http.MethodPut, mtzPath, "admin-a", "k3", mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	if mtzMe(t, e, "user-a") != nil {
		t.Error("the admin's zone leaked to another member")
	}
	nfProblem(t, e.mtzGet(t, ""), 401, "invalid_token")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, mtzPath, "", "k4", mtzETag("null"), `{"time_zone":"UTC"}`), 401, "invalid_token")
}

// covers: putMyTimeZone 400
// covers: putMyTimeZone 412
// covers: putMyTimeZone 422
// covers: putMyTimeZone 428
func TestMyTimeZoneRefusals(t *testing.T) {
	e := newETEnv(t)
	u := e.a.user
	null := mtzETag("null")
	put := func(key, ifMatch, body string) *httptest.ResponseRecorder {
		return e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", key, ifMatch, body)
	}
	for i, im := range []string{"", "*"} {
		nfProblem(t, put("m"+string(rune('a'+i)), im, `{"time_zone":"Europe/Berlin"}`), 428, "if_match_required")
	}
	for i, z := range []string{"Mars/Olympus", "Local", "", "bad zone!", "1Europe"} {
		r := put("z"+string(rune('a'+i)), null, `{"time_zone":"`+z+`"}`)
		nfProblem(t, r, 422, "invalid_time_zone")
		if !json.Valid(r.Body.Bytes()) || !strings.Contains(r.Body.String(), "/time_zone") || (z != "" && strings.Contains(r.Body.String(), z)) {
			t.Errorf("422 for %q does not name /time_zone, or echoes it: %s", z, r.Body)
		}
	}
	nfProblem(t, put("t1", null, `{"time_zone":5}`), 422, "invalid_time_zone")
	nfProblem(t, put("t2", null, `{}`), 422, "invalid_time_zone")
	// Extra members: 400 unknown_field, before If-Match is read, nothing echoed.
	for i, b := range []string{
		`{"time_zone":"UTC","principal_id":"` + e.a.admin.PrincipalID.String() + `"}`,
		`{"time_zone":"UTC","tenant_id":"` + e.b.id.String() + `"}`,
	} {
		r := put("u"+string(rune('a'+i)), "", b)
		nfProblem(t, r, 400, "unknown_field")
		if strings.Contains(r.Body.String(), "principal_id") || strings.Contains(r.Body.String(), "tenant_id") {
			t.Errorf("unknown_field echoes a member: %s", r.Body)
		}
	}
	nfProblem(t, put("s1", `"deadbeef"`, `{"time_zone":"UTC"}`), 412, "version_conflict")
	if r := put("s2", `"deadbeef"`, `{"time_zone":"UTC"}`); r.Header().Get("ETag") != null {
		t.Errorf("412 ETag = %s, want the current one", r.Header().Get("ETag"))
	}
	// A missing Idempotency-Key is the middleware's 400 on the header.
	r := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "", null, `{"time_zone":"UTC"}`)
	nfProblem(t, r, 400, "validation_failed")
	if !strings.Contains(r.Body.String(), "/header/Idempotency-Key") {
		t.Errorf("missing key: %s", r.Body)
	}
	if _, row := mtzStored(t, e, e.a.id, u.PrincipalID); row {
		t.Error("a refused write left a row")
	}
	// A stale ETag after a real change.
	if r := put("ok", null, `{"time_zone":"Europe/Berlin"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	r = put("stale", null, `{"time_zone":"Asia/Tokyo"}`)
	nfProblem(t, r, 412, "version_conflict")
	if r.Header().Get("ETag") != mtzETag(`"Europe/Berlin"`) {
		t.Errorf("412 ETag = %s", r.Header().Get("ETag"))
	}
	mtzWant(t, e, e.a.id, u.PrincipalID, ptr("Europe/Berlin"))
	// A tenant-settings ETag never matches.
	nfProblem(t, put("tenant-etag", dnETag(`{"time_zone":"Europe/Berlin"}`), `{"time_zone":"UTC"}`), 412, "version_conflict")
}

// A replay of a key after success returns the stored 200 and writes once.
func TestMyTimeZoneIdempotentReplay(t *testing.T) {
	e := newETEnv(t)
	first := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "same", mtzETag("null"), `{"time_zone":"Europe/Berlin"}`)
	again := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "same", mtzETag("null"), `{"time_zone":"Europe/Berlin"}`)
	if first.Code != 200 || again.Code != 200 || first.Body.String() != again.Body.String() {
		t.Fatalf("replay = %d %s vs %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	mtzWant(t, e, e.a.id, e.a.user.PrincipalID, ptr("Europe/Berlin"))
}

// Acceptance 2: two concurrent writes from the same ETag: one 200, one 412.
func TestMyTimeZoneCompareAndSetRace(t *testing.T) {
	race := func(t *testing.T, e *etEnv, ifMatch string) (codes []int) {
		t.Helper()
		var wg sync.WaitGroup
		out := make([]int, 2)
		start := make(chan struct{})
		for i, z := range []string{"Europe/Berlin", "Asia/Tokyo"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, mtzPath, strings.NewReader(`{"time_zone":"`+z+`"}`))
				req.Header.Set("Authorization", "Bearer user-a")
				req.Header.Set("Idempotency-Key", "race-"+z)
				req.Header.Set("If-Match", ifMatch)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				e.h.ServeHTTP(rec, req)
				out[i] = rec.Code
			}()
		}
		close(start)
		wg.Wait()
		return out
	}
	check := func(t *testing.T, codes []int) {
		t.Helper()
		if (codes[0] != 200 || codes[1] != 412) && (codes[0] != 412 || codes[1] != 200) {
			t.Fatalf("codes = %v, want one 200 and one 412", codes)
		}
	}
	for range 5 {
		e := newETEnv(t)
		check(t, race(t, e, mtzETag("null"))) // first-time form
	}
	e := newETEnv(t)
	if r := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "seed", mtzETag("null"), `{"time_zone":"UTC"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	check(t, race(t, e, mtzETag(`"UTC"`))) // value form
}

// Acceptance 3: A's token naming B by header, query and body changes only A's row.
func TestMyTimeZoneCrossTenant(t *testing.T) {
	e := newETEnv(t)
	bUser := e.b.user.PrincipalID
	if r := e.doIfMatch(t, http.MethodPut, mtzPath, "user-b", "b1", mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	bBefore := e.mtzGet(t, "user-b")
	// user-a and user-b are different people; one id in both tenants is
	// TestMyTimeZoneSamePrincipalTwoTenants.
	if mtzMe(t, e, "user-a") != nil {
		t.Fatal("A sees a zone set in B")
	}
	req := func(method, path, body string, ifMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer user-a")
		r.Header.Set("X-Tenant-Id", e.b.id.String())
		if method == http.MethodPut {
			r.Header.Set("Idempotency-Key", "x-"+path+body)
			r.Header.Set("If-Match", ifMatch)
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		return rec
	}
	if g := req(http.MethodGet, mtzPath+"?tenant_id="+e.b.id.String(), "", ""); g.Code != 200 || mtzBody(t, g) != nil {
		t.Errorf("A's GET with B named = %d %s", g.Code, g.Body)
	}
	nfProblem(t, req(http.MethodPut, mtzPath, `{"time_zone":"UTC","tenant_id":"`+e.b.id.String()+`"}`, mtzETag("null")), 400, "unknown_field")
	if r := req(http.MethodPut, mtzPath+"?tenant_id="+e.b.id.String(), `{"time_zone":"Europe/Berlin"}`, mtzETag("null")); r.Code != 200 {
		t.Fatalf("A's PUT = %d %s", r.Code, r.Body)
	}
	mtzWant(t, e, e.a.id, e.a.user.PrincipalID, ptr("Europe/Berlin"))
	mtzWant(t, e, e.b.id, bUser, ptr("Asia/Tokyo"))
	if after := e.mtzGet(t, "user-b"); after.Body.String() != bBefore.Body.String() || after.Header().Get("ETag") != bBefore.Header().Get("ETag") {
		t.Errorf("B's answer changed: %s %s -> %s %s", bBefore.Body, bBefore.Header().Get("ETag"), after.Body, after.Header().Get("ETag"))
	}
}

// Acceptance 3 (ADR-013-A1, test 3): the same principal id in tenants A and B
// keeps a separate zone in each. The id is the only thing the rows share, so a
// read, write, compare-and-set or stored replay that forgets tenant_id fails.
func TestMyTimeZoneSamePrincipalTwoTenants(t *testing.T) {
	e := newETEnv(t)
	p := uuid.New()
	for tok, tn := range map[string]uuid.UUID{"both-a": e.a.id, "both-b": e.b.id} {
		if _, err := e.super.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at)
			VALUES ($1, $2, 'both', 'both@example.test', true, '[]', now())`, tn, p); err != nil {
			t.Fatal(err)
		}
		e.tokens[tok] = identity.Principal{TenantID: tn, PrincipalID: p, Kind: identity.PrincipalKindUser}
	}
	// want checks both answers of both tenants and both stored rows.
	want := func(step string, a, b *string) {
		t.Helper()
		for _, c := range []struct {
			tok    string
			tenant uuid.UUID
			zone   *string
		}{{"both-a", e.a.id, a}, {"both-b", e.b.id, b}} {
			etag := mtzETag("null")
			if c.zone != nil {
				etag = mtzETag(`"` + *c.zone + `"`)
			}
			g := e.mtzGet(t, c.tok)
			if g.Code != 200 || deref(mtzBody(t, g)) != deref(c.zone) || g.Header().Get("ETag") != etag {
				t.Errorf("%s: %s GET = %d %s etag %s, want %s", step, c.tok, g.Code, g.Body, g.Header().Get("ETag"), deref(c.zone))
			}
			if got := mtzMe(t, e, c.tok); deref(got) != deref(c.zone) {
				t.Errorf("%s: %s Me.time_zone = %s, want %s", step, c.tok, deref(got), deref(c.zone))
			}
			mtzWant(t, e, c.tenant, p, c.zone)
		}
	}
	put := func(step, tok, key, ifMatch, body string) {
		t.Helper()
		if r := e.doIfMatch(t, http.MethodPut, mtzPath, tok, key, ifMatch, body); r.Code != 200 {
			t.Fatalf("%s: %s PUT = %d %s", step, tok, r.Code, r.Body)
		}
	}
	berlin, tokyo := ptr("Europe/Berlin"), ptr("Asia/Tokyo")

	put("set in A", "both-a", "same-key", mtzETag("null"), `{"time_zone":"Europe/Berlin"}`)
	want("set in A", berlin, nil)
	// B's first write still starts from the no-row ETag, and A's
	// Idempotency-Key is not B's: neither a 409 nor A's stored answer.
	put("set in B", "both-b", "same-key", mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`)
	want("set in B", berlin, tokyo)
	// A's current ETag is stale in B.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, mtzPath, "both-b", "k2", mtzETag(`"Europe/Berlin"`), `{"time_zone":"UTC"}`), 412, "version_conflict")
	put("clear in A", "both-a", "k3", mtzETag(`"Europe/Berlin"`), `{"time_zone":null}`)
	want("clear in A", nil, tokyo)
}

// Acceptance 4: P1's body naming P2 is a 400 and P2's row is unchanged.
func TestMyTimeZoneSameTenantProbe(t *testing.T) {
	e := newETEnv(t)
	p2 := e.a.admin.PrincipalID
	if r := e.doIfMatch(t, http.MethodPut, mtzPath, "admin-a", "p2", mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	r := e.doIfMatch(t, http.MethodPut, mtzPath, "user-a", "p1", mtzETag("null"), `{"time_zone":"UTC","principal_id":"`+p2.String()+`"}`)
	nfProblem(t, r, 400, "unknown_field")
	mtzWant(t, e, e.a.id, p2, ptr("Asia/Tokyo"))
	if _, row := mtzStored(t, e, e.a.id, e.a.user.PrincipalID); row {
		t.Error("P1 has a row after a refused write")
	}
}

// covers: putMyTimeZone 403
// Acceptance 5: an integration principal has no preferences.
func TestMyTimeZoneIntegrationPrincipal(t *testing.T) {
	e := newETEnv(t)
	integ := identity.Principal{TenantID: e.a.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	if _, err := e.super.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at, kind)
		VALUES ($1, $2, 'a-integration', NULL, true, '[]', now(), 'integration')`, e.a.id, integ.PrincipalID); err != nil {
		t.Fatal(err)
	}
	e.tokens["integ-a"] = integ
	nfProblem(t, e.doIfMatch(t, http.MethodPut, mtzPath, "integ-a", "i1", mtzETag("null"), `{"time_zone":"UTC"}`), 403, "forbidden")
	// The 403 comes after If-Match: a stale one is still 412.
	nfProblem(t, e.doIfMatch(t, http.MethodPut, mtzPath, "integ-a", "i2", `"stale"`, `{"time_zone":"UTC"}`), 412, "version_conflict")
	nfProblem(t, e.doIfMatch(t, http.MethodPut, mtzPath, "integ-a", "i3", "", `{"time_zone":"UTC"}`), 428, "if_match_required")
	if _, row := mtzStored(t, e, e.a.id, integ.PrincipalID); row {
		t.Error("an integration principal has a row")
	}
	// A raw INSERT as nava_app fails on the FK (and the CHECK refuses another kind).
	for _, kind := range []string{"default", "integration"} {
		err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
			if kind == "default" {
				_, err := tx.Exec(t.Context(), "INSERT INTO principal_preferences (tenant_id, principal_id, time_zone) VALUES ($1, $2, 'UTC')", e.a.id, integ.PrincipalID)
				return err
			}
			_, err := tx.Exec(t.Context(), "INSERT INTO principal_preferences (tenant_id, principal_id, principal_kind, time_zone) VALUES ($1, $2, 'integration', 'UTC')", e.a.id, integ.PrincipalID)
			return err
		})
		if err == nil {
			t.Errorf("raw INSERT (%s kind) for an integration principal succeeded", kind)
		}
	}
}

// Me.time_zone is the caller's own, never another person's (ADR-013-A1 A1-3).
func TestMyTimeZoneMeIsOwn(t *testing.T) {
	e := newETEnv(t)
	if r := e.doIfMatch(t, http.MethodPut, mtzPath, "admin-a", "me1", mtzETag("null"), `{"time_zone":"Asia/Tokyo"}`); r.Code != 200 {
		t.Fatal(r.Body)
	}
	if got := mtzMe(t, e, "admin-a"); got == nil || *got != "Asia/Tokyo" {
		t.Errorf("admin Me.time_zone = %s", deref(got))
	}
	for _, tok := range []string{"user-a", "user-b", "admin-b"} {
		if got := mtzMe(t, e, tok); got != nil {
			t.Errorf("%s Me.time_zone = %s, want null", tok, deref(got))
		}
	}
}

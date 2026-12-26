package keycloak

import (
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// TICK-1493 (V4 of the ADR-016 RFC): with two pinned issuers, the customers'
// realm and the operators' realm, one NAVA_OIDC_FETCH_BASE_URL must load the
// keys of both, and a token still verifies only against the realm that signed
// it.
func TestTwoPinnedIssuersLoadKeysThroughOneFetchBase(t *testing.T) {
	t.Parallel()
	const pinHost = "http://localhost:18081" // the browser address, unreachable here
	idp := newFakeIdP(t, "nava", "nava-operators")
	idp.discoveryHook = func(realm string, doc map[string]any) {
		doc["issuer"] = pinHost + "/realms/" + realm
		doc["jwks_uri"] = pinHost + "/realms/" + realm + "/protocol/openid-connect/certs"
	}
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), cfg.Telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	custIss, opIss := pinHost+"/realms/nava", pinHost+"/realms/nava-operators"
	clock := newFakeClock()
	a, err := newAdapter(t.Context(), Config{
		Issuers:       []string{custIss, opIss},
		FetchBaseURL:  idp.srv.URL,
		MeterProvider: tel.MeterProvider,
		Store:         newMemStore(),
		Operators:     []OperatorSubject{{Issuer: opIss, Subject: defaultSub}},
	}, out, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(t.Context()) })
	now := clock.now()

	opClaims := func(realm string) claims {
		c := idp.operatorClaims(realm, now)
		c["iss"] = pinHost + "/realms/" + realm
		return c
	}
	// The operators' realm key loads and an operator token verifies.
	if _, err := a.ResolveOperator(t.Context(), sign(t, idp.signer("nava-operators"), opClaims("nava-operators"))); err != nil {
		t.Fatalf("operator-realm token refused: %v", err)
	}
	// The customers' realm key also loads: its token verifies as a tenant
	// token up to the binding lookup (no binding here, so unresolved, not invalid).
	tc := idp.tenantClaims("nava", now)
	tc["iss"] = custIss
	_, err = a.Resolve(t.Context(), sign(t, idp.signer("nava"), tc))
	wantUnresolved(t, err)
	// A token for one issuer signed by the other realm's key is refused.
	if _, err := a.ResolveOperator(t.Context(), sign(t, idp.signer("nava"), opClaims("nava-operators"))); err == nil {
		t.Fatal("operator token signed by the customers' key accepted")
	}
	// A nava operator-shaped token, even listed by sub, is not the allow-listed issuer.
	if _, err := a.ResolveOperator(t.Context(), sign(t, idp.signer("nava"), opClaims("nava"))); err == nil {
		t.Fatal("nava-issued operator token accepted")
	}
	if n := idp.hitsOn(jwksPath("nava")); n == 0 {
		t.Error("no key fetch for nava")
	}
	if n := idp.hitsOn(jwksPath("nava-operators")); n == 0 {
		t.Error("no key fetch for nava-operators")
	}
}

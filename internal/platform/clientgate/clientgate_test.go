package clientgate_test

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func tenantID() uuid.UUID { return uuid.MustParse("0a000000-0000-4000-8000-00000000000a") }

type fakeStore struct {
	row   clientgate.Row
	found bool
	err   error
	calls []string
	tens  []uuid.UUID
}

func (f *fakeStore) Lookup(_ context.Context, t uuid.UUID, id string) (clientgate.Row, bool, error) {
	f.calls = append(f.calls, id)
	f.tens = append(f.tens, t)
	return f.row, f.found, f.err
}

func enabled() clientgate.Row {
	return clientgate.Row{State: embedding.StateEnabled, RegistryState: embedding.RegistryStateActive,
		AllowedOrigins: []string{"https://host.example"}, Share: 0.25}
}

type result struct {
	code   int
	body   string
	client embedding.Client
	hasCl  bool
	tenant uuid.UUID
	ran    bool
}

func run(t *testing.T, st *fakeStore, p *identity.Principal, origin string) result {
	t.Helper()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	g, err := clientgate.New(st, []string{"nava-web"}, reg, slog.New(slog.DiscardHandler), noop.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	var res result
	h := g.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res.ran = true
		res.client, res.hasCl = embedding.FromContext(r.Context())
		pp, _ := identity.FromContext(r.Context())
		res.tenant = pp.TenantID
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if p != nil {
		req = req.WithContext(identity.NewContext(req.Context(), *p))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res.code, res.body = rec.Code, rec.Body.String()
	return res
}

func principal(client string) *identity.Principal {
	return &identity.Principal{TenantID: tenantID(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, ClientID: client}
}

func TestFirstPartyPassesWithNoLookupAndNoClient(t *testing.T) {
	t.Parallel()
	st := &fakeStore{err: errors.New("must not be called")}
	r := run(t, st, principal("nava-web"), "https://anything.example")
	if r.code != 200 || !r.ran || len(st.calls) != 0 || r.hasCl || r.tenant != tenantID() {
		t.Fatalf("first-party: %+v lookups=%v", r, st.calls)
	}
}

func TestEmptyClientIDIsRefusedNotFirstParty(t *testing.T) {
	t.Parallel()
	st := &fakeStore{row: enabled(), found: true}
	r := run(t, st, principal(""), "")
	if r.code != 403 || r.ran || !strings.Contains(r.body, `"client_not_enabled"`) || len(st.calls) != 0 {
		t.Fatalf("empty client id: %+v lookups=%v", r, st.calls)
	}
}

func TestUnknownClientFailsClosed(t *testing.T) {
	t.Parallel()
	// A realm client that is neither first-party nor registered and enabled.
	r := run(t, &fakeStore{}, principal("some-realm-client"), "")
	if r.code != 403 || r.ran || !strings.Contains(r.body, `"client_not_enabled"`) {
		t.Fatalf("unregistered client: %+v", r)
	}
}

func TestRefusedStates(t *testing.T) {
	t.Parallel()
	disabled := enabled()
	disabled.State = embedding.StateDisabled
	retired := enabled()
	retired.RegistryState = embedding.RegistryStateRetired
	for name, row := range map[string]clientgate.Row{"disabled": disabled, "retired": retired, "empty state": {}} {
		r := run(t, &fakeStore{row: row, found: true}, principal("host-app"), "")
		if r.code != 403 || r.ran || !strings.Contains(r.body, `"client_not_enabled"`) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestEnabledClientCarriesClientAndShareAndKeepsTenant(t *testing.T) {
	t.Parallel()
	st := &fakeStore{row: enabled(), found: true}
	r := run(t, st, principal("host-app"), "https://host.example")
	if r.code != 200 || !r.hasCl || r.client != (embedding.Client{ClientID: "host-app", Share: 0.25}) {
		t.Fatalf("enabled: %+v", r)
	}
	if r.tenant != tenantID() || len(st.tens) != 1 || st.tens[0] != tenantID() {
		t.Errorf("the gate changed or ignored the principal's tenant: %v lookups for %v", r.tenant, st.tens)
	}
	if r := run(t, st, principal("host-app"), ""); r.code != 200 {
		t.Errorf("no Origin header: %d", r.code)
	}
}

func TestOriginNotListedIsRefused(t *testing.T) {
	t.Parallel()
	for _, origin := range []string{"https://evil.example", "https://host.example/", "HTTPS://host.example", "null"} {
		r := run(t, &fakeStore{row: enabled(), found: true}, principal("host-app"), origin)
		if r.code != 403 || r.ran || !strings.Contains(r.body, `"origin_not_allowed"`) {
			t.Errorf("origin %q: %+v", origin, r)
		}
		if strings.Contains(r.body, "evil") {
			t.Errorf("origin echoed in %s", r.body)
		}
	}
}

func TestStoreErrorIs500AndNoPrincipalIs500(t *testing.T) {
	t.Parallel()
	r := run(t, &fakeStore{err: errors.New("db down")}, principal("host-app"), "")
	if r.code != 500 || r.ran || strings.Contains(r.body, "db down") {
		t.Errorf("store error: %+v", r)
	}
	if r := run(t, &fakeStore{}, nil, ""); r.code != 500 || r.ran {
		t.Errorf("no principal: %+v", r)
	}
}

func TestNewRequiresItsArguments(t *testing.T) {
	t.Parallel()
	if _, err := clientgate.New(nil, nil, nil, nil, nil); err == nil {
		t.Fatal("want an error")
	}
}

// withClientUses returns the positions at which src refers to
// embedding.WithClient: a call, a method value, or either through an import
// alias or dot import. It resolves the import path, not the identifier text.
func withClientUses(t *testing.T, src string) int {
	t.Helper()
	const embeddingPath = "github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	local, dot := "", false
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path != embeddingPath {
			continue
		}
		switch {
		case imp.Name == nil:
			local = "embedding"
		case imp.Name.Name == ".":
			dot = true
		default:
			local = imp.Name.Name
		}
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && local != "" && id.Name == local && x.Sel.Name == "WithClient" {
				n++
			}
		case *ast.Ident:
			if dot && x.Name == "WithClient" {
				n++
			}
		}
		return true
	})
	return n
}

func TestWithClientDetectorFixtures(t *testing.T) {
	t.Parallel()
	const imp = `"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"`
	for name, tc := range map[string]struct {
		src  string
		want int
	}{
		"plain call":                    {"package p\nimport " + imp + "\nvar _ = embedding.WithClient\nfunc f() { embedding.WithClient(nil, embedding.Client{}) }", 2},
		"aliased":                       {"package p\nimport e " + imp + "\nfunc f() { e.WithClient(nil, e.Client{}) }", 1},
		"method value":                  {"package p\nimport emb " + imp + "\nvar set = emb.WithClient", 1},
		"dot import":                    {"package p\nimport . " + imp + "\nfunc f() { WithClient(nil, Client{}) }", 1},
		"other package named embedding": {"package p\nimport \"example.com/embedding\"\nfunc f() { embedding.WithClient() }", 0},
		"unrelated alias e":             {"package p\nimport e \"example.com/e\"\nfunc f() { e.WithClient() }", 0},
		"mention in a comment":          {"package p\nimport " + imp + "\n// embedding.WithClient(\nvar _ = embedding.Client{}", 0},
	} {
		if got := withClientUses(t, tc.src); got != tc.want {
			t.Errorf("%s: %d uses, want %d", name, got, tc.want)
		}
	}
}

// The gate is the only caller of embedding.WithClient (ADR-007 I2): any
// other writer could mark a request as an enabled embedding client. The check
// is on the resolved import path, so an aliased import or a method value is
// caught too.
func TestOnlyTheGateSetsTheClient(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	var offenders []string
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			slash := filepath.ToSlash(path)
			if strings.Contains(slash, "/platform/clientgate/") || strings.Contains(slash, "/platform/embedding/") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err == nil && withClientUses(t, string(b)) > 0 {
				offenders = append(offenders, slash)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(offenders) > 0 {
		t.Errorf("embedding.WithClient used outside internal/platform/clientgate: %v", offenders)
	}
}

func TestRefusalLogsTruncatedClientIDAndMetricHasOutcome(t *testing.T) {
	t.Parallel()
	data, _ := api.Files.ReadFile("errors.yaml")
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	rd := sdkmetric.NewManualReader()
	g, err := clientgate.New(&fakeStore{}, nil, reg, slog.New(slog.NewJSONHandler(&buf, nil)), sdkmetric.NewMeterProvider(sdkmetric.WithReader(rd)))
	if err != nil {
		t.Fatal(err)
	}
	h := g.Handler(http.NotFoundHandler())
	long := strings.Repeat("a", 300)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req = req.WithContext(identity.NewContext(req.Context(), *principal(long)))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(buf.String(), `"client_id":"`+strings.Repeat("a", 255)+`"`) || strings.Contains(buf.String(), strings.Repeat("a", 256)) {
		t.Errorf("client id not logged at 255 chars: %s", buf.String())
	}
	var rm metricdata.ResourceMetrics
	if err := rd.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if hist, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == "embedding_client_gate_seconds" {
				for _, dp := range hist.DataPoints {
					v, ok := dp.Attributes.Value("outcome")
					found = ok && v.AsString() == clientgate.OutcomeRefused && dp.Attributes.Len() == 1
				}
			}
		}
	}
	if !found {
		t.Errorf("no refused-outcome datapoint: %+v", rm)
	}
}

// ADR-017 D16 (TICK-1515, CI-X15 client id part): nava-portal passes only for
// an external caller, with no lookup and half the tenant's rate; every other
// pairing of kind and client id is 403 client_not_enabled.
func TestPortalClientIDPairings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		kind   string
		client string
		pass   bool
	}{
		{"external with the portal id", identity.PrincipalKindExternal, identity.PortalClientID, true},
		{"external with a first-party id", identity.PrincipalKindExternal, "nava-web", false},
		{"external with a registered id", identity.PrincipalKindExternal, "host-x", false},
		{"external with no id", identity.PrincipalKindExternal, "", false},
		{"user with the portal id", identity.PrincipalKindUser, identity.PortalClientID, false},
		{"integration with the portal id", identity.PrincipalKindIntegration, identity.PortalClientID, false},
		{"user with a first-party id", identity.PrincipalKindUser, "nava-web", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := &fakeStore{found: true, row: enabled()} // even an enabled row must not let a wrong pairing through
			p := principal(c.client)
			p.Kind = c.kind
			r := run(t, st, p, "")
			if c.pass {
				if r.code != 200 || !r.ran {
					t.Fatalf("code %d ran=%v, want pass: %s", r.code, r.ran, r.body)
				}
				if c.client == identity.PortalClientID && (len(st.calls) != 0 || !r.hasCl || r.client.Share != clientgate.PortalShare || r.client.ClientID != identity.PortalClientID) {
					t.Fatalf("portal: lookups=%v client=%+v has=%v, want no lookup and share %v", st.calls, r.client, r.hasCl, clientgate.PortalShare)
				}
				return
			}
			if r.code != 403 || r.ran || !strings.Contains(r.body, "client_not_enabled") {
				t.Fatalf("code %d ran=%v body=%s, want 403 client_not_enabled", r.code, r.ran, r.body)
			}
		})
	}
	if clientgate.PortalShare != 0.5 {
		t.Fatalf("PortalShare = %v, want 0.5", clientgate.PortalShare)
	}
}

// Only internal/platform/portalsession may give a principal the portal client
// id, or any external identity id or sign-in method (ADR-017 D16, CI-X15). A
// field is assigned by a composite literal or an assignment, so both are
// walked: ClientID with the constant or its literal as the value, the other
// two with any value. So is a principal's GuestTicket (ADR-017-E4 E4-2), which
// is a field of getMe's answer too: only a literal of a Principal, or an
// assignment, counts.
func TestOnlyPortalsessionAssignsThePortalClientID(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	var offenders []string
	isPortal := func(e ast.Expr) bool {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			return x.Sel.Name == "PortalClientID"
		case *ast.BasicLit:
			return x.Kind == token.STRING && x.Value == strconv.Quote(identity.PortalClientID)
		}
		return false
	}
	field := func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return x.Sel.Name
		}
		return ""
	}
	forbidden := func(target, value ast.Expr) bool {
		name := field(target)
		return name == "ExternalIdentityID" || name == "ExternalMethod" || name == "ClientID" && isPortal(value)
	}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			slash := filepath.ToSlash(path)
			if strings.Contains(slash, "/platform/portalsession/") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CompositeLit:
					if x.Type == nil || field(x.Type) != "Principal" {
						return true
					}
					for _, el := range x.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok && field(kv.Key) == "GuestTicket" {
							offenders = append(offenders, slash)
						}
					}
				case *ast.KeyValueExpr:
					if forbidden(x.Key, x.Value) {
						offenders = append(offenders, slash)
					}
				case *ast.AssignStmt:
					for i, l := range x.Lhs {
						if i < len(x.Rhs) && (forbidden(l, x.Rhs[i]) || field(l) == "GuestTicket") {
							offenders = append(offenders, slash)
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(offenders) > 0 {
		t.Errorf("a principal is given the portal client id or an external identity outside internal/platform/portalsession: %v", offenders)
	}
}

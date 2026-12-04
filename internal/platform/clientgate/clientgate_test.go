package clientgate_test

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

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
	return &identity.Principal{TenantID: tenantID(), PrincipalID: uuid.New(), ClientID: client}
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

// The gate is the only caller of embedding.WithClient (ADR-007 I2): any
// other writer could mark a request as an enabled embedding client.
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
			if err == nil && strings.Contains(string(b), "embedding.WithClient(") {
				offenders = append(offenders, slash)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(offenders) > 0 {
		t.Errorf("embedding.WithClient called outside internal/platform/clientgate: %v", offenders)
	}
}

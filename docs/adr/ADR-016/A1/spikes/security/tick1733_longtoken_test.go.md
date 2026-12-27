# tick1733_longtoken_test.go

Stored as Markdown so the module never compiles it.

```go
package keycloak_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

type t1733Store struct{}

func (t1733Store) Binding(context.Context, string, string) (identity.Binding, error) {
	return identity.Binding{TenantID: uuid.MustParse("00000000-0000-4000-8000-0000000000a1"), IdPAliases: []string{"idp-tenant-a"}, TenantState: "active"}, nil
}
func (t1733Store) Principal(context.Context, uuid.UUID, string) (identity.PrincipalRecord, error) {
	return identity.PrincipalRecord{ID: uuid.New(), Kind: "user", Enabled: true, LinksKnown: true}, nil
}

func TestTick1733LongToken(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("T1733_TOKEN"))
	if err != nil {
		t.Skip("spike only")
	}
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), cfg.Telemetry)
	if err != nil {
		t.Fatal(err)
	}
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := keycloak.New(t.Context(), keycloak.Config{Issuers: []string{"http://localhost:18291/realms/nava"}, FetchBaseURL: "http://tick1733-sec-kc:8080", Store: t1733Store{}}, out)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Resolve(t.Context(), strings.TrimSpace(string(raw)))
	t.Logf("RESOLVE tenant=%s kind=%s err=%v", p.TenantID, p.Kind, err)
}
```

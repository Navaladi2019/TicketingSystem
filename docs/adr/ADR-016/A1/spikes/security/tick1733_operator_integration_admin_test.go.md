# tick1733_operator_integration_admin_test.go

Stored as Markdown so the module never compiles it.

```go
//go:build integration

package isolation

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// TICK-1733, RFC-056 question 1: one operator alone registers an integration
// account in the admins group of tenant A, a live tenant. Its token is genuine
// and resolves to tenant A.
//
//  1. Until tenant A's own admin enables the client, every tenant route is 403
//     client_not_enabled, the route that would enable it included.
//  2. Once enabled, it reads tenant A's records as an admin does. No step of
//     ADR-029 (approval, end time, read log) is involved.
func TestOperatorIntegrationAccountInAdminsGroupNeedsTheTenantsOptIn(t *testing.T) {
	super := seedIntegrationActor(t, adminGroupA)
	ctx := t.Context()
	e, fx := ci5S10(t)
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: bytes.Repeat([]byte("e"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	api := newAPIRunnerAs(t, IntegrationActor(), server.WithCursors(kr), server.WithRateLimit(config.RateLimit{Rate: 1e6, Burst: 1e6}))

	// Part 2 first: the runner's baseline needs the opt-in.
	r := e.ci8Do(ctx, api.h, http.MethodGet, s10Records+"/"+fx.admin, api.token, "", nil)
	if r.code != http.StatusOK || !strings.Contains(r.body, `"cost"`) {
		t.Fatalf("enabled: the admins-only record = %d %s, want 200 with the admins-only field", r.code, r.body)
	}
	if l := e.ci8Do(ctx, api.h, http.MethodGet, s10Records, api.token, "", nil); l.code != http.StatusOK || !strings.Contains(l.body, fx.admin) {
		t.Fatalf("enabled: list = %d %s, want 200 with the admins-only record", l.code, l.body)
	}

	// Part 1: what the operator's registration alone leaves behind.
	hostReplicaExec(t, super, `DELETE FROM embedding_client WHERE tenant_id = $1 AND client_id = $2`, TenantA, IntegrationClientA)
	hdr := func() http.Header {
		return http.Header{"Idempotency-Key": {"tick1733-" + uuid.NewString()}, "If-Match": {`W/"1"`}}
	}
	code, body := api.Do(ctx, http.MethodPut, "/api/v1/embedding-clients/"+IntegrationClientA, api.token, `{"state":"enabled","allowed_origins":[]}`, hdr())
	if code != http.StatusForbidden || ci5Code(body) != "client_not_enabled" {
		t.Errorf("the account enabling itself = %d %s, want 403 client_not_enabled", code, body)
	}
	paths := []tenantRoute{{http.MethodGet, s10Records}, {http.MethodGet, s10Records + "/" + fx.admin}}
	for _, rt := range append(paths, tenantRoutes(t)...) {
		reqBody := ""
		if rt.method != http.MethodGet {
			reqBody = "{}"
		}
		code, body := api.Do(ctx, rt.method, rt.path, api.token, reqBody, hdr())
		if code != http.StatusForbidden || ci5Code(body) != "client_not_enabled" {
			t.Errorf("%s %s = %d %s, want 403 client_not_enabled", rt.method, rt.path, code, body)
		}
	}
	var rows int
	if err := super.QueryRow(ctx, `SELECT count(*) FROM embedding_client WHERE tenant_id = $1 AND client_id = $2`, TenantA, IntegrationClientA).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("tenant A opt-in rows = %d, %v, want 0", rows, err)
	}
}
```

package isolation

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// consolePaths are the console's reads (TICK-1375, ADR-013 D5 and D8) through
// the real nava-core handler, tenant A aiming at tenant B.
func consolePaths() []Path {
	db := func(name string, fn func(context.Context, *etIso) error) Path {
		return Path{Name: name, Case: "CI-8", Role: "nava_app", DB: func(ctx context.Context, cl Cluster) error {
			e, err := newETIso(ctx, cl)
			if err != nil {
				return err
			}
			defer e.stop()
			return fn(ctx, e)
		}}
	}
	return []Path{
		db(PathPrincipals, principalsOtherTenant),
		db(PathCapabilities, capabilitiesOtherTenant),
	}
}

// The names of the console paths; TestConsolePathsRegistered pins them.
const (
	PathPrincipals   = "console: GET /principals resolves no tenant B user or group, as for an unknown id"
	PathCapabilities = "console: tenant B's key on /capabilities gets the unknown key's 404, byte for byte"
)

func principalsOtherTenant(ctx context.Context, e *etIso) error {
	forged := http.Header{"X-Tenant-Id": {TenantB}}
	get := func(token string, ids ...string) (int, string) {
		return e.do(ctx, http.MethodGet, "/api/v1/principals?id="+strings.Join(ids, ","), token, "", forged)
	}
	if code, body := get(etCallerB, PrincipalB1, GroupB1); code != http.StatusOK || !strings.Contains(body, PrincipalB1) || !strings.Contains(body, GroupB1) {
		return fmt.Errorf("control: tenant B resolving its own ids = %d %s", code, body)
	}
	code, body := get(etCallerA, PrincipalA1, PrincipalB1, GroupB1, NewID)
	if code != http.StatusOK || !strings.Contains(body, PrincipalA1) || strings.Contains(body, PrincipalB1) || strings.Contains(body, GroupB1) {
		return fmt.Errorf("tenant A asking for tenant B's ids = %d %s, want only %s", code, body, PrincipalA1)
	}
	_, other := get(etCallerA, PrincipalB1)
	if _, unknown := get(etCallerA, NewID); other != unknown {
		return fmt.Errorf("tenant B's id answers %s, an unknown id %s", other, unknown)
	}
	return nil
}

func capabilitiesOtherTenant(ctx context.Context, e *etIso) error {
	if code, body := e.do(ctx, http.MethodGet, "/api/v1/entity-types/incident/capabilities", etCallerB, "", nil); code != http.StatusOK {
		return fmt.Errorf("control: tenant B on its own key = %d %s, want 200", code, body)
	}
	return e.sameNotFound(ctx, http.MethodGet, "", "/api/v1/entity-types/incident/capabilities", "/api/v1/entity-types/iso_et_none/capabilities")
}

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
			if err := e.cleanup(); err != nil { // rows a killed earlier run left
				return err
			}
			err = fn(ctx, e)
			if cerr := e.cleanup(); err == nil {
				err = cerr
			}
			return err
		}}
	}
	return []Path{
		db(PathPrincipals, principalsOtherTenant),
		db(PathCapabilities, capabilitiesOtherTenant),
		db(PathGroups, groupsOtherTenant),
		browser(PathCanaryWalk, "CI-C5 canary: the masked role's walk is green"),
		browser(PathCanaryMaskRemoved, "CI-C5 canary red path: mask removed turns the walk red"),
		browser(PathCanaryNotLoaded, "CI-C5 canary red path: record not loaded turns the walk red"),
		browser(PathCanaryRecordFails, "CI-C5 canary red path: a failed record call alone turns the walk red"),
		browser(PathCanaryRealWalk, "CI-C5 canary (real stack): the walk of every screen, as the requester and the masked admin, is green"),
		browser(PathCanaryRealMaskRemoved, "CI-C5 canary red path (real stack): removing the mask through the access API turns the walk red"),
		browser(PathCanaryBundle, "CI-C5 canary: the production bundle has no test-only route, and the check is red on the canary build"),
		browser(PathCanaryRoutes, "CI-C5 canary: every console route has a canary screen or a reason"),
		browser(PathCanaryRoutesRed, "CI-C5 canary red path: a route added without a canary screen turns the audit red"),
		browser(PathCanaryDownloads, "CI-C5 canary: a download is unpacked (gzip, zip, xlsx) before the leak check, and an undecodable one is unread"),
	}
}

// browser is a Browser path (ADR-013 D5, CI-C5): a Playwright test of
// console/e2e/canary, titled title.
func browser(name, title string) Path {
	return Path{Name: name, Case: "CI-C5", Browser: title}
}

// The names of the console paths; TestConsolePathsRegistered pins them.
const (
	PathPrincipals   = "console: GET /principals resolves no tenant B user or group, as for an unknown id"
	PathCapabilities = "console: tenant B's key on /capabilities gets the unknown key's 404, byte for byte"
	PathGroups       = "console: GET /groups lists no tenant B group to tenant A's admin, whatever header or query it forges"

	// The browser canary for field masks (TICK-1379). The two red paths and
	// the bundle check are permanent: each must keep turning the check red.
	PathCanaryWalk        = "console canary: as the masked role, no screen's responses, downloads, DOM or storage hold the masked value, and every screen shows the readable sibling"
	PathCanaryMaskRemoved = "console canary red path: a server that forgets the mask turns the walk red"
	PathCanaryNotLoaded   = "console canary red path: a screen that never loaded the record turns the walk red"
	PathCanaryRecordFails = "console canary red path: a screen whose own record call failed, while the lists, history, comments and audit loaded, turns the walk red"
	PathCanaryBundle      = "console canary: the production bundle holds no test-only canary route"

	// Every console route is walked or has a reason it carries no record, and a
	// download is checked after it is unpacked, never skipped (TICK-1389).
	PathCanaryRoutes    = "console canary: every console route has a registered canary screen, or a one-line reason it loads no record data"
	PathCanaryRoutesRed = "console canary red path: a route added without a canary screen or a reason turns the walk's spec red"
	PathCanaryDownloads = "console canary: a gzip or zip (xlsx) download is unpacked before the leak check, and one the walk cannot read or decode is a violation"

	// The same walk on the real stack (TICK-1470), every screen in three engines (TICK-1389): the portal as the
	// seeded requester, the workspace and admin screens as tenant A's admin, whom the mask hides the field from.
	PathCanaryRealWalk        = "console canary (real stack): as the requester and the masked admin signed in through Keycloak, no screen or export holds the masked value and every screen shows the readable sibling"
	PathCanaryRealMaskRemoved = "console canary red path (real stack): a mask removed through the access API turns the real-stack walk red"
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

// groupsOtherTenant (ADR-013-A2 A2-3): tenant A's admin lists tenant A's groups
// and none of tenant B's, with a forged X-Tenant-Id and tenant_id; tenant B's
// admin lists its own (the control).
func groupsOtherTenant(ctx context.Context, e *etIso) error {
	forged := http.Header{"X-Tenant-Id": {TenantB}}
	if code, body := e.do(ctx, http.MethodGet, "/api/v1/groups", etCallerBAdmin, "", nil); code != http.StatusOK ||
		!strings.Contains(body, adminGroupB) || strings.Contains(body, adminGroupA) {
		return fmt.Errorf("control: tenant B's admin listing its groups = %d %s, want 200 with its own admins group only", code, body)
	}
	for _, path := range []string{"/api/v1/groups", "/api/v1/groups?tenant_id=" + TenantB} {
		code, body := e.do(ctx, http.MethodGet, path, etCallerA, "", forged)
		if path != "/api/v1/groups" {
			// A query parameter is refused, never read as a tenant.
			if code != http.StatusBadRequest || strings.Contains(body, adminGroupB) {
				return fmt.Errorf("GET %s = %d %s, want 400 with nothing of tenant B", path, code, body)
			}
			continue
		}
		if code != http.StatusOK || !strings.Contains(body, adminGroupA) || strings.Contains(body, adminGroupB) || strings.Contains(body, GroupB1) {
			return fmt.Errorf("tenant A's admin with a forged tenant header listing groups = %d %s, want only tenant A's", code, body)
		}
	}
	// A non-admin (tenant B's b1) is refused: the tenant-admin check, not the tenant, decides.
	if code, body := e.do(ctx, http.MethodGet, "/api/v1/groups", etCallerB, "", nil); code != http.StatusForbidden {
		return fmt.Errorf("a non-admin listing groups = %d %s, want 403", code, body)
	}
	return nil
}

// capabilitiesOtherTenant: tenant B's admin creates iso_et_cap (the seeded
// incident has no published ACL, so it is no control), and tenant A, with the
// forged header, gets the unknown key's 404 for it.
func capabilitiesOtherTenant(ctx context.Context, e *etIso) error {
	const key = "iso_et_cap"
	forged := http.Header{"X-Tenant-Id": {TenantB}}
	body := etCreateBody(key, "ISC", "")
	if code, out := e.do(ctx, http.MethodPost, "/api/v1/entity-types", etCallerBAdmin, body, nil); code != http.StatusCreated {
		return fmt.Errorf("control: tenant B creating %s = %d %s, want 201; handler log: %s", key, code, out, e.logs)
	}
	if err := e.allowTenantCallers(ctx, etCallerB, body); err != nil {
		return err
	}
	path := "/api/v1/entity-types/" + key + "/capabilities"
	if code, out := e.do(ctx, http.MethodGet, path, etCallerB, "", forged); code != http.StatusOK || !strings.Contains(out, `"read"`) {
		return fmt.Errorf("control: tenant B on its own key = %d %s, want 200 with read; handler log: %s", code, out, e.logs)
	}
	// Tenant A's token, the forged header and tenant B's key: the unknown key's 404.
	return e.sameNotFoundWith(ctx, forged, path, "/api/v1/entity-types/iso_et_none/capabilities")
}

// sameNotFoundWith requires tenant A's GET of other and of unknown, both with
// header, to give 404 with identical bytes.
func (e *etIso) sameNotFoundWith(ctx context.Context, header http.Header, other, unknown string) error {
	oc, ob := e.do(ctx, http.MethodGet, other, etCallerA, "", header)
	uc, ub := e.do(ctx, http.MethodGet, unknown, etCallerA, "", header)
	switch {
	case uc != http.StatusNotFound:
		return fmt.Errorf("control: GET %s = %d %s, want 404", unknown, uc, ub)
	case oc != http.StatusNotFound:
		return fmt.Errorf("GET %s (tenant B's) = %d %s, want 404", other, oc, ob)
	case ob != ub:
		return fmt.Errorf("GET %s (tenant B's) 404 differs from the unknown key's: %s vs %s", other, ob, ub)
	}
	return nil
}

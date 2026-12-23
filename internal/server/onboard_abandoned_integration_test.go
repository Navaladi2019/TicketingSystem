//go:build integration

// TICK-1524 (S75 P18-03; ADR-018 D5): CI-9, POST /api/v1/operator/tenants
// with the old Idempotency-Key of a cancelled setup, through the real handler
// and the real onboard.PGStore as nava_onboard.

package server_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// covers: onboardTenant 409
// CI-9: the old key of an abandoned tenant, with the same body and with a
// corrected one, is 409 onboarding_abandoned, makes no Keycloak call and
// writes no row.
func TestOnboardOldKeyOfAbandonedTenantIs409(t *testing.T) {
	v := newIDEnv(t, nil)
	op := v.operatorToken(t)
	const key = "abandoned"
	body := onboardJSON("acme-abandoned.test")

	// A setup that failed halfway: provisioning, its domain claimed.
	v.dir.createErr = errors.New("keycloak down")
	wantStatus(t, v.call(t, http.MethodPost, "/api/v1/operator/tenants", op, key, body), http.StatusInternalServerError, problem.InternalError)
	v.dir.createErr = nil
	id := derivedTenantID(key)
	// The operator cancels it (ADR-018 D4 step 1).
	execTenant(t, v.e.super, platformtest.StateChange, id, "UPDATE tenants SET state = 'abandoned' WHERE id = $1", id)

	v.dir.forbid()
	before := v.footprint(t)
	for _, b := range []string{body, onboardJSON("acme-corrected.test")} {
		rec := v.call(t, http.MethodPost, "/api/v1/operator/tenants", op, key, b)
		wantStatus(t, rec, http.StatusConflict, problem.OnboardingAbandoned)
	}
	if n := v.dir.forbiddenCalls(); n != 0 {
		t.Errorf("Keycloak was called %d times", n)
	}
	sameFootprint(t, before, v.footprint(t))
	var state string
	if err := v.e.super.QueryRow(t.Context(), "SELECT state FROM tenants WHERE id = $1", id).Scan(&state); err != nil || state != "abandoned" {
		t.Errorf("state = %q (%v), want abandoned", state, err)
	}
}

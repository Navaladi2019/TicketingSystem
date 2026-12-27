package server_test

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// onboardTenant takes the identity provider's clientSecret inside
// identity_provider.config, so the check must know the route holds a secret.
func TestOnboardTenantIsKnownToHoldASecret(t *testing.T) {
	t.Parallel()
	core, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseAPI(t, core)
	op := doc["paths"].(map[string]any)["/api/v1/operator/tenants"].(map[string]any)["post"]
	c := secretCheck{doc, server.SecretRoutes(), ownStore(), notSecrets()}
	if !c.reaches(op, map[string]bool{}) {
		t.Error("POST /api/v1/operator/tenants takes config.clientSecret but reaches no property marked x-nava-secret")
	}
	if ownStore()["POST /api/v1/operator/tenants"] == "" {
		t.Error("POST /api/v1/operator/tenants isn't in ownStore, so no test shows its secret isn't stored")
	}
}

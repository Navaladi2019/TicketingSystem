//go:build identitystack

package identitystack

// Security review of PR #1071 (TICK-814, deviation 3): the onboarding account
// gains a realm-management role so the operator route can create host-app
// clients. Whatever role that is, it must not reach the clients that already
// exist. manage-clients does: it reads any confidential client's secret, and
// nava-platform's and nava-groupsync's service accounts hold manage-users, so
// the onboarding secret would become user reach. (TICK-822 later gave the
// account manage-users on purpose, for the org-member add; see
// TestOnboardingAccountFloor and AR-030.) It also edits nava-api and
// nava-operator-api, for example a hardcoded-claim mapper on every API token.
//
// Read probes are side-effect free. The write probes are a no-op PUT (the
// client's own representation sent back) and a mapper the test deletes, so a
// red run leaves the realm as it found it.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func clientUUID(t *testing.T, clientID string) string {
	t.Helper()
	_, b := adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(clientID), nil)
	var cs []struct{ ID, ClientID string }
	if err := json.Unmarshal(b, &cs); err != nil {
		t.Fatalf("clients %s: %s", clientID, b)
	}
	for _, c := range cs {
		if c.ClientID == clientID {
			return c.ID
		}
	}
	t.Fatalf("client %s not in the realm", clientID)
	return ""
}

// The onboarding account cannot read another client's secret, by the secret
// endpoint or inside the client representation.
func TestOnboardingAccountCannotReadOtherClientSecrets(t *testing.T) {
	tok := accountToken(t, onboardingCreds)
	secrets := map[string]string{
		runtimeCreds.ClientID:   runtimeCreds.ClientSecret,
		groupsyncCreds.ClientID: groupsyncCreds.ClientSecret,
	}
	for clientID, secret := range secrets {
		id := clientUUID(t, clientID)
		code, b := admin(t, tok, http.MethodGet, "/clients/"+id+"/client-secret", nil)
		if code != http.StatusForbidden {
			t.Errorf("onboarding account GET %s client-secret = %d, want 403", clientID, code)
		}
		if strings.Contains(string(b), secret) {
			t.Errorf("onboarding account read %s's secret from client-secret", clientID)
			proveUserReach(t, clientID, secret)
		}
		if _, b := admin(t, tok, http.MethodGet, "/clients/"+id, nil); strings.Contains(string(b), secret) {
			t.Errorf("onboarding account read %s's secret from the client representation", clientID)
		}
	}
}

// proveUserReach shows what a leaked secret is worth: the account behind it
// lists the realm's users, which the onboarding account must never do.
func proveUserReach(t *testing.T, clientID, secret string) {
	t.Helper()
	leaked := mustToken(t, url.Values{
		"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {secret},
	})
	if code := asAccount(t, leaked, http.MethodGet, "/users?max=1", nil); code == http.StatusOK {
		t.Errorf("escalation: onboarding account -> %s secret -> GET /users = 200", clientID)
	}
}

// The onboarding account cannot change a client it did not create: not the
// API clients whose tokens the platform trusts.
func TestOnboardingAccountCannotChangeExistingClients(t *testing.T) {
	tok := accountToken(t, onboardingCreds)
	for _, clientID := range []string{"nava-api", "nava-operator-api", runtimeCreds.ClientID} {
		id := clientUUID(t, clientID)
		_, rep := adminRealm(t, "nava", http.MethodGet, "/clients/"+id, nil)
		var body map[string]any
		if err := json.Unmarshal(rep, &body); err != nil {
			t.Fatalf("client %s: %s", clientID, rep)
		}
		// The client's own representation: a no-op if Keycloak accepts it.
		if code := asAccount(t, tok, http.MethodPut, "/clients/"+id, body); code != http.StatusForbidden {
			t.Errorf("onboarding account PUT %s = %d, want 403", clientID, code)
		}
		mapper := map[string]any{
			"name": "pr1071-forged-claim", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper",
			"config": map[string]string{
				"claim.name": "pr1071_forged", "claim.value": "x", "jsonType.label": "String", "access.token.claim": "true",
			},
		}
		code := asAccount(t, tok, http.MethodPost, "/clients/"+id+"/protocol-mappers/models", mapper)
		if code != http.StatusForbidden {
			t.Errorf("onboarding account POST %s protocol mapper = %d, want 403", clientID, code)
		}
		removeMapper(t, id, "pr1071-forged-claim")
	}
}

func removeMapper(t *testing.T, cid, name string) {
	t.Helper()
	_, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cid+"/protocol-mappers/models", nil)
	var ms []struct{ ID, Name string }
	_ = json.Unmarshal(b, &ms)
	for _, m := range ms {
		if m.Name == name {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+cid+"/protocol-mappers/models/"+m.ID, nil)
		}
	}
}

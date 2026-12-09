package contracttest

import "testing"

// SessionPolicy is the realm's session and refresh-token policy (ADR-013 D3).
type SessionPolicy struct {
	RevokeRefreshToken    bool `json:"revokeRefreshToken"`
	RefreshTokenMaxReuse  int  `json:"refreshTokenMaxReuse"`
	SSOSessionIdleTimeout int  `json:"ssoSessionIdleTimeout"`
	SSOSessionMaxLifespan int  `json:"ssoSessionMaxLifespan"`
}

// ConsoleSessionPolicy is the policy ADR-013 D3 fixes.
func ConsoleSessionPolicy() SessionPolicy {
	return SessionPolicy{RevokeRefreshToken: true, SSOSessionIdleTimeout: 1800, SSOSessionMaxLifespan: 36000}
}

// RefreshReuseRefused is CI-C11: a refresh token works once. refresh redeems a
// token and reports whether the identity provider accepted it.
func RefreshReuseRefused(t *testing.T, token string, refresh func(string) bool) {
	t.Helper()
	if token == "" {
		t.Fatal("CI-C11: the sign-in gave no refresh token")
	}
	if !refresh(token) {
		t.Fatal("CI-C11: the first refresh was refused")
	}
	if refresh(token) {
		t.Error("CI-C11: a reused refresh token was accepted")
	}
}

// PKCERequired is CI-C12: an authorization request with no code_challenge is
// refused. authorize sends one with or without a challenge and returns the
// "error" parameter of the redirect, or "" when sign-in goes on.
func PKCERequired(t *testing.T, client string, authorize func(client string, challenge bool) string) {
	t.Helper()
	if e := authorize(client, true); e != "" {
		t.Errorf("CI-C12 %s: a request with a challenge was refused: %s", client, e)
	}
	if e := authorize(client, false); e != "invalid_request" {
		t.Errorf("CI-C12 %s: a request with no code_challenge answered error=%q, want invalid_request", client, e)
	}
}

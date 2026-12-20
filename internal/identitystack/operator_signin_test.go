//go:build identitystack

package identitystack

// ADR-016 D12 (S67): operators sign in at realm nava-operators with a
// password and a one-time code. These are the helpers every stack test that
// needs an operator token uses; nothing else in this package builds an
// operator sign-in by hand.

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP with HMAC-SHA1 is what Keycloak's default policy uses
	"encoding/binary"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	operatorRealm = "nava-operators"
	// operatorTOTPSecret is the development operator's one-time-code secret
	// in realm-nava-operators.json (dev only; the production file holds no user).
	operatorTOTPSecret = "NavaDevOperatorTotp1"
)

// totpNow is the 6-digit code for secret at time at (RFC 6238, SHA-1, 30 s).
// The secret is used as its raw bytes, as Keycloak stores it.
func totpNow(secret string, at time.Time) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30)) //nolint:gosec // time is positive
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// operatorForm is the direct-grant form for nava-operator-cli, with the
// current code for the development operator.
func operatorForm(user, pass, totp string) url.Values {
	return url.Values{
		"grant_type": {"password"}, "client_id": {"nava-operator-cli"},
		"username": {user}, "password": {pass}, "totp": {totp}, "scope": {"openid"},
	}
}

// devOperatorForm signs in operator@nava.test with a valid code.
func devOperatorForm() url.Values {
	return operatorForm("operator@nava.test", operatorPass, totpNow(operatorTOTPSecret, time.Now()))
}

// operatorRealmToken returns an access token for the development operator from
// the operators' realm, through the published port.
func operatorRealmToken(t *testing.T) string {
	t.Helper()
	code, out := tokenForm(t, operatorRealm, devOperatorForm())
	if code != http.StatusOK {
		t.Fatalf("operator token: %d %v", code, out)
	}
	return out["access_token"].(string)
}

// operatorIssuerURL is the pinned issuer of the operators' realm: the
// customers' pinned issuer with the realm name swapped.
func operatorIssuerURL(t *testing.T) string {
	t.Helper()
	return strings.TrimSuffix(pinnedIssuer(t), "/realms/nava") + "/realms/" + operatorRealm
}

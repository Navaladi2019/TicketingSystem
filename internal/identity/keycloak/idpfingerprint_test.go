package keycloak

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// The expected text is written out, not computed: records made today are
// compared with it later, so a change here breaks every one of them.
func TestIdPSettingsFingerprint(t *testing.T) {
	config := map[string]string{
		"tokenUrl":     "https://login.example/token?a=1&b=<2>",
		"clientSecret": "**********",
		"clientId":     "a\"b\\c/\u00e9\u2028\x01\n\x7f",
		"issuer":       "",
		"Zeta":         "1",
	}
	const canonical = `{"Zeta":"1","clientId":"a\"b\\c/` + "\u00e9\u2028" + `\u0001\n` + "\x7f" + `","issuer":"","tokenUrl":"https://login.example/token?a=1&b=<2>"}`
	sum := sha256.Sum256([]byte(canonical))
	if got, want := IdPSettingsFingerprint(config), hex.EncodeToString(sum[:]); got != want {
		t.Errorf("fingerprint = %s, want %s", got, want)
	}
	config["clientSecret"] = "another"
	if got := IdPSettingsFingerprint(config); got != hex.EncodeToString(sum[:]) {
		t.Errorf("the client secret changed the fingerprint to %s", got)
	}
	config["tokenUrl"] += "x"
	if got := IdPSettingsFingerprint(config); got == hex.EncodeToString(sum[:]) {
		t.Error("another tokenUrl gave the same fingerprint")
	}
	const empty = "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a" // SHA-256 of {}
	if got := IdPSettingsFingerprint(nil); got != empty {
		t.Errorf("no settings = %s, want %s", got, empty)
	}
}

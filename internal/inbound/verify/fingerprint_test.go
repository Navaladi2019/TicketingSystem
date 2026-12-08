package verify_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/inbound/verify"
)

// golden is testdata/fingerprints.json. Its values were computed outside Go
// (Python hashlib/hmac, openssl for SPKI) so a shared Go mistake cannot make
// the implementation and the expectation agree.
type golden struct {
	HMAC []struct {
		Pepper, Secret, Fingerprint string
	} `json:"hmac"`
	ProviderJWT []struct {
		Iss, Aud, Discriminator, Fingerprint string
	} `json:"provider_jwt"`
	Delivery []struct {
		ID, Key string
	} `json:"delivery"`
	MailDelivery []struct {
		GatewayID string `json:"gateway_id"`
		Recipient string `json:"recipient"`
		Key       string `json:"key"`
	} `json:"mail_delivery"`
	SPKI []struct {
		Cert, Fingerprint string
	} `json:"spki"`
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "fingerprints.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.HMAC) == 0 || len(g.ProviderJWT) == 0 || len(g.Delivery) == 0 || len(g.MailDelivery) == 0 || len(g.SPKI) == 0 {
		t.Fatal("golden file has an empty section")
	}
	return g
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func eq32(t *testing.T, what string, got [32]byte, wantHex string) {
	t.Helper()
	if hex.EncodeToString(got[:]) != wantHex {
		t.Errorf("%s = %x, want %s", what, got, wantHex)
	}
}

func TestFingerprintGoldenVectors(t *testing.T) {
	g := loadGolden(t)
	for i, v := range g.HMAC {
		eq32(t, "FingerprintHMAC #"+strconv.Itoa(i), verify.FingerprintHMAC(unhex(t, v.Pepper), unhex(t, v.Secret)), v.Fingerprint)
	}
	for i, v := range g.ProviderJWT {
		eq32(t, "FingerprintProviderJWT #"+strconv.Itoa(i),
			verify.FingerprintProviderJWT(unhex(t, v.Iss), unhex(t, v.Aud), unhex(t, v.Discriminator)), v.Fingerprint)
	}
	for i, v := range g.Delivery {
		eq32(t, "DeliveryKey #"+strconv.Itoa(i), verify.DeliveryKey(unhex(t, v.ID)), v.Key)
	}
	for i, v := range g.MailDelivery {
		eq32(t, "MailDeliveryKey #"+strconv.Itoa(i), verify.MailDeliveryKey(unhex(t, v.GatewayID), unhex(t, v.Recipient)), v.Key)
	}
	for _, v := range g.SPKI {
		eq32(t, "FingerprintSPKI "+v.Cert, verify.FingerprintSPKI(loadCert(t, v.Cert)), v.Fingerprint)
	}
}

// The length prefix is the point of the provider-jwt encoding (D8): plain
// concatenation would give ("ab","c","") and ("a","bc","") one fingerprint,
// letting one endpoint's credential collide with another's.
func TestFingerprintProviderJWTLengthPrefix(t *testing.T) {
	cases := [][3]string{
		{"ab", "c", ""}, {"a", "bc", ""}, {"a", "b", "c"}, {"", "ab", "c"}, {"abc", "", ""}, {"", "", "abc"},
	}
	seen := map[[32]byte][3]string{}
	for _, c := range cases {
		fp := verify.FingerprintProviderJWT([]byte(c[0]), []byte(c[1]), []byte(c[2]))
		if prev, dup := seen[fp]; dup {
			t.Fatalf("%q and %q share a fingerprint", prev, c)
		}
		seen[fp] = c
	}
	// nil and empty are the same bytes, so the same fingerprint.
	if verify.FingerprintProviderJWT(nil, nil, nil) != verify.FingerprintProviderJWT([]byte{}, []byte{}, []byte{}) {
		t.Fatal("nil and empty inputs differ")
	}
}

func TestMailDeliveryKeyLengthPrefix(t *testing.T) {
	if verify.MailDeliveryKey([]byte("gw-0001"), []byte("support")) == verify.MailDeliveryKey([]byte("gw-000"), []byte("1support")) {
		t.Fatal("MailDeliveryKey is not length-prefixed")
	}
	if verify.MailDeliveryKey([]byte("gw-1"), []byte("a")) == verify.MailDeliveryKey([]byte("gw-1"), []byte("b")) {
		t.Fatal("one gateway delivery to two recipients must give two keys (D11e)")
	}
}

func TestFingerprintHMACDependsOnPepper(t *testing.T) {
	s := []byte("whsec-secret-0123456789abcdef01")
	if verify.FingerprintHMAC([]byte("p1"), s) == verify.FingerprintHMAC([]byte("p2"), s) {
		t.Fatal("pepper does not change the fingerprint")
	}
}

func TestCheckProviderSecret(t *testing.T) {
	for _, n := range []int{24, 32, 64} {
		if err := verify.CheckProviderSecret(bytes.Repeat([]byte{'k'}, n)); err != nil {
			t.Errorf("%d bytes rejected: %v", n, err)
		}
	}
	for _, n := range []int{0, 23, 65, 1024} {
		err := verify.CheckProviderSecret(bytes.Repeat([]byte{'k'}, n))
		if !errors.Is(err, verify.ErrSecretLength) {
			t.Errorf("%d bytes: got %v, want ErrSecretLength", n, err)
		}
	}
	if err := verify.CheckProviderSecret(nil); !errors.Is(err, verify.ErrSecretLength) {
		t.Errorf("nil: got %v, want ErrSecretLength", err)
	}
}

func TestNewPlatformSecret(t *testing.T) {
	a, err := verify.NewPlatformSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, err := verify.NewPlatformSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 32 || len(b) != 32 {
		t.Fatalf("lengths %d, %d, want 32 (256 bits, D7)", len(a), len(b))
	}
	if bytes.Equal(a, b) {
		t.Fatal("two platform secrets are equal")
	}
	if err := verify.CheckProviderSecret(a); err != nil {
		t.Fatalf("a platform secret fails the provider length rule: %v", err)
	}
}

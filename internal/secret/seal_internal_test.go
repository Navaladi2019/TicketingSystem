package secret

import (
	"bytes"
	"crypto/hpke"
	"testing"

	"github.com/google/uuid"
)

// No two calls share a DEK or a nonce (CI-K2). Neither is visible from outside,
// so this test unwraps the DEKs itself.
func TestSealUsesNewDEKAndNonce(t *testing.T) {
	priv, err := hpke.MLKEM768X25519().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := NewPublicKey(PairInbound, priv.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewValue([]byte("same value"))
	if err != nil {
		t.Fatal(err)
	}
	tenant, id := uuid.New(), uuid.New()
	deks, nonces := map[string]bool{}, map[string]bool{}
	const calls = 50
	for range calls {
		s, err := Seal(pub, tenant, id, KindInboundHMAC, 1, v)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Wraps) != 1 || len(s.Ciphertext) < 12 {
			t.Fatalf("%d wraps, %d bytes of ciphertext", len(s.Wraps), len(s.Ciphertext))
		}
		dek, err := hpke.Open(priv, hpke.HKDFSHA256(), hpke.AES256GCM(),
			WrapInfo(tenant, id, 1, pub.KEKID()), s.Wraps[0].DEK)
		if err != nil {
			t.Fatal(err)
		}
		if len(dek) != 32 || bytes.Equal(dek, make([]byte, 32)) {
			t.Fatalf("a DEK of %d bytes, or all zero", len(dek))
		}
		deks[string(dek)], nonces[string(s.Ciphertext[:12])] = true, true
	}
	if len(deks) != calls || len(nonces) != calls {
		t.Errorf("%d calls used %d DEKs and %d nonces", calls, len(deks), len(nonces))
	}
}

package open_test

import (
	"crypto/hpke"
	"encoding/pem"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

func pemBody(t *testing.T, data []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("no PEM block")
	}
	return block.Bytes
}

func privateKey(t *testing.T, k keyPair) hpke.PrivateKey {
	t.Helper()
	priv, err := hpke.MLKEM768X25519().NewPrivateKey(pemBody(t, k.prvPEM))
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

// dekOf unwraps the DEK of s with the standard library alone.
func dekOf(t *testing.T, k keyPair, s secret.Sealed) []byte {
	t.Helper()
	dek, err := hpke.Open(privateKey(t, k), hpke.HKDFSHA256(), hpke.AES256GCM(),
		secret.WrapInfo(s.Tenant, s.ID, s.Version, k.kekID), s.Wraps[0].DEK)
	if err != nil {
		t.Fatal(err)
	}
	return dek
}

// A correctly locked DEK of another length (AES would take 16 or 24 bytes) is
// refused.
func TestWrapWithShortDEK(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	tenant, id := uuid.New(), uuid.New()
	for _, n := range []int{0, 16, 24, 31, 33} {
		w, err := hpke.Seal(privateKey(t, k).PublicKey(), hpke.HKDFSHA256(), hpke.AES256GCM(),
			secret.WrapInfo(tenant, id, 1, k.kekID), make([]byte, n))
		if err != nil {
			t.Fatal(err)
		}
		s := secret.Sealed{Tenant: tenant, ID: id, Kind: secret.KindInboundHMAC, Version: 1,
			Ciphertext: make([]byte, 40), Wraps: []secret.Wrap{{KEKID: k.kekID, DEK: w}}}
		_, err = k.opener.Rewrap(t.Context(), s, k.public)
		wantErr(t, "Rewrap", err, open.ErrCorrupt)
		_, err = k.opener.Open(t.Context(), s)
		wantErr(t, "Open", err, open.ErrCorrupt)
	}
}

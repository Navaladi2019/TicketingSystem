package open_test

import (
	"crypto/aes"
	"crypto/cipher"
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

// plant builds a row the way someone with the public key and write access to
// the database could: every binding is right, whatever the fields say.
func plant(t *testing.T, k keyPair, s secret.Sealed) secret.Sealed {
	t.Helper()
	dek := []byte("0123456789abcdef0123456789abcdef")
	w, err := hpke.Seal(privateKey(t, k).PublicKey(), hpke.HKDFSHA256(), hpke.AES256GCM(),
		secret.WrapInfo(s.Tenant, s.ID, s.Version, k.kekID), dek)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	s.Ciphertext = aead.Seal(nil, nil, []byte(marker), secret.ValueAAD(s.Tenant, s.ID, s.Version, s.Kind))
	s.Wraps = []secret.Wrap{{KEKID: k.kekID, DEK: w}}
	return s
}

// Stored fields that Seal refuses are ErrCorrupt, even if the row decrypts.
func TestPlantedRowIsCorrupt(t *testing.T) {
	k, other := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound)
	good := secret.Sealed{Tenant: uuid.New(), ID: uuid.New(), Kind: secret.KindInboundHMAC, Version: 1}
	wantOpens(t, k.opener, plant(t, k, good), []byte(marker))

	for name, tc := range map[string]struct {
		change  func(*secret.Sealed)
		rewraps bool // Rewrap ignores the kind
	}{
		"nil tenant":             {func(s *secret.Sealed) { s.Tenant = uuid.Nil }, false},
		"nil id":                 {func(s *secret.Sealed) { s.ID = uuid.Nil }, false},
		"version 0":              {func(s *secret.Sealed) { s.Version = 0 }, false},
		"negative version":       {func(s *secret.Sealed) { s.Version = -1 }, false},
		"unknown kind":           {func(s *secret.Sealed) { s.Kind = "other" }, true},
		"kind of the other pair": {func(s *secret.Sealed) { s.Kind = secret.KindAIModelKey }, true},
	} {
		s := good
		tc.change(&s)
		s = plant(t, k, s)

		v, err := k.opener.Open(t.Context(), s)
		wantErr(t, "Open, "+name, err, open.ErrCorrupt)
		if v != (secret.Value{}) {
			t.Errorf("Open, %s: returned a value", name)
		}
		_, err = k.opener.Rewrap(t.Context(), s, other.public)
		if tc.rewraps {
			wantErr(t, "Rewrap, "+name, err, nil)
		} else {
			wantErr(t, "Rewrap, "+name, err, open.ErrCorrupt)
		}
		// Without a fitting key, that is the answer, whatever the fields say.
		_, err = other.opener.Open(t.Context(), s)
		wantErr(t, "Open with another key, "+name, err, open.ErrKeyUnavailable)
	}
}

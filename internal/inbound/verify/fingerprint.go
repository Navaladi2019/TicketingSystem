package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"hash"
	"math"
)

// FingerprintHMAC is the D8 fingerprint of an hmac-sha256 secret:
// HMAC-SHA256(pepper, secret). The pepper is installation config held only
// by nava-core, so a leaked fingerprint table does not reveal secrets.
func FingerprintHMAC(pepper, secret []byte) [32]byte {
	m := hmac.New(sha256.New, pepper)
	m.Write(secret)
	return sum32(m)
}

// FingerprintSPKI is the D8 fingerprint of an mtls-pinned credential: the
// SHA-256 of the certificate's SubjectPublicKeyInfo, which is also its pin.
func FingerprintSPKI(cert *x509.Certificate) [32]byte {
	return sha256.Sum256(cert.RawSubjectPublicKeyInfo)
}

// FingerprintProviderJWT is the D8 fingerprint of a provider-jwt credential:
// SHA-256(len32BE(iss)||iss||len32BE(aud)||aud||len32BE(disc)||disc), over
// the exact bytes the verifier compares. The length prefix keeps
// ("ab","c","") and ("a","bc","") apart.
func FingerprintProviderJWT(iss, aud, discriminator []byte) [32]byte {
	return lengthPrefixedSHA256(iss, aud, discriminator)
}

// DeliveryKey is the D9 delivery key: SHA-256 of the provider's delivery id
// (webhook-id for hmac-sha256). When the scheme carries no id, callers pass
// the signed string.
func DeliveryKey(providerDeliveryID []byte) [32]byte {
	return sha256.Sum256(providerDeliveryID)
}

// MailDeliveryKey is the D11(e) delivery key for one envelope recipient:
// SHA-256 over the length-prefixed gateway delivery id and normalized
// recipient (the key from NormalizeMailbox). It is never derived from the
// sender's Message-ID.
func MailDeliveryKey(gatewayDeliveryID, normalizedRecipient []byte) [32]byte {
	return lengthPrefixedSHA256(gatewayDeliveryID, normalizedRecipient)
}

// lengthPrefixedSHA256 hashes each part as a 4-byte big-endian length
// followed by its bytes.
func lengthPrefixedSHA256(parts ...[]byte) [32]byte {
	h := sha256.New()
	var n [4]byte
	for _, p := range parts {
		if uint64(len(p)) > math.MaxUint32 {
			panic("verify: fingerprint part longer than 4 GiB")
		}
		binary.BigEndian.PutUint32(n[:], uint32(len(p))) //nolint:gosec // G115: len(p) checked against MaxUint32 above
		h.Write(n[:])
		h.Write(p)
	}
	return sum32(h)
}

func sum32(h hash.Hash) [32]byte {
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

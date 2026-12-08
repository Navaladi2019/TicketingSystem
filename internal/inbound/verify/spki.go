package verify

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
)

// VerifySPKIPin checks that the SHA-256 of cert.RawSubjectPublicKeyInfo
// equals, in constant time, one of one or two pins (D7 mtls-pinned). The pin
// is on the key, not the subject or the issuer: no CA trust is involved.
//
// A nil certificate, a certificate without SPKI bytes or an empty pin list
// returns ErrUnauthenticated. More than two pins is a programming error and
// panics.
func VerifySPKIPin(cert *x509.Certificate, pins [][32]byte) error { //nolint:revive // name fixed by PLAN-012 contract C2 (TICK-1316)
	if len(pins) > maxCredentials {
		panic("verify: VerifySPKIPin takes at most two pins (current, previous)")
	}
	if cert == nil || len(cert.RawSubjectPublicKeyInfo) == 0 {
		return ErrUnauthenticated
	}
	got := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	matched := 0
	for i := range pins {
		matched |= subtle.ConstantTimeCompare(got[:], pins[i][:])
	}
	if matched != 1 {
		return ErrUnauthenticated
	}
	return nil
}

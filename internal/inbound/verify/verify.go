// Package verify holds the pure checks every inbound (webhook, callback and
// mail) request goes through before any tenant is known (ADR-011 D7, D8, D9,
// D11): Standard Webhooks HMAC, mTLS SPKI pins, credential fingerprints,
// delivery keys and mailbox normalization.
//
// Everything here is a pure function of its arguments: no database, no
// network, no clock (callers pass now) and no logging. Verifiers return
// exactly ErrUnauthenticated on every failure, never a wrapped detail, so a
// caller cannot leak which check failed (the uniform 401 of contract C4).
package verify

import (
	"crypto/rand"
	"errors"
	"time"
)

// ErrUnauthenticated is the only error a verifier returns to callers.
var ErrUnauthenticated = errors.New("inbound: unauthenticated")

// ErrSecretLength is returned by CheckProviderSecret for a provider-issued
// secret outside 24..64 bytes (D7: 192 bits up to 64 bytes).
var ErrSecretLength = errors.New("inbound: provider secret must be 24 to 64 bytes")

// Replay window bounds (D9): ±300 s by default; an adapter may lower it and
// nothing raises it past 900 s.
const (
	DefaultWindow = 300 * time.Second
	MaxWindow     = 900 * time.Second
)

// Secret sizes (D7).
const (
	platformSecretLen    = 32 // 256 bits
	minProviderSecretLen = 24 // 192 bits
	maxProviderSecretLen = 64
)

// maxCredentials is current plus previous (D7, D8 slot ∈ {current, previous}).
const maxCredentials = 2

// ClampWindow returns the window an adapter asked for, bounded by D9: zero
// or negative means DefaultWindow, anything above MaxWindow becomes
// MaxWindow.
func ClampWindow(adapterWindow time.Duration) time.Duration {
	switch {
	case adapterWindow <= 0:
		return DefaultWindow
	case adapterWindow > MaxWindow:
		return MaxWindow
	default:
		return adapterWindow
	}
}

// CheckProviderSecret accepts a provider-issued HMAC secret of 24 to 64
// bytes and returns ErrSecretLength otherwise.
func CheckProviderSecret(secret []byte) error {
	if len(secret) < minProviderSecretLen || len(secret) > maxProviderSecretLen {
		return ErrSecretLength
	}
	return nil
}

// NewPlatformSecret returns a fresh 32-byte (256-bit) secret from
// crypto/rand for an endpoint whose secret the platform generates.
func NewPlatformSecret() ([]byte, error) {
	s := make([]byte, platformSecretLen)
	if _, err := rand.Read(s); err != nil {
		return nil, err
	}
	return s, nil
}

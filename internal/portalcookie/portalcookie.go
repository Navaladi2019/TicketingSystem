// Package portalcookie is the session cookie of an outside user (ADR-017 D5),
// shared by nava-portal, which issues it, and nava-core, which checks it. The
// value is <tenant uuid>.<secret>.<signature>: secret is 32 random bytes,
// signature is HMAC-SHA256 of "<tenant uuid>.<secret>" under
// NAVA_PORTAL_SESSION_KEY, both base64url without padding. The database holds
// only the SHA-256 of the secret (external_session.token_hash).
//
// The tenant in the value only says whose rows to look in. The session row
// found there gives the request its tenant.
package portalcookie

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Name is the cookie's name. Browsers accept a __Host- cookie only when it is
// Secure, has Path=/ and no Domain, so no sibling address can set it.
const Name = "__Host-nava_portal"

const (
	secretBytes = 32
	partChars   = 43 // 32 bytes in base64url without padding
	uuidChars   = 36
)

// encoding is strict: one secret or signature has one spelling.
var encoding = base64.RawURLEncoding.Strict() //nolint:gochecknoglobals // immutable

// Key signs and checks cookies. The zero Key accepts and issues nothing.
type Key struct{ b *[32]byte }

// ParseKey reads NAVA_PORTAL_SESSION_KEY: 32 bytes in standard base64. The
// error never holds the value.
func ParseKey(s string) (Key, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return Key{}, errors.New("portalcookie: want 32 bytes in base64")
	}
	return Key{b: (*[32]byte)(raw)}, nil
}

// IsZero reports whether k holds no key.
func (k Key) IsZero() bool { return k.b == nil }

// Format prints a placeholder for every verb, so a key inside a printed or
// logged struct shows nothing.
func (Key) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[portal session key]")) }

// Token is what a genuine cookie says: where to look for the session row.
type Token struct {
	TenantID  uuid.UUID
	TokenHash [sha256.Size]byte
}

// New makes the cookie value of a new session, and the token to store.
func (k Key) New(tenant uuid.UUID) (string, Token, error) {
	if k.IsZero() || tenant == uuid.Nil {
		return "", Token{}, errors.New("portalcookie: a key and a tenant are required")
	}
	secret := make([]byte, secretBytes)
	if _, err := rand.Read(secret); err != nil {
		return "", Token{}, fmt.Errorf("portalcookie: %w", err)
	}
	signed := tenant.String() + "." + encoding.EncodeToString(secret)
	return signed + "." + encoding.EncodeToString(k.sign(signed)), Token{TenantID: tenant, TokenHash: sha256.Sum256(secret)}, nil
}

// Parse checks value's signature and returns its token. False means the value
// was not issued under k, whatever is wrong with it.
func (k Key) Parse(value string) (Token, bool) {
	if k.IsZero() || len(value) != uuidChars+1+partChars+1+partChars {
		return Token{}, false
	}
	signed, sig := value[:uuidChars+1+partChars], value[uuidChars+1+partChars+1:]
	mac, err := encoding.DecodeString(sig)
	if err != nil || value[len(signed)] != '.' || !hmac.Equal(mac, k.sign(signed)) {
		return Token{}, false
	}
	id, text, _ := strings.Cut(signed, ".")
	tenant, err := uuid.Parse(id)
	if err != nil || tenant == uuid.Nil {
		return Token{}, false
	}
	secret, err := encoding.DecodeString(text)
	if err != nil || len(secret) != secretBytes {
		return Token{}, false
	}
	return Token{TenantID: tenant, TokenHash: sha256.Sum256(secret)}, true
}

func (k Key) sign(s string) []byte {
	m := hmac.New(sha256.New, k.b[:])
	m.Write([]byte(s))
	return m.Sum(nil)
}

// Cookie is the session cookie holding value. It has no Max-Age: the session
// row decides when the session ends.
func Cookie(value string) *http.Cookie {
	return &http.Cookie{Name: Name, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
}

// Expired is the cookie that removes the session cookie from the browser.
func Expired() *http.Cookie {
	return &http.Cookie{Name: Name, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
}

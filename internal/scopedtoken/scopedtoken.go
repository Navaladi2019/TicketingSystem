// Package scopedtoken makes and reads the keys that sign an app in, and names
// the scopes a key can have (ADR-025 D3, D11). A key is
//
//	nava_app_<address label>_<tenant>_<secret>_<checksum>
//
// with the tenant's UUID as 32 hex digits, 32 random bytes as 64, and the
// CRC-32 (IEEE) of everything before the last "_" as 8, all in lower case. The
// database holds only a hash. The package uses no database: a key that Parse
// accepts is well formed, not valid.
package scopedtoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"strings"

	"github.com/google/uuid"
)

// The scopes. None implies another (ADR-025 D8).
const (
	ScopeNumberFormatRead  = "number_format:read"
	ScopeNumberFormatWrite = "number_format:write"
)

// Scopes returns every scope name, in a new slice on each call.
func Scopes() []string {
	return []string{ScopeNumberFormatRead, ScopeNumberFormatWrite}
}

const (
	prefix   = "nava_app_"
	redacted = "[redacted]"

	labelLen    = 21
	tenantLen   = 32
	secretLen   = 64
	checksumLen = 8

	// Where the parts of a key end; a "_" follows each but the last.
	labelEnd  = len(prefix) + labelLen
	tenantEnd = labelEnd + 1 + tenantLen
	bodyEnd   = tenantEnd + 1 + secretLen
	keyLen    = bodyEnd + 1 + checksumLen
)

// ErrMalformed is Parse's only error. It says nothing about the input, which
// may be a real key with a typing mistake.
var ErrMalformed = errors.New("scopedtoken: malformed key")

// Secret is a new key in plaintext. Printing, logging or encoding it shows
// "[redacted]"; only Reveal gives the text. The zero Secret holds nothing.
//
// fmt cannot call Format on a Secret in an unexported field, and would print a
// plain string there. For a pointer it prints an address. There are two, as in
// the platform's other secret types, because fmt follows one pointer to an
// array, slice, struct or map, should the text ever be held as bytes.
type Secret struct{ p **string }

func newSecret(s string) Secret {
	p := &s
	return Secret{p: &p}
}

// Reveal returns the key. For the zero Secret it returns "".
func (s Secret) Reveal() string {
	if s.p == nil {
		return ""
	}
	return **s.p
}

// Format writes "[redacted]" for every verb.
func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// LogValue returns "[redacted]".
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText returns "[redacted]". encoding/json uses it too, also for map keys.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Mint makes a new key for tenant, whose address label is label. hash is what
// the database holds of the key.
func Mint(label string, tenant uuid.UUID) (token Secret, hash [32]byte, err error) {
	if !isLabel(label) {
		return Secret{}, [32]byte{}, errors.New("scopedtoken: the address label is not t and 20 lower-case hex digits")
	}
	var secret [secretLen / 2]byte
	_, _ = rand.Read(secret[:]) // crypto/rand.Read never fails
	body := prefix + label + "_" + hex.EncodeToString(tenant[:]) + "_" + hex.EncodeToString(secret[:])
	return newSecret(body + "_" + checksum(body)), sha256.Sum256([]byte(body)), nil
}

// Parse reads a key. tenant only says whose rows to look in: the caller's
// tenant is the one on the row found there by hash (ADR-025 D4).
func Parse(raw string) (tenant uuid.UUID, hash [32]byte, err error) {
	if len(raw) != keyLen || !strings.HasPrefix(raw, prefix) ||
		raw[labelEnd] != '_' || raw[tenantEnd] != '_' || raw[bodyEnd] != '_' {
		return uuid.Nil, [32]byte{}, ErrMalformed
	}
	body, tenantHex := raw[:bodyEnd], raw[labelEnd+1:tenantEnd]
	if !isLabel(raw[len(prefix):labelEnd]) || !isLowerHex(tenantHex) || !isLowerHex(raw[tenantEnd+1:bodyEnd]) ||
		raw[bodyEnd+1:] != checksum(body) {
		return uuid.Nil, [32]byte{}, ErrMalformed
	}
	if _, err := hex.Decode(tenant[:], []byte(tenantHex)); err != nil {
		return uuid.Nil, [32]byte{}, ErrMalformed
	}
	return tenant, sha256.Sum256([]byte(body)), nil
}

func checksum(body string) string {
	return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(body)))
}

// isLabel reports whether s matches ^t[0-9a-f]{20}$, as tenants.address_label
// does (ADR-011-A1).
func isLabel(s string) bool {
	return len(s) == labelLen && s[0] == 't' && isLowerHex(s[1:])
}

func isLowerHex(s string) bool { return strings.Trim(s, "0123456789abcdef") == "" }

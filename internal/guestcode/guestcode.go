// Package guestcode makes and reads the secret code that opens a guest's
// ticket, and computes what the database holds of it (ADR-017 D12). A guest is
// a person who raised one ticket without giving an email address. See
// docs/architecture/guest-tickets.md.
package guestcode

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	// alphabet has no I, L, O or U. It is the one emailed codes use
	// (internal/portal/code.go).
	alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	chars    = 12
	maxTyped = 48 // bytes, spaces and dashes included
)

// Key is NAVA_PORTAL_CODE_KEY, which keys the HMAC of a guest's code.
//
// It is held behind two pointers because fmt cannot call Format on a Key in an
// unexported field: %s and %q would follow one pointer and print the bytes, but
// print only an address for two.
type Key struct{ b **[32]byte }

// ParseKey reads 32 bytes in standard base64. The error never holds the value.
func ParseKey(s string) (Key, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return Key{}, errors.New("guestcode: want 32 bytes in base64")
	}
	b := (*[32]byte)(raw)
	return Key{b: &b}, nil
}

// IsZero reports whether k holds no key.
func (k Key) IsZero() bool { return k.b == nil }

// Format prints a placeholder for every verb, for a Key printed directly or in
// an exported field. In an unexported field the second pointer hides the key.
func (Key) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[portal code key]")) }

// New returns a random code of 60 bits.
func New() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails
	n := binary.BigEndian.Uint64(raw[:])
	out := make([]byte, chars)
	for i := range out {
		out[i] = alphabet[n&31]
		n >>= 5
	}
	return string(out)
}

// Read returns a typed code as New spells it. It ignores case, spaces and
// dashes, and reads O as 0, and I and L as 1. ok is false when typed cannot be
// a code.
func Read(typed string) (code string, ok bool) {
	if len(typed) > maxTyped {
		return "", false
	}
	out := make([]byte, 0, maxTyped)
	// Byte by byte: strings.ToUpper would turn letters outside ASCII into I or S.
	for _, c := range []byte(typed) {
		if 'a' <= c && c <= 'z' {
			c -= 'a' - 'A'
		}
		switch c {
		case ' ', '-':
			continue
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		if strings.IndexByte(alphabet, c) < 0 {
			return "", false
		}
		out = append(out, c)
	}
	if len(out) != chars {
		return "", false
	}
	return string(out), true
}

// Subject is what external_identity.subject holds of code, which New or Read
// gave. It panics on a zero Key: a hash without a key would let anyone who
// reads the table try every code.
func (k Key) Subject(tenant uuid.UUID, code string) string {
	if k.IsZero() {
		panic("guestcode: Subject on a Key nobody parsed")
	}
	m := hmac.New(sha256.New, (*k.b)[:])
	m.Write([]byte("guest\x00"))
	m.Write(tenant[:])
	m.Write([]byte(code))
	return hex.EncodeToString(m.Sum(nil))
}

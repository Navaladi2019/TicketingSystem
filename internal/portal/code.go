package portal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/idna"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
)

const (
	// codeAlphabet has no I, L, O or U. A typed I or L reads as 1, O as 0.
	codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeChars    = 8

	browserCookieName = "__Host-nava_portal_browser"
	browserMaxAge     = time.Hour // a code lives ten minutes
)

// strict is base64url without padding, refusing stray trailing bits.
var strict = base64.RawURLEncoding.Strict() //nolint:gochecknoglobals // immutable

// newCode is a random code of 40 bits.
func newCode() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails
	n := binary.BigEndian.Uint64(raw[:])
	out := make([]byte, codeChars)
	for i := range out {
		out[i] = codeAlphabet[n&31]
		n >>= 5
	}
	return string(out)
}

// readCode returns a typed code as newCode spells it, or "" when it cannot be
// one.
func readCode(v string) string {
	if len(v) > 4*codeChars {
		return ""
	}
	v = strings.NewReplacer(" ", "", "-", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(v))
	if len(v) != codeChars || strings.Trim(v, codeAlphabet) != "" {
		return ""
	}
	return v
}

// codeHMAC is what the database holds of a code. It covers the full address,
// so a code sent to a+x@d does not work for a+y@d, which has the same key.
func (k CodeKey) codeHMAC(tenant, challenge uuid.UUID, address, code string) [sha256.Size]byte {
	m := hmac.New(sha256.New, (*k.b)[:])
	m.Write([]byte("code\x00"))
	m.Write(tenant[:])
	m.Write(challenge[:])
	m.Write([]byte(address + "\x00" + code))
	return [sha256.Size]byte(m.Sum(nil))
}

// address is one mail address: full as an identity or invitation holds it, key
// without its +tag (what the limits count), and its domain in punycode.
type address struct{ full, key, domain string }

func readAddress(v string) (address, bool) {
	v = strings.TrimSpace(v)
	if at := strings.LastIndexByte(v, '@'); at >= 0 && strings.ContainsFunc(v[at:], func(r rune) bool { return r > 0x7f }) {
		host, err := idna.Lookup.ToASCII(v[at+1:])
		if err != nil {
			return address{}, false
		}
		v = v[:at+1] + host
	}
	full, domain, err := externalaccess.NormalizeEmail(v)
	if err != nil {
		return address{}, false
	}
	local, _, _ := strings.Cut(full, "@")
	local, _, _ = strings.Cut(local, "+")
	return address{full: full, key: local + "@" + domain, domain: domain}, true
}

// newToken makes a random value for a browser to hold, such as the one that
// ties a code to the browser that asked for it, and the hash the database holds.
func newToken() (string, [sha256.Size]byte) {
	var raw [32]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails
	return strict.EncodeToString(raw[:]), sha256.Sum256(raw[:])
}

func tokenHash(value string) ([sha256.Size]byte, bool) {
	raw, err := strict.DecodeString(value)
	if err != nil || len(raw) != 32 {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func browserCookie(value string) *http.Cookie {
	return &http.Cookie{
		Name: browserCookieName, Value: value, Path: "/", MaxAge: int(browserMaxAge / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}

package tenantsettings

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ErrInvalidDisplayName means the value breaks the display-name content
// policy (ADR-013-E1 E1-2). The error never carries the value.
var ErrInvalidDisplayName = errors.New("tenantsettings: invalid display name")

// MaxDisplayNameRunes is the longest display name, in code points after NFC.
const MaxDisplayNameRunes = 128

// IsDisplayNameTrim reports whether r is in the shared trim set: the set
// the validator trims and the CHECK on tenants.display_name refuses at the
// ends. It is written out, not strings.TrimSpace, because the CHECK must
// match it exactly (Postgres C1).
func IsDisplayNameTrim(r rune) bool {
	switch {
	case r >= 0x0009 && r <= 0x000D,
		r == 0x0020, r == 0x0085, r == 0x00A0, r == 0x1680,
		r >= 0x2000 && r <= 0x200B,
		r == 0x2028, r == 0x2029, r == 0x202F, r == 0x205F, r == 0x3000, r == 0xFEFF:
		return true
	}
	return false
}

// NormalizeDisplayName applies the content policy and returns the NFC value
// to store: NFC, trim, refuse empty, refuse more than 128 code points,
// refuse Cc, Cf, Co, Cs, Zl and Zp, refuse a name whose NFKC form holds "@".
// Trim normalises, it does not refuse. A refusal is ErrInvalidDisplayName.
func NormalizeDisplayName(v string) (string, error) {
	if !utf8.ValidString(v) {
		return "", ErrInvalidDisplayName
	}
	v = strings.TrimFunc(norm.NFC.String(v), IsDisplayNameTrim)
	if v == "" || utf8.RuneCountInString(v) > MaxDisplayNameRunes {
		return "", ErrInvalidDisplayName
	}
	for _, r := range v {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp) {
			return "", ErrInvalidDisplayName
		}
	}
	if strings.Contains(norm.NFKC.String(v), "@") {
		return "", ErrInvalidDisplayName
	}
	return v, nil
}

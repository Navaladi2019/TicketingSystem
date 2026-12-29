package keycloak

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

// IdPSettingsFingerprint names one version of a tenant's staff sign-in
// settings (ADR-007-A3 A3-11, ADR-016-A1 A1-10): the lower-case hex SHA-256 of
// the canonical JSON of the provider's config without clientSecret. It takes
// the config as Keycloak's admin API returns it: nothing is added, trimmed or
// left out, and an empty value is not the same as a missing one. Refuse a null
// value before calling it, as the tool does: encoding/json decodes it into this
// map as an empty text, which would give a fingerprint of other settings.
//
// The canonical JSON is RFC 8785 (JCS) for an object of strings, in UTF-8:
//   - no white space; keys sorted by their UTF-16 code units;
//   - in a string only these are escaped: \" and \\, \b \t \n \f \r, and every
//     other character below U+0020 as \u00xx in lower case. So "/", "<", "&",
//     U+007F, U+2028 and every other character stand for themselves, which
//     encoding/json does not do.
//
// idpFingerprint in tools/realm-upgrade/realm-upgrade.mjs is the same function;
// internal/identitystack compares the two. Handover records keep the value, so
// changing the form makes every recorded one useless.
func IdPSettingsFingerprint(config map[string]string) string {
	keys := make([]string, 0, len(config))
	for k := range config {
		if k != "clientSecret" {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	})
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		writeCanonicalString(&b, k)
		b.WriteByte(':')
		writeCanonicalString(&b, config[k])
	}
	b.WriteByte('}')
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func writeCanonicalString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < ' ' {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

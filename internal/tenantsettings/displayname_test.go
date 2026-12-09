package tenantsettings

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeDisplayName(t *testing.T) {
	cases := []struct {
		name, in, want string
		refuse         bool
	}{
		{"plain", "Acme Corp", "Acme Corp", false},
		{"inner space kept", "a  b", "a  b", false},
		{"at sign", "a@b", "", true},
		{"fullwidth at", "x\uFF20y", "", true},
		{"small at", "x\uFE6By", "", true},
		{"leading space", " x", "x", false},
		{"trailing space", "x ", "x", false},
		{"leading nbsp", "\u00A0x", "x", false},
		{"trailing ideographic space", "x\u3000", "x", false},
		{"only zero width space", "\u200B", "", true},
		{"only nel", "\u0085", "", true},
		{"only bom", "\uFEFF", "", true},
		{"empty", "", "", true},
		{"c1 control", "a\u009Fb", "", true},
		{"soft hyphen", "a\u00ADb", "", true},
		{"line separator", "a\u2028b", "", true},
		{"paragraph separator", "a\u2029b", "", true},
		{"rlo", "a\u202Eb", "", true},
		{"isolate", "a\u2066b", "", true},
		{"bom inside", "a\uFEFFb", "", true},
		{"private use", "a\uE000b", "", true},
		{"nul", "a\x00b", "", true},
		{"newline inside", "a\nb", "", true},
		{"invalid utf8", "a\xffb", "", true},
		{"128 runes", strings.Repeat("a", 128), strings.Repeat("a", 128), false},
		{"129 runes", strings.Repeat("a", 129), "", true},
		{"nfd to nfc", "e\u0301", "\u00E9", false},
		{"128 composed after nfc", strings.Repeat("e\u0301", 128), strings.Repeat("\u00E9", 128), false},
	}
	for _, c := range cases {
		got, err := NormalizeDisplayName(c.in)
		if c.refuse {
			if !errors.Is(err, ErrInvalidDisplayName) {
				t.Errorf("%s: err = %v, want refusal", c.name, err)
			}
			if err != nil && c.in != "" && strings.Contains(err.Error(), c.in) {
				t.Errorf("%s: error echoes the value", c.name)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// Cs has no CHECK range (PostgreSQL text cannot hold a surrogate), so this
// test, not the agreement test, covers it: the UTF-8 encoding of U+D800 is
// invalid and is refused.
func TestNormalizeDisplayNameRefusesSurrogates(t *testing.T) {
	if _, err := NormalizeDisplayName("a\xed\xa0\x80"); err == nil {
		t.Error("encoded surrogate accepted")
	}
}

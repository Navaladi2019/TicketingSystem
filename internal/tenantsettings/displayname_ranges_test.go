package tenantsettings

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// displayNameMigration is the migration whose CHECK holds the generated
// class (ADR-013-E1 E1-3).
const displayNameMigration = "../../db/migrations/20261209120000_tenants_display_name.sql"

// forbiddenClassBody is the body of a regex bracket expression that matches
// every code point in Cc, Cf, Co, Zl and Zp, from Go's unicode tables at the
// pinned toolchain, written as ARE escapes so the migration holds no raw
// invisible characters. Cs is not in it: PostgreSQL text cannot hold one.
func forbiddenClassBody() string {
	var b strings.Builder
	esc := func(r rune) string {
		if r <= 0xFFFF {
			return fmt.Sprintf(`\u%04X`, r)
		}
		return fmt.Sprintf(`\U%08X`, r)
	}
	for _, t := range []*unicode.RangeTable{unicode.Cc, unicode.Cf, unicode.Co, unicode.Zl, unicode.Zp} {
		for _, r16 := range t.R16 {
			writeRange(&b, esc, rune(r16.Lo), rune(r16.Hi), rune(r16.Stride))
		}
		for _, r32 := range t.R32 {
			writeRange(&b, esc, rune(r32.Lo), rune(r32.Hi), rune(r32.Stride))
		}
	}
	return b.String()
}

func writeRange(b *strings.Builder, esc func(rune) string, lo, hi, stride rune) {
	if lo == 0 { // PostgreSQL text cannot hold NUL, and an ARE refuses the NUL escape
		lo = 1
	}
	if stride != 1 {
		for r := lo; r <= hi; r += stride {
			b.WriteString(esc(r))
		}
		return
	}
	b.WriteString(esc(lo))
	if hi != lo {
		b.WriteString("-" + esc(hi))
	}
}

// trimClassBody is the shared trim set as ARE escapes.
func trimClassBody() string {
	var b strings.Builder
	start := rune(-1)
	flush := func(end rune) {
		if start < 0 {
			return
		}
		fmt.Fprintf(&b, `\u%04X`, start)
		if end != start {
			fmt.Fprintf(&b, `-\u%04X`, end)
		}
		start = -1
	}
	prev := rune(-1)
	for r := rune(0); r <= 0xFFFF; r++ {
		if !IsDisplayNameTrim(r) {
			continue
		}
		if start >= 0 && r != prev+1 {
			flush(prev)
		}
		if start < 0 {
			start = r
		}
		prev = r
	}
	flush(prev)
	return b.String()
}

// Drift: the generated classes equal the literals in the migration, so a
// Go toolchain bump that changes a Unicode table fails here until the
// migration is regenerated.
func TestDisplayNameClassesMatchMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.FromSlash(displayNameMigration))
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for name, want := range map[string]string{"forbidden": forbiddenClassBody(), "trim": trimClassBody()} {
		marker := "[" + want + "]"
		if !strings.Contains(sql, marker) {
			t.Errorf("migration does not contain the generated %s class; regenerate it:\n%s", name, marker)
		}
	}
	if regexp.MustCompile(`[^\x00-\x7F]`).MatchString(sql) {
		t.Error("migration holds a raw non-ASCII character; write ARE escapes")
	}
}

func TestIsDisplayNameTrimMatchesList(t *testing.T) {
	for _, r := range []rune{0x9, 0xD, 0x20, 0x85, 0xA0, 0x1680, 0x2000, 0x200B, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF} {
		if !IsDisplayNameTrim(r) {
			t.Errorf("U+%04X not trimmed", r)
		}
	}
	for _, r := range []rune{0x8, 0xE, 0x1F, 0x21, 0x84, 0x86, 0x200C, 0x2027, 0x202A, 0xFEFE, 'x'} {
		if IsDisplayNameTrim(r) {
			t.Errorf("U+%04X trimmed", r)
		}
	}
}

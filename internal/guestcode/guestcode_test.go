package guestcode

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const code = "K7MW4QXR9TDH"

func key(t *testing.T, fill string) Key {
	t.Helper()
	k, err := ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat(fill, 32))))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestNew(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		c := New()
		if len(c) != 12 || strings.Trim(c, "0123456789ABCDEFGHJKMNPQRSTVWXYZ") != "" {
			t.Fatalf("New() = %q, want 12 characters of the alphabet", c)
		}
		if got, ok := Read(c); !ok || got != c {
			t.Fatalf("Read(%q) = %q, %v; want it unchanged", c, got, ok)
		}
		seen[c] = true
	}
	if len(seen) != 1000 {
		t.Errorf("%d different codes in 1000", len(seen))
	}
	// Every position takes every one of the 32 characters, so no bit is fixed.
	for i := range 12 {
		at := map[byte]bool{}
		for c := range seen {
			at[c[i]] = true
		}
		if len(at) != 32 {
			t.Errorf("position %d took %d of 32 characters", i, len(at))
		}
	}
}

func TestRead(t *testing.T) {
	for typed, want := range map[string]string{
		"k7mw 4qxr 9tdh":               code,
		"K7MW-4QXR-9TDH":               code,
		code:                           code,
		"oOiI lL00 1111":               "001111001111",
		code + strings.Repeat(" ", 36): code, // 48 bytes
		code + strings.Repeat(" ", 37): "",   // 49 bytes
		"":                             "",
		"K7MW4QXR9TD":                  "", // 11
		"K7MW4QXR9TDHH":                "", // 13
		"K7MW4QXR9TDU":                 "",
		"K7MW_4QXR_9TDH":               "",
		"K7MW4QXR9TD\u0131":            "", // a dotless i is not an I
		"K7MW4QXR9TD\u017f":            "", // a long s is not an S
		"K7MW4QXR9TD\x00":              "",
		"\uff2b7MW4QXR9TDH":            "", // a full-width K
	} {
		if got, ok := Read(typed); got != want || ok != (want != "") {
			t.Errorf("Read(%q) = %q, %v; want %q", typed, got, ok, want)
		}
	}
}

func TestParseKey(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	for name, s := range map[string]string{
		"empty":      "",
		"31 bytes":   enc([]byte(strings.Repeat("s", 31))),
		"33 bytes":   enc([]byte(strings.Repeat("s", 33))),
		"not base64": "secret!secret!secret!secret!secret!secret!!!",
	} {
		k, err := ParseKey(s)
		if err == nil || !k.IsZero() {
			t.Errorf("%s: zero %v, err %v; want a zero key and an error", name, k.IsZero(), err)
			continue
		}
		if s != "" && strings.Contains(err.Error(), s) {
			t.Errorf("%s: the error holds the value: %v", name, err)
		}
	}
	if !(Key{}).IsZero() || key(t, "k").IsZero() {
		t.Error("IsZero must be true for a Key nobody parsed, and only for it")
	}
}

func TestKeyPrintsAPlaceholder(t *testing.T) {
	k := key(t, "k")
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%q", "%d"} {
		if got := fmt.Sprintf(verb, k); got != "[portal code key]" {
			t.Errorf("%s prints %q", verb, got)
		}
		if got := fmt.Sprintf(verb, struct{ K Key }{k}); !strings.Contains(got, "[portal code key]") {
			t.Errorf("%s of a struct prints %q", verb, got)
		}
	}
}

// fmt cannot call Format on an unexported field, so there the key's own shape
// has to hide the bytes.
func TestKeyInAnUnexportedFieldPrintsNoBytes(t *testing.T) {
	h := struct{ k Key }{key(t, "k")}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%q", "%d"} {
		got := fmt.Sprintf(verb, h)
		for _, leak := range []string{"107 107", "0x6b, 0x6b", "6b6b"} {
			if strings.Contains(got, leak) {
				t.Errorf("%s prints the key: %q", verb, got)
			}
		}
	}
}

func TestSubject(t *testing.T) {
	tenant := uuid.MustParse("0190a000-0000-7000-8000-00000000000a")
	k := key(t, "k")
	// Computed with Python: hmac.new(b"k"*32, b"guest\0" + tenant.bytes + b"K7MW4QXR9TDH", sha256).
	const want = "641b85279e08795fe8aa5f6788efef4e0b01da0c16bfb0bbb42f6fc430506830"
	if got := k.Subject(tenant, code); got != want {
		t.Errorf("Subject = %q, want %q", got, want)
	}
	for name, got := range map[string]string{
		"another tenant": k.Subject(uuid.MustParse("0190a000-0000-7000-8000-00000000000b"), code),
		"another code":   k.Subject(tenant, "K7MW4QXR9TDJ"),
		"another key":    key(t, "j").Subject(tenant, code),
	} {
		if got == want || len(got) != 64 {
			t.Errorf("%s gives %q", name, got)
		}
	}
}

func TestSubjectOfAZeroKeyPanics(t *testing.T) {
	defer func() {
		if r := recover(); r != "guestcode: Subject on a Key nobody parsed" {
			t.Errorf("recovered %v, want the panic that names the mistake", r)
		}
	}()
	Key{}.Subject(uuid.New(), code)
}

package scopedtoken

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"hash/crc32"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Computed with Python's zlib.crc32 and hashlib.sha256, not with this package.
// If this test fails, keys that customers already hold stop working.
const (
	fixedLabel    = "t0123456789abcdef0123"
	fixedTenant   = "0190a000-0000-7000-8000-00000000000a"
	fixedSecret   = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	fixedBody     = "nava_app_" + fixedLabel + "_0190a00000007000800000000000000a_" + fixedSecret
	fixedChecksum = "dde82dc6"
	fixedKey      = fixedBody + "_" + fixedChecksum
	fixedHash     = "eb61e471f420323a08fadb7f7e2089eab3d19de602484919c009d8f751446bed"
)

// withChecksum gives body a correct checksum, so that a test key is refused for
// its shape and not for its checksum.
func withChecksum(body string) string {
	return fmt.Sprintf("%s_%08x", body, crc32.ChecksumIEEE([]byte(body)))
}

// onlyMalformed is stricter than errors.Is: an error that wraps ErrMalformed
// could hold the input.
func onlyMalformed(err error) bool {
	return errors.Is(err, ErrMalformed) && err.Error() == "scopedtoken: malformed key"
}

func TestFixedKey(t *testing.T) {
	tenant, hash, err := Parse(fixedKey)
	if err != nil {
		t.Fatal(err)
	}
	if tenant != uuid.MustParse(fixedTenant) {
		t.Errorf("tenant = %s, want %s", tenant, fixedTenant)
	}
	if got := hex.EncodeToString(hash[:]); got != fixedHash {
		t.Errorf("hash = %s, want %s", got, fixedHash)
	}
}

func TestScopeNames(t *testing.T) {
	want := []string{"number_format:read", "number_format:write"}
	if got := []string{ScopeNumberFormatRead, ScopeNumberFormatWrite}; !slices.Equal(got, want) {
		t.Errorf("the constants are %q, want %q", got, want)
	}
	got := Scopes()
	if !slices.Equal(got, want) {
		t.Fatalf("Scopes() = %q, want %q", got, want)
	}
	got[0] = "changed"
	if again := Scopes(); !slices.Equal(again, want) {
		t.Errorf("a caller changed the list: %q", again)
	}
}

// A new Scope constant that Scopes leaves out would be refused as unknown.
func TestScopesListsEveryConstant(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "scopedtoken.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			v := spec.(*ast.ValueSpec)
			for i, name := range v.Names {
				if !strings.HasPrefix(name.Name, "Scope") {
					continue
				}
				value, err := strconv.Unquote(v.Values[i].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				declared = append(declared, value)
			}
		}
	}
	if got := Scopes(); !slices.Equal(got, declared) {
		t.Errorf("Scopes() = %q, but the constants are %q", got, declared)
	}
}

func TestMint(t *testing.T) {
	tenant := uuid.MustParse(fixedTenant)
	shape := regexp.MustCompile(`^nava_app_` + fixedLabel + `_0190a00000007000800000000000000a_[0-9a-f]{64}_[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for range 1000 {
		token, hash, err := Mint(fixedLabel, tenant)
		if err != nil {
			t.Fatal(err)
		}
		raw := token.Reveal()
		if !shape.MatchString(raw) {
			t.Fatalf("Mint made %q", raw)
		}
		gotTenant, gotHash, err := Parse(raw)
		if err != nil || gotTenant != tenant || gotHash != hash {
			t.Fatalf("Parse(%q) = %s, %x, %v; want tenant %s and hash %x", raw, gotTenant, gotHash, err, tenant, hash)
		}
		seen[raw] = true
	}
	if len(seen) != 1000 {
		t.Errorf("%d different keys in 1000", len(seen))
	}
	// Every byte of the secret varies, so none is left unfilled.
	for i := range 32 {
		at := map[string]bool{}
		for raw := range seen {
			start := len("nava_app_") + 21 + 1 + 32 + 1 + 2*i
			at[raw[start:start+2]] = true
		}
		if len(at) < 200 {
			t.Errorf("byte %d of the secret took %d of 256 values", i, len(at))
		}
	}
}

func badLabels() map[string]string {
	return map[string]string{
		"empty":            "",
		"no t":             "00123456789abcdef0123",
		"uppercase T":      "T0123456789abcdef0123",
		"uppercase hex":    "t0123456789ABCDEF0123",
		"not hex":          "t0123456789abcdefg123",
		"19 digits":        "t0123456789abcdef012",
		"21 digits":        "t0123456789abcdef01234",
		"trailing newline": "t0123456789abcdef0123\n",
		"underscore":       "t0123456789_bcdef0123",
		"two-byte letter":  "t0123456789abcdef01\u00e9",
	}
}

func TestMintRefusesALabel(t *testing.T) {
	for name, label := range badLabels() {
		token, hash, err := Mint(label, uuid.MustParse(fixedTenant))
		if err == nil || token != (Secret{}) || hash != [32]byte{} {
			t.Errorf("%s: err %v, zero token %v; want an error and nothing else", name, err, token == Secret{})
			continue
		}
		if label != "" && strings.Contains(err.Error(), label) {
			t.Errorf("%s: the error holds the label: %v", name, err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	const tenant = "0190a00000007000800000000000000a"
	bad := map[string]string{
		"empty":                   "",
		"only the prefix":         "nava_app_",
		"wrong checksum":          fixedBody + "_dde82dc7",
		"changed label":           strings.Replace(fixedKey, "t0", "t1", 1),
		"changed tenant":          strings.Replace(fixedKey, "000a_", "000b_", 1),
		"changed secret":          strings.Replace(fixedKey, "_0001", "_0002", 1),
		"no checksum":             fixedBody,
		"uppercase checksum":      fixedBody + "_" + strings.ToUpper(fixedChecksum),
		"short checksum":          fixedKey[:len(fixedKey)-1],
		"long checksum":           fixedKey + "0",
		"trailing newline":        fixedKey + "\n",
		"leading space":           " " + fixedKey,
		"other kind":              withChecksum(strings.Replace(fixedBody, "nava_app_", "nava_run_", 1)),
		"other kind, no checksum": strings.Replace(fixedKey, "nava_app_", "nava_run_", 1),
		"uppercase prefix":        withChecksum(strings.Replace(fixedBody, "nava_app_", "NAVA_APP_", 1)),
		"short secret":            withChecksum(fixedBody[:len(fixedBody)-1]),
		"long secret":             withChecksum(fixedBody + "0"),
		"uppercase secret":        withChecksum(strings.Replace(fixedBody, "0a0b0c", "0A0B0C", 1)),
		"secret not hex":          withChecksum(strings.Replace(fixedBody, "0a0b0c", "0a0g0c", 1)),
		"uppercase tenant":        withChecksum(strings.Replace(fixedBody, tenant, strings.ToUpper(tenant), 1)),
		"tenant not hex":          withChecksum(strings.Replace(fixedBody, "0190a", "0190g", 1)),
		"dashed tenant":           withChecksum(strings.Replace(fixedBody, tenant, fixedTenant, 1)),
		"no separator (label)":    withChecksum(strings.Replace(fixedBody, "0123_0190", "0123-0190", 1)),
		"no separator (tenant)":   withChecksum(strings.Replace(fixedBody, "000a_0001", "000a-0001", 1)),
		"no separator (checksum)": fixedBody + "-" + fixedChecksum,
		"very long":               "nava_app_" + strings.Repeat("a", 1<<20),
	}
	for name, label := range badLabels() {
		bad["label: "+name] = withChecksum(strings.Replace(fixedBody, fixedLabel, label, 1))
	}
	for name, raw := range bad {
		if raw == fixedKey {
			t.Errorf("%s: the test key is the valid one", name)
		}
		tenant, hash, err := Parse(raw)
		// One error for every case: it can't hold the input or tell what is wrong.
		if !onlyMalformed(err) || tenant != uuid.Nil || hash != [32]byte{} {
			t.Errorf("%s: tenant %s, hash %x, err %.200v; want only ErrMalformed", name, tenant, hash, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{fixedKey, fixedBody, "", "nava_run_" + fixedKey[9:], strings.ToUpper(fixedKey), fixedKey + "0"} {
		f.Add(s)
	}
	shape := regexp.MustCompile(`^nava_app_t[0-9a-f]{20}_([0-9a-f]{32})_[0-9a-f]{64}_[0-9a-f]{8}$`)
	f.Fuzz(func(t *testing.T, raw string) {
		// The second input has a correct checksum, which random bytes never have.
		for _, raw := range []string{raw, withChecksum(raw)} {
			tenant, hash, err := Parse(raw)
			m := shape.FindStringSubmatch(raw)
			if m == nil || withChecksum(raw[:strings.LastIndexByte(raw, '_')]) != raw {
				if !onlyMalformed(err) || tenant != uuid.Nil || hash != [32]byte{} {
					t.Fatalf("Parse(%q) = %s, %x, %v; want only ErrMalformed", raw, tenant, hash, err)
				}
				continue
			}
			want := sha256.Sum256([]byte(raw[:strings.LastIndexByte(raw, '_')]))
			if err != nil || strings.ReplaceAll(tenant.String(), "-", "") != m[1] || hash != want {
				t.Fatalf("Parse(%q) = %s, %x, %v", raw, tenant, hash, err)
			}
		}
	})
}

const redactedText = "[redacted]"

// verbs returns those of TICK-1723's test, and the rest of fmt's.
func verbs() []string {
	return []string{"%v", "%+v", "%#v", "%s", "%x", "%q", "%d", "%X", "% x", "%#x", "%#q", "%o", "%b", "%c", "%U", "%e", "%t", "%10.3s", "%w", "%p", "%T", "%!"}
}

func mint(t *testing.T) Secret {
	t.Helper()
	token, _, err := Mint(fixedLabel, uuid.MustParse(fixedTenant))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// checkNoKey fails if out holds a piece of the key, as text, as hex or as a
// list of byte values. The pieces are from the start and from the secret part.
func checkNoKey(t *testing.T, how, out string, token Secret) {
	t.Helper()
	raw := token.Reveal()
	for _, piece := range []string{raw[:6], raw[64:72], raw[100:108]} {
		b := []byte(piece)
		dec := strings.Trim(fmt.Sprintf("%d", b), "[]")
		for _, leak := range []string{piece, hex.EncodeToString(b), dec, strings.ReplaceAll(dec, " ", ", "), fmt.Sprintf("% x", b)} {
			if strings.Contains(strings.ToLower(out), leak) {
				t.Errorf("%s prints the key: %q", how, out)
				return
			}
		}
	}
}

type exported struct{ K Secret }

type unexported struct{ k Secret }

func TestSecretPrintsAPlaceholder(t *testing.T) {
	token := mint(t)
	for name, s := range map[string]Secret{"minted": token, "zero": {}} {
		for _, verb := range verbs() {
			got := fmt.Sprintf(verb, s)
			checkNoKey(t, name+" "+verb, got, token)
			// fmt answers these without calling Format.
			if verb == "%w" || verb == "%p" || verb == "%T" || verb == "%!" {
				continue
			}
			if got != redactedText {
				t.Errorf("%s: %s prints %q", name, verb, got)
			}
			if got := fmt.Sprintf(verb, exported{s}); !strings.Contains(got, redactedText) {
				t.Errorf("%s: %s of a struct prints %q", name, verb, got)
			}
		}
		if got := fmt.Sprint(&s); got != redactedText {
			t.Errorf("%s: a pointer prints %q", name, got)
		}
	}
}

// fmt can't call Format on an unexported field, so there the Secret's own shape
// has to hide the text.
func TestSecretInAnUnexportedFieldPrintsNoKey(t *testing.T) {
	token := mint(t)
	h := unexported{token}
	for _, verb := range verbs() {
		for name, v := range map[string]any{
			"struct":            h,
			"pointer":           &h,
			"slice":             []unexported{h},
			"map":               map[string]unexported{"a": h},
			"nested":            struct{ u unexported }{h},
			"pointer in struct": struct{ p *Secret }{&token},
			"slice in struct":   struct{ s []Secret }{[]Secret{token}},
			"any in struct":     struct{ a any }{token},
			"zero":              unexported{},
		} {
			checkNoKey(t, verb+" of "+name, fmt.Sprintf(verb, v), token)
			checkNoKey(t, verb+" of "+name+" in an error", fmt.Errorf(verb, v).Error(), token)
		}
	}
}

func TestSecretInJSON(t *testing.T) {
	token := mint(t)
	for name, s := range map[string]Secret{"minted": token, "zero": {}} {
		for want, v := range map[string]any{
			`"[redacted]"`:       s,
			`{"K":"[redacted]"}`: exported{s},
			`{}`:                 unexported{s},
			`{"[redacted]":1}`:   map[Secret]int{s: 1},
		} {
			got, err := json.Marshal(v)
			if err != nil || string(got) != want {
				t.Errorf("%s: JSON of %T is %s, %v; want %s", name, v, got, err, want)
			}
		}
	}
}

func TestSecretInSlog(t *testing.T) {
	token := mint(t)
	for name, s := range map[string]Secret{"minted": token, "zero": {}} {
		// For a handler that reads neither text nor JSON from a value.
		if got := slog.AnyValue(s).Resolve(); got.Kind() != slog.KindString || got.String() != redactedText {
			t.Errorf("%s: resolves to %v of kind %s", name, got, got.Kind())
		}
		for format, handler := range map[string]func(*bytes.Buffer) slog.Handler{
			"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
			"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		} {
			for field, v := range map[string]any{"secret": s, "pointer": &s, "struct": exported{s}, "hidden": unexported{s}, "hidden pointer": &unexported{s}} {
				var b bytes.Buffer
				slog.New(handler(&b)).InfoContext(t.Context(), "m", slog.Any("v", v))
				got := b.String()
				checkNoKey(t, name+" "+format+" "+field, got, token)
				if strings.Contains(got, "panic") || strings.Contains(got, "!ERROR") {
					t.Errorf("%s: %s of %s logs %q", name, format, field, got)
				}
				if !strings.HasPrefix(field, "hidden") && !strings.Contains(got, redactedText) {
					t.Errorf("%s: %s of %s logs %q, want the placeholder", name, format, field, got)
				}
			}
		}
	}
}

func TestZeroSecretRevealsNothing(t *testing.T) {
	if got := (Secret{}).Reveal(); got != "" {
		t.Errorf("Reveal = %q", got)
	}
}

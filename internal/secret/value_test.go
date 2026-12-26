package secret_test

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

const (
	marker  = "MARKER-whsec-7Qz"
	maxSize = 16 << 10
)

func newValue(t *testing.T, b []byte) secret.Value {
	t.Helper()
	v, err := secret.NewValue(b)
	if err != nil {
		t.Fatalf("NewValue(%d bytes): %v", len(b), err)
	}
	return v
}

func TestKindPair(t *testing.T) {
	for kind, want := range map[secret.Kind]secret.Pair{
		secret.KindInboundHMAC: secret.PairInbound,
		secret.KindAIModelKey:  secret.PairOutbound,
	} {
		if got, ok := kind.Pair(); got != want || !ok {
			t.Errorf("%s: pair %q, %v; want %q", kind, got, ok, want)
		}
	}
	for _, kind := range []secret.Kind{"", "a2a_callback", "INBOUND_HMAC"} {
		if got, ok := kind.Pair(); got != "" || ok {
			t.Errorf("unknown kind %q: pair %q, %v", kind, got, ok)
		}
	}
}

func TestNewValueSize(t *testing.T) {
	for _, n := range []int{1, maxSize} {
		if _, err := secret.NewValue(make([]byte, n)); err != nil {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
	for _, n := range []int{0, maxSize + 1} {
		if _, err := secret.NewValue(make([]byte, n)); !errors.Is(err, secret.ErrValueSize) {
			t.Errorf("%d bytes: %v, want ErrValueSize", n, err)
		}
	}
}

func TestNewValueCopies(t *testing.T) {
	in := []byte(marker)
	v := newValue(t, in)
	clear(in)
	if err := v.Expose(func(b []byte) error {
		if string(b) != marker {
			t.Error("the value changed with the caller's slice")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestExpose(t *testing.T) {
	v := newValue(t, []byte(marker))

	want := errors.New("from f")
	var kept []byte
	got := v.Expose(func(b []byte) error {
		if string(b) != marker {
			t.Error("Expose passed other bytes")
		}
		kept = b
		return want
	})
	if any(got) != any(want) {
		t.Errorf("Expose returned %v, want f's error unchanged", got)
	}
	if len(kept) != len(marker) || !bytes.Equal(kept, make([]byte, len(marker))) {
		t.Error("the exposed copy wasn't cleared")
	}

	kept = nil
	func() {
		defer func() { _ = recover() }()
		_ = v.Expose(func(b []byte) error { kept = b; panic("f") })
	}()
	if len(kept) != len(marker) || !bytes.Equal(kept, make([]byte, len(marker))) {
		t.Error("the exposed copy wasn't cleared after a panic")
	}

	_ = v.Expose(func(b []byte) error {
		if string(b) != marker {
			t.Error("an earlier Expose changed the value")
		}
		return nil
	})
}

func TestExposeZeroValue(t *testing.T) {
	err := secret.Value{}.Expose(func([]byte) error { t.Error("f was called"); return nil })
	if !errors.Is(err, secret.ErrEmptyValue) {
		t.Errorf("zero value: %v, want ErrEmptyValue", err)
	}
}

type (
	exported   struct{ V secret.Value }
	unexported struct{ v secret.Value }
	nested     struct{ p *unexported }
)

// holders are the places a value can hide in. fmt calls our methods for some of
// them only.
func holders(v secret.Value) map[string]any {
	return map[string]any{
		"value":                v,
		"pointer":              &v,
		"exported field":       exported{v},
		"unexported field":     unexported{v},
		"pointer to struct":    &unexported{v},
		"nested pointer":       nested{&unexported{v}},
		"map":                  map[string]secret.Value{"k": v},
		"map of structs":       map[string]unexported{"k": {v}},
		"map key":              map[secret.Value]int{v: 1},
		"slice":                []secret.Value{v},
		"slice of interfaces":  []any{v, &v},
		"unexported interface": struct{ a any }{v},
	}
}

// leaked reports whether out shows the marker the way fmt would print its bytes
// with the same format, as text, or as a list of numbers.
func leaked(out, format string) bool {
	forms := []string{marker, strings.Trim(fmt.Sprintf("%d", []byte(marker)), "[]")}
	for _, a := range []any{marker, []byte(marker)} {
		if s := strings.Trim(fmt.Sprintf(format, a), "[]"); s != "" {
			forms = append(forms, s)
		}
	}
	for _, f := range forms {
		if strings.Contains(out, f) {
			return true
		}
	}
	return false
}

func TestValueNeverPrints(t *testing.T) {
	v := newValue(t, []byte(marker))
	for name, h := range holders(v) {
		for _, flags := range []string{"", "+", "#", " ", "0", "-", "# ", "200", ".3"} {
			for c := byte('A'); c <= 'z'; c++ {
				if c == 'T' || (c > 'Z' && c < 'a') { // %T is the type name
					continue
				}
				format := "%" + flags + string(c)
				if out := fmt.Sprintf(format, h); leaked(out, format) {
					t.Errorf("%s in a %s shows the value", format, name)
				}
			}
		}
		if leaked(fmt.Sprint(h), "%v") || leaked(fmt.Sprintln(h), "%v") {
			t.Errorf("Sprint of a %s shows the value", name)
		}
	}
}

func TestValueRedacts(t *testing.T) {
	for name, v := range map[string]secret.Value{"value": newValue(t, []byte(marker)), "zero value": {}} {
		for form, got := range map[string]string{
			"String": v.String(), "GoString": v.GoString(), "LogValue": v.LogValue().String(),
			"%v": fmt.Sprintf("%v", v), "%+v": fmt.Sprintf("%+v", v), "%#v": fmt.Sprintf("%#v", v),
			"%s": fmt.Sprintf("%s", v), "%q": fmt.Sprintf("%q", v), "%x": fmt.Sprintf("%x", v), "%d": fmt.Sprintf("%d", v),
		} {
			if got != "[redacted]" {
				t.Errorf("%s of a %s = %q", form, name, got)
			}
		}
	}
}

func TestValueNeverLogs(t *testing.T) {
	var buf bytes.Buffer
	for format, h := range map[string]slog.Handler{
		"text": slog.NewTextHandler(&buf, nil), "json": slog.NewJSONHandler(&buf, nil),
	} {
		for name, holder := range holders(newValue(t, []byte(marker))) {
			buf.Reset()
			slog.New(h).LogAttrs(t.Context(), slog.LevelInfo, "m",
				slog.Any("a", holder), slog.Group("g", slog.Any("a", holder)))
			if buf.Len() == 0 || leaked(buf.String(), "%v") || leaked(buf.String(), "%x") {
				t.Errorf("slog %s shows the value in a %s (or logged nothing)", format, name)
			}
		}
	}
}

func TestValueDoesNotEncode(t *testing.T) {
	for name, v := range map[string]secret.Value{"value": newValue(t, []byte(marker)), "zero value": {}} {
		for enc, f := range map[string]func() ([]byte, error){
			"MarshalJSON": v.MarshalJSON, "MarshalText": v.MarshalText,
			"MarshalBinary": v.MarshalBinary, "GobEncode": v.GobEncode,
		} {
			if b, err := f(); b != nil || !errors.Is(err, secret.ErrNotEncodable) {
				t.Errorf("%s of a %s: %d bytes, %v; want ErrNotEncodable", enc, name, len(b), err)
			}
		}
		for enc, f := range map[string]func(any) error{
			"json": func(a any) error { _, err := json.Marshal(a); return err },
			"xml":  func(a any) error { _, err := xml.Marshal(a); return err },
			"gob":  func(a any) error { return gob.NewEncoder(&bytes.Buffer{}).Encode(a) },
		} {
			for holder, a := range map[string]any{"itself": v, "pointer": &v, "field": exported{v}} {
				if name == "zero value" && enc == "gob" && holder == "field" {
					continue // gob leaves out a zero field without calling its encoder
				}
				if err := f(a); err == nil || strings.Contains(err.Error(), marker) {
					t.Errorf("%s of a %s (%s): %v; want an error without the value", enc, name, holder, err)
				}
			}
		}
	}
}

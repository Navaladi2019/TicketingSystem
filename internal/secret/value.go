package secret

import (
	"fmt"
	"log/slog"
)

// Value is a secret in plaintext.
type Value struct{ b string }

// NewValue copies b.
func NewValue(b []byte) (Value, error) { return Value{string(b)}, nil }

// Expose is the only way to the bytes.
func (v Value) Expose(f func([]byte) error) error { return f([]byte(v.b)) }

// String is a stub.
func (v Value) String() string { return v.b }

// GoString is a stub.
func (v Value) GoString() string { return v.b }

// Format is a stub.
func (v Value) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte(v.b)) }

// LogValue is a stub.
func (v Value) LogValue() slog.Value { return slog.StringValue(v.b) }

// MarshalJSON is a stub.
func (v Value) MarshalJSON() ([]byte, error) { return []byte(`"` + v.b + `"`), nil }

// MarshalText is a stub.
func (v Value) MarshalText() ([]byte, error) { return []byte(v.b), nil }

// MarshalBinary is a stub.
func (v Value) MarshalBinary() ([]byte, error) { return []byte(v.b), nil }

// GobEncode is a stub.
func (v Value) GobEncode() ([]byte, error) { return []byte(v.b), nil }

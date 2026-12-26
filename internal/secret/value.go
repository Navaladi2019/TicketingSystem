package secret

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
)

const (
	maxValueSize = 16 << 10
	redacted     = "[redacted]"
)

// Value is a secret in plaintext. Printing or logging it shows "[redacted]",
// encoding it is an error, and the bytes come out only through Expose (ADR-023
// D6). The zero Value holds nothing.
type Value struct {
	p *plaintext
}

// plaintext keeps the bytes two pointers away from a Value. fmt doesn't call
// our methods for a Value in another struct's unexported field. There it prints
// an address, but for a verb that doesn't suit a pointer it follows the first
// pointer (as in %s of a map[string]struct{ v Value }). It never follows a
// second one.
type plaintext struct{ b *[]byte }

// NewValue copies b, which must be 1 byte to 16 KiB long; otherwise the error
// is ErrValueSize.
func NewValue(b []byte) (Value, error) {
	if len(b) == 0 || len(b) > maxValueSize {
		return Value{}, ErrValueSize
	}
	b = bytes.Clone(b)
	return Value{&plaintext{&b}}, nil
}

// Expose calls f with a copy of the bytes, clears the copy when f returns, and
// returns f's error unchanged. f must not keep the slice. For the zero Value
// it returns ErrEmptyValue without calling f.
func (v Value) Expose(f func([]byte) error) error {
	if v.p == nil {
		return ErrEmptyValue
	}
	b := bytes.Clone(*v.p.b)
	defer clear(b)
	return f(b)
}

// String returns "[redacted]".
func (Value) String() string { return redacted }

// GoString returns "[redacted]".
func (Value) GoString() string { return redacted }

// Format writes "[redacted]" for every verb.
func (Value) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, redacted) }

// LogValue returns "[redacted]".
func (Value) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON returns ErrNotEncodable.
func (Value) MarshalJSON() ([]byte, error) { return nil, ErrNotEncodable }

// MarshalText returns ErrNotEncodable.
func (Value) MarshalText() ([]byte, error) { return nil, ErrNotEncodable }

// MarshalBinary returns ErrNotEncodable.
func (Value) MarshalBinary() ([]byte, error) { return nil, ErrNotEncodable }

// GobEncode returns ErrNotEncodable.
func (Value) GobEncode() ([]byte, error) { return nil, ErrNotEncodable }

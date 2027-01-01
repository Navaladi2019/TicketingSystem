package chain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The errors of CanonicalJSON. They never quote the input.
var (
	ErrJSONSyntax       = errors.New("chain: not one JSON value")
	ErrJSONText         = errors.New("chain: text is not valid UTF-8")
	ErrJSONNumber       = errors.New("chain: a number is out of range")
	ErrJSONDuplicateKey = errors.New("chain: an object has a key twice")
)

// CanonicalJSON returns raw, one JSON value, in the form of RFC 8785. As there,
// a number is read as a float64, so 1, 1.0 and 1e0 are the same.
//
// An unpaired surrogate escape becomes U+FFFD, as encoding/json reads it. A
// caller that must refuse one checks before.
func CanonicalJSON(raw []byte) ([]byte, error) {
	if !utf8.Valid(raw) {
		return nil, ErrJSONText
	}
	// The decoder also limits how deep the value is.
	if !json.Valid(raw) {
		return nil, ErrJSONSyntax
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var b bytes.Buffer
	if err := writeJCS(&b, d); err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrJSONSyntax
	}
	return b.Bytes(), nil
}

// writeJCS writes d's next value.
func writeJCS(b *bytes.Buffer, d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return ErrJSONSyntax
	}
	switch v := tok.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case string:
		writeJCSString(b, v)
	case json.Number:
		return writeJCSNumber(b, v)
	case json.Delim:
		if v == '[' {
			return writeJCSArray(b, d)
		}
		return writeJCSObject(b, d)
	}
	return nil
}

func writeJCSArray(b *bytes.Buffer, d *json.Decoder) error {
	b.WriteByte('[')
	for i := 0; d.More(); i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := writeJCS(b, d); err != nil {
			return err
		}
	}
	b.WriteByte(']')
	return closeJCS(d)
}

func writeJCSObject(b *bytes.Buffer, d *json.Decoder) error {
	type member struct {
		key   string
		value []byte
	}
	var ms []member
	seen := map[string]bool{}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok {
			return ErrJSONSyntax
		}
		if seen[key] {
			return ErrJSONDuplicateKey
		}
		seen[key] = true
		var v bytes.Buffer
		if err := writeJCS(&v, d); err != nil {
			return err
		}
		ms = append(ms, member{key, v.Bytes()})
	}
	sortByUTF16(ms, func(m member) string { return m.key })
	b.WriteByte('{')
	for i, m := range ms {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJCSString(b, m.key)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return closeJCS(d)
}

// closeJCS reads the closing bracket.
func closeJCS(d *json.Decoder) error {
	if _, err := d.Token(); err != nil {
		return ErrJSONSyntax
	}
	return nil
}

// writeJCSNumber writes n as ECMAScript's Number.prototype.toString does
// (RFC 8785 §3.2.2.3).
func writeJCSNumber(b *bytes.Buffer, n json.Number) error {
	f, err := strconv.ParseFloat(n.String(), 64)
	if err != nil {
		return ErrJSONNumber
	}
	switch abs := max(f, -f); {
	case f == 0:
		b.WriteByte('0') // -0 too
	case abs >= 1e-6 && abs < 1e21:
		b.WriteString(strconv.FormatFloat(f, 'f', -1, 64))
	default:
		// Go writes at least two digits of the exponent.
		mantissa, exp, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
		b.WriteString(mantissa + "e" + exp[:1] + strings.TrimLeft(exp[1:], "0"))
	}
	return nil
}

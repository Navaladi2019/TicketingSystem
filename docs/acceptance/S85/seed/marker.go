package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// markerPrefix starts every value the kit stores: s85-marker-value.<tenant>.<kind>.<random>.
const markerPrefix = "s85-marker-value."

func markerFor(tenant uuid.UUID, kind secret.Kind) string {
	return markerPrefix + tenant.String() + "." + string(kind) + "."
}

func newMarker(tenant uuid.UUID, kind secret.Kind) (secret.Value, error) {
	return secret.NewValue([]byte(markerFor(tenant, kind) + rand.Text()))
}

// checkMarker doesn't show the value it refuses.
func checkMarker(b []byte, tenant uuid.UUID, kind secret.Kind) error {
	if !bytes.HasPrefix(b, []byte(markerFor(tenant, kind))) {
		return errors.New("opened, but to a value that isn't this tenant's marker of this kind")
	}
	return nil
}

// markerForms returns the forms in which a marker could show in a dump, a log or an
// export: as text, in hex (PostgreSQL's bytea), and in base64 at each of its three
// offsets. Upper-case hex is found because scan also looks in lower case.
func markerForms() []string {
	forms := []string{markerPrefix, hex.EncodeToString([]byte(markerPrefix))}
	for offset := range 3 {
		b := append(bytes.Repeat([]byte{0}, offset), markerPrefix...)
		e := base64.StdEncoding.EncodeToString(b)
		// Without the characters that the bytes before and after the prefix change.
		first, last := (offset*8+5)/6, len(b)*8/6
		forms = append(forms, e[first:last])
	}
	return forms
}

// scan fails if any file has a marker in any form, is empty, or can't be read.
func scan(files []string, out io.Writer) error {
	if len(files) == 0 {
		return fmt.Errorf("%w: scan needs files", errUsage)
	}
	found := 0
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // G304: the operator names the files
		if err != nil {
			return err
		}
		if len(b) == 0 {
			return fmt.Errorf("%s is empty: nothing was checked", f)
		}
		n := 0
		text, lower := string(b), strings.ToLower(string(b))
		for _, form := range markerForms() {
			if strings.Contains(text, form) || strings.Contains(lower, form) {
				n++
			}
		}
		_, _ = fmt.Fprintf(out, "scan: %s, %d bytes: marker found in %d of %d forms\n", f, len(b), n, len(markerForms()))
		found += n
	}
	if found > 0 {
		return errors.New("a marker value is readable")
	}
	return nil
}

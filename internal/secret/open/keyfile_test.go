package open_test

import (
	"bytes"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

const (
	publicType  = "NAVA SECRETS PUBLIC KEY"
	privateType = "NAVA SECRETS PRIVATE KEY"
)

func TestKeyFileFormat(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	for typ, data := range map[string][]byte{publicType: k.pubPEM, privateType: k.prvPEM} {
		block, rest := pem.Decode(data)
		if block == nil || len(rest) != 0 || block.Type != typ || len(block.Headers) != 1 || block.Headers["Kek-Id"] != k.kekID {
			t.Errorf("%s: wrong block, type, header or trailing data", typ)
		}
	}
	if !bytes.Equal(pemBody(t, k.pubPEM), privateKey(t, k).PublicKey().Bytes()) {
		t.Error("the two files hold different keys")
	}
}

// readers run the shared cases against both kinds of file.
func readers() map[string]func(string, secret.Pair) error {
	return map[string]func(string, secret.Pair) error{
		publicType:  func(p string, want secret.Pair) error { _, err := secret.ReadPublicFile(p, want); return err },
		privateType: func(p string, want secret.Pair) error { _, err := open.ReadPrivateFile(p, want); return err },
	}
}

func replace(t *testing.T, data []byte, old, repl string) []byte {
	t.Helper()
	out := strings.Replace(string(data), old, repl, 1)
	if out == string(data) {
		t.Fatalf("%q isn't in the file", old)
	}
	return []byte(out)
}

func TestKeyFileSpacing(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	for typ, read := range readers() {
		data := k.pubPEM
		if typ == privateType {
			data = k.prvPEM
		}
		for name, file := range map[string][]byte{
			"as written":        data,
			"CRLF":              bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n")),
			"white space round": slices.Concat([]byte(" \n\t\n"), data, []byte("\n \n")),
			"no last newline":   bytes.TrimSpace(data),
		} {
			if err := read(writeFile(t, file), secret.PairInbound); err != nil {
				t.Errorf("%s, %s: %v", typ, name, err)
			}
		}
	}
}

func TestMalformedKeyFiles(t *testing.T) {
	k, other, out := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound), newPair(t, secret.PairOutbound)
	header := "Kek-Id: " + k.kekID + "\n"

	for typ, read := range readers() {
		pick := func(k keyPair) []byte {
			if typ == privateType {
				return k.prvPEM
			}
			return k.pubPEM
		}
		good := pick(k)
		body := pemBody(t, good)
		end := "-----END " + typ + "-----"
		encode := func(body []byte) []byte {
			return pem.EncodeToMemory(&pem.Block{Type: typ, Headers: map[string]string{"Kek-Id": k.kekID}, Bytes: body})
		}
		flipped := bytes.Clone(body)
		flipped[0] ^= 1

		cases := map[string]struct {
			file []byte
			want secret.Pair
		}{
			"empty":                  {nil, secret.PairInbound},
			"white space":            {[]byte(" \n\n"), secret.PairInbound},
			"no PEM":                 {[]byte("hello"), secret.PairInbound},
			"cut":                    {good[:len(good)-20], secret.PairInbound},
			"text before":            {slices.Concat([]byte("note\n"), good), secret.PairInbound},
			"text after":             {slices.Concat(good, []byte("note\n")), secret.PairInbound},
			"broken block before":    {slices.Concat(replace(t, good, end, "-----END X-----"), good), secret.PairInbound},
			"broken block after":     {slices.Concat(good, replace(t, good, end, "-----END X-----")), secret.PairInbound},
			"other block type":       {bytes.ReplaceAll(good, []byte("NAVA SECRETS"), []byte("OTHER")), secret.PairInbound},
			"no header":              {replace(t, good, header+"\n", ""), secret.PairInbound},
			"header of another key":  {replace(t, good, k.kekID, other.kekID), secret.PairInbound},
			"another header too":     {replace(t, good, header, header+"Note: x\n"), secret.PairInbound},
			"another header instead": {replace(t, good, "Kek-Id", "Key"), secret.PairInbound},
			"header twice":           {replace(t, good, header, "Kek-Id: x\n"+header), secret.PairInbound},
			"body of another key":    {encode(flipped), secret.PairInbound},
			"short body":             {encode(body[1:]), secret.PairInbound},
			"no body":                {encode(nil), secret.PairInbound},
			"other pair wanted":      {good, secret.PairOutbound},
			"same key twice":         {slices.Concat(good, good), secret.PairInbound},
			"keys of both pairs":     {slices.Concat(good, pick(out)), secret.PairInbound},
		}
		if typ == publicType {
			cases["two public keys"] = struct {
				file []byte
				want secret.Pair
			}{slices.Concat(good, other.pubPEM), secret.PairInbound}
			cases["private block"] = struct {
				file []byte
				want secret.Pair
			}{k.prvPEM, secret.PairInbound}
		} else {
			cases["public block"] = struct {
				file []byte
				want secret.Pair
			}{slices.Concat(good, other.pubPEM), secret.PairInbound}
		}

		for name, tc := range cases {
			path := writeFile(t, tc.file)
			err := read(path, tc.want)
			if err == nil {
				t.Errorf("%s, %s: accepted", typ, name)
				continue
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("%s, %s: the error doesn't name the file: %v", typ, name, err)
			}
			for _, line := range strings.Split(string(k.prvPEM), "\n") {
				if len(line) > 20 && !strings.HasPrefix(line, "---") && !strings.HasPrefix(line, "Kek-Id") && strings.Contains(err.Error(), line) {
					t.Errorf("%s, %s: the error shows the key", typ, name)
				}
			}
		}

		err := read(writeFile(t, good), secret.PairOutbound)
		wantErr(t, typ+", other pair", err, secret.ErrWrongPair)
		err = read(writeFile(t, good), "both")
		wantErr(t, typ+", unknown pair", err, secret.ErrInvalidArgument)
		err = read(filepath.Join(t.TempDir(), "absent.pem"), secret.PairInbound)
		if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "absent.pem") {
			t.Errorf("%s, missing file: %v", typ, err)
		}
	}
}

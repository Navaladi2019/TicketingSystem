// Package keyfile reads and writes the PEM files that hold the keys of the
// secret store. It checks the form of a file; its callers check the keys. No
// error shows anything of a file's content.
package keyfile

import (
	"bytes"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
)

// The PEM block types, and the one header a block has.
const (
	PublicType  = "NAVA SECRETS PUBLIC KEY"
	PrivateType = "NAVA SECRETS PRIVATE KEY"
	Header      = "Kek-Id"
)

// ErrWrongPair is secret.ErrWrongPair, which package secret exports.
var ErrWrongPair = errors.New("secret: key of the wrong pair")

// Block is one key in a file.
type Block struct {
	KEKID string // as the header says; not checked against the key
	Body  []byte
}

// Encode returns the PEM form of one key.
func Encode(blockType string, b Block) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Headers: map[string]string{Header: b.KEKID}, Bytes: b.Body})
}

// Read returns the keys in a file, at least one. It refuses a file with
// anything in it except blocks of blockType, as Encode writes them, and white
// space around them.
func Read(path, blockType string) ([]Block, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator configures the path
	if err != nil {
		return nil, fmt.Errorf("key file: %w", err) // names the path
	}
	defer clear(data)
	blocks, err := parse(data, blockType)
	if err != nil {
		return nil, fmt.Errorf("key file %s: %w", path, err)
	}
	return blocks, nil
}

func parse(data []byte, blockType string) ([]Block, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	defer clear(data)
	var blocks []Block
	for rest := bytes.TrimSpace(data); len(rest) > 0; {
		p, after := pem.Decode(rest)
		if p == nil {
			return nil, errors.New("not a PEM file, or text outside the key blocks")
		}
		// pem.Decode silently skips other text, broken blocks and repeated
		// headers. Encoding the block again shows whether it skipped any.
		again := pem.EncodeToMemory(p)
		same := bytes.Equal(bytes.TrimSpace(rest[:len(rest)-len(after)]), bytes.TrimSpace(again))
		clear(again)
		if !same {
			return nil, errors.New("malformed block, or text outside the key blocks")
		}
		if p.Type != blockType {
			return nil, fmt.Errorf("holds a block of another type, want %q", blockType)
		}
		id, ok := p.Headers[Header]
		if !ok || len(p.Headers) != 1 {
			return nil, fmt.Errorf("a block must have the header %s and no other", Header)
		}
		blocks = append(blocks, Block{KEKID: id, Body: p.Bytes})
		rest = bytes.TrimSpace(after)
	}
	if len(blocks) == 0 {
		return nil, errors.New("no key in it")
	}
	return blocks, nil
}

// CheckID compares the id in a block's header with the id computed from its key
// and the wanted pair. Ids that differ only in the pair, their first part, give
// ErrWrongPair.
func CheckID(header, computed string) error {
	if header == computed {
		return nil
	}
	_, headerKey, _ := strings.Cut(header, ":")
	want, key, _ := strings.Cut(computed, ":")
	if headerKey == key {
		return fmt.Errorf("%w: want %s", ErrWrongPair, want)
	}
	return fmt.Errorf("the %s header doesn't match the key", Header)
}

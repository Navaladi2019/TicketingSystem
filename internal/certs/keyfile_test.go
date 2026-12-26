package certs

import (
	"bytes"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEncryptedKeyFile(t *testing.T) {
	t.Parallel()
	key := p256(t)
	file, err := encryptKey(key, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decryptKey(file, testPassphrase)
	if err != nil || !got.Equal(key) {
		t.Fatalf("the key didn't come back: %v", err)
	}

	block, _ := pem.Decode(file)
	if block.Type != "NAVA CERTS ENCRYPTED KEY" || block.Headers["Version"] != "1" ||
		block.Headers["Iterations"] != "600000" || len(block.Headers["Salt"]) != 32 {
		t.Errorf("block %q with headers %v", block.Type, block.Headers)
	}
	plain, err := keyFile("", key)
	if err != nil {
		t.Fatal(err)
	}
	plainBlock, _ := pem.Decode(plain.data)
	secret, err := key.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range [][]byte{secret, []byte(hex.EncodeToString(secret)), plainBlock.Bytes[:20]} {
		if bytes.Contains(file, s) || bytes.Contains(block.Bytes, s) {
			t.Error("ca.key.enc holds the plain key")
		}
	}

	again, err := encryptKey(key, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if second, _ := pem.Decode(again); second.Headers["Salt"] == block.Headers["Salt"] || bytes.Equal(second.Bytes[:12], block.Bytes[:12]) {
		t.Error("salt or nonce was used twice")
	}
}

func TestWrongPassphraseAndChangedFileLookTheSame(t *testing.T) {
	t.Parallel()
	good, err := encryptKey(p256(t), testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	// changed re-encodes the file after a change, so that only the change
	// itself can be the reason for a refusal.
	changed := func(change func(*pem.Block)) []byte {
		block, _ := pem.Decode(good)
		change(block)
		return pem.EncodeToMemory(block)
	}
	flip := func(at func(n int) int) []byte {
		return changed(func(b *pem.Block) { b.Bytes[at(len(b.Bytes))] ^= 1 })
	}
	header := func(name, value string) []byte {
		return changed(func(b *pem.Block) { b.Headers[name] = value })
	}
	for name, file := range map[string][]byte{
		"nonce":             flip(func(int) int { return 0 }),
		"ciphertext":        flip(func(n int) int { return n / 2 }),
		"tag":               flip(func(n int) int { return n - 1 }),
		"cut short":         changed(func(b *pem.Block) { b.Bytes = b.Bytes[:5] }),
		"version":           header("Version", "2"),
		"salt":              header("Salt", strings.Repeat("0", 32)),
		"short salt":        header("Salt", "00"),
		"salt not hex":      header("Salt", strings.Repeat("z", 32)),
		"salt, other case":  changed(func(b *pem.Block) { b.Headers["Salt"] = strings.ToUpper("a" + b.Headers["Salt"][1:]) }),
		"fewer iterations":  header("Iterations", "1"),
		"more iterations":   header("Iterations", "600001"),
		"iterations, signs": header("Iterations", "+600000"),
		"another header":    header("Note", "hello"),
		"block type":        changed(func(b *pem.Block) { b.Type = "PRIVATE KEY" }),
		"text in front":     append([]byte("x\n"), good...),
		"text at the end":   append(bytes.Clone(good), 'x'),
		"empty":             nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := decryptKey(file, testPassphrase); !errors.Is(err, ErrKeyFile) || err.Error() != ErrKeyFile.Error() {
				t.Errorf("error %v, want %v", err, ErrKeyFile)
			}
		})
	}
	if _, err := decryptKey(good, testPassphrase+"x"); !errors.Is(err, ErrKeyFile) || err.Error() != ErrKeyFile.Error() {
		t.Errorf("wrong passphrase: error %v, want %v", err, ErrKeyFile)
	}
}

// Two billion iterations would take about ten minutes; a refusal takes none.
func TestIterationCountIsRefusedBeforeWorkStarts(t *testing.T) {
	t.Parallel()
	block := &pem.Block{Type: encryptedKeyType, Bytes: make([]byte, 64), Headers: map[string]string{
		"Version": "1", "Salt": strings.Repeat("0", 32), "Iterations": "2000000000",
	}}
	done := make(chan error, 1)
	go func() {
		_, err := decryptKey(pem.EncodeToMemory(block), testPassphrase)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrKeyFile) {
			t.Errorf("error %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("still working after a minute")
	}
}

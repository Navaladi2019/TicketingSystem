package certs

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestEncryptedKeyFile(t *testing.T) {
	t.Parallel()
	key := p256(t)
	file, err := encryptKey(fastKey, key, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decryptKey(fastKey, file, testPassphrase)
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

	again, err := encryptKey(fastKey, key, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if second, _ := pem.Decode(again); second.Headers["Salt"] == block.Headers["Salt"] || bytes.Equal(second.Bytes[:12], block.Bytes[:12]) {
		t.Error("salt or nonce was used twice")
	}
}

// This opens the file from its written description alone. If it fails, files
// that people already keep offline no longer open.
func TestKeyFileFormat(t *testing.T) {
	t.Parallel()
	key := p256(t)
	issuer := NewIssuer(io.Discard)
	file, err := encryptKey(issuer.derive, key, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(file)
	salt, err := hex.DecodeString(block.Headers["Salt"])
	if err != nil {
		t.Fatal(err)
	}
	aesKey, err := pbkdf2.Key(sha256.New, testPassphrase, salt, 600_000, 32)
	if err != nil {
		t.Fatal(err)
	}
	aesBlock, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(aesBlock)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, block.Bytes[:12], block.Bytes[12:], []byte("nava-certs/v1\n"+block.Headers["Salt"]+"\n600000"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := x509.ParsePKCS8PrivateKey(plain)
	if err != nil || !key.Equal(got) {
		t.Errorf("another key came back: %v", err)
	}
}

func TestWrongPassphraseAndChangedFileLookTheSame(t *testing.T) {
	t.Parallel()
	good, err := encryptKey(fastKey, p256(t), testPassphrase)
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
			if _, err := decryptKey(fastKey, file, testPassphrase); !errors.Is(err, ErrKeyFile) || err.Error() != ErrKeyFile.Error() {
				t.Errorf("error %v, want %v", err, ErrKeyFile)
			}
		})
	}
	if _, err := decryptKey(fastKey, good, testPassphrase+"x"); !errors.Is(err, ErrKeyFile) || err.Error() != ErrKeyFile.Error() {
		t.Errorf("wrong passphrase: error %v, want %v", err, ErrKeyFile)
	}
}

// A changed file must not choose how much work is done.
func TestIterationCountIsRefusedBeforeWorkStarts(t *testing.T) {
	t.Parallel()
	for _, iterations := range []string{"1", "599999", "2000000000", ""} {
		file := pem.EncodeToMemory(&pem.Block{Type: encryptedKeyType, Bytes: make([]byte, 64), Headers: map[string]string{
			"Version": "1", "Salt": strings.Repeat("0", 32), "Iterations": iterations,
		}})
		derive := func(string, []byte) ([]byte, error) {
			t.Errorf("%q iterations: work started", iterations)
			return make([]byte, 32), nil
		}
		if _, err := decryptKey(derive, file, testPassphrase); !errors.Is(err, ErrKeyFile) {
			t.Errorf("%q iterations: error %v", iterations, err)
		}
	}
}

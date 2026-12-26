package certs

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The format of ca.key.enc. A change here needs a new version: older files
// would no longer open.
const (
	encryptedKeyType = "NAVA CERTS ENCRYPTED KEY"
	keyFileVersion   = "1"
	keyFileContext   = "nava-certs/v1"
	kdfIterations    = 600_000
	saltBytes        = 16
	aesKeyBytes      = 32

	minPassphrase = 16
)

// ErrKeyFile is the one answer to a wrong passphrase and to a changed file, so
// that nobody learns from the message which of the two it was.
var ErrKeyFile = errors.New("the CA key can't be opened: the passphrase is wrong or the file was changed")

// deriveKey turns a passphrase and a salt into an AES-256 key. It is always
// pbkdf2Key, except in tests that aren't about the key file: it is slow on purpose.
type deriveKey func(passphrase string, salt []byte) ([]byte, error)

func pbkdf2Key(passphrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, passphrase, salt, kdfIterations, aesKeyBytes)
}

func checkPassphrase(passphrase string) error {
	if utf8.RuneCountInString(passphrase) < minPassphrase {
		return fmt.Errorf("the passphrase must have at least %d characters", minPassphrase)
	}
	return nil
}

func encryptKey(derive deriveKey, key *ecdsa.PrivateKey, passphrase string) ([]byte, error) {
	plain, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode CA key: %w", err)
	}
	rawSalt := make([]byte, saltBytes)
	if _, err := rand.Read(rawSalt); err != nil {
		return nil, fmt.Errorf("create salt: %w", err)
	}
	aead, err := keyCipher(derive, passphrase, rawSalt)
	if err != nil {
		return nil, fmt.Errorf("encrypt CA key: %w", err)
	}
	salt := hex.EncodeToString(rawSalt)
	return pem.EncodeToMemory(&pem.Block{
		Type: encryptedKeyType,
		Headers: map[string]string{
			"Version": keyFileVersion, "Salt": salt, "Iterations": strconv.Itoa(kdfIterations),
		},
		Bytes: aead.Seal(nil, nil, plain, additionalData(salt)), //nolint:gosec // G407: no nonce is passed; this AEAD makes a random one (keyCipher)
	}), nil
}

func decryptKey(derive deriveKey, file []byte, passphrase string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(file)
	// PEM readers skip text around the block and forgive odd line breaks.
	// Comparing with a fresh encoding refuses every such change.
	if block == nil || block.Type != encryptedKeyType || !bytes.Equal(pem.EncodeToMemory(block), file) {
		return nil, ErrKeyFile
	}
	salt := block.Headers["Salt"]
	rawSalt, err := hex.DecodeString(salt)
	// The iteration count is checked before any work starts: a changed file
	// can neither weaken the key nor keep the computer busy for hours.
	if err != nil || len(rawSalt) != saltBytes || len(block.Headers) != 3 ||
		block.Headers["Version"] != keyFileVersion ||
		block.Headers["Iterations"] != strconv.Itoa(kdfIterations) {
		return nil, ErrKeyFile
	}
	aead, err := keyCipher(derive, passphrase, rawSalt)
	if err != nil {
		return nil, ErrKeyFile
	}
	plain, err := aead.Open(nil, nil, block.Bytes, additionalData(salt))
	if err != nil {
		return nil, ErrKeyFile
	}
	parsed, err := x509.ParsePKCS8PrivateKey(plain)
	if err != nil {
		return nil, ErrKeyFile
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, ErrKeyFile
	}
	return key, nil
}

// keyCipher returns AES-256-GCM that puts a random 12-byte nonce before the
// ciphertext.
func keyCipher(derive deriveKey, passphrase string, salt []byte) (cipher.AEAD, error) {
	key, err := derive(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func additionalData(salt string) []byte {
	return []byte(strings.Join([]string{keyFileContext, salt, strconv.Itoa(kdfIterations)}, "\n"))
}

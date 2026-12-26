package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strconv"

	"github.com/google/uuid"
)

// Wrap is the DEK of one secret version, locked to the key KEKID: HPKE's
// encapsulated key, then the ciphertext (1,168 bytes).
type Wrap struct {
	KEKID string
	DEK   []byte
}

// Sealed is one stored secret version with its wraps (two during a rotation).
type Sealed struct {
	Tenant  uuid.UUID
	ID      Ref
	Kind    Kind
	Version int
	// Ciphertext is a 12-byte nonce, then AES-256-GCM ciphertext and tag.
	Ciphertext []byte
	Wraps      []Wrap
}

// Seal encrypts v under a new DEK and locks the DEK to pub. The result has
// exactly one wrap.
func Seal(pub PublicKey, tenant uuid.UUID, id Ref, kind Kind, version int, v Value) (Sealed, error) {
	pair, ok := kind.Pair()
	if !ok {
		return Sealed{}, fmt.Errorf("%w: unknown kind", ErrInvalidArgument)
	}
	if pub.key == nil {
		return Sealed{}, fmt.Errorf("%w: zero public key", ErrInvalidArgument)
	}
	if err := checkSecret(tenant, id, version); err != nil {
		return Sealed{}, err
	}
	if pub.pair != pair {
		return Sealed{}, fmt.Errorf("%w: kind %s needs pair %s", ErrWrongPair, kind, pair)
	}
	if v.p == nil {
		return Sealed{}, ErrEmptyValue
	}

	dek := make([]byte, dekSize)
	defer clear(dek)
	if _, err := rand.Read(dek); err != nil {
		return Sealed{}, fmt.Errorf("secret: new DEK: %w", err)
	}
	wrap, err := pub.WrapDEK(tenant, id, version, dek)
	if err != nil {
		return Sealed{}, err
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return Sealed{}, fmt.Errorf("secret: cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block) // puts the nonce in front
	if err != nil {
		return Sealed{}, fmt.Errorf("secret: cipher: %w", err)
	}
	return Sealed{
		Tenant: tenant, ID: id, Kind: kind, Version: version,
		Ciphertext: aead.Seal(nil, nil, *v.p.b, ValueAAD(tenant, id, version, kind)), //nolint:gosec // G407: this AEAD makes a random nonce itself and takes none
		Wraps:      []Wrap{wrap},
	}, nil
}

// ValueAAD is the additional data that binds an encrypted value to its place.
func ValueAAD(tenant uuid.UUID, id Ref, version int, kind Kind) []byte {
	return bind("nava.secret/v1", tenant.String(), id.String(), strconv.Itoa(version), string(kind))
}

// WrapInfo is the HPKE info that binds a wrap to its secret and its key.
func WrapInfo(tenant uuid.UUID, id Ref, version int, kekID string) []byte {
	return bind("nava.secret.wrap/v1", tenant.String(), id.String(), strconv.Itoa(version), kekID)
}

// bind joins fields, each behind its length, so that no two lists of fields
// give the same bytes. Stored secrets depend on the exact result.
func bind(fields ...string) []byte {
	var b []byte
	for _, f := range fields {
		b = binary.BigEndian.AppendUint32(b, uint32(len(f))) //nolint:gosec // G115: ids and short names, far below 4 GiB
		b = append(b, f...)
	}
	return b
}

func checkSecret(tenant uuid.UUID, id Ref, version int) error {
	switch {
	case tenant == uuid.Nil:
		return fmt.Errorf("%w: nil tenant", ErrInvalidArgument)
	case id == uuid.Nil:
		return fmt.Errorf("%w: nil id", ErrInvalidArgument)
	case version < 1:
		return fmt.Errorf("%w: version below 1", ErrInvalidArgument)
	}
	return nil
}

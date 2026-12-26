package secret

import (
	"crypto/hpke"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret/internal/keyfile"
)

// dekSize is the length of an AES-256 key.
const dekSize = 32

// PublicKey is the public half of a KEK: it locks DEKs. The zero PublicKey is
// refused everywhere.
type PublicKey struct {
	key   hpke.PublicKey
	kekID string
	pair  Pair
}

// KEKID names the key: "<pair>:local:s1:" and the first 128 bits of the
// SHA-256 of its bytes, in hex.
func (k PublicKey) KEKID() string { return k.kekID }

// Pair returns the key pair that k belongs to.
func (k PublicKey) Pair() Pair { return k.pair }

// NewPublicKey makes the key of a pair from its raw bytes, for package open.
// It returns ErrInvalidArgument for an unknown pair or unusable bytes.
func NewPublicKey(pair Pair, raw []byte) (PublicKey, error) {
	if pair != PairInbound && pair != PairOutbound {
		return PublicKey{}, fmt.Errorf("%w: unknown key pair", ErrInvalidArgument)
	}
	key, err := hpke.MLKEM768X25519().NewPublicKey(raw)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: not a public key of this suite", ErrInvalidArgument)
	}
	sum := sha256.Sum256(raw)
	return PublicKey{key: key, kekID: string(pair) + ":local:s1:" + hex.EncodeToString(sum[:16]), pair: pair}, nil
}

// ReadPublicFile reads a file with exactly one public key, which must belong to
// the wanted pair.
func ReadPublicFile(path string, want Pair) (PublicKey, error) {
	blocks, err := keyfile.Read(path, keyfile.PublicType)
	if err != nil {
		return PublicKey{}, fmt.Errorf("secret: %w", err)
	}
	if len(blocks) != 1 {
		return PublicKey{}, fmt.Errorf("secret: key file %s: holds %d keys, want 1", path, len(blocks))
	}
	k, err := NewPublicKey(want, blocks[0].Body)
	if err != nil {
		return PublicKey{}, fmt.Errorf("secret: key file %s: %w", path, err)
	}
	if err := keyfile.CheckID(blocks[0].KEKID, k.kekID); err != nil {
		return PublicKey{}, fmt.Errorf("secret: key file %s: %w", path, err)
	}
	return k, nil
}

// WrapDEK locks a 32-byte DEK to k, for one version of one secret. Seal uses
// it, and Rewrap in package open.
func (k PublicKey) WrapDEK(tenant uuid.UUID, id Ref, version int, dek []byte) (Wrap, error) {
	if err := checkSecret(tenant, id, version); err != nil {
		return Wrap{}, err
	}
	if k.key == nil {
		return Wrap{}, fmt.Errorf("%w: zero public key", ErrInvalidArgument)
	}
	if len(dek) != dekSize {
		return Wrap{}, fmt.Errorf("%w: a DEK is %d bytes", ErrInvalidArgument, dekSize)
	}
	locked, err := hpke.Seal(k.key, hpke.HKDFSHA256(), hpke.AES256GCM(), WrapInfo(tenant, id, version, k.kekID), dek)
	if err != nil {
		return Wrap{}, fmt.Errorf("secret: wrap DEK: %w", err)
	}
	return Wrap{KEKID: k.kekID, DEK: locked}, nil
}

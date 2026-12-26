// Package open decrypts the secrets that package secret encrypts. A program
// that contains it can unlock customers' secrets, so only nava-inbound,
// nava-worker and nava-secrets may import it, and none of them may contain an
// engine that runs tenant code (ADR-023 D3, D9). TestOnlyListedProgramsUnlock
// checks both.
package open

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hpke"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/internal/keyfile"
)

// Errors of Open and Rewrap; test for them with errors.Is.
var (
	// ErrKeyUnavailable means no key here fits any wrap of the secret.
	ErrKeyUnavailable = errors.New("open: no key here fits this secret")
	// ErrCorrupt means the key fits, but the wrap or the value doesn't open (it
	// was changed, cut, or copied from another place), or the row has a tenant,
	// id, version or kind that Seal would refuse.
	ErrCorrupt = errors.New("open: the secret doesn't open")
)

const (
	dekSize  = 32
	redacted = "[redacted]"
)

// Opener holds the private keys of one pair. It is safe for concurrent use and
// prints as "[redacted]". The zero Opener holds no key.
type Opener struct {
	// The keys are more than one pointer away, for the reason given at
	// plaintext in package secret.
	ring *keyring
}

type keyring struct {
	pair secret.Pair
	keys map[string]hpke.PrivateKey // by KEK id
}

// ReadPrivateFile reads a file with one or more private keys, all of the wanted
// pair.
func ReadPrivateFile(path string, want secret.Pair) (*Opener, error) {
	blocks, err := keyfile.Read(path, keyfile.PrivateType)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	keys := make(map[string]hpke.PrivateKey, len(blocks))
	for _, b := range blocks {
		defer clear(b.Body)
		priv, err := hpke.MLKEM768X25519().NewPrivateKey(b.Body)
		if err != nil {
			return nil, fmt.Errorf("open: key file %s: not a private key of this suite", path)
		}
		pub, err := secret.NewPublicKey(want, priv.PublicKey().Bytes())
		if err != nil {
			return nil, fmt.Errorf("open: key file %s: %w", path, err)
		}
		if err := keyfile.CheckID(b.KEKID, pub.KEKID()); err != nil {
			return nil, fmt.Errorf("open: key file %s: %w", path, err)
		}
		if _, ok := keys[b.KEKID]; ok {
			return nil, fmt.Errorf("open: key file %s: holds the same key twice", path)
		}
		keys[b.KEKID] = priv
	}
	return &Opener{&keyring{pair: want, keys: keys}}, nil
}

// KEKIDs returns the ids of the keys held, sorted.
func (o *Opener) KEKIDs() []string {
	if o.ring == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(o.ring.keys))
}

// Open decrypts a secret with the first of its wraps whose key is held. The
// error is ErrKeyUnavailable if there is none, and ErrCorrupt if anything after
// that fails. ctx is only checked for cancellation.
func (o *Opener) Open(ctx context.Context, s secret.Sealed) (secret.Value, error) {
	dek, err := o.unwrap(ctx, s)
	if err != nil {
		return secret.Value{}, err
	}
	defer clear(dek)
	if pair, ok := s.Kind.Pair(); !ok || pair != o.ring.pair {
		return secret.Value{}, fmt.Errorf("%w: kind", ErrCorrupt)
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return secret.Value{}, fmt.Errorf("open: cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block) // takes the nonce from the front
	if err != nil {
		return secret.Value{}, fmt.Errorf("open: cipher: %w", err)
	}
	plain, err := aead.Open(nil, nil, s.Ciphertext, secret.ValueAAD(s.Tenant, s.ID, s.Version, s.Kind))
	if err != nil {
		return secret.Value{}, fmt.Errorf("%w: value", ErrCorrupt)
	}
	defer clear(plain)
	v, err := secret.NewValue(plain)
	if err != nil {
		return secret.Value{}, fmt.Errorf("%w: value size", ErrCorrupt)
	}
	return v, nil
}

// Rewrap locks the DEK of s to another key of the same pair, for a rotation. It
// needs only the wraps: s.Ciphertext and s.Kind are ignored. It picks the wrap
// and reports errors as Open does; a key of the other pair is
// secret.ErrWrongPair.
func (o *Opener) Rewrap(ctx context.Context, s secret.Sealed, to secret.PublicKey) (secret.Wrap, error) {
	if to.KEKID() == "" {
		return secret.Wrap{}, fmt.Errorf("%w: zero public key", secret.ErrInvalidArgument)
	}
	dek, err := o.unwrap(ctx, s)
	if err != nil {
		return secret.Wrap{}, err
	}
	defer clear(dek)
	if to.Pair() != o.ring.pair {
		return secret.Wrap{}, fmt.Errorf("%w: rewrap from pair %s to %s", secret.ErrWrongPair, o.ring.pair, to.Pair())
	}
	return to.WrapDEK(s.Tenant, s.ID, s.Version, dek)
}

// unwrap returns the DEK of s. The caller clears it.
func (o *Opener) unwrap(ctx context.Context, s secret.Sealed) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if o.ring == nil {
		return nil, ErrKeyUnavailable
	}
	for _, w := range s.Wraps {
		key, ok := o.ring.keys[w.KEKID]
		if !ok {
			continue
		}
		// Only now: a row that no key here fits is ErrKeyUnavailable.
		if s.Tenant == uuid.Nil || s.ID == uuid.Nil || s.Version < 1 {
			return nil, fmt.Errorf("%w: tenant, id or version", ErrCorrupt)
		}
		dek, err := hpke.Open(key, hpke.HKDFSHA256(), hpke.AES256GCM(),
			secret.WrapInfo(s.Tenant, s.ID, s.Version, w.KEKID), w.DEK)
		if err != nil {
			return nil, fmt.Errorf("%w: wrap", ErrCorrupt)
		}
		if len(dek) != dekSize {
			clear(dek)
			return nil, fmt.Errorf("%w: DEK size", ErrCorrupt)
		}
		return dek, nil
	}
	return nil, ErrKeyUnavailable
}

// GenerateKey makes a new key of a pair and returns its two key files and its
// id. The caller clears privatePEM after use.
func GenerateKey(pair secret.Pair) (publicPEM, privatePEM []byte, kekID string, err error) {
	priv, err := hpke.MLKEM768X25519().GenerateKey()
	if err != nil {
		return nil, nil, "", fmt.Errorf("open: generate key: %w", err)
	}
	raw := priv.PublicKey().Bytes()
	pub, err := secret.NewPublicKey(pair, raw)
	if err != nil {
		return nil, nil, "", err
	}
	seed, err := priv.Bytes()
	if err != nil {
		return nil, nil, "", fmt.Errorf("open: generate key: %w", err)
	}
	defer clear(seed)
	kekID = pub.KEKID()
	return keyfile.Encode(keyfile.PublicType, keyfile.Block{KEKID: kekID, Body: raw}),
		keyfile.Encode(keyfile.PrivateType, keyfile.Block{KEKID: kekID, Body: seed}), kekID, nil
}

// String returns "[redacted]".
func (Opener) String() string { return redacted }

// GoString returns "[redacted]".
func (Opener) GoString() string { return redacted }

// Format writes "[redacted]" for every verb.
func (Opener) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, redacted) }

// LogValue returns "[redacted]".
func (Opener) LogValue() slog.Value { return slog.StringValue(redacted) }

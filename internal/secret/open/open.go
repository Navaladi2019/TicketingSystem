// Package open is a stub.
package open

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// Errors.
var (
	ErrKeyUnavailable = errors.New("open: no key here fits this secret")
	ErrCorrupt        = errors.New("open: the secret doesn't open")
)

// Opener is a stub.
type Opener struct{ marker string }

// ReadPrivateFile is a stub.
func ReadPrivateFile(string, secret.Pair) (*Opener, error) { return &Opener{"key"}, nil }

// KEKIDs is a stub.
func (o *Opener) KEKIDs() []string { return nil }

// Open is a stub.
func (o *Opener) Open(context.Context, secret.Sealed) (secret.Value, error) {
	return secret.Value{}, nil
}

// Rewrap is a stub.
func (o *Opener) Rewrap(context.Context, secret.Sealed, secret.PublicKey) (secret.Wrap, error) {
	return secret.Wrap{}, nil
}

// GenerateKey is a stub.
func GenerateKey(secret.Pair) (publicPEM, privatePEM []byte, kekID string, err error) {
	return nil, nil, "", nil
}

// String is a stub.
func (o Opener) String() string { return o.marker }

// GoString is a stub.
func (o Opener) GoString() string { return o.marker }

// LogValue is a stub.
func (o Opener) LogValue() slog.Value { return slog.StringValue(o.marker) }

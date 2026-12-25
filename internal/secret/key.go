package secret

import "github.com/google/uuid"

// PublicKey is a stub.
type PublicKey struct{}

// KEKID is a stub.
func (k PublicKey) KEKID() string { return "" }

// Pair is a stub.
func (k PublicKey) Pair() Pair { return "" }

// NewPublicKey is a stub.
func NewPublicKey(Pair, []byte) (PublicKey, error) { return PublicKey{}, nil }

// ReadPublicFile is a stub.
func ReadPublicFile(string, Pair) (PublicKey, error) { return PublicKey{}, nil }

// WrapDEK is a stub.
func (k PublicKey) WrapDEK(uuid.UUID, Ref, int, []byte) (Wrap, error) { return Wrap{}, nil }

// WrapInfo is a stub.
func WrapInfo(uuid.UUID, Ref, int, string) []byte { return nil }

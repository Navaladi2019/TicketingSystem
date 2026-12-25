package secret

import "github.com/google/uuid"

// Wrap is a DEK locked to one key.
type Wrap struct {
	KEKID string
	DEK   []byte
}

// Sealed is one stored secret version with its wraps (two during a rotation).
type Sealed struct {
	Tenant     uuid.UUID
	ID         Ref
	Kind       Kind
	Version    int
	Ciphertext []byte
	Wraps      []Wrap
}

// ValueAAD is a stub.
func ValueAAD(uuid.UUID, Ref, int, Kind) []byte { return nil }

// Seal is a stub.
func Seal(PublicKey, uuid.UUID, Ref, Kind, int, Value) (Sealed, error) {
	return Sealed{Wraps: []Wrap{{}}}, nil
}

// Package secret encrypts customers' secrets (ADR-023 D2). It can lock a value
// to a public key but can't unlock one: that is package
// [github.com/Navaladi2019/TicketingSystem/internal/secret/open], which only
// nava-inbound, nava-worker and nava-secrets may import (D3, D9).
//
// Each value is encrypted under its own random key (the DEK), and the DEK is
// locked ("wrapped") to the public half of a key pair (the KEK). Both are bound
// to the tenant, id and version, so a row copied elsewhere doesn't open.
package secret

import (
	"errors"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret/internal/keyfile"
)

// Errors of this package; test for them with errors.Is.
var (
	// ErrValueSize means a value is empty or longer than 16 KiB.
	ErrValueSize = errors.New("secret: a value must be 1 byte to 16 KiB")
	// ErrEmptyValue means a zero Value was used.
	ErrEmptyValue = errors.New("secret: empty value")
	// ErrNotEncodable is what every encoder of a Value returns.
	ErrNotEncodable = errors.New("secret: a value can't be encoded")
	// ErrWrongPair means a key belongs to the other key pair.
	ErrWrongPair = keyfile.ErrWrongPair
	// ErrInvalidArgument means an unknown kind or pair, an unusable key, a nil
	// tenant or id, or a version below 1.
	ErrInvalidArgument = errors.New("secret: invalid argument")
)

// Kind is what a secret is for. It decides the key pair.
type Kind string

// The kinds of secret.
const (
	KindInboundHMAC Kind = "inbound_hmac" // a webhook's signing secret
	KindAIModelKey  Kind = "ai_model_key" // the key of a customer's AI model
)

// Pair names one of the two key pairs.
type Pair string

// The key pairs: inbound for webhook secrets, outbound for keys we use to call
// other systems.
const (
	PairInbound  Pair = "inbound"
	PairOutbound Pair = "outbound"
)

// Pair returns the key pair that locks secrets of this kind, and false for an
// unknown kind.
func (k Kind) Pair() (Pair, bool) {
	switch k {
	case KindInboundHMAC:
		return PairInbound, true
	case KindAIModelKey:
		return PairOutbound, true
	}
	return "", false
}

// Kinds returns every kind of secret.
func Kinds() []Kind { return []Kind{KindInboundHMAC, KindAIModelKey} }

// Ref is the id of a stored secret.
type Ref = uuid.UUID

package portal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"time"

	"github.com/google/uuid"
)

const (
	puzzleTTL        = 5 * time.Minute
	maxSolutionChars = 64

	// A puzzle is base64url of: tenant (16), expiry in Unix seconds (8), bits
	// (1), random (16), HMAC-SHA256 of all that (32).
	puzzleSigned = 16 + 8 + 1 + 16
	puzzleBytes  = puzzleSigned + sha256.Size
)

// CodeKey is NAVA_PORTAL_CODE_KEY: it signs the bot puzzles and keys the HMAC
// of the emailed codes. The second pointer keeps the bytes out of a printed
// struct that holds a CodeKey in an unexported field, where fmt never calls Format.
type CodeKey struct{ b **[32]byte }

// ParseCodeKey reads 32 bytes in standard base64. The error never holds the
// value.
func ParseCodeKey(s string) (CodeKey, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return CodeKey{}, errors.New("portal: want 32 bytes in base64")
	}
	b := (*[32]byte)(raw)
	return CodeKey{b: &b}, nil
}

// IsZero reports whether k holds no key.
func (k CodeKey) IsZero() bool { return k.b == nil }

// Format prints a placeholder for every verb, so a key inside a printed or
// logged struct shows nothing.
func (CodeKey) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[portal code key]")) }

func (k CodeKey) signPuzzle(payload []byte) []byte {
	m := hmac.New(sha256.New, (*k.b)[:])
	m.Write([]byte("puzzle\x00"))
	m.Write(payload)
	return m.Sum(nil)
}

// newPuzzle makes a puzzle for tenant. expires comes from the database's
// clock, which also decides when it has passed.
func (k CodeKey) newPuzzle(tenant uuid.UUID, expires time.Time, zeroBits int) string {
	b := make([]byte, 0, puzzleBytes)
	b = append(b, tenant[:]...)
	b = binary.BigEndian.AppendUint64(b, uint64(expires.Unix())) //nolint:gosec // a time after 1970
	b = append(b, byte(zeroBits))                                //nolint:gosec // 1 to 32, checked by NewHandler
	b = b[:puzzleSigned]
	_, _ = rand.Read(b[puzzleSigned-16:]) // crypto/rand.Read never fails
	return strict.EncodeToString(append(b, k.signPuzzle(b)...))
}

// proof is one solved puzzle. hash is of the puzzle alone, so another solution
// to the same puzzle is a replay.
type proof struct {
	hash    [sha256.Size]byte
	expires time.Time
}

// checkPuzzle reports whether puzzle was issued to tenant under k and solution
// solves it. The caller still has to spend the proof: the database decides
// whether it has expired or was used.
func (k CodeKey) checkPuzzle(tenant uuid.UUID, puzzle, solution string) (proof, bool) {
	if len(solution) == 0 || len(solution) > maxSolutionChars {
		return proof{}, false
	}
	raw, err := strict.DecodeString(puzzle)
	// The decoder skips line breaks: only the spelling we issued counts, or one
	// puzzle would have many hashes and work once for each.
	if err != nil || len(raw) != puzzleBytes || strict.EncodeToString(raw) != puzzle {
		return proof{}, false
	}
	payload, sig := raw[:puzzleSigned], raw[puzzleSigned:]
	if !hmac.Equal(sig, k.signPuzzle(payload)) || uuid.UUID(payload[:16]) != tenant {
		return proof{}, false
	}
	if leadingZeroBits(sha256.Sum256([]byte(puzzle+":"+solution))) < int(payload[24]) {
		return proof{}, false
	}
	return proof{
		hash:    sha256.Sum256([]byte(puzzle)),
		expires: time.Unix(int64(binary.BigEndian.Uint64(payload[16:24])), 0).UTC(), //nolint:gosec // we wrote it
	}, true
}

func leadingZeroBits(sum [sha256.Size]byte) int {
	n := 0
	for _, b := range sum {
		if b != 0 {
			return n + bits.LeadingZeros8(b)
		}
		n += 8
	}
	return n
}

package portal

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
)

func testCodeKey(t *testing.T, fill string) CodeKey {
	t.Helper()
	k, err := ParseCodeKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat(fill, 32))))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// solve finds a solution other than those in not.
func solve(t *testing.T, puzzle string, bits int, not ...string) string {
	t.Helper()
next:
	for i := range 1 << 24 {
		s := strconv.Itoa(i)
		sum := sha256.Sum256([]byte(puzzle + ":" + s))
		if leadingZeroBits(sum) < bits {
			continue
		}
		for _, n := range not {
			if s == n {
				continue next
			}
		}
		return s
	}
	t.Fatal("no solution found")
	return ""
}

func TestPuzzleSolved(t *testing.T) {
	t.Parallel()
	k, tenant := testCodeKey(t, "k"), uuid.New()
	expires := time.Date(2026, 12, 24, 10, 5, 0, 0, time.UTC)
	p := k.newPuzzle(tenant, expires, 8)
	good := solve(t, p, 8)
	proof, ok := k.checkPuzzle(tenant, p, good)
	if !ok || !proof.expires.Equal(expires) || proof.hash != sha256.Sum256([]byte(p)) {
		t.Fatalf("checkPuzzle = %+v, %v, want the expiry and the SHA-256 of the puzzle alone", proof, ok)
	}
	if again, ok := k.checkPuzzle(tenant, p, solve(t, p, 8, good)); !ok || again.hash != proof.hash {
		t.Errorf("a second solution gives hash %x, %v, want the first one's: it is a replay", again.hash, ok)
	}
	if k.newPuzzle(tenant, expires, 8) == p {
		t.Error("two puzzles are equal")
	}
}

func TestPuzzleRefused(t *testing.T) {
	t.Parallel()
	k, tenant := testCodeKey(t, "k"), uuid.New()
	p := k.newPuzzle(tenant, time.Now().Add(time.Minute), 8)
	good := solve(t, p, 8)
	other := testCodeKey(t, "x").newPuzzle(tenant, time.Now().Add(time.Minute), 8)
	last := byte('A')
	if p[len(p)-1] == 'A' {
		last = 'B'
	}
	easy := k.newPuzzle(tenant, time.Now().Add(time.Minute), 0)
	unsolved := "0"
	for i := 0; i < 1000 && leadingZeroBits(sha256.Sum256([]byte(p+":"+unsolved))) >= 8; i++ {
		unsolved = strconv.Itoa(i)
	}
	for name, c := range map[string]struct {
		tenant           uuid.UUID
		puzzle, solution string
	}{
		"another tenant":        {uuid.New(), p, good},
		"another key":           {tenant, other, solve(t, other, 8)},
		"not solved":            {tenant, p, unsolved},
		"no solution":           {tenant, easy, ""},
		"solution too long":     {tenant, easy, strings.Repeat("a", 65)},
		"last character edited": {tenant, p[:len(p)-1] + string(last), good},
		"padding":               {tenant, p + "=", good},
		"empty":                 {tenant, "", good},
	} {
		if _, ok := k.checkPuzzle(c.tenant, c.puzzle, c.solution); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

// One puzzle has one spelling. Go's base64 decoder skips line breaks, so the
// same puzzle with one inside would have another hash and work twice.
func TestPuzzleHasOneSpelling(t *testing.T) {
	t.Parallel()
	k, tenant := testCodeKey(t, "k"), uuid.New()
	p := k.newPuzzle(tenant, time.Now().Add(time.Minute), 0)
	for _, v := range []string{p[:9] + "\n" + p[9:], p[:9] + "\r\n" + p[9:], p + "\n", " " + p} {
		if _, ok := k.checkPuzzle(tenant, v, "1"); ok {
			t.Errorf("accepted %q", v)
		}
	}
	if _, ok := k.checkPuzzle(tenant, p, "1"); !ok {
		t.Error("the puzzle as issued is refused")
	}
}

func TestLeadingZeroBits(t *testing.T) {
	t.Parallel()
	var sum [32]byte
	if got := leadingZeroBits(sum); got != 256 {
		t.Errorf("all zero = %d, want 256", got)
	}
	sum[2] = 0x20
	if got := leadingZeroBits(sum); got != 18 {
		t.Errorf("= %d, want 18", got)
	}
}

// testGuestKey is the key of guests' codes from the same secret as testCodeKey.
func testGuestKey(t *testing.T, fill string) guestcode.Key {
	t.Helper()
	k, err := guestcode.ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte(fill), 32)))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// A struct that holds the key prints none of its bytes, whichever verb prints
// it: fmt can't call Format on an unexported field.
func TestCodeKeyNeverPrints(t *testing.T) {
	t.Parallel()
	k := testCodeKey(t, "k")
	holder := struct{ key CodeKey }{k}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%q", "%d"} {
		for _, v := range []any{k, holder, &holder} {
			got := fmt.Sprintf(verb, v)
			for _, leak := range []string{"kkk", "6b6b", "6B6B", "107 107", "0x6b, 0x6b"} {
				if strings.Contains(got, leak) {
					t.Errorf("%s of %T prints the key: %s", verb, v, got)
				}
			}
		}
	}
}

func TestParseCodeKey(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"", "c2hvcnQ=", "not base64", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 33))} {
		if k, err := ParseCodeKey(v); err == nil || !k.IsZero() || (v != "" && strings.Contains(err.Error(), v)) {
			t.Errorf("ParseCodeKey(%q) = %v, want an error without the value", v, err)
		}
	}
}

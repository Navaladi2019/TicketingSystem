package verify_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/inbound/verify"
)

// The Standard Webhooks v1 published test vector
// (github.com/standard-webhooks/standard-webhooks, libraries' shared test).
const (
	swSecretB64 = "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw" // "whsec_" prefix stripped
	swID        = "msg_p5jXN8AQM9LWM0D4loKWxJek"
	swTS        = "1614265330"
	swBody      = `{"test": 2432232314}`
	swSig       = "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="
)

func swSecret(t *testing.T) []byte {
	t.Helper()
	s, err := base64.StdEncoding.DecodeString(swSecretB64)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func swNow() time.Time { return time.Unix(1614265330, 0) }

// sign builds a "v1,<base64>" entry the way a Standard Webhooks sender does.
func sign(secret []byte, id, ts string, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(id + "." + ts + "."))
	m.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// requireUnauthenticated checks a failure is exactly ErrUnauthenticated:
// identity equality and errors.Is, so no wrapped detail can reach a caller.
func requireUnauthenticated(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("got nil, want ErrUnauthenticated")
	}
	if !errors.Is(err, verify.ErrUnauthenticated) {
		t.Fatalf("errors.Is(%v, ErrUnauthenticated) = false", err)
	}
	// errors.Is plus "unwraps to nothing" plus the same text is identity
	// (err == ErrUnauthenticated) without an errorlint exception: a wrapped
	// or joined error has an Unwrap and a different message.
	if errors.Unwrap(err) != nil || err.Error() != verify.ErrUnauthenticated.Error() {
		t.Fatalf("got %#v (%q), want exactly ErrUnauthenticated, never wrapped", err, err)
	}
	if _, joined := err.(interface{ Unwrap() []error }); joined {
		t.Fatalf("got a joined error %q, want exactly ErrUnauthenticated", err)
	}
}

func TestVerifyHMACStandardWebhooksVector(t *testing.T) {
	err := verify.VerifyHMAC([][]byte{swSecret(t)}, swID, swTS, []byte(swBody), swSig, swNow(), verify.DefaultWindow)
	if err != nil {
		t.Fatalf("published vector rejected: %v", err)
	}
}

func TestVerifyHMACSignatureList(t *testing.T) {
	sec := swSecret(t)
	other := []byte("another-secret-of-24-bytes!!")
	tests := []struct {
		name    string
		secrets [][]byte
		header  string
		ok      bool
	}{
		{"v1 among others", [][]byte{sec}, "v1,AAAA " + swSig + " v1a,xyz", true},
		{"v2 entry with the right MAC is ignored", [][]byte{sec}, "v2," + swSig[3:], false},
		{"v1a entry ignored", [][]byte{sec}, "v1a," + swSig[3:], false},
		{"bare MAC without scheme ignored", [][]byte{sec}, swSig[3:], false},
		{"second of two secrets accepted", [][]byte{other, sec}, swSig, true},
		{"first of two secrets accepted", [][]byte{sec, other}, swSig, true},
		{"wrong secret", [][]byte{other}, swSig, false},
		{"no secrets", nil, swSig, false},
		{"empty secret never verifies", [][]byte{{}}, sign(nil, swID, swTS, []byte(swBody)), false},
		{"empty header", [][]byte{sec}, "", false},
		{"malformed base64", [][]byte{sec}, "v1,!!!", false},
		{"truncated MAC", [][]byte{sec}, swSig[:len(swSig)-8], false},
		{"tab-delimited is not the list form", [][]byte{sec}, "v1,AAAA\t" + swSig, false},
		{"double spaces tolerated", [][]byte{sec}, "v1,AAAA  " + swSig, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verify.VerifyHMAC(tt.secrets, swID, swTS, []byte(swBody), tt.header, swNow(), verify.DefaultWindow)
			if tt.ok {
				if err != nil {
					t.Fatalf("want nil, got %v", err)
				}
				return
			}
			requireUnauthenticated(t, err)
		})
	}
}

func TestVerifyHMACBodyAndIDTampering(t *testing.T) {
	sec := swSecret(t)
	body := []byte(swBody)
	for i := range body {
		tampered := append([]byte(nil), body...)
		tampered[i] ^= 0x01
		requireUnauthenticated(t, verify.VerifyHMAC([][]byte{sec}, swID, swTS, tampered, swSig, swNow(), verify.DefaultWindow))
	}
	requireUnauthenticated(t, verify.VerifyHMAC([][]byte{sec}, swID+"x", swTS, body, swSig, swNow(), verify.DefaultWindow))
	requireUnauthenticated(t, verify.VerifyHMAC([][]byte{sec}, swID, swTS, append(body, ' '), swSig, swNow(), verify.DefaultWindow))
}

// An id containing '.' would make the signed string ambiguous with the
// timestamp and body boundaries; the verifier refuses it, as it refuses an
// empty id (D9 keys the delivery on it).
func TestVerifyHMACRejectsAmbiguousOrEmptyID(t *testing.T) {
	sec := swSecret(t)
	ts := swTS
	for _, id := range []string{"", "msg.1", "."} {
		sig := sign(sec, id, ts, []byte(swBody))
		requireUnauthenticated(t, verify.VerifyHMAC([][]byte{sec}, id, ts, []byte(swBody), sig, swNow(), verify.DefaultWindow))
	}
}

func TestVerifyHMACTimestampWindow(t *testing.T) {
	sec := swSecret(t)
	base := swNow()
	tests := []struct {
		name string
		ts   string
		ok   bool
	}{
		{"exact", strconv.FormatInt(base.Unix(), 10), true},
		{"+300s", strconv.FormatInt(base.Unix()+300, 10), true},
		{"-300s", strconv.FormatInt(base.Unix()-300, 10), true},
		{"+301s", strconv.FormatInt(base.Unix()+301, 10), false},
		{"-301s", strconv.FormatInt(base.Unix()-301, 10), false},
		{"non-numeric", "16142653a0", false},
		{"empty", "", false},
		{"leading plus", "+" + strconv.FormatInt(base.Unix(), 10), false},
		{"negative", "-1", false},
		{"fractional", strconv.FormatInt(base.Unix(), 10) + ".0", false},
		{"overflow", "99999999999999999999999", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sig := sign(sec, swID, tt.ts, []byte(swBody))
			err := verify.VerifyHMAC([][]byte{sec}, swID, tt.ts, []byte(swBody), sig, base, verify.DefaultWindow)
			if tt.ok {
				if err != nil {
					t.Fatalf("want nil, got %v", err)
				}
				return
			}
			requireUnauthenticated(t, err)
		})
	}
}

// The window passed in goes through ClampWindow: an adapter's lower value
// narrows it, zero means the default and nothing widens it past MaxWindow.
func TestVerifyHMACWindowIsClamped(t *testing.T) {
	sec := swSecret(t)
	base := swNow()
	at := func(off int64, window time.Duration) error {
		ts := strconv.FormatInt(base.Unix()+off, 10)
		return verify.VerifyHMAC([][]byte{sec}, swID, ts, []byte(swBody), sign(sec, swID, ts, []byte(swBody)), base, window)
	}
	if err := at(60, 60*time.Second); err != nil {
		t.Fatalf("60s inside a 60s window: %v", err)
	}
	requireUnauthenticated(t, at(61, 60*time.Second))
	if err := at(300, 0); err != nil {
		t.Fatalf("zero window must mean DefaultWindow: %v", err)
	}
	requireUnauthenticated(t, at(301, 0))
	if err := at(900, time.Hour); err != nil {
		t.Fatalf("900s inside a clamped window: %v", err)
	}
	requireUnauthenticated(t, at(901, time.Hour))
}

// More than two secrets is a programming error (D7: current and previous
// only); the verifier panics rather than silently widening the key set.
func TestVerifyHMACMoreThanTwoSecretsPanics(t *testing.T) {
	sec := swSecret(t)
	defer func() {
		if recover() == nil {
			t.Fatal("want panic for three secrets")
		}
	}()
	_ = verify.VerifyHMAC([][]byte{sec, sec, sec}, swID, swTS, []byte(swBody), swSig, swNow(), verify.DefaultWindow)
}

func TestClampWindow(t *testing.T) {
	tests := []struct{ in, want time.Duration }{
		{0, verify.DefaultWindow},
		{-time.Second, verify.DefaultWindow},
		{time.Second, time.Second},
		{verify.DefaultWindow, verify.DefaultWindow},
		{verify.MaxWindow, verify.MaxWindow},
		{verify.MaxWindow + time.Nanosecond, verify.MaxWindow},
		{24 * time.Hour, verify.MaxWindow},
	}
	for _, tt := range tests {
		if got := verify.ClampWindow(tt.in); got != tt.want {
			t.Errorf("ClampWindow(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
	if verify.DefaultWindow != 300*time.Second || verify.MaxWindow != 900*time.Second {
		t.Fatalf("D9 windows changed: default %v, max %v", verify.DefaultWindow, verify.MaxWindow)
	}
}

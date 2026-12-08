package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// VerifyHMAC checks a Standard Webhooks v1 request (D7 hmac-sha256).
//
// The signed string is id + "." + ts + "." + body. sigHeader is the
// space-delimited signature list; only entries with the prefix "v1," count
// and every other entry is ignored. Each v1 MAC is compared with hmac.Equal
// against the MAC under each secret (current and previous).
//
// ts is decimal Unix seconds (ASCII digits only) and must lie within
// now ± ClampWindow(window), bounds included; callers pass the adapter's
// window and get D9's default and ceiling for free.
//
// Fail-closed rules beyond the wire format: an empty id, or an id containing
// '.', is refused because it would make the signed string ambiguous and D9
// keys the delivery on it; an empty secret never verifies.
//
// Every failure returns exactly ErrUnauthenticated. Passing more than two
// secrets is a programming error and panics.
func VerifyHMAC(secrets [][]byte, id, ts string, body []byte, sigHeader string, now time.Time, window time.Duration) error { //nolint:revive // name fixed by PLAN-012 contract C2 (TICK-1316)
	if len(secrets) > maxCredentials {
		panic("verify: VerifyHMAC takes at most two secrets (current, previous)")
	}
	if id == "" || strings.ContainsRune(id, '.') {
		return ErrUnauthenticated
	}
	sent, ok := parseUnixSeconds(ts)
	if !ok || !withinWindow(sent, now.Unix(), ClampWindow(window)) {
		return ErrUnauthenticated
	}

	macs := make([][]byte, 0, maxCredentials)
	for _, s := range secrets {
		if len(s) == 0 {
			continue
		}
		m := hmac.New(sha256.New, s)
		m.Write([]byte(id))
		m.Write([]byte{'.'})
		m.Write([]byte(ts))
		m.Write([]byte{'.'})
		m.Write(body)
		macs = append(macs, m.Sum(nil))
	}
	if len(macs) == 0 {
		return ErrUnauthenticated
	}

	matched := false
	for _, entry := range strings.Split(sigHeader, " ") {
		enc, isV1 := strings.CutPrefix(entry, "v1,")
		if !isV1 {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			continue
		}
		for _, want := range macs {
			// No early exit: every entry is compared against every MAC.
			if hmac.Equal(got, want) {
				matched = true
			}
		}
	}
	if !matched {
		return ErrUnauthenticated
	}
	return nil
}

// parseUnixSeconds accepts only non-empty ASCII digits that fit an int64:
// no sign, no fraction, no spaces.
func parseUnixSeconds(ts string) (int64, bool) {
	if ts == "" {
		return 0, false
	}
	for i := 0; i < len(ts); i++ {
		if ts[i] < '0' || ts[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// withinWindow reports |now - sent| <= window in whole seconds, without
// overflow: sent is non-negative and now is a real clock reading.
func withinWindow(sent, now int64, window time.Duration) bool {
	limit := int64(window / time.Second)
	if sent >= now {
		return sent-now <= limit
	}
	return now-sent <= limit
}

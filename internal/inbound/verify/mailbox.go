package verify

import (
	"encoding/hex"
	"strings"
)

const (
	maxMailboxKeyLen = 63
	replyTokenPrefix = "r-"
	replyTokenHexLen = 32 // 128 bits
)

// ValidMailboxKey reports whether k matches ^[a-z0-9][a-z0-9-]{0,62}$, the
// mailbox route_key CHECK of D4 and D11(a). ASCII only.
func ValidMailboxKey(k string) bool {
	if len(k) == 0 || len(k) > maxMailboxKeyLen {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && i > 0:
		default:
			return false
		}
	}
	return true
}

// NormalizeMailbox is the one lookup normalization of D11(b), shared by the
// mail gateway adapter and the edge.
//
// addr is a bare envelope address. It is split at its last '@'. The domain
// must equal inboundDomain, compared case-insensitively in ASCII only. The
// local part is lower-cased (ASCII only, so U+212A KELVIN SIGN never folds
// into 'k') and cut at the first '+'. The part before it is the key and must
// pass ValidMailboxKey. When the part after it starts with "r-" and the rest
// is exactly 32 hex digits, those 128 bits are returned as replyToken;
// otherwise replyToken is nil.
//
// On any refusal it returns ("", nil, false); the caller drops the recipient
// (D11g).
func NormalizeMailbox(addr, inboundDomain string) (key string, replyToken []byte, ok bool) {
	at := strings.LastIndexByte(addr, '@')
	if at < 0 || inboundDomain == "" || !asciiEqualFold(addr[at+1:], inboundDomain) {
		return "", nil, false
	}
	local := asciiLower(addr[:at])
	key, tag, hasTag := strings.Cut(local, "+")
	if !ValidMailboxKey(key) {
		return "", nil, false
	}
	if hasTag {
		if enc, isReply := strings.CutPrefix(tag, replyTokenPrefix); isReply && len(enc) == replyTokenHexLen {
			if tok, err := hex.DecodeString(enc); err == nil {
				replyToken = tok
			}
		}
	}
	return key, replyToken, true
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func asciiEqualFold(a, b string) bool {
	return len(a) == len(b) && asciiLower(a) == asciiLower(b)
}

package verify_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/inbound/verify"
)

const inboundDomain = "in.example"

func TestValidMailboxKey(t *testing.T) {
	valid := []string{"a", "0", "support", "help-desk", "a-", "0abc-123", strings.Repeat("a", 63)}
	invalid := []string{
		"", "-a", "Support", "a.b", "a_b", "a+b", "a b", "a@b", "é", "Key",
		strings.Repeat("a", 64), "support\n", "\x00",
	}
	for _, k := range valid {
		if !verify.ValidMailboxKey(k) {
			t.Errorf("ValidMailboxKey(%q) = false, want true", k)
		}
	}
	for _, k := range invalid {
		if verify.ValidMailboxKey(k) {
			t.Errorf("ValidMailboxKey(%q) = true, want false", k)
		}
	}
}

// CI-D12, unit half (ADR-011 D11b).
func TestNormalizeMailbox(t *testing.T) {
	tokHex := "0123456789abcdef0123456789ABCDEF"
	tok, _ := hex.DecodeString(strings.ToLower(tokHex))

	tests := []struct {
		name   string
		addr   string
		key    string
		token  []byte
		wantOK bool
	}{
		{"reply token, mixed case", "Support+r-" + tokHex + "@IN.example", "support", tok, true},
		{"plain", "support@in.example", "support", nil, true},
		{"plus tag without r-", "x+abc@in.example", "x", nil, true},
		{"r- but not 128 bits", "x+r-abcd@in.example", "x", nil, true},
		{"r- with 33 hex", "x+r-" + tokHex + "0@in.example", "x", nil, true},
		{"r- with non-hex", "x+r-" + strings.Repeat("zz", 16) + "@in.example", "x", nil, true},
		{"cut at the first plus", "x+r-" + tokHex + "+more@in.example", "x", nil, true},
		{"R- upper case is lower-cased first", "x+R-" + tokHex + "@in.example", "x", tok, true},
		{"empty plus tag", "x+@in.example", "x", nil, true},
		{"63-char key", strings.Repeat("a", 63) + "@in.example", strings.Repeat("a", 63), nil, true},
		{"trailing dot in local part", "x.@in.example", "", nil, false},
		{"underscore", "X_y@in.example", "", nil, false},
		{"64-char key", strings.Repeat("a", 64) + "@in.example", "", nil, false},
		{"wrong domain", "support@other.example", "", nil, false},
		{"subdomain of the inbound domain", "support@x.in.example", "", nil, false},
		{"inbound domain as a suffix", "support@evilin.example", "", nil, false},
		{"trailing dot on the domain", "support@in.example.", "", nil, false},
		{"no at sign", "support", "", nil, false},
		{"empty local part", "@in.example", "", nil, false},
		{"empty key before plus", "+r-" + tokHex + "@in.example", "", nil, false},
		{"leading hyphen", "-x@in.example", "", nil, false},
		{"Kelvin sign does not fold to k", "Key@in.example", "", nil, false},
		{"Kelvin sign in the domain", "key@in.eK" + "ample", "", nil, false},
		{"display-name form", "<support@in.example>", "", nil, false},
		{"quoted local part with at sign", `"a@b"@in.example`, "", nil, false},
		{"empty address", "", "", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, token, ok := verify.NormalizeMailbox(tt.addr, inboundDomain)
			if ok != tt.wantOK || key != tt.key || !bytes.Equal(token, tt.token) {
				t.Fatalf("NormalizeMailbox(%q) = (%q, %x, %v), want (%q, %x, %v)",
					tt.addr, key, token, ok, tt.key, tt.token, tt.wantOK)
			}
			if !ok && token != nil {
				t.Fatal("a refused address must not return a reply token")
			}
			if tt.token == nil && token != nil {
				t.Fatalf("token %x, want nil", token)
			}
		})
	}
}

func TestNormalizeMailboxDomainCaseAndEmptyConfig(t *testing.T) {
	if k, _, ok := verify.NormalizeMailbox("support@in.example", "IN.Example"); !ok || k != "support" {
		t.Fatalf("configured domain case must not matter: (%q, %v)", k, ok)
	}
	if _, _, ok := verify.NormalizeMailbox("support@", ""); ok {
		t.Fatal("an empty inbound domain must match nothing")
	}
}

// The result of NormalizeMailbox always satisfies ValidMailboxKey, the
// route_key CHECK in D4, so a lookup never sees a key the table cannot hold.
func TestNormalizeMailboxResultIsAValidKey(t *testing.T) {
	for _, local := range []string{"A", "Help-Desk", "x+y", "Z9+r-00", "a.b", "é"} {
		if k, _, ok := verify.NormalizeMailbox(local+"@in.example", inboundDomain); ok && !verify.ValidMailboxKey(k) {
			t.Errorf("%q normalised to invalid key %q", local, k)
		}
	}
}

func FuzzNormalizeMailbox(f *testing.F) {
	for _, s := range []string{"Support+r-0123456789abcdef0123456789abcdef@IN.example", "x@in.example", "K@in.example", "@", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, addr string) {
		k, tok, ok := verify.NormalizeMailbox(addr, inboundDomain)
		if !ok {
			if k != "" || tok != nil {
				t.Fatalf("refused %q but returned (%q, %x)", addr, k, tok)
			}
			return
		}
		if !verify.ValidMailboxKey(k) {
			t.Fatalf("%q -> invalid key %q", addr, k)
		}
		if tok != nil && len(tok) != 16 {
			t.Fatalf("%q -> token of %d bytes", addr, len(tok))
		}
	})
}

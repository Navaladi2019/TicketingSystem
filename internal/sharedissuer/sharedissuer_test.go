package sharedissuer

import "testing"

func TestLookup(t *testing.T) {
	t.Parallel()
	const personal = "https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"
	for issuer, want := range map[string]struct {
		claim  string
		shared bool
	}{
		"https://accounts.google.com":      {"hd", true},
		"https://accounts.google.com/":     {"hd", true},
		"https://Accounts.Google.COM":      {"hd", true},
		"HTTPS://accounts.google.com":      {"hd", true},
		"https://accounts.google.com:443":  {"hd", true},
		"https://accounts.google.com:":     {"hd", true},
		"https://accounts.google.com:8443": {"", false},
		personal:                           {"", true},
		personal + "/":                     {"", true},
		"https://LOGIN.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0": {"", true},
		// The path is compared as written: another case is another issuer.
		"https://login.microsoftonline.com/9188040D-6c67-4c5b-b112-36a304b66dad/v2.0": {"", false},
		// One organisation's own issuer.
		"https://login.microsoftonline.com/11111111-2222-3333-4444-555555555555/v2.0": {"", false},
		"https://accounts.google.com.example.test":                                    {"", false},
		"https://accounts.google.com/realms/x":                                        {"", false},
		"https://example.test/accounts.google.com":                                    {"", false},
		"":                          {"", false},
		"https://bad host.example/": {"", false},
	} {
		if claim, shared := Lookup(issuer); claim != want.claim || shared != want.shared {
			t.Errorf("Lookup(%q) = %q, %v, want %q, %v", issuer, claim, shared, want.claim, want.shared)
		}
	}
}

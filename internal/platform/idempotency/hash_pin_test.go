package idempotency

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The hashes below are in customers' databases for as long as a key is kept. A
// change of any of them answers every retry over an upgrade with 409, so it
// needs a decision, not a new expected value. They were computed outside Go,
// from the description of RequestHash.
func TestStoredRequestHashesDoNotChange(t *testing.T) {
	const plain, secret, ifMatch = "POST /things", "POST /secrets", "POST /drafts:publish"
	m := &Middleware{}
	m.SecretRoutes(secret)
	m.HashIfMatch(ifMatch)
	if err := m.SetPepper(bytes.Repeat([]byte("p"), MinPepperSize)); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{ "b": [2, 1], "a": 1 }`)
	for pattern, want := range map[string]string{
		plain:   "a26cc8d1f53a05599ff0f7dc088dd1f69e5e3154aad2c1ba3777e2873caa1e59",
		secret:  "114bb57a20fe7fd0d8a7200d6494f52b1ba958c3d5b9ac40c0f9fe1abebbb52e",
		ifMatch: "34de603987d17d8eb9e34c8a76a45bc4fc5c28f4af6de3d8e1f015766d736a07",
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/things?x=1", nil)
		r.Pattern = pattern
		r.Header.Set("If-Match", `"v1"`) // counts on the third route only
		got, ok := m.requestHash(r, body)
		if !ok || hex.EncodeToString(got) != want {
			t.Errorf("%s: hash %x, want %s", pattern, got, want)
		}
	}
	if got := hex.EncodeToString(RequestHash(http.MethodPost, "/api/v1/things?x=1", body)); got != "a26cc8d1f53a05599ff0f7dc088dd1f69e5e3154aad2c1ba3777e2873caa1e59" {
		t.Errorf("RequestHash = %s", got)
	}
}

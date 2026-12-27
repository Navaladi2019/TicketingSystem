package oidc_test

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc"
)

// A company chooses the key its tokens are checked with. The time a check takes
// grows with the square of the key's length, and no deadline stops it, so one
// hostile company could keep nava-portal busy for every tenant (E3-7).
func TestHugeSigningKeyIsNotUsed(t *testing.T) {
	t.Parallel()
	const size = 16 << 10 // bytes; an answer may hold about 40 times as much
	r := newRig(t)
	b64 := base64.RawURLEncoding.EncodeToString
	keys := `{"keys":[{"kty":"RSA","kid":"k","e":"` + b64([]byte{0x7f, 0xff, 0xff, 0xff}) + `","n":"` + b64([]byte(strings.Repeat("\xff", size))) + `"}]}`
	token := b64([]byte(`{"alg":"RS256","kid":"k"}`)) + "." + b64([]byte(`{"sub":"x"}`)) + "." + b64([]byte(strings.Repeat("\x5a", size)))
	r.company.Answer("/keys", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(keys)) })
	r.company.Answer("/token", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"id_token":"` + token + `"}`)) })
	start := time.Now()
	_, err := r.Person(t.Context(), r.c, portal.Attempt{Nonce: "n-1"}, "c")
	if err == nil || !strings.Contains(err.Error(), "unknown key") {
		t.Errorf("a key of %d bits was used to check a token, for %s: %v", size*8, time.Since(start), err)
	}
}

// Correctly signed, but not with an algorithm we allow.
func TestSignedWithAnotherAlgorithm(t *testing.T) {
	t.Parallel()
	for _, alg := range []string{"RS384", "RS512", "PS512"} {
		r := newRig(t)
		r.company.Rotate(t, alg)
		if _, err := r.signIn(t, ana(nil)); err == nil || !strings.Contains(err.Error(), "algorithm") {
			t.Errorf("%s: %v", alg, err)
		}
	}
}

func TestIDTokenNotYetValid(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	_, err := r.signIn(t, ana(map[string]any{"nbf": time.Now().Add(time.Minute).Unix()}))
	wantUnreachable(t, "not yet valid", err, false)
}

// A Kubernetes secret volume is links inside the tenant's folder. A chain that
// leaves the folder on the way is refused.
func TestSecretLinkChains(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege here; CI runs on Linux")
	}
	dir := t.TempDir()
	secrets, err := oidc.OpenSecrets(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(o *oidc.Options) { o.Secrets = secrets })
	own, other := filepath.Join(dir, r.c.TenantID.String()), filepath.Join(dir, uuid.NewString())
	for path, content := range map[string]string{filepath.Join(own, "..2026_12_26", "key"): "secret of a", filepath.Join(other, "key"): "secret of b"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{
		"..data": "..2026_12_26", "key": "..data/key",
		"hop": other, "chain": "hop/key", "absolute": filepath.Join(other, "key"),
	} {
		if err := os.Symlink(target, filepath.Join(own, name)); err != nil {
			t.Fatal(err)
		}
	}
	r.c.SecretRef = "key"
	if _, err := r.signIn(t, ana(nil)); err != nil {
		t.Errorf("a Kubernetes volume: %v", err)
	}
	for _, ref := range []string{"chain", "absolute"} {
		r.c.SecretRef = ref
		before := r.company.Calls().Token
		if _, err := r.signIn(t, ana(nil)); err == nil || r.company.Calls().Token != before {
			t.Errorf("%s: the company was asked, %v", ref, err)
		}
	}
}

package idempotency

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/actionpath"
)

// MinPepperSize is the fewest bytes SetPepper accepts.
const MinPepperSize = 32

// hashKeyInfo binds the key derived from the pepper to this one use.
const hashKeyInfo = "nava/idempotency-request-hash/v1"

// SecretRoutes registers the routes with these patterns (http.Request.Pattern)
// as routes whose request or response holds a secret (ADR-023 D7), so that the
// secret never reaches idempotency_keys:
//
//   - The stored request hash is keyed with the pepper (SetPepper), so it can't
//     be used to check a guess. Without a pepper every request to the route is
//     422 secret_store_not_available, and its handler doesn't run.
//   - The response is stored only as the handler passes it to CompleteInTx,
//     which must be without the secret. The fallback stores the status alone,
//     and a replay then has no body. A ClaimInTx route has no fallback.
//
// A pattern may be spelled as in the contract, `{id}:rotate`. All verbs of such
// a path share one mux pattern, so all of them become secret routes.
//
// The first caller always gets the handler's real response. Call it before the
// middleware serves a request; it can be combined with ClaimInTx.
func (m *Middleware) SecretRoutes(patterns ...string) {
	if m.secret == nil {
		m.secret = map[string]bool{}
	}
	for _, p := range patterns {
		mux, _, _, _ := actionpath.Split(p)
		m.secret[mux] = true
	}
}

// SetPepper derives the key of SecretRoutes' request hashes from pepper, which
// it doesn't keep. Call it before the middleware serves a request. With another
// pepper than before, a retry of a stored request is 409 idempotency_key_reuse.
func (m *Middleware) SetPepper(pepper []byte) error {
	if len(pepper) < MinPepperSize {
		return fmt.Errorf("idempotency: the pepper has %d bytes, want at least %d", len(pepper), MinPepperSize)
	}
	key, err := hkdf.Key(sha256.New, pepper, nil, hashKeyInfo, sha256.Size)
	if err != nil {
		return fmt.Errorf("idempotency: derive the hash key: %w", err)
	}
	m.hashKey = key
	return nil
}

// requestHash is the hash stored for r: RequestHash, with the If-Match header
// on a HashIfMatch route. On a secret route it is an HMAC-SHA256 of the same
// input, and false without a pepper.
func (m *Middleware) requestHash(r *http.Request, body []byte) ([]byte, bool) {
	h := sha256.New()
	if m.secret[r.Pattern] {
		if m.hashKey == nil {
			return nil, false
		}
		h = hmac.New(sha256.New, m.hashKey)
	}
	writeHashInput(h, r.Method, r.URL.RequestURI(), body)
	if m.ifMatch[r.Pattern] {
		writeField(h, []byte(r.Header.Get("If-Match")))
	}
	return h.Sum(nil), true
}

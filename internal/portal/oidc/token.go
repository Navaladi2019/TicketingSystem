package oidc

import (
	"context"
	"crypto/subtle"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jws"
	"github.com/lestrrat-go/jwx/v3/jwt"

	"github.com/Navaladi2019/TicketingSystem/internal/portal"
)

const (
	skew            = 30 * time.Second // as for staff tokens
	maxSubjectBytes = 255              // OpenID Connect Core section 2

	// maxRSABits is crypto/tls's limit too. A check's time grows with the square
	// of the key's length and no deadline stops it, so without a limit one
	// company could keep this service busy for every tenant (E3-7).
	maxRSABits = 8192
)

type keySet struct{ set jwk.Set }

// checkToken checks an ID token and returns who it names (D11).
func (a *Adapter) checkToken(ctx context.Context, c portal.Company, s settings, nonce, raw string) (portal.CompanyPerson, error) {
	refuse := func(cause string) (portal.CompanyPerson, error) {
		return portal.CompanyPerson{}, &callError{step: "ID token", cause: cause}
	}
	// Compact serialisation only: one protected header, one signature.
	if strings.Count(raw, ".") != 2 || strings.HasPrefix(raw, "{") {
		return refuse("malformed")
	}
	msg, err := jws.ParseString(raw)
	if err != nil || len(msg.Signatures()) != 1 {
		return refuse("malformed")
	}
	header := msg.Signatures()[0].ProtectedHeaders()
	alg, ok := header.Algorithm()
	if !ok || (alg != jwa.RS256() && alg != jwa.PS256() && alg != jwa.ES256()) {
		return refuse("algorithm")
	}
	kid, _ := header.KeyID()
	signer, err := a.signer(ctx, c, s, kid, alg)
	if err != nil {
		return portal.CompanyPerson{}, err
	}
	if signer == nil {
		return refuse("unknown key")
	}
	tok, err := jwt.Parse([]byte(raw),
		jwt.WithKey(alg, signer),
		jwt.WithValidate(true),
		jwt.WithIssuer(c.Issuer),
		jwt.WithAudience(c.ClientID),
		jwt.WithRequiredClaim("exp"),
		jwt.WithAcceptableSkew(skew),
		jwt.WithClock(jwt.ClockFunc(a.now)),
	)
	if err != nil {
		return refuse(claimCause(err))
	}
	if aud, _ := tok.Audience(); len(aud) > 1 && textClaim(tok, "azp") != c.ClientID {
		return refuse("azp")
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(textClaim(tok, "nonce")), []byte(nonce)) != 1 {
		return refuse("nonce")
	}
	p := portal.CompanyPerson{Email: textClaim(tok, "email")}
	p.Subject, _ = tok.Subject()
	if p.Subject == "" || len(p.Subject) > maxSubjectBytes || !utf8.ValidString(p.Subject) || strings.ContainsRune(p.Subject, 0) {
		return refuse("subject")
	}
	if c.OrgClaim != "" {
		p.Organization = textClaim(tok, c.OrgClaim)
	}
	return p, nil
}

// signer finds the key that signed, or nil. For a key id we don't have, the
// company's keys are fetched again.
func (a *Adapter) signer(ctx context.Context, c portal.Company, s settings, kid string, alg jwa.SignatureAlgorithm) (jwk.Key, error) {
	started := a.now()
	fetch := func(ctx context.Context) (keySet, error) { return a.fetchKeys(ctx, s.keys) }
	set, err := a.keys.get(ctx, keyOf(c), fetch)
	if err != nil {
		return nil, keysError(err)
	}
	if k := set.find(kid, alg); k != nil {
		return k, nil
	}
	if set, err = a.keys.refresh(ctx, keyOf(c), started, fetch); err != nil {
		return nil, keysError(err)
	}
	return set.find(kid, alg), nil
}

// keysError keeps a failure of the fetch itself as it is, and makes one that
// is remembered, or a wait that ran out, unreachable.
func keysError(err error) error {
	var call *callError
	if errors.As(err, &call) {
		return call
	}
	return &callError{step: "keys", cause: causeOf(err), unreachable: true, err: err}
}

func (a *Adapter) fetchKeys(ctx context.Context, address string) (keySet, error) {
	const step = "keys"
	body, err := a.call(ctx, step, keysRoute, http.MethodGet, address, nil, nil)
	if err != nil {
		return keySet{}, err
	}
	// A company may publish keys of a kind we don't know beside those we use.
	set, err := jwk.Parse(body, jwk.WithIgnoreParseError(true))
	if err != nil {
		return keySet{}, &callError{step: step, cause: "malformed"}
	}
	return keySet{set}, nil
}

// find returns the key with kid that fits alg, or nil. A token may leave the id
// out only when there is one key to choose from.
func (s keySet) find(kid string, alg jwa.SignatureAlgorithm) jwk.Key {
	for i := range s.set.Len() {
		k, _ := s.set.Key(i)
		id, _ := k.KeyID()
		if (id == kid && kid != "" || kid == "" && s.set.Len() == 1) && fits(k, alg) {
			return k
		}
	}
	return nil
}

// fits reports whether k is a public signing key of alg's kind, so that a
// token can never choose how a key is read.
func fits(k jwk.Key, alg jwa.SignatureAlgorithm) bool {
	if own, ok := k.Algorithm(); ok && own.String() != alg.String() {
		return false
	}
	if use, ok := k.KeyUsage(); ok && use != "sig" {
		return false
	}
	if alg == jwa.ES256() {
		ec, ok := k.(jwk.ECDSAPublicKey)
		if !ok {
			return false
		}
		crv, _ := ec.Crv()
		return crv == jwa.P256()
	}
	pub, ok := k.(jwk.RSAPublicKey)
	if !ok {
		return false
	}
	n, ok := pub.N()
	return ok && new(big.Int).SetBytes(n).BitLen() <= maxRSABits
}

func claimCause(err error) string {
	for _, c := range []struct {
		is   error
		name string
	}{
		{jwt.TokenExpiredError(), "expired"},
		{jwt.TokenNotYetValidError(), "not yet valid"},
		{jwt.InvalidIssuedAtError(), "issued in the future"},
		{jwt.InvalidAudienceError(), "audience"},
		{jwt.InvalidIssuerError(), "issuer"},
		{jwt.ValidateError(), "claims"},
	} {
		if errors.Is(err, c.is) {
			return c.name
		}
	}
	return "signature"
}

// textClaim is a claim that is text, or "".
func textClaim(tok jwt.Token, name string) string {
	if !slices.Contains(tok.Keys(), name) {
		return ""
	}
	var v any
	if err := tok.Get(name, &v); err != nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

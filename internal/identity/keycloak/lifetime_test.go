package keycloak

import (
	"context"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// ADR-016-A1 A1-11 (CI-A11): a token made to last longer than 15 minutes, or
// one that does not say when it was made, is refused for customers and for
// operators. The other claims are good in every case.
func TestTokenLifetimeLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, []string{realmNava})
	bindDefault(h)
	now := h.clock.now()
	at := func(d time.Duration) int64 { return now.Add(d).Unix() }

	const refused = "lifetime"
	cases := []struct {
		name     string
		iat, exp any // a nil iat leaves the claim out
		reason   string
	}{
		{"15 minutes", at(0), at(15 * time.Minute), ""},
		{"15 minutes and 1 second", at(0), at(15*time.Minute + time.Second), refused},
		{"no iat", nil, at(5 * time.Minute), refused},
		{"10 years", at(0), at(10 * 365 * 24 * time.Hour), refused},
		// The skew is no part of the limit, and what is left of a token's life
		// does not count: only how long it was made to last.
		{"15 minutes and 1 second, nearly over", at(-15 * time.Minute), at(time.Second), refused},
		{"longer than a time.Duration holds", at(0), int64(1) << 40, refused},
		// A late iat cannot make a long life look short.
		{"10 years ahead, made to last 5 minutes", at(10 * 365 * 24 * time.Hour), at(10*365*24*time.Hour + 5*time.Minute), "iat"},
	}
	resolvers := map[string]struct {
		claims  func(string, time.Time) claims
		resolve func(context.Context, string) error
	}{
		"Resolve": {h.idp.tenantClaims, func(ctx context.Context, raw string) error {
			_, err := h.a.Resolve(ctx, raw)
			return err
		}},
		"ResolveOperator": {h.idp.operatorClaims, func(ctx context.Context, raw string) error {
			_, err := h.a.ResolveOperator(ctx, raw)
			return err
		}},
	}
	for name, r := range resolvers {
		for _, c := range cases {
			t.Run(name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				body := r.claims(realmNava, now)
				body["iat"], body["exp"] = c.iat, c.exp
				if c.iat == nil {
					delete(body, "iat")
				}
				err := r.resolve(t.Context(), sign(t, h.idp.signer(realmNava), body))
				if c.reason == "" {
					if err != nil {
						t.Fatalf("refused: %v", err)
					}
					return
				}
				wantInvalid(t, err)
				if want := identity.ErrInvalidToken.Error() + ": " + c.reason; err.Error() != want {
					t.Errorf("err = %q, want %q", err, want)
				}
			})
		}
	}
}

package secret_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

func publicKey(t *testing.T, pair secret.Pair) secret.PublicKey {
	t.Helper()
	pub, _, _, err := open.GenerateKey(pair)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pub.pem")
	if err := os.WriteFile(path, pub, 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := secret.ReadPublicFile(path, pair)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestNewSealer(t *testing.T) {
	in, in2, out := publicKey(t, secret.PairInbound), publicKey(t, secret.PairInbound), publicKey(t, secret.PairOutbound)
	for name, keys := range map[string][]secret.PublicKey{"none": nil, "one": {out}, "one per pair": {in, out}} {
		if s, err := secret.NewSealer(keys...); err != nil || s == nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, keys := range map[string][]secret.PublicKey{
		"two of a pair": {in, out, in2}, "the same twice": {in, in}, "a zero key": {in, {}},
	} {
		if _, err := secret.NewSealer(keys...); !errors.Is(err, secret.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
}

// These errors come before any SQL: the transaction here is nil, so using it
// would panic.
func TestStoreRefusesBeforeSQL(t *testing.T) {
	user := identity.NewContext(context.Background(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New()})
	system := identity.NewContext(context.Background(), identity.Principal{TenantID: uuid.New(), Kind: identity.PrincipalKindSystem})
	inbound, err := secret.NewSealer(publicKey(t, secret.PairInbound))
	if err != nil {
		t.Fatal(err)
	}
	v, ref := newValue(t, []byte("x")), uuid.New()
	for name, tc := range map[string]struct {
		ctx  context.Context
		kind secret.Kind
		want error
	}{
		"no key for the pair": {user, secret.KindAIModelKey, secret.ErrNoSealingKey},
		"unknown kind":        {user, "other", secret.ErrInvalidArgument},
		"no principal":        {context.Background(), secret.KindInboundHMAC, secret.ErrNoActor},
		"principal, no id":    {system, secret.KindInboundHMAC, secret.ErrNoActor},
	} {
		if _, err := inbound.Put(tc.ctx, nil, tc.kind, v); !errors.Is(err, tc.want) {
			t.Errorf("%s: Put: %v, want %v", name, err, tc.want)
		}
		if err := inbound.Replace(tc.ctx, nil, ref, tc.kind, v); !errors.Is(err, tc.want) {
			t.Errorf("%s: Replace: %v, want %v", name, err, tc.want)
		}
	}
	if err := secret.Delete(context.Background(), nil, ref); !errors.Is(err, secret.ErrNoActor) {
		t.Errorf("Delete without a principal: %v", err)
	}
}

func TestKinds(t *testing.T) {
	pairs := map[secret.Pair]bool{}
	for _, k := range secret.Kinds() {
		p, ok := k.Pair()
		if !ok {
			t.Errorf("kind %s has no pair", k)
		}
		pairs[p] = true
	}
	if !pairs[secret.PairInbound] || !pairs[secret.PairOutbound] {
		t.Errorf("Kinds() covers %v, want both pairs", pairs)
	}
}

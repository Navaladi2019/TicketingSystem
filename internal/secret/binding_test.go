package secret_test

import (
	"bytes"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

const (
	tenantText = "0f8fad5b-d9cb-469f-a165-70867728950e"
	idText     = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
)

// The bytes are written out, not built by the code's own helper: stored secrets
// depend on them.
func TestBindingBytes(t *testing.T) {
	tenant, id := uuid.MustParse(tenantText), uuid.MustParse(idText)
	const ids = "\x00\x00\x00\x24" + tenantText + "\x00\x00\x00\x24" + idText + "\x00\x00\x00\x0212"

	want := "\x00\x00\x00\x0enava.secret/v1" + ids + "\x00\x00\x00\x0cinbound_hmac"
	if got := secret.ValueAAD(tenant, id, 12, secret.KindInboundHMAC); string(got) != want {
		t.Errorf("ValueAAD = %q\nwant       %q", got, want)
	}
	want = "\x00\x00\x00\x13nava.secret.wrap/v1" + ids + "\x00\x00\x00\x03kek"
	if got := secret.WrapInfo(tenant, id, 12, "kek"); string(got) != want {
		t.Errorf("WrapInfo = %q\nwant       %q", got, want)
	}
}

func rawPublicKey(t *testing.T) []byte {
	t.Helper()
	priv, err := hpke.MLKEM768X25519().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return priv.PublicKey().Bytes()
}

func TestNewPublicKey(t *testing.T) {
	raw := rawPublicKey(t)
	sum := sha256.Sum256(raw)
	k, err := secret.NewPublicKey(secret.PairOutbound, raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := "outbound:local:s1:" + hex.EncodeToString(sum[:16]); k.KEKID() != want || k.Pair() != secret.PairOutbound {
		t.Errorf("KEKID %q, pair %q; want %q", k.KEKID(), k.Pair(), want)
	}
	for name, f := range map[string]func() (secret.PublicKey, error){
		"unknown pair": func() (secret.PublicKey, error) { return secret.NewPublicKey("both", raw) },
		"short key":    func() (secret.PublicKey, error) { return secret.NewPublicKey(secret.PairInbound, raw[1:]) },
		"no key":       func() (secret.PublicKey, error) { return secret.NewPublicKey(secret.PairInbound, nil) },
	} {
		if k, err := f(); !errors.Is(err, secret.ErrInvalidArgument) || k.KEKID() != "" {
			t.Errorf("%s: key %q, %v; want ErrInvalidArgument", name, k.KEKID(), err)
		}
	}
}

func TestInvalidArguments(t *testing.T) {
	inbound, err := secret.NewPublicKey(secret.PairInbound, rawPublicKey(t))
	if err != nil {
		t.Fatal(err)
	}
	v := newValue(t, []byte(marker))
	tenant, id := uuid.New(), uuid.New()
	const kind = secret.KindInboundHMAC
	seal := func(k secret.PublicKey, tenant, id uuid.UUID, kind secret.Kind, version int, v secret.Value) func() error {
		return func() error { _, err := secret.Seal(k, tenant, id, kind, version, v); return err }
	}
	wrap := func(k secret.PublicKey, tenant, id uuid.UUID, version int, dek []byte) func() error {
		return func() error { _, err := k.WrapDEK(tenant, id, version, dek); return err }
	}
	dek := bytes.Repeat([]byte{7}, 32)

	for name, tc := range map[string]struct {
		call func() error
		want error
	}{
		"valid seal":            {seal(inbound, tenant, id, kind, 1, v), nil},
		"seal unknown kind":     {seal(inbound, tenant, id, "other", 1, v), secret.ErrInvalidArgument},
		"seal zero key":         {seal(secret.PublicKey{}, tenant, id, kind, 1, v), secret.ErrInvalidArgument},
		"seal nil tenant":       {seal(inbound, uuid.Nil, id, kind, 1, v), secret.ErrInvalidArgument},
		"seal nil id":           {seal(inbound, tenant, uuid.Nil, kind, 1, v), secret.ErrInvalidArgument},
		"seal version 0":        {seal(inbound, tenant, id, kind, 0, v), secret.ErrInvalidArgument},
		"seal negative version": {seal(inbound, tenant, id, kind, -1, v), secret.ErrInvalidArgument},
		"seal wrong pair":       {seal(inbound, tenant, id, secret.KindAIModelKey, 1, v), secret.ErrWrongPair},
		"seal zero value":       {seal(inbound, tenant, id, kind, 1, secret.Value{}), secret.ErrEmptyValue},
		"valid wrap":            {wrap(inbound, tenant, id, 1, dek), nil},
		"wrap zero key":         {wrap(secret.PublicKey{}, tenant, id, 1, dek), secret.ErrInvalidArgument},
		"wrap nil tenant":       {wrap(inbound, uuid.Nil, id, 1, dek), secret.ErrInvalidArgument},
		"wrap nil id":           {wrap(inbound, tenant, uuid.Nil, 1, dek), secret.ErrInvalidArgument},
		"wrap version 0":        {wrap(inbound, tenant, id, 0, dek), secret.ErrInvalidArgument},
		"wrap short DEK":        {wrap(inbound, tenant, id, 1, dek[:16]), secret.ErrInvalidArgument},
	} {
		if err := tc.call(); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

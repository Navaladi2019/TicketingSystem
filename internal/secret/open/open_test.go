package open_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

const marker = "MARKER-whsec-7Qz"

// keyPair is one generated pair, read back from its files.
type keyPair struct {
	public         secret.PublicKey
	opener         *open.Opener
	pubPEM, prvPEM []byte
	kekID          string
}

func writeFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newPair(t *testing.T, pair secret.Pair) keyPair {
	t.Helper()
	pub, prv, kekID, err := open.GenerateKey(pair)
	if err != nil {
		t.Fatal(err)
	}
	k := keyPair{pubPEM: pub, prvPEM: prv, kekID: kekID}
	if k.public, err = secret.ReadPublicFile(writeFile(t, pub), pair); err != nil {
		t.Fatal(err)
	}
	if k.opener, err = open.ReadPrivateFile(writeFile(t, prv), pair); err != nil {
		t.Fatal(err)
	}
	return k
}

func seal(t *testing.T, k keyPair, kind secret.Kind, plain []byte) secret.Sealed {
	t.Helper()
	v, err := secret.NewValue(plain)
	if err != nil {
		t.Fatal(err)
	}
	s, err := secret.Seal(k.public, uuid.New(), uuid.New(), kind, 3, v)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantOpens(t *testing.T, o *open.Opener, s secret.Sealed, want []byte) {
	t.Helper()
	v, err := o.Open(t.Context(), s)
	if err != nil {
		t.Errorf("Open: %v", err)
		return
	}
	if err := v.Expose(func(b []byte) error {
		if !bytes.Equal(b, want) {
			t.Error("Open returned another value")
		}
		return nil
	}); err != nil {
		t.Errorf("Expose: %v", err)
	}
}

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %v", what, err, want)
	}
}

func TestGenerateKey(t *testing.T) {
	for _, pair := range []secret.Pair{secret.PairInbound, secret.PairOutbound} {
		a, b := newPair(t, pair), newPair(t, pair)
		if a.kekID == b.kekID {
			t.Error("two keys with one id")
		}
		if !strings.HasPrefix(a.kekID, string(pair)+":local:s1:") || a.public.KEKID() != a.kekID || a.public.Pair() != pair {
			t.Errorf("id %q, public key %q of pair %q", a.kekID, a.public.KEKID(), a.public.Pair())
		}
		if got := a.opener.KEKIDs(); !slices.Equal(got, []string{a.kekID}) {
			t.Errorf("KEKIDs = %v, want %s", got, a.kekID)
		}
	}
	_, _, _, err := open.GenerateKey("both")
	wantErr(t, "unknown pair", err, secret.ErrInvalidArgument)
}

func TestRoundTrip(t *testing.T) {
	for kind, pair := range map[secret.Kind]secret.Pair{
		secret.KindInboundHMAC: secret.PairInbound, secret.KindAIModelKey: secret.PairOutbound,
	} {
		k := newPair(t, pair)
		for _, n := range []int{1, 16 << 10} {
			plain := bytes.Repeat([]byte{0xa5}, n)
			s := seal(t, k, kind, plain)
			if len(s.Ciphertext) != n+28 || len(s.Wraps) != 1 || len(s.Wraps[0].DEK) != 1168 || s.Wraps[0].KEKID != k.kekID {
				t.Errorf("%s, %d bytes: ciphertext %d, wraps %d", kind, n, len(s.Ciphertext), len(s.Wraps))
			}
			wantOpens(t, k.opener, s, plain)
		}
	}
}

// clone lets a test change one part of s.
func clone(s secret.Sealed) secret.Sealed {
	s.Ciphertext = bytes.Clone(s.Ciphertext)
	s.Wraps = slices.Clone(s.Wraps)
	for i := range s.Wraps {
		s.Wraps[i].DEK = bytes.Clone(s.Wraps[i].DEK)
	}
	return s
}

// CI-K2: each field is part of both bindings.
func TestMovedSecretDoesNotOpen(t *testing.T) {
	old, next := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound)
	both, err := open.ReadPrivateFile(writeFile(t, slices.Concat(old.prvPEM, next.prvPEM)), secret.PairInbound)
	if err != nil {
		t.Fatal(err)
	}
	s := seal(t, old, secret.KindInboundHMAC, []byte(marker))
	wantOpens(t, both, s, []byte(marker))

	for name, move := range map[string]func(*secret.Sealed){
		"tenant":  func(s *secret.Sealed) { s.Tenant = uuid.New() },
		"id":      func(s *secret.Sealed) { s.ID = uuid.New() },
		"version": func(s *secret.Sealed) { s.Version++ },
	} {
		m := clone(s)
		move(&m)
		// The wrap alone: Rewrap never looks at the value.
		_, err := both.Rewrap(t.Context(), m, next.public)
		wantErr(t, "wrap moved to another "+name, err, open.ErrCorrupt)

		// The value alone: a wrap of the same DEK, valid at the new place.
		w, err := next.public.WrapDEK(m.Tenant, m.ID, m.Version, dekOf(t, old, s))
		if err != nil {
			t.Fatal(err)
		}
		m.Wraps = []secret.Wrap{w}
		if _, err := both.Rewrap(t.Context(), m, next.public); err != nil {
			t.Fatalf("the new wrap itself must open: %v", err)
		}
		_, err = both.Open(t.Context(), m)
		wantErr(t, "value moved to another "+name, err, open.ErrCorrupt)
	}

	m := clone(s)
	m.Kind = secret.KindAIModelKey
	_, err = both.Open(t.Context(), m)
	wantErr(t, "value moved to another kind", err, open.ErrCorrupt)

	m = clone(s)
	m.Wraps[0].KEKID = next.kekID
	_, err = both.Open(t.Context(), m)
	wantErr(t, "wrap moved to another KEK id", err, open.ErrCorrupt)
}

func TestTamperedSecretDoesNotOpen(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	s := seal(t, k, secret.KindInboundHMAC, []byte(marker))
	check := func(what string, change func(*secret.Sealed)) {
		t.Helper()
		m := clone(s)
		change(&m)
		_, err := k.opener.Open(t.Context(), m)
		wantErr(t, what, err, open.ErrCorrupt)
		if err != nil && strings.Contains(err.Error(), marker) {
			t.Errorf("%s: the error shows the value", what)
		}
	}
	for i := range s.Ciphertext { // nonce, ciphertext and tag
		check(fmt.Sprintf("value byte %d flipped", i), func(m *secret.Sealed) { m.Ciphertext[i] ^= 1 })
		check(fmt.Sprintf("value cut to %d", i), func(m *secret.Sealed) { m.Ciphertext = m.Ciphertext[:i] })
	}
	check("value extended", func(m *secret.Sealed) { m.Ciphertext = append(m.Ciphertext, 0) })
	// Every part of a wrap: ML-KEM ciphertext, X25519 share, DEK, tag.
	for _, i := range []int{0, 1087, 1088, 1119, 1120, 1151, 1152, 1167} {
		check(fmt.Sprintf("wrap byte %d flipped", i), func(m *secret.Sealed) { m.Wraps[0].DEK[i] ^= 1 })
		check(fmt.Sprintf("wrap cut to %d", i), func(m *secret.Sealed) { m.Wraps[0].DEK = m.Wraps[0].DEK[:i] })
	}
	check("wrap extended", func(m *secret.Sealed) { m.Wraps[0].DEK = append(m.Wraps[0].DEK, 0) })
	other := seal(t, k, secret.KindInboundHMAC, []byte(marker))
	check("wrap of another secret", func(m *secret.Sealed) { m.Wraps = other.Wraps })
	check("value of another secret", func(m *secret.Sealed) { m.Ciphertext = other.Ciphertext })
	check("nil tenant", func(m *secret.Sealed) { m.Tenant = uuid.Nil })
}

func TestOtherKeyIsUnavailable(t *testing.T) {
	in, out := newPair(t, secret.PairInbound), newPair(t, secret.PairOutbound)
	hook := seal(t, in, secret.KindInboundHMAC, []byte(marker))
	model := seal(t, out, secret.KindAIModelKey, []byte(marker))
	none := clone(hook)
	none.Wraps = nil

	for name, tc := range map[string]struct {
		o *open.Opener
		s secret.Sealed
	}{
		"inbound key, ai_model_key":  {in.opener, model},
		"outbound key, inbound_hmac": {out.opener, hook},
		"another inbound key":        {newPair(t, secret.PairInbound).opener, hook},
		"no wrap":                    {in.opener, none},
		"zero Opener":                {&open.Opener{}, hook},
	} {
		_, err := tc.o.Open(t.Context(), tc.s)
		wantErr(t, "Open, "+name, err, open.ErrKeyUnavailable)
		_, err = tc.o.Rewrap(t.Context(), tc.s, in.public)
		wantErr(t, "Rewrap, "+name, err, open.ErrKeyUnavailable)
	}
}

func TestRewrap(t *testing.T) {
	old, next := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound)
	s := seal(t, old, secret.KindInboundHMAC, []byte(marker))

	bare := clone(s)
	bare.Ciphertext, bare.Kind = nil, ""
	w, err := old.opener.Rewrap(t.Context(), bare, next.public)
	if err != nil {
		t.Fatal(err)
	}
	if w.KEKID != next.kekID || len(w.DEK) != 1168 {
		t.Errorf("wrap under %q, %d bytes", w.KEKID, len(w.DEK))
	}

	s.Wraps = append(s.Wraps, w)
	wantOpens(t, old.opener, s, []byte(marker))
	wantOpens(t, next.opener, s, []byte(marker))
	s.Wraps = s.Wraps[1:]
	wantOpens(t, next.opener, s, []byte(marker))
}

func TestRewrapRefuses(t *testing.T) {
	in, out := newPair(t, secret.PairInbound), newPair(t, secret.PairOutbound)
	s := seal(t, in, secret.KindInboundHMAC, []byte(marker))
	_, err := in.opener.Rewrap(t.Context(), s, out.public)
	wantErr(t, "to the other pair", err, secret.ErrWrongPair)
	_, err = in.opener.Rewrap(t.Context(), s, secret.PublicKey{})
	wantErr(t, "to a zero key", err, secret.ErrInvalidArgument)
}

// The first wrap whose key is held decides; there is no second try.
func TestFirstHeldWrapIsUsed(t *testing.T) {
	a, b := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound)
	s := seal(t, a, secret.KindInboundHMAC, []byte(marker))
	w, err := a.opener.Rewrap(t.Context(), s, b.public)
	if err != nil {
		t.Fatal(err)
	}
	both, err := open.ReadPrivateFile(writeFile(t, slices.Concat(a.prvPEM, b.prvPEM)), secret.PairInbound)
	if err != nil {
		t.Fatal(err)
	}
	broken := clone(s).Wraps[0]
	broken.DEK[0] ^= 1
	s.Wraps = []secret.Wrap{broken, w}
	_, err = both.Open(t.Context(), s)
	wantErr(t, "broken wrap first", err, open.ErrCorrupt)
	s.Wraps = []secret.Wrap{w, broken}
	wantOpens(t, both, s, []byte(marker))
}

func TestCancelledContext(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	s := seal(t, k, secret.KindInboundHMAC, []byte(marker))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := k.opener.Open(ctx, s)
	wantErr(t, "Open", err, context.Canceled)
	_, err = k.opener.Rewrap(ctx, s, k.public)
	wantErr(t, "Rewrap", err, context.Canceled)
}

func TestOldAndNewKeyInOneFile(t *testing.T) {
	a, b := newPair(t, secret.PairInbound), newPair(t, secret.PairInbound)
	want := []string{a.kekID, b.kekID}
	slices.Sort(want)
	for _, file := range [][]byte{slices.Concat(a.prvPEM, b.prvPEM), slices.Concat(b.prvPEM, []byte("\n\n"), a.prvPEM)} {
		o, err := open.ReadPrivateFile(writeFile(t, file), secret.PairInbound)
		if err != nil {
			t.Fatal(err)
		}
		got := o.KEKIDs()
		if !slices.Equal(got, want) {
			t.Fatalf("KEKIDs = %v, want %v", got, want)
		}
		got[0] = "changed"
		if !slices.Equal(o.KEKIDs(), want) {
			t.Error("KEKIDs returned the Opener's own slice")
		}
		wantOpens(t, o, seal(t, a, secret.KindInboundHMAC, []byte("old")), []byte("old"))
		wantOpens(t, o, seal(t, b, secret.KindInboundHMAC, []byte("new")), []byte("new"))
	}
}

func TestOpenerConcurrentUse(t *testing.T) {
	k := newPair(t, secret.PairOutbound)
	s := seal(t, k, secret.KindAIModelKey, []byte(marker))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				wantOpens(t, k.opener, s, []byte(marker))
				if _, err := k.opener.Rewrap(t.Context(), s, k.public); err != nil {
					t.Error(err)
				}
				_ = k.opener.KEKIDs()
			}
		})
	}
	wg.Wait()
}

func TestOpenerNeverPrints(t *testing.T) {
	k := newPair(t, secret.PairInbound)
	seed := pemBody(t, k.prvPEM)
	type byValue struct{ o open.Opener }
	type byPointer struct{ o *open.Opener }
	for name, h := range map[string]any{
		"pointer": k.opener, "value": *k.opener,
		"field": byValue{*k.opener}, "pointer field": byPointer{k.opener}, "pointer to struct": &byValue{*k.opener},
		"map of structs": map[string]byValue{"k": {*k.opener}}, "map of pointers": map[string]byPointer{"k": {k.opener}},
	} {
		for c := byte('A'); c <= 'z'; c++ {
			if c > 'Z' && c < 'a' {
				continue
			}
			for _, flag := range []string{"", "+", "#"} {
				format := "%" + flag + string(c)
				out := fmt.Sprintf(format, h)
				if strings.Contains(out, strings.Trim(fmt.Sprintf(format, seed), "[]")) && c != 'T' && c != 'p' {
					t.Errorf("%s of a %s shows the key", format, name)
				}
				if strings.Contains(out, strings.Trim(fmt.Sprintf("%d", seed), "[]")) {
					t.Errorf("%s of a %s shows the key as numbers", format, name)
				}
			}
		}
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).LogAttrs(t.Context(), slog.LevelInfo, "m", slog.Any("o", k.opener))
	for form, got := range map[string]string{
		"%v": fmt.Sprintf("%v", k.opener), "%+v": fmt.Sprintf("%+v", *k.opener), "%#v": fmt.Sprintf("%#v", k.opener),
		"%s": fmt.Sprintf("%s", k.opener), "%d": fmt.Sprintf("%d", k.opener), "%x": fmt.Sprintf("%x", *k.opener), "String": k.opener.String(), "GoString": k.opener.GoString(),
		"LogValue": k.opener.LogValue().String(),
	} {
		if got != "[redacted]" {
			t.Errorf("%s = %q", form, got)
		}
	}
	if !strings.Contains(buf.String(), "o=[redacted]") {
		t.Errorf("slog: %s", buf.String())
	}
}

// Golden vectors: secrets sealed by the first version of this code still open.
func TestGoldenVectors(t *testing.T) {
	for kind, pair := range map[secret.Kind]secret.Pair{
		secret.KindInboundHMAC: secret.PairInbound, secret.KindAIModelKey: secret.PairOutbound,
	} {
		o, err := open.ReadPrivateFile(filepath.Join("testdata", "golden-"+string(pair)+".private.pem"), pair)
		if err != nil {
			t.Error(err)
			continue
		}
		b, err := os.ReadFile(filepath.Join("testdata", "golden-"+string(kind)+".json"))
		if err != nil {
			t.Error(err)
			continue
		}
		var golden struct {
			Sealed secret.Sealed `json:"sealed"`
			Value  []byte        `json:"value"`
		}
		if err := json.Unmarshal(b, &golden); err != nil {
			t.Fatal(err)
		}
		if golden.Sealed.Kind != kind || len(golden.Value) == 0 {
			t.Fatalf("golden-%s.json holds kind %q and a value of %d bytes", kind, golden.Sealed.Kind, len(golden.Value))
		}
		wantOpens(t, o, golden.Sealed, golden.Value)
	}
}

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAccountKeysReadsEveryVariableThatIsSet(t *testing.T) {
	env := []string{"INSTABOX_API_KEY=a", "INSTABOX_API_KEY_3=c", "INSTABOX_API_KEY_2=b", "INSTABOX_API_KEY_4=", "INSTABOX_API_KEY_X=z", "INSTABOX_API_KEY_1=dup", "PATH=/bin", "NOEQUALS"}
	if got := accountKeys(env); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("got %v", got)
	}
	if got := accountKeys([]string{"INSTABOX_API_KEY_7=x"}); !slices.Equal(got, []int{7}) {
		t.Fatalf("a fourth key is not hard-coded away: %v", got)
	}
	if keyEnv(1) != "INSTABOX_API_KEY" || keyEnv(3) != "INSTABOX_API_KEY_3" {
		t.Fatal("keyEnv")
	}
}

func TestSettingsAndCap(t *testing.T) {
	s := settings(nil)
	if s.Cap(1) != 2 || s.Cap(2) != 3 || s.LeaseTTL != 12*time.Hour {
		t.Fatalf("defaults: %+v", s)
	}
	s = settings([]string{"KCPOOL_KC_CAP=0", "KCPOOL_LEASE_TTL=bad"})
	if s.Cap(1) != 0 || s.Cap(2) != 0 || s.LeaseTTL != 12*time.Hour {
		t.Fatalf("cap 0 must empty every account: %+v", s)
	}
	s = settings([]string{"KCPOOL_KC_CAP=2", "KCPOOL_KC_CAP_MAIN=5", "KCPOOL_LEASE_TTL=1h"})
	if s.Cap(1) != 2 || s.LeaseTTL != time.Hour {
		t.Fatalf("main cap never above the cap: %+v", s)
	}
	if envString([]string{"A=b"}, "A", "d") != "b" || envString(nil, "A", "d") != "d" || envInt([]string{"N=x"}, "N", 4) != 4 {
		t.Fatal("env helpers")
	}
}

func TestPickPort(t *testing.T) {
	p, err := pickPort(100, map[int]bool{100: true}, func(p int) bool { return p != 101 })
	if err != nil || p != 102 {
		t.Fatalf("%d %v", p, err)
	}
	if _, err := pickPort(65000, nil, func(int) bool { return false }); err == nil {
		t.Fatal("want no free port")
	}
}

func TestStoreLockExcludesAndRecoversFromACrashedHolder(t *testing.T) {
	now := time.Now()
	s := Store{Path: filepath.Join(t.TempDir(), "s.json"), Now: time.Now, Wait: 50 * time.Millisecond, StaleAfter: time.Hour, Poll: time.Millisecond}
	unlock, err := s.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.lock(t.Context()); err == nil {
		t.Fatal("second lock succeeded")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.lock(ctx); err == nil {
		t.Fatal("cancelled context locked")
	}
	unlock()
	// A lock file left by a crashed run, older than StaleAfter, is taken over.
	if err := os.WriteFile(s.Path+".lock", []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-2 * time.Hour)
	if err := os.Chtimes(s.Path+".lock", old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(t.Context(), func(st *State) error { st.Leases = append(st.Leases, Lease{Holder: "x"}); return nil }); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); len(st.Leases) != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestStoreSavesEvenWhenTheUpdateFailsAndRejectsBadJSON(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "s.json"), Now: time.Now, Wait: time.Second, StaleAfter: time.Hour, Poll: time.Millisecond}
	want := errors.New("boom")
	if err := s.Update(t.Context(), func(st *State) error { st.Boxes = map[string]BoxRec{"1": {Name: "b", Created: true}}; return want }); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if st, _ := s.Load(); !st.Boxes["1"].Created {
		t.Fatal("a box created before the failure was not recorded")
	}
	if err := os.WriteFile(s.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestKeysNeverReachChildEnvironmentsOrOutput(t *testing.T) {
	ib := &instabox{cli: []string{"instabox"}, environ: []string{"INSTABOX_API_KEY=ibk_secret1", "INSTABOX_API_KEY_2=ibk_secret2", "HOME=/h"}}
	env := ib.childEnv(2)
	if !slices.Contains(env, "INSTABOX_API_KEY=ibk_secret2") || slices.Contains(env, "INSTABOX_API_KEY=ibk_secret1") || slices.Contains(env, "INSTABOX_API_KEY_2=ibk_secret2") {
		t.Fatalf("child env: %v", env)
	}
	got := ib.scrub("failed with ibk_secret1 and ibk_secret2")
	if strings.Contains(got, "secret") {
		t.Fatalf("not scrubbed: %q", got)
	}
	if _, err := ib.Inspect(t.Context(), 3); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("account without a key: %v", err)
	}
}

func TestNewInstaboxHonoursKCPOOLINSTABOX(t *testing.T) {
	ib := newInstabox([]string{"KCPOOL_INSTABOX=my cli --flag"})
	if !slices.Equal(ib.cli, []string{"my", "cli", "--flag"}) {
		t.Fatalf("%v", ib.cli)
	}
	if len(newInstabox(nil).cli) == 0 {
		t.Fatal("no default command")
	}
}

func TestParseListAndShellQuote(t *testing.T) {
	boxes, err := parseList([]byte(`[{"name":"a","state":"suspended","cooldownUntil":"2026-12-04T10:05:00Z","extra":1}]`))
	if err != nil || boxes[0].Name != "a" || boxes[0].CooldownUntil == nil {
		t.Fatalf("%+v %v", boxes, err)
	}
	if _, err := parseList([]byte("nope")); err == nil {
		t.Fatal("want error")
	}
	for in, want := range map[string]string{"up": "up", "a b": "'a b'", "it's": `'it'\''s'`, "": "''", "{{.State.Health.Status}}": `'{{.State.Health.Status}}'`} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestComposeEnvCarriesThePinnedIssuer(t *testing.T) {
	l := Lease{HTTPPort: 18085, BoxHTTPPort: 18081, BoxMgmtPort: 19000}
	if !slices.Contains(kcEnv(l), "KEYCLOAK_PUBLIC_URL=http://localhost:18085") || !slices.Contains(kcEnv(l), "KC_BOX_HTTP_PORT=18081") {
		t.Fatalf("%v", kcEnv(l))
	}
}

func TestCLIUsage(t *testing.T) {
	var out, errb strings.Builder
	if got := cli(t.Context(), nil, nil, &out, &errb); got != 2 {
		t.Fatalf("no args: %d", got)
	}
	if got := cli(t.Context(), []string{"bogus"}, nil, &out, &errb); got != 2 {
		t.Fatalf("bogus: %d", got)
	}
	if got := cli(t.Context(), []string{"up", "a b"}, []string{"KCPOOL_STATE=" + filepath.Join(t.TempDir(), "s.json")}, &out, &errb); got != 1 {
		t.Fatalf("bad id: %d", got)
	}
	if got := cli(t.Context(), []string{"status"}, []string{"KCPOOL_STATE=" + filepath.Join(t.TempDir(), "s.json")}, &out, &errb); got != 0 {
		t.Fatalf("status: %d %s", got, errb.String())
	}
}

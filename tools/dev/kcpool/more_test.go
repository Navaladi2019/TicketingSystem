package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessStartIdentifiesRunningProcessesOnly(t *testing.T) {
	if processStart(os.Getpid()) == "" {
		t.Fatal("the test process has no start time")
	}
	first := processStart(os.Getpid())
	if processStart(os.Getpid()) != first {
		t.Fatal("start time is not stable")
	}
	if got := processStart(2147480000); got != "" {
		t.Fatalf("no such process: %q", got)
	}
}

func TestNetOpsFreeSeesABusyPort(t *testing.T) {
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	if (netOps{}).Free(port) || !(netOps{}).Listening(port) {
		t.Fatal("busy port reported free")
	}
}

func TestUpdateReportsAnUnusableStatePath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := Store{Path: filepath.Join(file, "sub", "s.json"), Now: time.Now, Wait: time.Second, StaleAfter: time.Hour, Poll: time.Millisecond}
	if err := s.Update(t.Context(), func(*State) error { return nil }); err == nil {
		t.Fatal("a state path under a file was accepted")
	}
	// Saving into a missing directory fails and is reported with the update's own error.
	s = Store{Path: filepath.Join(dir, "s.json"), Now: time.Now, Wait: time.Second, StaleAfter: time.Hour, Poll: time.Millisecond}
	if err := os.Mkdir(s.Path, 0o700); err != nil { // the target is a directory: rename fails
		t.Fatal(err)
	}
	want := errors.New("boom")
	if err := s.Update(t.Context(), func(*State) error { return want }); err == nil {
		t.Fatal("save error lost")
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("a directory loaded as state")
	}
}

func TestReclaimRemoteLeaseWithNoContainers(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.cloud.boxes[1] = &BoxInfo{Name: "b", State: stateRunning}
	_ = r.app.Store.Update(t.Context(), func(st *State) error {
		st.Leases = []Lease{
			{Holder: "GONE", Kind: kindKC, Account: 1, Box: "b", Project: "kc-gone", HTTPPort: 18081, MgmtPort: 19000, Created: r.now.Add(-time.Hour)},
			{Holder: "PAUSED", Kind: kindKC, Account: 1, Box: "b", Project: "kc-paused", HTTPPort: 18082, MgmtPort: 19001, Created: r.now.Add(-time.Hour)},
		}
		return nil
	})
	if r.app.containersGone(t.Context(), Lease{Account: 1, Box: "b", Project: "p"}) != true {
		t.Fatal("empty ps on a running box means gone")
	}
	r.cloud.boxes[1].State = stateSuspended
	if r.app.containersGone(t.Context(), Lease{Account: 1, Box: "b", Project: "p"}) {
		t.Fatal("a paused box says nothing about its containers")
	}
	r.cloud.down[1] = true
	if r.app.containersGone(t.Context(), Lease{Account: 1, Box: "b", Project: "p"}) {
		t.Fatal("an unreachable account says nothing either")
	}
}

func TestObsMovesToLocalDockerWhenAccountOneBecomesUnusable(t *testing.T) {
	r := newRig(t, []int{1, 2}, 3, 2)
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	r.cloud.boxes[1].State = stateSuspended
	r.cloud.boxes[1].CooldownUntil = r.now.Add(time.Hour)
	// TICK-2 is new, so only the telemetry lease is re-placed.
	res, err := r.app.leaseObsForTest(t, "TICK-2")
	if err != nil {
		t.Fatal(err)
	}
	if res.Account != 0 {
		t.Fatalf("obs on %d, want local", res.Account)
	}
}

func (a *App) leaseObsForTest(t *testing.T, _ string) (Lease, error) {
	t.Helper()
	var l Lease
	err := a.Store.Update(t.Context(), func(st *State) error {
		var err error
		l, err = a.leaseObs(t.Context(), st)
		return err
	})
	return l, err
}

func TestEnsureBoxErrors(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.cloud.boxes[1] = &BoxInfo{Name: "b", State: "error"}
	if _, _, err := r.app.ensureBox(t.Context(), &State{}, 1); err == nil || !strings.Contains(err.Error(), "not usable") {
		t.Fatalf("%v", err)
	}
	r.cloud.down[1] = true
	if _, _, err := r.app.ensureBox(t.Context(), &State{}, 1); err == nil {
		t.Fatal("unreachable account accepted")
	}
}

func TestDownWakesAPausedBoxAndReportsACooldown(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	r.cloud.boxes[1].State = stateSuspended
	r.cloud.boxes[1].CooldownUntil = r.now.Add(time.Minute)
	if err := r.app.Down(t.Context(), "TICK-1", false); err == nil || !strings.Contains(err.Error(), "cooldown") {
		t.Fatalf("%v", err)
	}
	if _, ok := r.state(t).find("TICK-1", kindKC); !ok {
		t.Fatal("lease dropped during a cooldown")
	}
	r.cloud.boxes[1].CooldownUntil = time.Time{}
	if err := r.app.Down(t.Context(), "TICK-1", false); err != nil {
		t.Fatal(err)
	}
	if r.cloud.boxes[1].State != stateRunning && r.cloud.boxes[1].State != stateStopped {
		t.Fatalf("box state %s", r.cloud.boxes[1].State)
	}
	// A box that no longer exists has no containers to remove.
	delete(r.cloud.boxes, 1)
	if err := r.app.wake(t.Context(), Lease{Account: 1, Box: "gone"}); err != nil {
		t.Fatal(err)
	}
	r.cloud.down[1] = true
	if err := r.app.wake(t.Context(), Lease{Account: 1, Box: "gone"}); err == nil {
		t.Fatal("unreachable account accepted")
	}
}

func TestCLIDownAndStatusWithoutLeases(t *testing.T) {
	var out, errb strings.Builder
	env := []string{"KCPOOL_STATE=" + filepath.Join(t.TempDir(), "s.json")}
	if got := cli(t.Context(), []string{"down", "TICK-1"}, env, &out, &errb); got != 0 || !strings.Contains(out.String(), "nothing to remove") {
		t.Fatalf("down: %d %s %s", got, out.String(), errb.String())
	}
	if got := cli(t.Context(), []string{"up", "--bad-flag"}, env, &out, &errb); got != 2 {
		t.Fatalf("bad flag: %d", got)
	}
	if got := cli(t.Context(), []string{"down", "a b"}, env, &out, &errb); got != 1 {
		t.Fatalf("bad id: %d", got)
	}
}

type portsRunOut struct{ left *int }

func (p portsRunOut) Free(int) bool {
	if *p.left <= 0 {
		return false
	}
	*p.left--
	return true
}
func (portsRunOut) Listening(int) bool { return true }

func TestUpReportsWhenNoLocalPortIsFree(t *testing.T) {
	for n := 0; n < 40; n += 1 {
		r := newRig(t, []int{1}, 3, 2)
		left := n
		r.app.Net = portsRunOut{left: &left}
		_, err := r.app.Up(t.Context(), "TICK-1")
		if n == 0 && err == nil {
			t.Fatal("no free port at all must fail")
		}
		if err != nil && !strings.Contains(err.Error(), "no free port") {
			t.Fatalf("n=%d: %v", n, err)
		}
	}
}

func TestDownFailuresAreReported(t *testing.T) {
	for name, tc := range map[string]struct{ failOn string }{
		"stack":     {"nava-tick-1 -f compose.yaml -f compose.remote-infra.yaml down"},
		"keycloak":  {"kc-tick-1 -f compose.yaml -f deploy/compose/dev-remote/kc.override.yaml down"},
		"telemetry": {"nava-obs -f compose.yaml -f deploy/compose/dev-remote/obs.override.yaml --profile operator down"},
	} {
		r := newRig(t, []int{1}, 3, 2)
		if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
			t.Fatal(err)
		}
		r.host.failOn = tc.failOn
		if err := r.app.Down(t.Context(), "TICK-1", false); err == nil {
			t.Fatalf("%s: want an error", name)
		}
	}
	r := newRig(t, []int{1}, 3, 2)
	if err := os.WriteFile(r.app.Store.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.app.Down(t.Context(), "TICK-1", false); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestUpFailuresBeforeTheContainersStart(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.host.syncErr = errors.New("copy failed")
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil || !strings.Contains(err.Error(), "copy failed") {
		t.Fatalf("%v", err)
	}
	r = newRig(t, []int{1}, 3, 2)
	r.host.failOn = "date -u -s"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil || !strings.Contains(err.Error(), "clock") {
		t.Fatalf("%v", err)
	}
	r = newRig(t, []int{1}, 3, 2)
	r.host.failOn = "build keycloak"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil {
		t.Fatal("build failure lost")
	}
	r = newRig(t, []int{1}, 3, 2)
	r.host.failOn = "--build --wait"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil || !strings.Contains(err.Error(), "did not become healthy") {
		t.Fatalf("%v", err)
	}
}

func TestAdapterErrorPaths(t *testing.T) {
	f := forwarder{ib: newInstabox(helperEnv(t)), logDir: filepath.Join(t.TempDir(), "f", "sub"), net: netOps{}}
	if err := os.WriteFile(filepath.Dir(f.logDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.Start(t.Context(), 1, "b", nil, "x"); err == nil {
		t.Fatal("log dir under a file accepted")
	}
	if err := newInstabox(helperEnv(t)).Resume(t.Context(), 3, "b"); err == nil {
		t.Fatal("account without a key accepted")
	}
	if _, err := newBoxWith(t, "KCPOOL_HELPER_FAIL=exec").Run(t.Context(), Cmd{Args: []string{"x"}}); err == nil {
		t.Fatal("failed exec accepted")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := newBoxWith(t, "KCPOOL_HELPER_FAIL=cp").Sync(t.Context(), root, []string{"f"}); err == nil {
		t.Fatal("failed copy accepted")
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeCloud struct {
	mu      sync.Mutex
	boxes   map[int]*BoxInfo
	down    map[int]bool // unreachable accounts
	calls   []string
	created map[int]int
}

func newFakeCloud() *fakeCloud {
	return &fakeCloud{boxes: map[int]*BoxInfo{}, down: map[int]bool{}, created: map[int]int{}}
}

func (f *fakeCloud) Inspect(_ context.Context, a int) (AcctInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("inspect %d", a))
	if f.down[a] {
		return AcctInfo{}, errors.New("unreachable")
	}
	b := f.boxes[a]
	if b != nil {
		c := *b
		b = &c
	}
	return AcctInfo{Reachable: true, Box: b}, nil
}

func (f *fakeCloud) Create(_ context.Context, a int, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("create %d", a))
	f.created[a]++
	f.boxes[a] = &BoxInfo{Name: name, State: stateRunning}
	return nil
}

func (f *fakeCloud) Resume(_ context.Context, a int, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("resume %d", a))
	f.boxes[a].State = stateRunning
	return nil
}

func (f *fakeCloud) Stop(_ context.Context, a int, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("stop %d", a))
	f.boxes[a].State = stateStopped
	return nil
}

func (f *fakeCloud) touched(a int) bool {
	for _, c := range f.calls {
		if strings.HasSuffix(c, fmt.Sprintf(" %d", a)) {
			return true
		}
	}
	return false
}

type fakeMachine struct {
	h       *fakeHost
	account int
}

func (m fakeMachine) Dir() string                                  { return "/x" }
func (m fakeMachine) Sync(context.Context, string, []string) error { return m.h.syncErr }
func (m fakeMachine) Run(_ context.Context, c Cmd) (string, error) {
	m.h.mu.Lock()
	defer m.h.mu.Unlock()
	line := fmt.Sprintf("%d: %s", m.account, strings.Join(c.Args, " "))
	m.h.runs = append(m.h.runs, line)
	m.h.envs = append(m.h.envs, c.Env)
	if m.h.failOn != "" && strings.Contains(line, m.h.failOn) {
		return "boom", errors.New("exit status 1")
	}
	if strings.Contains(line, " ps -aq") {
		return m.h.psOut, nil
	}
	if strings.Contains(line, "docker inspect") {
		return "healthy\n", nil
	}
	return "", nil
}

type fakeHost struct {
	mu      sync.Mutex
	runs    []string
	envs    [][]string // the environment of runs[i]
	psOut   string
	failOn  string
	syncErr error
}

func (h *fakeHost) Machine(account int, _ string) Machine { return fakeMachine{h: h, account: account} }

func (h *fakeHost) ran(sub string) bool {
	for _, r := range h.runs {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

type fakeFwd struct {
	mu      sync.Mutex
	next    int
	alive   map[int]bool
	started [][][2]int
}

func (f *fakeFwd) Start(_ context.Context, _ int, _ string, p [][2]int, _ string) (int, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	pid := 1000 + f.next
	f.alive[pid] = true
	f.started = append(f.started, p)
	return pid, "t" + strconv.Itoa(pid), nil
}
func (f *fakeFwd) Alive(pid int, start string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive[pid] && start == "t"+strconv.Itoa(pid)
}
func (f *fakeFwd) Stop(pid int, start string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if start == "t"+strconv.Itoa(pid) {
		delete(f.alive, pid)
	}
}

type fakeNet struct{}

func (fakeNet) Free(int) bool      { return true }
func (fakeNet) Listening(int) bool { return true }

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }
func (l *lockedBuf) Reset()         { l.mu.Lock(); defer l.mu.Unlock(); l.b.Reset() }

type rig struct {
	app   *App
	cloud *fakeCloud
	host  *fakeHost
	fwd   *fakeFwd
	out   *lockedBuf
	now   *time.Time
}

func newRig(t *testing.T, accounts []int, kcCap, mainCap int) *rig {
	t.Helper()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	r := &rig{cloud: newFakeCloud(), host: &fakeHost{}, fwd: &fakeFwd{alive: map[int]bool{}}, out: &lockedBuf{}, now: &now}
	r.app = &App{
		Store: Store{Path: filepath.Join(t.TempDir(), "leases.json"), Now: time.Now,
			Wait: 30 * time.Second, StaleAfter: time.Minute, Poll: time.Millisecond},
		Set: Settings{KCCap: kcCap, KCCapMain: mainCap, LeaseTTL: 12 * time.Hour}, Accounts: accounts,
		Cloud: r.cloud, Host: r.host, Fwd: r.fwd, Net: fakeNet{}, Root: "/repo", Out: r.out, Now: func() time.Time { return now },
		Sleep: func(context.Context, time.Duration) error { return nil }, Grace: 15 * time.Minute, HealthWait: time.Minute, BoxNamePrefix: "nava-dev-",
	}
	return r
}

func (r *rig) state(t *testing.T) State {
	t.Helper()
	st, err := r.app.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestOneTaskLandsOnAccountOneAndLeavesTheOthersAlone(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 3, 2)
	res, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.KC.Account != 1 || res.Obs.Account != 1 {
		t.Fatalf("kc on %d, obs on %d, want both on 1", res.KC.Account, res.Obs.Account)
	}
	if r.cloud.touched(2) || r.cloud.touched(3) {
		t.Fatalf("accounts 2 and 3 were contacted: %v", r.cloud.calls)
	}
	if r.cloud.created[1] != 1 {
		t.Fatalf("created %d boxes on account 1, want 1", r.cloud.created[1])
	}
	if res.KC.HTTPPort != 18081 || res.Obs.HTTPPort != 5080 || res.Obs.MgmtPort != 9091 {
		t.Fatalf("ports kc %d obs %d/%d", res.KC.HTTPPort, res.Obs.HTTPPort, res.Obs.MgmtPort)
	}
	if !r.host.ran("0: docker compose -p nava-tick-1 -f compose.yaml -f compose.remote-infra.yaml up -d --build --wait") {
		t.Fatalf("local stack not started: %v", r.host.runs)
	}
	if !r.host.ran("1: sudo -n date -u -s @") {
		t.Fatalf("box clock not set: %v", r.host.runs)
	}
	if len(r.fwd.started) != 2 {
		t.Fatalf("forwards started: %v, want obs and kc", r.fwd.started)
	}
}

func TestSecondTaskSpillsToAccountTwoWhileTelemetryStaysOnOne(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 3, 1)
	a, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.app.Up(t.Context(), "TICK-2")
	if err != nil {
		t.Fatal(err)
	}
	if a.KC.Account != 1 || b.KC.Account != 2 || b.Obs.Account != 1 {
		t.Fatalf("kc %d and %d, obs %d; want 1, 2, 1", a.KC.Account, b.KC.Account, b.Obs.Account)
	}
	if a.KC.HTTPPort == b.KC.HTTPPort || a.KC.CorePort == b.KC.CorePort || a.KC.Project == b.KC.Project {
		t.Fatalf("two tasks share a port or project: %+v %+v", a.KC, b.KC)
	}
	if r.cloud.touched(3) {
		t.Fatal("account 3 was contacted")
	}
	st := r.state(t)
	if got := st.onAccount(1, kindObs); got != 1 {
		t.Fatalf("obs leases on account 1: %d, want 1 (shared)", got)
	}
}

// nava-onboard publishes the operator web app's port (ADR-016 D11), so each
// task has its own, and its Keycloak imports the realm with it.
func TestEachTaskHasItsOwnOperatorPort(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 3, 1)
	ports := map[string]bool{}
	for _, task := range []string{"TICK-1", "TICK-2"} {
		res, err := r.app.Up(t.Context(), task)
		if err != nil {
			t.Fatal(err)
		}
		want := "NAVA_OPERATOR_PORT=" + strconv.Itoa(res.KC.OperatorPort)
		ports[want] = true
		for _, p := range []int{res.KC.HTTPPort, res.KC.MgmtPort, res.KC.CorePort, res.Obs.HTTPPort, res.Obs.MgmtPort} {
			if res.KC.OperatorPort == p {
				t.Errorf("%s: operator port %d is also another service's", task, p)
			}
		}
		for _, project := range []string{res.KC.Project, stackProject(task)} {
			found := false
			for i, run := range r.host.runs {
				if strings.Contains(run, "-p "+project+" ") && strings.Contains(run, " up -d") {
					found = true
					if !slices.Contains(r.host.envs[i], want) {
						t.Errorf("%s: %s is started without %s: %v", task, project, want, r.host.envs[i])
					}
				}
			}
			if !found {
				t.Fatalf("control: no up command for %s", project)
			}
		}
	}
	if len(ports) != 2 {
		t.Errorf("the two tasks share an operator port: %v", ports)
	}
}

func TestFullAccountsFallBackToLocalDocker(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 0, 0)
	res, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.KC.Account != 0 {
		t.Fatalf("kc on %d, want local", res.KC.Account)
	}
	if res.Obs.Account != 1 {
		t.Fatalf("obs on %d: telemetry does not depend on the Keycloak cap", res.Obs.Account)
	}
	if res.KC.BoxHTTPPort != res.KC.HTTPPort {
		t.Fatalf("local ports differ: %+v", res.KC)
	}
	if !r.host.ran("0: docker compose -p kc-tick-1 -f compose.yaml -f deploy/compose/dev-remote/kc.override.yaml up -d --no-deps keycloak kc-postgres") {
		t.Fatalf("local keycloak not started: %v", r.host.runs)
	}
}

func TestUnavailableMainBoxSendsTelemetryAndKeycloakElsewhere(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 3, 2)
	r.cloud.down[1] = true
	res, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Obs.Account != 0 || res.KC.Account != 2 {
		t.Fatalf("obs on %d, kc on %d; want obs local, kc on 2", res.Obs.Account, res.KC.Account)
	}
}

func TestCooldownAndPausedBoxes(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	cool := AcctInfo{Reachable: true, Box: &BoxInfo{State: stateSuspended, CooldownUntil: now.Add(time.Minute)}}
	paused := AcctInfo{Reachable: true, Box: &BoxInfo{State: stateSuspended}}
	broken := AcctInfo{Reachable: true, Box: &BoxInfo{State: "error"}}
	for name, tc := range map[string]struct {
		in   AcctInfo
		want bool
	}{"cooldown": {cool, false}, "paused": {paused, true}, "error": {broken, false}, "unreachable": {AcctInfo{}, false}, "none": {AcctInfo{Reachable: true}, true}} {
		if got := tc.in.Usable(now); got != tc.want {
			t.Errorf("%s: usable %v, want %v", name, got, tc.want)
		}
	}
}

func TestExistingBoxIsReusedAndNeverCreatedOrStopped(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.cloud.boxes[1] = &BoxInfo{Name: "someone-elses", State: stateSuspended}
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	if r.cloud.created[1] != 0 || r.cloud.boxes[1].State != stateRunning {
		t.Fatalf("box must be resumed, not created: created %d state %s", r.cloud.created[1], r.cloud.boxes[1].State)
	}
	if err := r.app.Down(t.Context(), "TICK-1", false); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.cloud.calls, "stop 1") {
		t.Fatal("stopped a box this tool did not create")
	}
	if got := r.state(t); len(got.Leases) != 0 {
		t.Fatalf("leases left: %+v", got.Leases)
	}
}

func TestDownOnOneTaskLeavesTheOthersAndStopsACreatedBoxLast(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	for _, id := range []string{"TICK-1", "TICK-2"} {
		if _, err := r.app.Up(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.app.Down(t.Context(), "TICK-1", false); err != nil {
		t.Fatal(err)
	}
	st := r.state(t)
	if _, ok := st.find("TICK-2", kindKC); !ok {
		t.Fatal("TICK-2's lease was removed")
	}
	if _, ok := st.find(holderObs, kindObs); !ok {
		t.Fatal("shared telemetry removed while a task still runs")
	}
	if r.host.ran("kc-tick-2 -f compose.yaml -f deploy/compose/dev-remote/kc.override.yaml down") {
		t.Fatal("down touched another task's project")
	}
	if slices.Contains(r.cloud.calls, "stop 1") {
		t.Fatal("box stopped while a lease remains")
	}
	if err := r.app.Down(t.Context(), "TICK-2", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.cloud.calls, "stop 1") || len(r.state(t).Leases) != 0 {
		t.Fatalf("last down must release the telemetry and stop the box: %v / %+v", r.cloud.calls, r.state(t).Leases)
	}
	if !r.host.ran("nava-tick-2 -f compose.yaml -f compose.remote-infra.yaml down -v") {
		t.Fatal("-purge must remove the stack's volumes")
	}
}

func TestDownUnknownTaskIsANoop(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	if err := r.app.Down(t.Context(), "TICK-9", false); err != nil {
		t.Fatal(err)
	}
	if len(r.host.runs) != 0 {
		t.Fatalf("ran %v", r.host.runs)
	}
}

func TestDownKeepsTheLeaseWhenTeardownFails(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	r.host.failOn = "kc-tick-1 -f compose.yaml -f deploy/compose/dev-remote/kc.override.yaml down"
	if err := r.app.Down(t.Context(), "TICK-1", false); err == nil {
		t.Fatal("want an error")
	}
	if _, ok := r.state(t).find("TICK-1", kindKC); !ok {
		t.Fatal("lease dropped although its containers may remain")
	}
}

func TestUpIsIdempotentAndRestartsADeadForward(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	first, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	r.fwd.Stop(first.KC.ForwardPID, first.KC.ForwardStart)
	second, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	if second.KC.HTTPPort != first.KC.HTTPPort || len(r.state(t).Leases) != 2 {
		t.Fatalf("second up changed the placement: %+v / %+v", first.KC, second.KC)
	}
	if second.KC.ForwardPID == first.KC.ForwardPID || !r.fwd.Alive(second.KC.ForwardPID, second.KC.ForwardStart) {
		t.Fatal("dead forward not restarted")
	}
	if r.cloud.created[1] != 1 {
		t.Fatal("created a second box")
	}
}

func TestFailedUpReleasesItsFreshLease(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.host.failOn = "keycloak kc-postgres"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil {
		t.Fatal("want an error")
	}
	st := r.state(t)
	if _, ok := st.find("TICK-1", kindKC); ok {
		t.Fatal("failed lease kept")
	}
	if _, ok := st.find(holderObs, kindObs); !ok {
		t.Fatal("telemetry that came up was released")
	}
}

func TestFailedObsReleasesTheKeycloakLeaseItPlacedToo(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.host.failOn = "--profile operator up"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil {
		t.Fatal("want an error")
	}
	if st := r.state(t); len(st.Leases) != 0 {
		t.Fatalf("leases left behind: %+v", st.Leases)
	}
}

func TestReclaimsStaleLeases(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.app.Store.Update(t.Context(), func(st *State) error { //nolint:errcheck // test setup
		old := r.now.Add(-13 * time.Hour)
		gone := r.now.Add(-time.Hour)
		st.Leases = []Lease{
			{Holder: "OLD", Kind: kindKC, Project: "kc-old", HTTPPort: 18081, MgmtPort: 19000, Created: old},
			{Holder: "GONE", Kind: kindKC, Project: "kc-gone", HTTPPort: 18082, MgmtPort: 19001, Created: gone},
			{Holder: "NEW", Kind: kindKC, Project: "kc-new", HTTPPort: 18083, MgmtPort: 19002, Created: *r.now},
		}
		return nil
	})
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	st := r.state(t)
	for _, h := range []string{"OLD", "GONE"} {
		if _, ok := st.find(h, kindKC); ok {
			t.Errorf("%s not reclaimed", h)
		}
	}
	if _, ok := st.find("NEW", kindKC); !ok {
		t.Error("a lease inside the grace period was reclaimed")
	}
}

func TestInvalidTaskIDs(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	for _, id := range []string{"", "obs", "a b", "../x", "-x", strings.Repeat("a", 41)} {
		if _, err := r.app.Up(t.Context(), id); err == nil {
			t.Errorf("up %q accepted", id)
		}
		if err := r.app.Down(t.Context(), id, false); err == nil {
			t.Errorf("down %q accepted", id)
		}
	}
	if !validTask("TICK-1256") || slug("TICK_1.A") != "tick-1-a" {
		t.Fatal("valid id rejected or slug wrong")
	}
}

func TestConcurrentUpsGetDifferentSlotsAndPorts(t *testing.T) {
	r := newRig(t, []int{1, 2, 3}, 3, 1)
	var wg sync.WaitGroup
	results := make([]Result, 3)
	errs := make([]error, 3)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = r.app.Up(t.Context(), fmt.Sprintf("TICK-%d", i+1))
		}()
	}
	wg.Wait()
	seen := map[int]bool{}
	for i, res := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		for _, p := range []int{res.KC.HTTPPort, res.KC.MgmtPort, res.KC.CorePort, res.KC.OperatorPort} {
			if seen[p] {
				t.Fatalf("port %d handed out twice", p)
			}
			seen[p] = true
		}
	}
	st := r.state(t)
	if got := st.onAccount(1, kindKC); got > 1 {
		t.Fatalf("account 1 holds %d Keycloaks with a cap of 1", got)
	}
}

func TestStatus(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	if err := r.app.Status(t.Context()); err != nil || !strings.Contains(r.out.String(), "no leases") {
		t.Fatalf("%v %q", err, r.out.String())
	}
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	r.out.Reset()
	if err := r.app.Status(t.Context()); err != nil || !strings.Contains(r.out.String(), "TICK-1") {
		t.Fatalf("%v %q", err, r.out.String())
	}
}

func TestUpResumesTheBoxOfAnExistingLease(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	r.cloud.boxes[1].State = stateSuspended
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	if r.cloud.boxes[1].State != stateRunning || !slices.Contains(r.cloud.calls, "resume 1") {
		t.Fatalf("paused box not resumed: %v", r.cloud.calls)
	}
	if len(r.fwd.started) != 4 {
		t.Fatalf("forwards of a resumed box must be started again: %d starts", len(r.fwd.started))
	}
	r.cloud.boxes[1].State = stateSuspended
	r.cloud.boxes[1].CooldownUntil = r.now.Add(time.Minute)
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil || !strings.Contains(err.Error(), "cooldown") {
		t.Fatalf("a box in cooldown must say so: %v", err)
	}
}

func TestForwardWithAReusedPidIsNotTouchedAndIsRestarted(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	first, err := r.app.Up(t.Context(), "TICK-1")
	if err != nil {
		t.Fatal(err)
	}
	// The lease's pid now belongs to another process (other start time).
	if err := r.app.Store.Update(t.Context(), func(st *State) error {
		for i := range st.Leases {
			st.Leases[i].ForwardStart = "someone else"
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	if !r.fwd.Alive(first.KC.ForwardPID, first.KC.ForwardStart) {
		t.Fatal("stopped a process that only shares the pid")
	}
	if len(r.fwd.started) != 4 {
		t.Fatalf("forwards not restarted: %d starts", len(r.fwd.started))
	}
}

func TestReclaimTearsDownALiveLeaseBeforeDroppingIt(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	old := r.now.Add(-13 * time.Hour)
	seed := func() {
		_ = r.app.Store.Update(t.Context(), func(st *State) error {
			st.Leases = []Lease{{Holder: "OLD", Kind: kindKC, Project: "kc-old", HTTPPort: 18081, MgmtPort: 19000, Created: old}}
			return nil
		})
	}
	seed()
	r.host.psOut = "abc" // containers still there
	r.host.failOn = "kc-old"
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.state(t).find("OLD", kindKC); !ok {
		t.Fatal("lease dropped although its teardown failed")
	}
	r.host.failOn = ""
	if _, err := r.app.Up(t.Context(), "TICK-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.state(t).find("OLD", kindKC); ok || !r.host.ran("-p kc-old -f compose.yaml -f deploy/compose/dev-remote/kc.override.yaml down -v") {
		t.Fatalf("stale lease not torn down and dropped: %v", r.host.runs)
	}
}

func TestFailedUpTearsDownWhatItStarted(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.host.failOn = "docker inspect" // never healthy
	r.app.HealthWait = 0
	if _, err := r.app.Up(t.Context(), "TICK-1"); err == nil {
		t.Fatal("want an error")
	}
	if !r.host.ran("-p nava-obs -f compose.yaml -f deploy/compose/dev-remote/obs.override.yaml --profile operator down") {
		t.Fatalf("containers left running: %v", r.host.runs)
	}
}

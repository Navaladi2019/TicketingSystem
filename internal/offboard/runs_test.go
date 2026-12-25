package offboard_test

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/offboard"
)

func tenantA() uuid.UUID { return uuid.MustParse("0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90") }
func tenantB() uuid.UUID { return uuid.MustParse("7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f") }

func idA(rest string) string { return offboard.WorkflowIDPrefix(tenantA()) + rest }

// fakeClock moves only when the code under test sleeps. wake, when set, says
// how long a sleep really lasts.
type fakeClock struct {
	now    time.Time
	sleeps []time.Duration
	wake   func(d time.Duration) time.Duration
	err    error
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.sleeps = append(c.sleeps, d)
	if c.err != nil {
		return c.err
	}
	if c.wake != nil {
		d = c.wake(d)
	}
	c.now = c.now.Add(d)
	return nil
}

// fakeRuns is a Temporal with one open run per id. onList runs before each
// list, with its number from 1.
type fakeRuns struct {
	clock      *fakeClock
	open       map[string]bool
	onList     func(n int)
	lists      []time.Time
	terminated []string
	reasons    []string
	listErr    error
	termErr    error
	sticky     bool // a terminated run stays listed
}

func newRuns(c *fakeClock, ids ...string) *fakeRuns {
	r := &fakeRuns{clock: c, open: map[string]bool{}}
	for _, id := range ids {
		r.open[id] = true
	}
	return r
}

func (r *fakeRuns) ListOpen(_ context.Context, tenant uuid.UUID) ([]string, error) {
	r.lists = append(r.lists, r.clock.now)
	if r.onList != nil {
		r.onList(len(r.lists))
	}
	if r.listErr != nil {
		return nil, r.listErr
	}
	var out []string
	for id := range r.open {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

func (r *fakeRuns) Terminate(_ context.Context, tenant uuid.UUID, id, reason string) error {
	if err := offboard.CheckWorkflowID(tenant, id); err != nil {
		return err
	}
	if r.termErr != nil {
		return r.termErr
	}
	r.terminated, r.reasons = append(r.terminated, id), append(r.reasons, reason)
	if !r.sticky {
		delete(r.open, id) // a missing id is success, as on the port
	}
	return nil
}

// fakeRefs is workflow_ref. Nothing closes a row when its run is terminated, so
// the ids stay, as they do in the real table.
type fakeRefs struct {
	ids []string
	err error
}

func (r fakeRefs) OpenWorkflowIDs(context.Context, uuid.UUID) ([]string, error) { return r.ids, r.err }

// requireQuietEnd fails unless the last two lists are at least 5 s apart.
func requireQuietEnd(t *testing.T, r *fakeRuns) {
	t.Helper()
	n := len(r.lists)
	if n < 2 {
		t.Fatalf("%d lists, want at least 2", n)
	}
	first := r.lists[n-1]
	for _, at := range r.lists[:n-1] {
		if r.lists[n-1].Sub(at) >= 5*time.Second {
			first = at
		}
	}
	if first.Equal(r.lists[n-1]) {
		t.Errorf("no earlier list at least 5 s before the last: %v", r.lists)
	}
}

func TestEndAllRunsEndsEveryListedRun(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock, idA("held"), idA("timer"))
	ended, last, err := offboard.EndAllRuns(context.Background(), runs, fakeRefs{}, tenantA(), clock)
	if err != nil {
		t.Fatal(err)
	}
	if ended != 2 || len(runs.open) != 0 {
		t.Fatalf("ended = %d, still open %v; want 2 and none", ended, runs.open)
	}
	if want := []string{idA("held"), idA("timer")}; !slices.Equal(runs.terminated, want) {
		t.Errorf("terminated %v, want %v", runs.terminated, want)
	}
	if !slices.Equal(runs.reasons, []string{"offboarding", "offboarding"}) {
		t.Errorf("reasons = %v, want offboarding", runs.reasons)
	}
	if !last.Equal(runs.lists[0]) {
		t.Errorf("lastTerminate = %v, want the time of the last Terminate %v", last, runs.lists[0])
	}
	requireQuietEnd(t, runs)
}

func TestEndAllRunsWithNothingOpenStillListsTwice(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock)
	ended, last, err := offboard.EndAllRuns(context.Background(), runs, fakeRefs{}, tenantA(), clock)
	if err != nil || ended != 0 || !last.IsZero() {
		t.Fatalf("got %d, %v, %v; want 0, the zero time, nil", ended, last, err)
	}
	if len(runs.lists) != 2 {
		t.Errorf("%d lists, want 2", len(runs.lists))
	}
	requireQuietEnd(t, runs)
}

// A run that a list missed (a child, a continue-as-new, a list store that
// lags) shows up in the second list: it is ended and the wait starts again.
func TestEndAllRunsCatchesARunBetweenTwoLists(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock, idA("first"))
	runs.onList = func(n int) {
		if n == 3 { // after one empty list
			runs.open[idA("late")] = true
		}
	}
	ended, last, err := offboard.EndAllRuns(context.Background(), runs, fakeRefs{}, tenantA(), clock)
	if err != nil || ended != 2 || len(runs.open) != 0 {
		t.Fatalf("ended = %d, open = %v, err = %v; want 2, none, nil", ended, runs.open, err)
	}
	if len(runs.lists) < 3 || !last.Equal(runs.lists[2]) {
		t.Errorf("lastTerminate = %v, want the late run's %v", last, runs.lists[2])
	}
	if got := runs.lists[len(runs.lists)-1].Sub(last); got < 5*time.Second {
		t.Errorf("stopped %v after the late run, want at least 5 s", got)
	}
}

func TestEndAllRunsTwoEmptyListsTooCloseDoNotStop(t *testing.T) {
	clock := newClock()
	clock.wake = func(time.Duration) time.Duration { return 2 * time.Second } // every sleep ends early
	runs := newRuns(clock)
	if _, _, err := offboard.EndAllRuns(context.Background(), runs, fakeRefs{}, tenantA(), clock); err != nil {
		t.Fatal(err)
	}
	// Lists at 0, 2 and 4 s are too close to the first; the one at 6 s is not.
	if len(runs.lists) != 4 {
		t.Errorf("%d lists at %v, want 4", len(runs.lists), runs.lists)
	}
	requireQuietEnd(t, runs)
}

// workflow_ref names a run the list does not show: it is ended too. Its row
// stays open (only the workflow itself closes it), and must not hold the loop.
func TestEndAllRunsEndsRunsOnlyWorkflowRefNames(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock, idA("listed"))
	refs := fakeRefs{ids: []string{idA("listed"), idA("unlisted")}}
	ended, last, err := offboard.EndAllRuns(context.Background(), runs, refs, tenantA(), clock)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{idA("listed"), idA("unlisted")}; !slices.Equal(runs.terminated, want) {
		t.Errorf("terminated %v, want %v, each once", runs.terminated, want)
	}
	if ended != 1 {
		t.Errorf("ended = %d, want 1: only a listed run is known to have been open", ended)
	}
	if last.IsZero() {
		t.Error("lastTerminate is zero")
	}
	requireQuietEnd(t, runs)
}

// The list store lags, so a run just ended may be listed again: it is
// terminated again and counted once.
func TestEndAllRunsCountsALaggingRunOnce(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock, idA("slow"))
	runs.sticky = true
	runs.onList = func(n int) {
		if n == 3 {
			delete(runs.open, idA("slow"))
		}
	}
	ended, _, err := offboard.EndAllRuns(context.Background(), runs, fakeRefs{}, tenantA(), clock)
	if err != nil || ended != 1 || len(runs.terminated) != 2 {
		t.Errorf("ended = %d, terminated %v, err = %v; want 1, twice, nil", ended, runs.terminated, err)
	}
	if len(clock.sleeps) == 0 || clock.sleeps[0] <= 0 {
		t.Errorf("sleeps = %v: the loop must not spin on a lagging list", clock.sleeps)
	}
}

func TestEndAllRunsTwiceEndsNothingTheSecondTime(t *testing.T) {
	clock := newClock()
	runs := newRuns(clock, idA("one"), idA("two"))
	refs := fakeRefs{ids: []string{idA("one")}}
	if ended, _, err := offboard.EndAllRuns(context.Background(), runs, refs, tenantA(), clock); err != nil || ended != 2 {
		t.Fatalf("first: ended = %d, err = %v; want 2, nil", ended, err)
	}
	if ended, _, err := offboard.EndAllRuns(context.Background(), runs, refs, tenantA(), clock); err != nil || ended != 0 {
		t.Errorf("second: ended = %d, err = %v; want 0, nil", ended, err)
	}
}

// Another tenant's id, from either source, stops the job before any run ends.
func TestEndAllRunsRefusesAForeignID(t *testing.T) {
	for name, id := range map[string]string{
		"other tenant":  offboard.WorkflowIDPrefix(tenantB()) + "x",
		"longer tenant": "t:" + tenantA().String() + "x:1",
		"no prefix":     "temporal-sys-scheduler:nightly",
		"empty":         "",
	} {
		for source, build := range map[string]func(*fakeClock) (*fakeRuns, fakeRefs){
			"list":         func(c *fakeClock) (*fakeRuns, fakeRefs) { return newRuns(c, idA("a"), id), fakeRefs{} },
			"workflow_ref": func(c *fakeClock) (*fakeRuns, fakeRefs) { return newRuns(c, idA("a")), fakeRefs{ids: []string{id}} },
		} {
			t.Run(name+" from "+source, func(t *testing.T) {
				clock := newClock()
				runs, refs := build(clock)
				_, _, err := offboard.EndAllRuns(context.Background(), runs, refs, tenantA(), clock)
				if !errors.Is(err, offboard.ErrForeignWorkflowID) {
					t.Errorf("err = %v, want ErrForeignWorkflowID", err)
				}
				if len(runs.terminated) != 0 {
					t.Errorf("terminated %v before refusing", runs.terminated)
				}
			})
		}
	}
}

func TestEndAllRunsStopsOnAnError(t *testing.T) {
	boom := errors.New("boom")
	for name, set := range map[string]func(*fakeClock, *fakeRuns, *fakeRefs){
		"list":         func(_ *fakeClock, r *fakeRuns, _ *fakeRefs) { r.listErr = boom },
		"workflow_ref": func(_ *fakeClock, _ *fakeRuns, r *fakeRefs) { r.err = boom },
		"terminate":    func(_ *fakeClock, r *fakeRuns, _ *fakeRefs) { r.termErr = boom },
		"sleep":        func(c *fakeClock, _ *fakeRuns, _ *fakeRefs) { c.err = boom },
	} {
		t.Run(name, func(t *testing.T) {
			clock := newClock()
			runs, refs := newRuns(clock, idA("a")), fakeRefs{}
			set(clock, runs, &refs)
			ended, last, err := offboard.EndAllRuns(context.Background(), runs, refs, tenantA(), clock)
			if !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
			// What was done before the error is still reported.
			if want := len(runs.terminated); ended != want || last.IsZero() != (want == 0) {
				t.Errorf("ended = %d, lastTerminate = %v after %d terminates", ended, last, want)
			}
		})
	}
	clock := newClock()
	if _, _, err := offboard.EndAllRuns(context.Background(), newRuns(clock), fakeRefs{}, uuid.Nil, clock); err == nil {
		t.Error("the nil tenant was accepted")
	}
}

func TestSystemClock(t *testing.T) {
	var c offboard.SystemClock
	before := time.Now()
	if err := c.Sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := c.Now().Sub(before); got < time.Millisecond {
		t.Errorf("slept %v, want at least 1ms", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled sleep: %v, want context.Canceled", err)
	}
}

// The core reaches Temporal only through TenantRuns (PLAN-022 C1).
func TestCoreDoesNotImportTemporal(t *testing.T) {
	out, err := exec.CommandContext(context.Background(), "go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for dep := range strings.FieldsSeq(string(out)) {
		if strings.HasPrefix(dep, "go.temporal.io/") {
			t.Errorf("internal/offboard depends on %s", dep)
		}
	}
}

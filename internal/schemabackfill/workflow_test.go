package schemabackfill

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// The workflow's branches, on the SDK test environment with stubbed
// activities: every step that reports a stop ends the run cleanly, a
// non-retryable ErrTypeNoJob ends it with that error (it never loops), and a
// plain activity error is retried.

// stubs are the seven activities' stand-ins and how often each ran. admit
// is what each Slot call does, the last one repeating: Admitted holds the
// slot (Admitted then reports it) until the workflow cancels it, Ended ends
// the job, neither leaves it pending.
type stubs struct {
	admit   []AdmitResult // one per Slot call; the last one repeats
	barrier error
	fill    FillResult
	fillErr error
	pages   []PageResult
	pageErr []error // per call, before pages; nil: no error
	end     EndResult
	endErr  error
	r6Err   error
	calls   map[string]int
	elapsed time.Duration // test time the run took
	held    atomic.Bool   // a Slot holds the slot
	cancels atomic.Int32  // Slots that ended by the workflow's cancel
	mu      sync.Mutex    // calls: Slot runs alongside the other stubs
	onR6    func()        // runs at the R6 check
	slotErr error         // every Slot call's error, before admit
	admErr  error         // every Admitted call's error
}

// released is how many held Slots the workflow cancelled. The test
// environment resolves a cancelled activity at once, without
// WaitForCancellation, and the Slot itself stops on its next heartbeat, so
// it waits up to 5 s for one.
func (s *stubs) released() int32 {
	for deadline := time.Now().Add(5 * time.Second); s.cancels.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	return s.cancels.Load()
}

// inc counts a call to name and returns the count before it.
func (s *stubs) inc(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.calls[name]
	s.calls[name]++
	return n
}

func noJobErr() error {
	return temporal.NewNonRetryableApplicationError("schema backfill: stub", ErrTypeNoJob, nil)
}

func (s *stubs) register(env *testsuite.TestWorkflowEnvironment) {
	s.calls = map[string]int{}
	reg := func(name string, fn any) {
		env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
	reg(SlotActivity, func(ctx context.Context) (SlotResult, error) {
		n := s.inc(SlotActivity)
		if s.slotErr != nil {
			return SlotResult{}, s.slotErr
		}
		if n >= len(s.admit) {
			n = len(s.admit) - 1
		}
		if n < 0 {
			return SlotResult{}, noJobErr()
		}
		switch a := s.admit[n]; {
		case a.Ended != nil:
			return SlotResult{Ended: a.Ended}, nil
		case a.Admitted != nil:
			s.held.Store(true)
			for ctx.Err() == nil {
				activity.RecordHeartbeat(ctx)
				time.Sleep(20 * time.Millisecond)
			}
			s.cancels.Add(1)
			return SlotResult{}, ctx.Err()
		}
		return SlotResult{}, nil
	})
	reg(AdmittedActivity, func(context.Context) (AdmittedResult, error) {
		s.inc(AdmittedActivity)
		if s.admErr != nil {
			return AdmittedResult{}, s.admErr
		}
		if s.held.Load() {
			d := uuid.New()
			return AdmittedResult{Admitted: &d}, nil
		}
		return AdmittedResult{}, nil
	})
	reg(BarrierActivity, func(context.Context) error { s.inc(BarrierActivity); return s.barrier })
	reg(FillActivity, func(context.Context) (FillResult, error) { s.inc(FillActivity); return s.fill, s.fillErr })
	reg(PageActivity, func(_ context.Context, _ Cursor) (PageResult, error) {
		n := s.inc(PageActivity)
		if n < len(s.pageErr) && s.pageErr[n] != nil {
			return PageResult{}, s.pageErr[n]
		}
		k := n - len(s.pageErr)
		if k < 0 || k >= len(s.pages) {
			return PageResult{}, nil
		}
		return s.pages[k], nil
	})
	reg(EndActivity, func(context.Context) (EndResult, error) { s.inc(EndActivity); return s.end, s.endErr })
	reg(R6Activity, func(context.Context) error {
		s.inc(R6Activity)
		if s.onR6 != nil {
			s.onR6()
		}
		return s.r6Err
	})
}

// runStubbed runs the workflow for a job with s and the given input
// payload, records the test time it took in s.elapsed, and returns the run's
// error.
func runStubbed(t *testing.T, s *stubs, w *Workflow, id string, payload json.RawMessage) error {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: id})
	s.register(env)
	if w == nil {
		w = &Workflow{}
	}
	if w.SlotHeartbeat == 0 {
		w.SlotHeartbeat = time.Second
	}
	w.Register(env)
	start := env.Now()
	env.ExecuteWorkflow(WorkflowType, outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: payload})
	s.elapsed = env.Now().Sub(start)
	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not complete")
	}
	return env.GetWorkflowError()
}

func stubJob() (Job, string, json.RawMessage) {
	j := Job{Tenant: uuid.New(), Definition: uuid.New(), Version: 2}
	return j, WorkflowID(j), json.RawMessage(`{"entity_definition_id":"` + j.Definition.String() + `"}`)
}

func isNoJob(err error) bool {
	var app *temporal.ApplicationError
	return errors.As(err, &app) && app.Type() == ErrTypeNoJob
}

func TestWorkflowRefusesAnIDOrPayloadThatIsNotAJob(t *testing.T) {
	j, id, _ := stubJob()
	s := &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}}
	if err := runStubbed(t, s, nil, "t:"+j.Tenant.String()+":schema.backfill:x:2", nil); !isNoJob(err) || s.calls[SlotActivity] != 0 {
		t.Errorf("bad id: %v after %d admissions; want ErrTypeNoJob before any activity", err, s.calls[SlotActivity])
	}
	s = &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}}
	other := json.RawMessage(`{"entity_definition_id":"` + uuid.NewString() + `"}`)
	if err := runStubbed(t, s, nil, id, other); !isNoJob(err) || s.calls[SlotActivity] != 0 {
		t.Errorf("payload of another definition: %v after %d admissions; want ErrTypeNoJob before any activity", err, s.calls[SlotActivity])
	}
}

// Admission: a missing row stops the run with ErrTypeNoJob; a busy tenant
// waits 10 s, 20 s, 40 s, 60 s, ... between asks; an ended job completes.
func TestWorkflowAdmission(t *testing.T) {
	j, id, payload := stubJob()
	s := &stubs{}
	if err := runStubbed(t, s, nil, id, payload); !isNoJob(err) || s.calls[SlotActivity] != 1 || s.calls[BarrierActivity] != 0 {
		t.Errorf("no row: %v, %v; want ErrTypeNoJob after one admission", err, s.calls)
	}

	busy := AdmitResult{}
	s = &stubs{admit: []AdmitResult{busy, busy, busy, busy, busy, {Admitted: &j.Definition}}, fill: FillResult{Ended: &j.Definition}}
	err := runStubbed(t, s, nil, id, payload)
	if err != nil || s.calls[SlotActivity] != 6 || s.calls[FillActivity] != 1 || s.calls[PageActivity] != 0 {
		t.Fatalf("busy tenant: %v, %v; want six admissions, a fill that ends, no page", err, s.calls)
	}
	// Five waits, backing off to the cap: 10 + 20 + 40 + 60 + 60 s.
	if want := 190 * time.Second; s.elapsed < want || s.elapsed > want+time.Minute {
		t.Errorf("busy tenant waited %v, want about %v", s.elapsed, want)
	}

	s = &stubs{admit: []AdmitResult{{Ended: &j.Definition}}}
	if err := runStubbed(t, s, nil, id, payload); err != nil || s.calls[BarrierActivity] != 0 {
		t.Errorf("ended at admission: %v, %v; want a clean end with no barrier", err, s.calls)
	}
}

// Every later step's ErrTypeNoJob ends the run with it, and nothing after
// that step runs.
func TestWorkflowStopsOnANonRetryableStep(t *testing.T) {
	j, id, payload := stubJob()
	admitted := []AdmitResult{{Admitted: &j.Definition}}
	for name, s := range map[string]*stubs{
		BarrierActivity: {admit: admitted, barrier: noJobErr()},
		FillActivity:    {admit: admitted, fillErr: noJobErr()},
		PageActivity:    {admit: admitted, pageErr: []error{noJobErr()}},
		EndActivity:     {admit: admitted, endErr: noJobErr()},
		R6Activity:      {admit: admitted, end: EndResult{FailedRecords: &j.Definition}, r6Err: noJobErr()},
	} {
		t.Run(name, func(t *testing.T) {
			err := runStubbed(t, s, &Workflow{R6After: time.Hour}, id, payload)
			if !isNoJob(err) || s.calls[name] != 1 {
				t.Errorf("%s: %v, %v; want ErrTypeNoJob after one call", name, err, s.calls)
			}
		})
	}
}

// A page's plain error is retried; a page that finds the job superseded
// ends the run before End; an empty queue goes to End, and a done job ends
// with no R6 check.
func TestWorkflowPages(t *testing.T) {
	j, id, payload := stubJob()
	admitted := []AdmitResult{{Admitted: &j.Definition}}
	a, b := uuid.New(), uuid.New()

	s := &stubs{admit: admitted, pageErr: []error{errors.New("transient")}, pages: []PageResult{{Next: &a}, {Next: &b}, {}}}
	if err := runStubbed(t, s, nil, id, payload); err != nil || s.calls[PageActivity] != 4 || s.calls[EndActivity] != 1 || s.calls[R6Activity] != 0 {
		t.Errorf("retried page: %v, %v; want 1 failed + 3 pages, End, no R6", err, s.calls)
	}

	s = &stubs{admit: admitted, pages: []PageResult{{Next: &a}, {Ended: &j.Definition}}}
	if err := runStubbed(t, s, nil, id, payload); err != nil || s.calls[EndActivity] != 0 {
		t.Errorf("superseded mid-run: %v, %v; want a clean end with no End", err, s.calls)
	}
}

// failed_records: the run waits R6After, then runs the R6 check once.
func TestWorkflowR6AfterFailedRecords(t *testing.T) {
	j, id, payload := stubJob()
	s := &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}, end: EndResult{FailedRecords: &j.Definition}}
	err := runStubbed(t, s, &Workflow{R6After: 3 * time.Hour}, id, payload)
	if err != nil || s.calls[R6Activity] != 1 {
		t.Fatalf("failed_records: %v, %v; want one R6 check", err, s.calls)
	}
	if s.elapsed < 3*time.Hour {
		t.Errorf("the R6 check ran after %v, want after the 3 h window", s.elapsed)
	}

	// The default window is a week.
	if (&Workflow{}).r6After() != DefaultR6After || (&Workflow{}).admitWait() != DefaultAdmitWait ||
		(&Workflow{}).admitWaitMax() != DefaultAdmitWaitMax || (&Workflow{}).admittedPoll() != DefaultAdmittedPoll ||
		(&Workflow{}).slotHeartbeat() != DefaultSlotHeartbeat || (&Activities{}).slotBeat() != DefaultSlotBeat ||
		(&Activities{}).slots() != DefaultSlots {
		t.Error("zero Workflow does not take the defaults")
	}
}

// RegisterWorkflow, the form the handbook build parses, registers the
// workflow with the defaults under WorkflowType.
func TestRegisterWorkflowWithDefaults(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	j, id, payload := stubJob()
	s := &stubs{admit: []AdmitResult{{Ended: &j.Definition}}}
	s.register(env)
	RegisterWorkflow(env)
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: id})
	env.ExecuteWorkflow(WorkflowType, outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: payload})
	if !env.IsWorkflowCompleted() || env.GetWorkflowError() != nil || s.calls[SlotActivity] != 1 {
		t.Errorf("default registration: completed %v, %v, %v", env.IsWorkflowCompleted(), env.GetWorkflowError(), s.calls)
	}
}

// The held slot is released on every way an admitted run ends (TICK-1208):
// the end, a supersede at the fill or a page, a non-retryable error, and
// before the R6 wait, not after it.
func TestWorkflowReleasesTheSlot(t *testing.T) {
	j, id, payload := stubJob()
	admitted := []AdmitResult{{Admitted: &j.Definition}}
	for name, s := range map[string]*stubs{
		"done":                 {admit: admitted},
		"superseded at fill":   {admit: admitted, fill: FillResult{Ended: &j.Definition}},
		"superseded at a page": {admit: admitted, pages: []PageResult{{Ended: &j.Definition}}},
		"page error":           {admit: admitted, pageErr: []error{noJobErr()}},
		"barrier error":        {admit: admitted, barrier: noJobErr()},
	} {
		t.Run(name, func(t *testing.T) {
			_ = runStubbed(t, s, nil, id, payload)
			if s.released() != 1 || s.calls[SlotActivity] != 1 {
				t.Errorf("%s: %d slots taken, %d released; want one and one", name, s.calls[SlotActivity], s.cancels.Load())
			}
		})
	}

	s := &stubs{admit: admitted, end: EndResult{FailedRecords: &j.Definition}}
	var heldAtR6 bool
	s.onR6 = func() { heldAtR6 = s.cancels.Load() == 0 }
	if err := runStubbed(t, s, &Workflow{R6After: time.Hour}, id, payload); err != nil || heldAtR6 || s.cancels.Load() != 1 {
		t.Errorf("failed_records: %v, slot held at the R6 check %v, released %d; want it released before the wait",
			err, heldAtR6, s.cancels.Load())
	}
}

// A cancelled run releases its slot too.
func TestWorkflowCancelledReleasesTheSlot(t *testing.T) {
	j, id, payload := stubJob()
	a := uuid.New()
	pages := make([]PageResult, 1000)
	for i := range pages {
		pages[i] = PageResult{Next: &a}
	}
	s := &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}, pages: pages}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: id})
	s.register(env)
	(&Workflow{SlotHeartbeat: time.Second}).Register(env)
	env.RegisterDelayedCallback(env.CancelWorkflow, 10*time.Second)
	env.ExecuteWorkflow(WorkflowType, outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: payload})
	if !env.IsWorkflowCompleted() || !temporal.IsCanceledError(env.GetWorkflowError()) {
		t.Fatalf("cancelled run: completed %v, %v; want a cancelled run", env.IsWorkflowCompleted(), env.GetWorkflowError())
	}
	if s.released() != 1 {
		t.Errorf("cancelled run released %d slots, want 1", s.cancels.Load())
	}
}

// A non-retryable Slot or Admitted error ends the run with it before any
// later step; a Slot's error after it took no slot holds nothing.
func TestWorkflowAdmissionErrors(t *testing.T) {
	j, id, payload := stubJob()
	s := &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}, slotErr: noJobErr()}
	if err := runStubbed(t, s, nil, id, payload); !isNoJob(err) || s.calls[BarrierActivity] != 0 {
		t.Errorf("slot error: %v, %v; want ErrTypeNoJob and no barrier", err, s.calls)
	}
	s = &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}, admErr: noJobErr()}
	if err := runStubbed(t, s, nil, id, payload); !isNoJob(err) || s.calls[BarrierActivity] != 0 || s.released() != 1 {
		t.Errorf("admitted error: %v, %v, released %d; want ErrTypeNoJob, no barrier, the slot released",
			err, s.calls, s.cancels.Load())
	}
}

// PauseStart (TICK-927): the pacer's start value and floor. Ten pages at
// the default pause take at least 9 × InitialPause of test time; at 0 the
// pages run back to back.
func TestWorkflowPauseStart(t *testing.T) {
	j, id, payload := stubJob()
	pages := make([]PageResult, 10)
	for i := range pages[:9] {
		n := uuid.New()
		pages[i] = PageResult{Next: &n}
	}
	run := func(w *Workflow) time.Duration {
		s := &stubs{admit: []AdmitResult{{Admitted: &j.Definition}}, pages: pages}
		if err := runStubbed(t, s, w, id, payload); err != nil || s.calls[PageActivity] != 10 {
			t.Fatalf("%v, %v; want ten pages", err, s.calls)
		}
		return s.elapsed
	}
	def := run(nil)
	zero := time.Duration(0)
	off := run(&Workflow{PauseStart: &zero})
	// Admission takes the same test time in both runs; the pauses are the
	// difference.
	if def-off < 9*fieldindex.InitialPause {
		t.Errorf("default took %v, pause 0 took %v: want the default longer by at least 9 × %v",
			def, off, fieldindex.InitialPause)
	}
	if off >= def/2 {
		t.Errorf("pause 0 took %v, want well under the default's %v", off, def)
	}

}

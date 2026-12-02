package backfill

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// removeStubs scripts FieldIndexRemove's activities: each RemoveStorage,
// ClearSlot, FreeSlot, RemoveBatch and Retire call takes the next answer
// (true: the slot is held, or work is left), then false.
type removeStubs struct {
	mu      sync.Mutex
	held    []bool
	clears  []bool
	frees   []bool
	batches []bool
	retires []bool
	calls   []string // activity names, in call order
	failing string
}

func (s *removeStubs) next(name string, q *[]bool, field uuid.UUID) (Pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, name)
	if s.failing == name {
		return Pending{}, temporal.NewNonRetryableApplicationError(name+" failed", "test.Fail", nil)
	}
	if len(*q) == 0 {
		return Pending{}, nil
	}
	more := (*q)[0]
	*q = (*q)[1:]
	if more {
		return Pending{Field: &field}, nil
	}
	return Pending{}, nil
}

func removeEnv(t *testing.T, s *removeStubs, r *Remove, field uuid.UUID) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: ChildID(uuid.MustParse(unitTenant), fieldindex.RemoveWorkflowType, field, 2)})
	env.SetTestTimeout(time.Minute)
	env.RegisterActivityWithOptions(func(context.Context) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.calls = append(s.calls, BarrierActivity)
		return nil
	}, activity.RegisterOptions{Name: BarrierActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.next(RemoveStorageActivity, &s.held, field) },
		activity.RegisterOptions{Name: RemoveStorageActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.next(ClearSlotActivity, &s.clears, field) },
		activity.RegisterOptions{Name: ClearSlotActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.next(FreeSlotActivity, &s.frees, field) },
		activity.RegisterOptions{Name: FreeSlotActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.next(RemoveBatchActivity, &s.batches, field) },
		activity.RegisterOptions{Name: RemoveBatchActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.next(RetireActivity, &s.retires, field) },
		activity.RegisterOptions{Name: RetireActivity})
	r.Register(env)
	return env
}

// The storage flip and the barrier first, then batches until one finds
// nothing more, then Retire; a Retire that finds side rows left goes back to
// the batches (D11 step 4). A field that holds no slot runs no NULL sweep.
func TestRemoveRunsBarrierBatchesThenRetire(t *testing.T) {
	f := uuid.New()
	s := &removeStubs{batches: []bool{true, true, false, false}, retires: []bool{true, false}}
	env := removeEnv(t, s, &Remove{}, f)
	env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	want := []string{RemoveStorageActivity, BarrierActivity, RemoveBatchActivity, RemoveBatchActivity, RemoveBatchActivity, RetireActivity,
		RemoveBatchActivity, RetireActivity}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v, want %v", s.calls, want)
	}
}

// The TICK-1222 versioning gate: a removal started before the upgrade
// replays on workflow.DefaultVersion, so its command sequence is S22's:
// the barrier, the batches and Retire, and no RemoveStorage, NULL sweep or
// timer, even when the stubs would report a slot held and a Retire finds
// work left (S22 went straight back to RemoveBatch). On the new version the
// same script starts with RemoveStorage and pauses after that Retire.
func TestRemoveVersionGateCoversEveryNewCommand(t *testing.T) {
	for _, c := range []struct {
		name    string
		version workflow.Version
		want    []string
		timers  int
	}{
		{"default version: S22's sequence, no timer", workflow.DefaultVersion,
			[]string{BarrierActivity, RemoveBatchActivity, RetireActivity, RemoveBatchActivity, RetireActivity}, 0},
		{"new version: storage flip first, a pause after the Retire with work left", UnflagSlotVersion,
			[]string{RemoveStorageActivity, BarrierActivity, RemoveBatchActivity, RetireActivity, RemoveBatchActivity, RetireActivity}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := uuid.New()
			s := &removeStubs{retires: []bool{true, false}}
			if c.version == workflow.DefaultVersion {
				s.held, s.clears = []bool{true}, []bool{true}
			}
			env := removeEnv(t, s, &Remove{}, f)
			env.OnGetVersion(UnflagSlotChange, workflow.DefaultVersion, UnflagSlotVersion).Return(c.version)
			var timers atomic.Int64
			env.SetOnTimerScheduledListener(func(string, time.Duration) { timers.Add(1) })
			env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(s.calls, c.want) {
				t.Errorf("calls %v, want %v", s.calls, c.want)
			}
			if n := int(timers.Load()); n != c.timers {
				t.Errorf("%d timers scheduled, want %d", n, c.timers)
			}
		})
	}
}

// A3-5 unflag (D-7A3-5): for a field that still holds a slot, storage =
// side and the barrier come first, then T4's NULL sweep (ClearSlot until one
// clears fewer than a batch), then FreeSlot, which sends the run back to the
// sweep while a value is left; only once the slot is free do the side rows
// go and the row retire.
func TestRemoveOfAPromotedFieldFreesTheSlotFirst(t *testing.T) {
	f := uuid.New()
	s := &removeStubs{held: []bool{true}, clears: []bool{true, false, false}, frees: []bool{true, false}}
	env := removeEnv(t, s, &Remove{}, f)
	env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	want := []string{RemoveStorageActivity, BarrierActivity, ClearSlotActivity, ClearSlotActivity, FreeSlotActivity,
		ClearSlotActivity, FreeSlotActivity, RemoveBatchActivity, RetireActivity}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v, want %v", s.calls, want)
	}
}

// A run continued during the NULL sweep starts again at the storage flip
// (a no-op by then) and the barrier: the sweep's steps count towards
// MaxBatchesPerRun.
func TestRemoveContinuesAsNewDuringTheNullSweep(t *testing.T) {
	f := uuid.New()
	s := &removeStubs{held: []bool{true}, clears: []bool{true, true, true}}
	env := removeEnv(t, s, &Remove{MaxBatchesPerRun: 2}, f)
	env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
	var can *workflow.ContinueAsNewError
	if err := env.GetWorkflowError(); !errors.As(err, &can) {
		t.Fatalf("error %v, want continue-as-new", err)
	}
	want := []string{RemoveStorageActivity, BarrierActivity, ClearSlotActivity, ClearSlotActivity}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v, want %v", s.calls, want)
	}
}

// After MaxBatchesPerRun steps the run continues as new with the field
// only, so a large field's history stays bounded.
func TestRemoveContinuesAsNew(t *testing.T) {
	f := uuid.New()
	s := &removeStubs{batches: []bool{true, true, true}}
	env := removeEnv(t, s, &Remove{MaxBatchesPerRun: 2}, f)
	env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
	var can *workflow.ContinueAsNewError
	if err := env.GetWorkflowError(); !errors.As(err, &can) {
		t.Fatalf("error %v, want continue-as-new", err)
	}
	if can.WorkflowType.Name != fieldindex.RemoveWorkflowType {
		t.Errorf("continued as %s", can.WorkflowType.Name)
	}
	var in FieldRef
	if err := json.Unmarshal(can.Input.GetPayloads()[0].GetData(), &in); err != nil || in.FieldID != f {
		t.Errorf("continue-as-new input %+v (%v), want the field", in, err)
	}
}

// A workflow id that is not a removal child's, or names another field, runs
// nothing; a failed step fails the run (the coordinator logs it and moves on).
func TestRemoveRefusesAMismatchedInputAndReportsFailures(t *testing.T) {
	f := uuid.New()
	s := &removeStubs{}
	env := removeEnv(t, s, &Remove{}, f)
	env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: uuid.New()})
	if err := env.GetWorkflowError(); err == nil || len(s.calls) != 0 {
		t.Errorf("error %v and calls %v, want a refusal before any activity", err, s.calls)
	}
	for _, name := range []string{RemoveStorageActivity, ClearSlotActivity, FreeSlotActivity, RemoveBatchActivity, RetireActivity} {
		s := &removeStubs{failing: name, held: []bool{true}}
		env := removeEnv(t, s, &Remove{}, f)
		env.ExecuteWorkflow(fieldindex.RemoveWorkflowType, FieldRef{FieldID: f})
		if err := env.GetWorkflowError(); err == nil {
			t.Errorf("a failed %s was not reported", name)
		}
	}
}

// The coordinator starts the removal as its child under the removal's id,
// with the field as its only input, and RegisterWorkflow registers it.
func TestCoordinatorRunsTheRealRemoval(t *testing.T) {
	f := uuid.New()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: coordinatorID()})
	env.SetTestTimeout(time.Minute)
	RegisterWorkflow(env)
	var calls []string
	var mu sync.Mutex
	rec := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, name)
	}
	env.RegisterActivityWithOptions(func(_ context.Context, in FieldRef) (Classified, error) {
		return Classified{Remove: &in.FieldID}, nil
	}, activity.RegisterOptions{Name: ClassifyActivity})
	env.RegisterActivityWithOptions(func(context.Context) error { rec(BarrierActivity); return nil },
		activity.RegisterOptions{Name: BarrierActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { rec(RemoveStorageActivity); return Pending{}, nil },
		activity.RegisterOptions{Name: RemoveStorageActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context) (Pending, error) {
		rec(activity.GetInfo(ctx).WorkflowExecution.ID)
		return Pending{}, nil
	}, activity.RegisterOptions{Name: RemoveBatchActivity})
	env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { rec(RetireActivity); return Pending{}, nil },
		activity.RegisterOptions{Name: RetireActivity})
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(fieldindex.SignalEnqueue, fieldindex.EnqueueItem{Op: fieldindex.OpRemove,
			FieldID: f.String(), RequestedVersion: 5, OutboxID: uuid.Must(uuid.NewV7()).String()})
	}, 0)
	env.ExecuteWorkflow(fieldindex.CoordinatorWorkflowType, start())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	want := []string{RemoveStorageActivity, BarrierActivity, ChildID(uuid.MustParse(unitTenant), fieldindex.RemoveWorkflowType, f, 5), RetireActivity}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls %v, want %v", calls, want)
	}
}

// The removal's activities refuse to run outside a removal child, before
// touching the database (the pool is nil).
func TestRemoveActivitiesRefuseOutsideARemovalChild(t *testing.T) {
	a := &Activities{}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	env.RegisterActivityWithOptions(a.RemoveBatch, activity.RegisterOptions{Name: RemoveBatchActivity})
	env.RegisterActivityWithOptions(a.Retire, activity.RegisterOptions{Name: RetireActivity})
	env.RegisterActivityWithOptions(a.RemoveStorage, activity.RegisterOptions{Name: RemoveStorageActivity})
	for _, name := range []string{RemoveBatchActivity, RetireActivity, RemoveStorageActivity} {
		if _, err := env.ExecuteActivity(name); err == nil {
			t.Errorf("%s ran outside a removal child", name)
		}
	}
}

// The removal's recorded shapes pass the guard's references-only rule (CI-7).
func TestRemoveShapesAreReferencesOnly(t *testing.T) {
	f := uuid.New()
	for name, v := range map[string]any{
		"pending":   Pending{Field: &f},
		"done":      Pending{},
		"child in":  FieldRef{FieldID: f},
		"continued": FieldRef{FieldID: f},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := outbox.ValidatePayload(b); err != nil {
			t.Errorf("%s %s: %v", name, b, err)
		}
	}
}

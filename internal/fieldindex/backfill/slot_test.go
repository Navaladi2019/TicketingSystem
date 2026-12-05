package backfill

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// Unit tests of FieldIndexPromote and FieldIndexDemote on the SDK test
// environment with stubbed activities: the order of the steps, where a run
// continues as new and resumes, and the refusals. slot_integration_test.go
// runs the real activities against PostgreSQL.

// slotStubs scripts the transitions' activities: a sweep returns the next
// of cursors, then {}; a tail step takes the next of its queue (true: work
// left), then false.
type slotStubs struct {
	mu      sync.Mutex
	cursors []uuid.UUID
	tails   map[string][]bool
	calls   []string
	failing string
}

func (s *slotStubs) call(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, name)
	if s.failing == name {
		return temporal.NewNonRetryableApplicationError(name+" failed", "test.Fail", nil)
	}
	return nil
}

func (s *slotStubs) sweep(name string) (Cursor, error) {
	if err := s.call(name); err != nil {
		return Cursor{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cursors) == 0 {
		return Cursor{}, nil
	}
	c := s.cursors[0]
	s.cursors = s.cursors[1:]
	return Cursor{Cursor: &c}, nil
}

func (s *slotStubs) tail(name string, field uuid.UUID) (Pending, error) {
	if err := s.call(name); err != nil {
		return Pending{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.tails[name]
	if len(q) == 0 {
		return Pending{}, nil
	}
	s.tails[name] = q[1:]
	if q[0] {
		return Pending{Field: &field}, nil
	}
	return Pending{}, nil
}

func registerSlotStubs(env *testsuite.TestWorkflowEnvironment, s *slotStubs, field uuid.UUID) {
	if s.tails == nil {
		s.tails = map[string][]bool{}
	}
	for _, name := range []string{BarrierActivity, PromoteStorageActivity, PromoteReadyActivity, DemoteStorageActivity, DemoteReadyActivity} {
		env.RegisterActivityWithOptions(func(context.Context) error { return s.call(name) }, activity.RegisterOptions{Name: name})
	}
	for _, name := range []string{PromoteSweepActivity, DemoteRebuildActivity} {
		env.RegisterActivityWithOptions(func(context.Context, Cursor) (Cursor, error) { return s.sweep(name) }, activity.RegisterOptions{Name: name})
	}
	for _, name := range []string{PurgeSideActivity, ClearSlotActivity, FreeSlotActivity} {
		env.RegisterActivityWithOptions(func(context.Context) (Pending, error) { return s.tail(name, field) }, activity.RegisterOptions{Name: name})
	}
}

func slotEnv(t *testing.T, s *slotStubs, wt string, field uuid.UUID, register func(worker.WorkflowRegistry)) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: ChildID(uuid.MustParse(unitTenant), wt, field, 2)})
	env.SetTestTimeout(time.Minute)
	registerSlotStubs(env, s, field)
	register(env)
	return env
}

func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.New()
	}
	return out
}

// Promote: the barrier, the sweep until its cursor runs out, each flip
// followed by the barrier, then the purge until a batch finds nothing more.
func TestPromoteRunsTheStepsInOrder(t *testing.T) {
	f := uuid.New()
	s := &slotStubs{cursors: ids(2), tails: map[string][]bool{PurgeSideActivity: {true, false}}}
	env := slotEnv(t, s, fieldindex.PromoteWorkflowType, f, (&Promote{}).Register)
	env.ExecuteWorkflow(fieldindex.PromoteWorkflowType, SlotInput{FieldID: f})
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	want := []string{BarrierActivity, PromoteSweepActivity, PromoteSweepActivity, PromoteSweepActivity,
		PromoteStorageActivity, BarrierActivity, PromoteReadyActivity, BarrierActivity, PurgeSideActivity, PurgeSideActivity}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v,\nwant %v", s.calls, want)
	}
}

// Demote: the barrier, the rebuild, each flip followed by the barrier, the
// NULL sweep, then FreeSlot, which sends the run back to the sweep while a
// value is left (step 6 only once px_<s> is NULL for every record).
func TestDemoteRunsTheStepsInOrder(t *testing.T) {
	f := uuid.New()
	s := &slotStubs{cursors: ids(1), tails: map[string][]bool{ClearSlotActivity: {true, false, false}, FreeSlotActivity: {true, false}}}
	env := slotEnv(t, s, fieldindex.DemoteWorkflowType, f, (&Demote{}).Register)
	env.ExecuteWorkflow(fieldindex.DemoteWorkflowType, SlotInput{FieldID: f})
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	want := []string{BarrierActivity, DemoteRebuildActivity, DemoteRebuildActivity,
		DemoteStorageActivity, BarrierActivity, DemoteReadyActivity, BarrierActivity,
		ClearSlotActivity, ClearSlotActivity, FreeSlotActivity, ClearSlotActivity, FreeSlotActivity}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v,\nwant %v", s.calls, want)
	}
}

func continuedAs(t *testing.T, env *testsuite.TestWorkflowEnvironment, wt string) SlotInput {
	t.Helper()
	var can *workflow.ContinueAsNewError
	if err := env.GetWorkflowError(); !errors.As(err, &can) {
		t.Fatalf("error %v, want continue-as-new", err)
	}
	if can.WorkflowType.Name != wt {
		t.Errorf("continued as %s, want %s", can.WorkflowType.Name, wt)
	}
	var in SlotInput
	if err := json.Unmarshal(can.Input.GetPayloads()[0].GetData(), &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// After MaxBatchesPerRun sweep batches the run continues as new with its
// cursor; the continued run skips the first barrier and resumes there. In
// the tail it continues as new with Tail set, and that run runs the tail
// only. Both directions.
func TestTransitionsContinueAsNewAndResume(t *testing.T) {
	for wt, c := range map[string]struct {
		register   func(int) func(worker.WorkflowRegistry)
		sweep, end string
		flips      []string
	}{
		fieldindex.PromoteWorkflowType: {func(n int) func(worker.WorkflowRegistry) { return (&Promote{MaxBatchesPerRun: n}).Register },
			PromoteSweepActivity, PurgeSideActivity, []string{PromoteStorageActivity, PromoteReadyActivity}},
		fieldindex.DemoteWorkflowType: {func(n int) func(worker.WorkflowRegistry) { return (&Demote{MaxBatchesPerRun: n}).Register },
			DemoteRebuildActivity, ClearSlotActivity, []string{DemoteStorageActivity, DemoteReadyActivity}},
	} {
		t.Run(wt, func(t *testing.T) {
			f := uuid.New()
			cur := ids(3)
			s := &slotStubs{cursors: slices.Clone(cur)}
			env := slotEnv(t, s, wt, f, c.register(2))
			env.ExecuteWorkflow(wt, SlotInput{FieldID: f})
			in := continuedAs(t, env, wt)
			if in.FieldID != f || in.Cursor == nil || *in.Cursor != cur[1] || in.Tail != nil {
				t.Fatalf("continued with %+v, want the field and cursor %s", in, cur[1])
			}

			s = &slotStubs{}
			env = slotEnv(t, s, wt, f, c.register(2))
			env.ExecuteWorkflow(wt, in)
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if s.calls[0] != c.sweep {
				t.Errorf("the resumed run began with %s, want %s (no barrier)", s.calls[0], c.sweep)
			}

			s = &slotStubs{tails: map[string][]bool{c.end: {true, true, true}}}
			env = slotEnv(t, s, wt, f, c.register(2))
			env.ExecuteWorkflow(wt, SlotInput{FieldID: f, Tail: &f})
			in = continuedAs(t, env, wt)
			if in.Tail == nil || *in.Tail != f || in.Cursor != nil {
				t.Fatalf("continued with %+v, want the tail", in)
			}
			if slices.ContainsFunc(s.calls, func(n string) bool { return n == BarrierActivity || slices.Contains(c.flips, n) }) {
				t.Errorf("a tail run ran %v, want the last step only", s.calls)
			}
		})
	}
}

// A run whose workflow id is not its type's child, or whose input names
// another field, or a tail that is not the field, runs nothing; a failed
// step fails the run (the coordinator logs it and moves on).
func TestTransitionsRefuseAMismatchedInputAndReportFailures(t *testing.T) {
	type dir struct {
		wt    string
		reg   func(worker.WorkflowRegistry)
		steps []string
	}
	for _, d := range []dir{
		{fieldindex.PromoteWorkflowType, (&Promote{}).Register, []string{BarrierActivity, PromoteSweepActivity,
			PromoteStorageActivity, PromoteReadyActivity, PurgeSideActivity}},
		{fieldindex.DemoteWorkflowType, (&Demote{}).Register, []string{BarrierActivity, DemoteRebuildActivity,
			DemoteStorageActivity, DemoteReadyActivity, ClearSlotActivity, FreeSlotActivity}},
	} {
		t.Run(d.wt, func(t *testing.T) {
			f, other := uuid.New(), uuid.New()
			for _, in := range []SlotInput{{FieldID: other}, {FieldID: f, Tail: &other}} {
				s := &slotStubs{}
				env := slotEnv(t, s, d.wt, f, d.reg)
				env.ExecuteWorkflow(d.wt, in)
				if err := env.GetWorkflowError(); err == nil || len(s.calls) != 0 {
					t.Errorf("input %+v: error %v and calls %v, want a refusal before any activity", in, err, s.calls)
				}
			}
			// Another type's id.
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: ChildID(uuid.MustParse(unitTenant), fieldindex.BackfillWorkflowType, f, 2)})
			s := &slotStubs{}
			registerSlotStubs(env, s, f)
			d.reg(env)
			env.ExecuteWorkflow(d.wt, SlotInput{FieldID: f})
			if err := env.GetWorkflowError(); err == nil || len(s.calls) != 0 {
				t.Errorf("a backfill child's id: error %v and calls %v, want a refusal", err, s.calls)
			}
			for _, step := range d.steps {
				s := &slotStubs{failing: step}
				env := slotEnv(t, s, d.wt, f, d.reg)
				env.ExecuteWorkflow(d.wt, SlotInput{FieldID: f})
				if err := env.GetWorkflowError(); err == nil || !strings.Contains(err.Error(), step+" failed") {
					t.Errorf("a failed %s: error %v, want it reported", step, err)
				}
			}
		})
	}
}

// The coordinator routes a promoting field to FieldIndexPromote and a
// demoting one to FieldIndexDemote, as children under their ids with the
// field as their only input; RegisterWorkflow registers both.
func TestCoordinatorRunsTheRealTransitions(t *testing.T) {
	p, d := uuid.New(), uuid.New()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: coordinatorID()})
	env.SetTestTimeout(time.Minute)
	RegisterWorkflow(env)
	var mu sync.Mutex
	var seen []string
	s := &slotStubs{}
	registerSlotStubs(env, s, uuid.Nil)
	env.RegisterActivityWithOptions(func(_ context.Context, in FieldRef) (Classified, error) {
		if in.FieldID == p {
			return Classified{Promote: &in.FieldID}, nil
		}
		return Classified{Demote: &in.FieldID}, nil
	}, activity.RegisterOptions{Name: ClassifyActivity})
	env.SetOnChildWorkflowStartedListener(func(info *workflow.Info, _ workflow.Context, _ converter.EncodedValues) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, info.WorkflowExecution.ID)
	})
	tenant := uuid.MustParse(unitTenant)
	for i, it := range []fieldindex.EnqueueItem{
		{Op: fieldindex.OpPromote, FieldID: p.String(), RequestedVersion: 3},
		{Op: fieldindex.OpDemote, FieldID: d.String(), RequestedVersion: 4},
		// The same field and version as the promote, as a demote: kept apart
		// by the op in the dedupe key.
		{Op: fieldindex.OpDemote, FieldID: p.String(), RequestedVersion: 3},
	} {
		it.OutboxID = uuid.Must(uuid.NewV7()).String()
		env.RegisterDelayedCallback(func() { env.SignalWorkflow(fieldindex.SignalEnqueue, it) }, time.Duration(i)*time.Millisecond)
	}
	env.ExecuteWorkflow(fieldindex.CoordinatorWorkflowType, start())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	// The third item is a demote of the promoted field at the same version:
	// the op keeps it apart from the first in the dedupe, and Classify (the
	// stub answers by field) routes it to a promotion again.
	want := []string{ChildID(tenant, fieldindex.PromoteWorkflowType, p, 3), ChildID(tenant, fieldindex.DemoteWorkflowType, d, 4),
		ChildID(tenant, fieldindex.PromoteWorkflowType, p, 3)}
	if !slices.Equal(seen, want) {
		t.Fatalf("children %v, want %v", seen, want)
	}
}

// The transitions' activities refuse to run outside their own child, before
// touching the database (the pool is nil).
func TestTransitionActivitiesRefuseOutsideTheirChild(t *testing.T) {
	a := &Activities{}
	for wt, names := range map[string][]string{
		fieldindex.BackfillWorkflowType: {PromoteSweepActivity, PromoteStorageActivity, PromoteReadyActivity, PurgeSideActivity,
			DemoteRebuildActivity, DemoteStorageActivity, DemoteReadyActivity, ClearSlotActivity, FreeSlotActivity, RemoveStorageActivity},
		fieldindex.PromoteWorkflowType: {DemoteRebuildActivity, DemoteStorageActivity, DemoteReadyActivity, ClearSlotActivity, FreeSlotActivity,
			RemoveStorageActivity},
		fieldindex.DemoteWorkflowType: {PromoteSweepActivity, PromoteStorageActivity, PromoteReadyActivity, PurgeSideActivity,
			RemoveStorageActivity},
		// A removal runs RemoveStorage and T4's ClearSlot and FreeSlot
		// (D-7A3-5), none of the other transition steps.
		fieldindex.RemoveWorkflowType: {PromoteSweepActivity, PromoteStorageActivity, PromoteReadyActivity, PurgeSideActivity,
			DemoteRebuildActivity, DemoteStorageActivity, DemoteReadyActivity},
	} {
		for _, name := range names {
			t.Run(wt+"/"+name, func(t *testing.T) {
				err := runOne(t, a, ChildID(uuid.MustParse(unitTenant), wt, uuid.New(), 1), name)
				var app *temporal.ApplicationError
				if !errors.As(err, &app) || app.Type() != ErrTypeNoChild {
					t.Errorf("%s in a %s child: %v, want %s", name, wt, err, ErrTypeNoChild)
				}
			})
		}
	}
}

// runOne runs activity name once, from a workflow with id workflowID.
func runOne(t *testing.T, a *Activities, workflowID, name string) error {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: workflowID})
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: workerguard.ContextWithTenant(context.Background(), uuid.MustParse(unitTenant))})
	a.Register(env)
	env.RegisterWorkflowWithOptions(func(ctx workflow.Context) error {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 30 * time.Second,
			RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
		var args []any
		if name == PromoteSweepActivity || name == DemoteRebuildActivity {
			args = []any{Cursor{}}
		}
		return workflow.ExecuteActivity(ctx, name, args...).Get(ctx, nil)
	}, workflow.RegisterOptions{Name: "test.run"})
	env.ExecuteWorkflow("test.run")
	return env.GetWorkflowError()
}

// Every transition activity reports a database failure as an error, never
// as a result: here the pool points at a closed port.
func TestTransitionActivitiesReportDatabaseErrors(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	a := &Activities{Pool: pool, Log: slog.New(slog.DiscardHandler)}
	for wt, names := range map[string][]string{
		fieldindex.PromoteWorkflowType: {PromoteSweepActivity, PromoteStorageActivity, PromoteReadyActivity, PurgeSideActivity},
		fieldindex.DemoteWorkflowType:  {DemoteRebuildActivity, DemoteStorageActivity, DemoteReadyActivity, ClearSlotActivity, FreeSlotActivity},
		fieldindex.RemoveWorkflowType:  {RemoveStorageActivity, ClearSlotActivity, FreeSlotActivity},
	} {
		for _, name := range names {
			t.Run(wt+"/"+name, func(t *testing.T) {
				if err := runOne(t, a, ChildID(uuid.MustParse(unitTenant), wt, uuid.New(), 1), name); err == nil {
					t.Fatalf("%s succeeded against a closed port", name)
				}
			})
		}
	}
}

// The transitions' recorded shapes pass the guard's references-only rule
// (CI-7): every input, continued input and result.
func TestTransitionShapesAreReferencesOnly(t *testing.T) {
	f, c := uuid.New(), uuid.New()
	for name, v := range map[string]any{
		"child in":         SlotInput{FieldID: f},
		"continued sweep":  SlotInput{FieldID: f, Cursor: &c},
		"continued tail":   SlotInput{FieldID: f, Tail: &f},
		"classified":       Classified{Promote: &f},
		"classified again": Classified{Demote: &f},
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

// The SQL helpers: a slot's column and the other four, a bad slot, the
// state check, the cursor after a batch, and the child ids parse back.
func TestSlotRowHelpers(t *testing.T) {
	one, bad := int16(1), int16(9)
	if col, err := (slotRow{slot: &one}).column(); err != nil || col != "px_num_1" {
		t.Errorf("column() = %q, %v", col, err)
	}
	if _, err := (slotRow{slot: &bad}).column(); err == nil {
		t.Error("slot 9 has a column")
	}
	r := slotRow{slot: &one, state: fieldindex.StateReady, storage: fieldindex.StorageSlot}
	if !r.is(fieldindex.StateReady, fieldindex.StorageSlot) || !r.is(fieldindex.StateReady, "") ||
		r.is(fieldindex.StateReady, fieldindex.StorageSide) || r.is(fieldindex.StatePromoting, "") || (slotRow{state: fieldindex.StateReady}).is(fieldindex.StateReady, "") {
		t.Error("is() is wrong")
	}
	got := ids(3)
	if cursorAfter(got, 4) != nil || *cursorAfter(got, 3) != got[2] {
		t.Error("cursorAfter is wrong")
	}
	f := uuid.New()
	for _, wt := range []string{fieldindex.PromoteWorkflowType, fieldindex.DemoteWorkflowType} {
		if c, err := parseAnyChildID(ChildID(uuid.MustParse(unitTenant), wt, f, 7)); err != nil || c.field != f || c.version != 7 {
			t.Errorf("%s: parseAnyChildID = %+v, %v", wt, c, err)
		}
	}
	if pending(child{field: f}, false).Field != nil || *pending(child{field: f}, true).Field != f {
		t.Error("pending is wrong")
	}
}

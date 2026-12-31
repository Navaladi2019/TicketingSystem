package claimcheck

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	commandpb "go.temporal.io/api/command/v1"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	historypb "go.temporal.io/api/history/v1"
	namespacepb "go.temporal.io/api/namespace/v1"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// frontend is the part of a Temporal server that one workflow execution needs,
// so that the tests see the history a real worker writes, and can hand any
// history to a real worker. Every workflow task carries the whole history, so
// the worker replays it from the start, unless sticky is set.
type frontend struct {
	workflowservice.UnimplementedWorkflowServiceServer
	t       *testing.T
	address string

	mu         sync.Mutex
	id, runID  string
	typ        string
	events     []*historypb.HistoryEvent
	sticky     bool
	hold       bool  // hand out no activities
	lastStart  int64 // the last completed workflow task's started event
	started    int64 // the open workflow task's, or 0
	taskDue    bool
	activities []*workflowservice.PollActivityTaskQueueResponse
	attempts   map[int64]int32 // activity attempts by scheduled event
	timers     map[string]int64
	taskFails  []*workflowservice.RespondWorkflowTaskFailedRequest
	closed     bool
	changed    chan struct{} // closed and replaced at every change
}

func newFrontend(t *testing.T) *frontend {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &frontend{t: t, address: l.Addr().String(), changed: make(chan struct{}), attempts: map[int64]int32{}, timers: map[string]int64{}}
	s := grpc.NewServer()
	workflowservice.RegisterWorkflowServiceServer(s, f)
	go func() { _ = s.Serve(l) }()
	t.Cleanup(s.Stop)
	return f
}

// notify must be called with mu held.
func (f *frontend) notify() {
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *frontend) add(typ enumspb.EventType, set func(*historypb.HistoryEvent)) int64 {
	e := &historypb.HistoryEvent{EventId: int64(len(f.events) + 1), EventTime: timestamppb.Now(), EventType: typ}
	set(e)
	f.events = append(f.events, e)
	return e.EventId
}

func startedEvent(id, typ, header string, input *commonpb.Payloads) func(*historypb.HistoryEvent) {
	fields := map[string]*commonpb.Payload{}
	if header != "" {
		p, err := converter.GetDefaultDataConverter().ToPayload(header)
		if err != nil {
			panic(err)
		}
		fields[workerguard.TenantHeader] = p
	}
	return func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{
			WorkflowType: &commonpb.WorkflowType{Name: typ}, TaskQueue: &taskqueuepb.TaskQueue{Name: "tq"}, Input: input, WorkflowId: id,
			Header: &commonpb.Header{Fields: fields}, WorkflowTaskTimeout: durationpb.New(10 * time.Second), Attempt: 1,
		}}
	}
}

// start begins an execution. header is the tenant in its nava-tenant header.
func (f *frontend) start(id, typ, header string, input ...*commonpb.Payload) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.id, f.typ, f.runID = id, typ, uuid.NewString()
	f.events, f.closed, f.lastStart, f.started = nil, false, 0, 0
	f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, startedEvent(id, typ, header, &commonpb.Payloads{Payloads: input}))
	f.scheduleTask()
}

// resume continues an execution whose history the test wrote. It ends with a
// completed workflow task and whatever came after it.
func (f *frontend) resume(id, typ string, events []*historypb.HistoryEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.id, f.typ, f.runID, f.events, f.closed, f.started = id, typ, uuid.NewString(), events, false, 0
	for _, e := range events {
		if e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_STARTED {
			f.lastStart = e.GetEventId()
		}
	}
	f.scheduleTask()
}

// lockIdle locks f when no workflow task is open: a server holds back the
// events that arrive during one.
func (f *frontend) lockIdle() {
	for {
		f.mu.Lock()
		if f.started == 0 {
			return
		}
		changed := f.changed
		f.mu.Unlock()
		<-changed
	}
}

func (f *frontend) scheduleTask() {
	f.taskDue = true
	f.notify()
}

// edit changes the history between two workflow tasks.
func (f *frontend) edit(change func([]*historypb.HistoryEvent)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.events)
}

func (f *frontend) signal(name, header string, p *commonpb.Payload) {
	h, err := converter.GetDefaultDataConverter().ToPayload(header)
	if err != nil {
		f.t.Fatal(err)
	}
	f.lockIdle()
	defer f.mu.Unlock()
	f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_SIGNALED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_WorkflowExecutionSignaledEventAttributes{WorkflowExecutionSignaledEventAttributes: &historypb.WorkflowExecutionSignaledEventAttributes{
			SignalName: name, Input: &commonpb.Payloads{Payloads: []*commonpb.Payload{p}},
			Header: &commonpb.Header{Fields: map[string]*commonpb.Payload{workerguard.TenantHeader: h}},
		}}
	})
	f.scheduleTask()
}

// fireTimers ends every running timer.
func (f *frontend) fireTimers() {
	f.lockIdle()
	defer f.mu.Unlock()
	for id, startedID := range f.timers {
		f.add(enumspb.EVENT_TYPE_TIMER_FIRED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_TimerFiredEventAttributes{TimerFiredEventAttributes: &historypb.TimerFiredEventAttributes{TimerId: id, StartedEventId: startedID}}
		})
	}
	clear(f.timers)
	f.scheduleTask()
}

// await waits until ok holds. ok is called with mu held.
func (f *frontend) await(what string, ok func() bool) {
	f.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		f.mu.Lock()
		done, changed := ok(), f.changed
		f.mu.Unlock()
		if done {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			f.t.Fatalf("no %s; history:\n%s", what, f.dump())
		}
	}
}

func (f *frontend) awaitClose() *historypb.HistoryEvent {
	f.t.Helper()
	f.await("end of the workflow", func() bool { return f.closed })
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.events[len(f.events)-1]
}

func (f *frontend) awaitTimer() {
	f.t.Helper()
	f.await("timer", func() bool { return len(f.timers) > 0 && f.started == 0 && !f.taskDue })
}

func (f *frontend) awaitTaskFailures(n int) *failurepb.Failure {
	f.t.Helper()
	f.await(fmt.Sprintf("%d failed workflow tasks", n), func() bool { return len(f.taskFails) >= n })
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.taskFails[n-1].GetFailure()
}

func (f *frontend) failedTasks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.taskFails)
}

// history is a copy of the events so far.
func (f *frontend) history() []*historypb.HistoryEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	h, _ := proto.Clone(&historypb.History{Events: f.events}).(*historypb.History)
	return h.GetEvents()
}

// dump is everything a server would have recorded, failed workflow tasks
// included.
func (f *frontend) dump() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := ""
	for _, e := range f.events {
		out += e.String() + "\n"
	}
	for _, r := range f.taskFails {
		out += r.String() + "\n"
	}
	return out
}

// --- the service --------------------------------------------------------------

func (f *frontend) GetSystemInfo(context.Context, *workflowservice.GetSystemInfoRequest) (*workflowservice.GetSystemInfoResponse, error) {
	return &workflowservice.GetSystemInfoResponse{Capabilities: &workflowservice.GetSystemInfoResponse_Capabilities{
		SignalAndQueryHeader: true, InternalErrorDifferentiation: true, ActivityFailureIncludeHeartbeat: true, EncodedFailureAttributes: true, SdkMetadata: true,
	}}, nil
}

func (f *frontend) DescribeNamespace(context.Context, *workflowservice.DescribeNamespaceRequest) (*workflowservice.DescribeNamespaceResponse, error) {
	return &workflowservice.DescribeNamespaceResponse{NamespaceInfo: &namespacepb.NamespaceInfo{Name: "nava"}}, nil
}

// wait blocks a poll until take returns something.
func wait[T any](ctx context.Context, f *frontend, take func() *T) *T {
	for {
		f.mu.Lock()
		r, changed := take(), f.changed
		f.mu.Unlock()
		if r != nil {
			return r
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil
		}
	}
}

func (f *frontend) PollWorkflowTaskQueue(ctx context.Context, _ *workflowservice.PollWorkflowTaskQueueRequest) (*workflowservice.PollWorkflowTaskQueueResponse, error) {
	r := wait(ctx, f, func() *workflowservice.PollWorkflowTaskQueueResponse {
		if !f.taskDue || f.started != 0 || f.closed {
			return nil
		}
		f.taskDue = false
		scheduled := f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowTaskScheduledEventAttributes{WorkflowTaskScheduledEventAttributes: &historypb.WorkflowTaskScheduledEventAttributes{TaskQueue: &taskqueuepb.TaskQueue{Name: "tq"}}}
		})
		f.started = f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_STARTED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowTaskStartedEventAttributes{WorkflowTaskStartedEventAttributes: &historypb.WorkflowTaskStartedEventAttributes{ScheduledEventId: scheduled}}
		})
		events := f.events
		if f.sticky {
			events = events[f.lastStart:]
		}
		h, _ := proto.Clone(&historypb.History{Events: events}).(*historypb.History)
		return &workflowservice.PollWorkflowTaskQueueResponse{
			TaskToken: []byte("workflow"), WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: f.id, RunId: f.runID},
			WorkflowType: &commonpb.WorkflowType{Name: f.typ}, PreviousStartedEventId: f.lastStart, StartedEventId: f.started, Attempt: 1,
			History: h, ScheduledTime: timestamppb.Now(), StartedTime: timestamppb.Now(),
		}
	})
	if r == nil {
		return &workflowservice.PollWorkflowTaskQueueResponse{}, nil
	}
	return r, nil
}

func (f *frontend) RespondWorkflowTaskFailed(_ context.Context, r *workflowservice.RespondWorkflowTaskFailedRequest) (*workflowservice.RespondWorkflowTaskFailedResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.taskFails = append(f.taskFails, r)
	// A server records the first failure and retries for ever. The tests need
	// no more than a few.
	f.events = f.events[:f.started-2]
	f.started = 0
	f.taskDue = len(f.taskFails) < 3
	f.notify()
	return &workflowservice.RespondWorkflowTaskFailedResponse{}, nil
}

func (f *frontend) RespondWorkflowTaskCompleted(_ context.Context, r *workflowservice.RespondWorkflowTaskCompletedRequest) (*workflowservice.RespondWorkflowTaskCompletedResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastStart, f.started = f.started, 0
	done := f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_COMPLETED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_WorkflowTaskCompletedEventAttributes{WorkflowTaskCompletedEventAttributes: &historypb.WorkflowTaskCompletedEventAttributes{
			ScheduledEventId: f.lastStart - 1, StartedEventId: f.lastStart, SdkMetadata: r.GetSdkMetadata(),
		}}
	})
	for _, c := range r.GetCommands() {
		f.command(c, done)
		f.events[len(f.events)-1].UserMetadata = c.GetUserMetadata()
	}
	if r.GetForceCreateNewWorkflowTask() {
		f.taskDue = true
	}
	f.notify()
	return &workflowservice.RespondWorkflowTaskCompletedResponse{}, nil
}

func (f *frontend) command(c *commandpb.Command, done int64) {
	switch c.GetCommandType() {
	case enumspb.COMMAND_TYPE_SCHEDULE_ACTIVITY_TASK:
		a := c.GetScheduleActivityTaskCommandAttributes()
		id := f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, scheduledEvent(a, done))
		f.queueActivity(id, a)
	case enumspb.COMMAND_TYPE_START_TIMER:
		a := c.GetStartTimerCommandAttributes()
		f.timers[a.GetTimerId()] = f.add(enumspb.EVENT_TYPE_TIMER_STARTED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_TimerStartedEventAttributes{TimerStartedEventAttributes: &historypb.TimerStartedEventAttributes{
				TimerId: a.GetTimerId(), StartToFireTimeout: a.GetStartToFireTimeout(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_RECORD_MARKER:
		a := c.GetRecordMarkerCommandAttributes()
		f.add(enumspb.EVENT_TYPE_MARKER_RECORDED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_MarkerRecordedEventAttributes{MarkerRecordedEventAttributes: &historypb.MarkerRecordedEventAttributes{
				MarkerName: a.GetMarkerName(), Details: a.GetDetails(), Failure: a.GetFailure(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION:
		f.closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionCompletedEventAttributes{WorkflowExecutionCompletedEventAttributes: &historypb.WorkflowExecutionCompletedEventAttributes{
				Result: c.GetCompleteWorkflowExecutionCommandAttributes().GetResult(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_FAIL_WORKFLOW_EXECUTION:
		f.closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
				Failure: c.GetFailWorkflowExecutionCommandAttributes().GetFailure(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION:
		a := c.GetContinueAsNewWorkflowExecutionCommandAttributes()
		f.closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionContinuedAsNewEventAttributes{WorkflowExecutionContinuedAsNewEventAttributes: &historypb.WorkflowExecutionContinuedAsNewEventAttributes{
				WorkflowType: a.GetWorkflowType(), Input: a.GetInput(), Header: a.GetHeader(), WorkflowTaskCompletedEventId: done,
			}}
		})
	default:
		f.t.Errorf("the test frontend doesn't know the command %s", c.GetCommandType())
	}
}

func scheduledEvent(a *commandpb.ScheduleActivityTaskCommandAttributes, done int64) func(*historypb.HistoryEvent) {
	return func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{
			ActivityId: a.GetActivityId(), ActivityType: a.GetActivityType(), TaskQueue: a.GetTaskQueue(), Header: a.GetHeader(), Input: a.GetInput(),
			StartToCloseTimeout: a.GetStartToCloseTimeout(), RetryPolicy: a.GetRetryPolicy(), WorkflowTaskCompletedEventId: done,
		}}
	}
}

func (f *frontend) queueActivity(scheduled int64, a *commandpb.ScheduleActivityTaskCommandAttributes) {
	f.attempts[scheduled]++
	f.activities = append(f.activities, &workflowservice.PollActivityTaskQueueResponse{
		TaskToken: fmt.Appendf(nil, "%d", scheduled), WorkflowNamespace: "nava", WorkflowType: &commonpb.WorkflowType{Name: f.typ},
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: f.id, RunId: f.runID}, ActivityType: a.GetActivityType(), ActivityId: a.GetActivityId(),
		Header: a.GetHeader(), Input: a.GetInput(), Attempt: f.attempts[scheduled], RetryPolicy: a.GetRetryPolicy(),
		ScheduledTime: timestamppb.Now(), StartedTime: timestamppb.Now(), CurrentAttemptScheduledTime: timestamppb.Now(),
		StartToCloseTimeout: a.GetStartToCloseTimeout(), ScheduleToCloseTimeout: durationpb.New(time.Hour),
	})
}

func (f *frontend) PollActivityTaskQueue(ctx context.Context, _ *workflowservice.PollActivityTaskQueueRequest) (*workflowservice.PollActivityTaskQueueResponse, error) {
	r := wait(ctx, f, func() *workflowservice.PollActivityTaskQueueResponse {
		if len(f.activities) == 0 || f.hold {
			return nil
		}
		a := f.activities[0]
		f.activities = f.activities[1:]
		return a
	})
	if r == nil {
		return &workflowservice.PollActivityTaskQueueResponse{}, nil
	}
	return r, nil
}

// activityStarted records the start of the activity that token names.
func (f *frontend) activityStarted(token []byte) (scheduled, started int64) {
	if _, err := fmt.Sscanf(string(token), "%d", &scheduled); err != nil {
		f.t.Error(err)
	}
	return scheduled, f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{
			ScheduledEventId: scheduled, Attempt: f.attempts[scheduled],
		}}
	})
}

func (f *frontend) RespondActivityTaskCompleted(_ context.Context, r *workflowservice.RespondActivityTaskCompletedRequest) (*workflowservice.RespondActivityTaskCompletedResponse, error) {
	f.lockIdle()
	defer f.mu.Unlock()
	scheduled, started := f.activityStarted(r.GetTaskToken())
	f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, completedEvent(scheduled, started, r.GetResult()))
	f.scheduleTask()
	return &workflowservice.RespondActivityTaskCompletedResponse{}, nil
}

func completedEvent(scheduled, started int64, result *commonpb.Payloads) func(*historypb.HistoryEvent) {
	return func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{
			Result: result, ScheduledEventId: scheduled, StartedEventId: started,
		}}
	}
}

func (f *frontend) RespondActivityTaskFailed(_ context.Context, r *workflowservice.RespondActivityTaskFailedRequest) (*workflowservice.RespondActivityTaskFailedResponse, error) {
	f.lockIdle()
	defer f.mu.Unlock()
	scheduled, started := f.activityStarted(r.GetTaskToken())
	a := f.events[scheduled-1].GetActivityTaskScheduledEventAttributes()
	f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskFailedEventAttributes{ActivityTaskFailedEventAttributes: &historypb.ActivityTaskFailedEventAttributes{
			Failure: r.GetFailure(), ScheduledEventId: scheduled, StartedEventId: started, RetryState: enumspb.RETRY_STATE_NON_RETRYABLE_FAILURE,
		}}
	})
	// A retry: the server records no failed attempt but the last.
	if n := a.GetRetryPolicy().GetMaximumAttempts(); !r.GetFailure().GetApplicationFailureInfo().GetNonRetryable() && f.attempts[scheduled] < n {
		f.events = f.events[:len(f.events)-2]
		f.queueActivity(scheduled, &commandpb.ScheduleActivityTaskCommandAttributes{
			ActivityId: a.GetActivityId(), ActivityType: a.GetActivityType(), Header: a.GetHeader(), Input: a.GetInput(),
			StartToCloseTimeout: a.GetStartToCloseTimeout(), RetryPolicy: a.GetRetryPolicy(),
		})
		f.notify()
		return &workflowservice.RespondActivityTaskFailedResponse{}, nil
	}
	f.scheduleTask()
	return &workflowservice.RespondActivityTaskFailedResponse{}, nil
}

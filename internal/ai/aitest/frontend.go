// Package aitest has what the tests of the agent's packages share: the part of a
// Temporal server that one workflow needs, and a migrated database.
package aitest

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
	"go.temporal.io/api/serviceerror"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// Frontend is the part of a Temporal server that one workflow execution needs,
// so that the tests see the history a real worker writes, and can hand any
// history to a real worker. Every workflow task carries the whole history, so
// the worker replays it from the start, unless sticky is set.
type Frontend struct {
	workflowservice.UnimplementedWorkflowServiceServer
	t       testing.TB
	Address string

	Mu         sync.Mutex
	ID, RunID  string
	Type       string
	Events     []*historypb.HistoryEvent
	Sticky     bool
	Hold       bool  // hand out no activities
	LastStart  int64 // the last completed workflow task's started event
	Started    int64 // the open workflow task's, or 0
	TaskDue    bool
	Activities []*workflowservice.PollActivityTaskQueueResponse
	Attempts   map[int64]int32 // activity attempts by scheduled event
	Timers     map[string]int64
	TaskFails  []*workflowservice.RespondWorkflowTaskFailedRequest
	Closed     bool
	// Chain starts the next run when one continues as new. Past has the
	// histories of the runs before.
	Chain bool
	Past  []*historypb.History
	// Lose, if set, says whether the answer of an activity's attempt gets lost:
	// the activity has run, and is run again.
	Lose func(activity string, attempt int32) bool
	// Ahead is how far this server's clock is before the database's.
	Ahead time.Duration

	Changed chan struct{} // closed and replaced at every change
}

// NewFrontend serves a frontend on a local port until the test ends.
func NewFrontend(t *testing.T) *Frontend {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &Frontend{t: t, Address: l.Addr().String(), Changed: make(chan struct{}), Attempts: map[int64]int32{}, Timers: map[string]int64{}}
	s := grpc.NewServer()
	workflowservice.RegisterWorkflowServiceServer(s, f)
	go func() { _ = s.Serve(l) }()
	t.Cleanup(s.Stop)
	return f
}

// Notify tells the waiting tests and pollers of a change. Hold Mu.
func (f *Frontend) Notify() {
	close(f.Changed)
	f.Changed = make(chan struct{})
}

func (f *Frontend) add(typ enumspb.EventType, set func(*historypb.HistoryEvent)) int64 {
	e := &historypb.HistoryEvent{EventId: int64(len(f.Events) + 1), EventTime: timestamppb.New(time.Now().Add(f.Ahead)), EventType: typ}
	set(e)
	f.Events = append(f.Events, e)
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

func newRunID() string { return uuid.Must(uuid.NewV7()).String() }

// Start begins an execution. header is the tenant in its nava-tenant header.
func (f *Frontend) Start(id, typ, header string, input ...*commonpb.Payload) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.ID, f.Type, f.RunID = id, typ, newRunID()
	f.Events, f.Closed, f.LastStart, f.Started = nil, false, 0, 0
	f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, startedEvent(id, typ, header, &commonpb.Payloads{Payloads: input}))
	f.setRunIDs()
	f.ScheduleTask()
}

// Resume continues an execution whose history the test wrote. It ends with a
// completed workflow task and whatever came after it.
func (f *Frontend) Resume(id, typ string, events []*historypb.HistoryEvent) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.ID, f.Type, f.RunID, f.Events, f.Closed, f.Started = id, typ, newRunID(), events, false, 0
	for _, e := range events {
		if e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_STARTED {
			f.LastStart = e.GetEventId()
		}
	}
	f.ScheduleTask()
}

// LockIdle locks f when no workflow task is open: a server holds back the
// events that arrive during one.
func (f *Frontend) LockIdle() {
	for {
		f.Mu.Lock()
		if f.Started == 0 {
			return
		}
		changed := f.Changed
		f.Mu.Unlock()
		<-changed
	}
}

// ScheduleTask makes a workflow task due. Hold Mu.
func (f *Frontend) ScheduleTask() {
	f.TaskDue = true
	f.Notify()
}

// Edit changes the history between two workflow tasks.
func (f *Frontend) Edit(change func([]*historypb.HistoryEvent)) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	change(f.Events)
}

// Signal sends the execution a signal. header is the tenant in its nava-tenant header.
// Signals of one call reach the workflow in one task.
func (f *Frontend) Signal(name, header string, inputs ...*commonpb.Payload) {
	h, err := converter.GetDefaultDataConverter().ToPayload(header)
	if err != nil {
		f.t.Fatal(err)
	}
	f.LockIdle()
	defer f.Mu.Unlock()
	for _, p := range inputs {
		f.signaled(name, &commonpb.Header{Fields: map[string]*commonpb.Payload{workerguard.TenantHeader: h}}, &commonpb.Payloads{Payloads: []*commonpb.Payload{p}})
	}
	f.ScheduleTask()
}

func (f *Frontend) signaled(name string, h *commonpb.Header, input *commonpb.Payloads) {
	f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_SIGNALED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_WorkflowExecutionSignaledEventAttributes{WorkflowExecutionSignaledEventAttributes: &historypb.WorkflowExecutionSignaledEventAttributes{
			SignalName: name, Input: input, Header: h,
		}}
	})
}

// SignalWorkflowExecution is part of the WorkflowService. Only the one
// execution is there, by its workflow id.
func (f *Frontend) SignalWorkflowExecution(_ context.Context, r *workflowservice.SignalWorkflowExecutionRequest) (*workflowservice.SignalWorkflowExecutionResponse, error) {
	f.LockIdle()
	defer f.Mu.Unlock()
	if f.Closed || r.GetWorkflowExecution().GetWorkflowId() != f.ID {
		return nil, serviceerror.NewNotFound("workflow not found")
	}
	f.signaled(r.GetSignalName(), r.GetHeader(), r.GetInput())
	f.ScheduleTask()
	return &workflowservice.SignalWorkflowExecutionResponse{}, nil
}

// FireTimers ends every running timer.
func (f *Frontend) FireTimers() {
	f.LockIdle()
	defer f.Mu.Unlock()
	for id, startedID := range f.Timers {
		f.add(enumspb.EVENT_TYPE_TIMER_FIRED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_TimerFiredEventAttributes{TimerFiredEventAttributes: &historypb.TimerFiredEventAttributes{TimerId: id, StartedEventId: startedID}}
		})
	}
	clear(f.Timers)
	f.ScheduleTask()
}

// Await waits until ok holds. ok is called with mu held.
func (f *Frontend) Await(what string, ok func() bool) {
	f.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		f.Mu.Lock()
		done, changed := ok(), f.Changed
		f.Mu.Unlock()
		if done {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			f.t.Fatalf("no %s; history:\n%s", what, f.Dump())
		}
	}
}

// AwaitClose waits for the end of the execution and returns its last event.
func (f *Frontend) AwaitClose() *historypb.HistoryEvent {
	f.t.Helper()
	f.Await("end of the workflow", func() bool { return f.Closed })
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return f.Events[len(f.Events)-1]
}

// AwaitTimer waits until the workflow waits for a timer.
func (f *Frontend) AwaitTimer() {
	f.t.Helper()
	f.Await("timer", func() bool { return len(f.Timers) > 0 && f.Started == 0 && !f.TaskDue })
}

// AwaitTaskFailures waits for n failed workflow tasks and returns the last failure.
func (f *Frontend) AwaitTaskFailures(n int) *failurepb.Failure {
	f.t.Helper()
	f.Await(fmt.Sprintf("%d failed workflow tasks", n), func() bool { return len(f.TaskFails) >= n })
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return f.TaskFails[n-1].GetFailure()
}

// FailedTasks counts the failed workflow tasks.
func (f *Frontend) FailedTasks() int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return len(f.TaskFails)
}

// History is a copy of the events so far.
func (f *Frontend) History() []*historypb.HistoryEvent {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	h, _ := proto.Clone(&historypb.History{Events: f.Events}).(*historypb.History)
	return h.GetEvents()
}

// Dump is everything a server would have recorded, failed workflow tasks
// included.
func (f *Frontend) Dump() string {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	out := ""
	for _, e := range f.Events {
		out += e.String() + "\n"
	}
	for _, r := range f.TaskFails {
		out += r.String() + "\n"
	}
	return out
}

// --- the service --------------------------------------------------------------

// GetSystemInfo is part of the WorkflowService.
func (f *Frontend) GetSystemInfo(context.Context, *workflowservice.GetSystemInfoRequest) (*workflowservice.GetSystemInfoResponse, error) {
	return &workflowservice.GetSystemInfoResponse{Capabilities: &workflowservice.GetSystemInfoResponse_Capabilities{
		SignalAndQueryHeader: true, InternalErrorDifferentiation: true, ActivityFailureIncludeHeartbeat: true, EncodedFailureAttributes: true, SdkMetadata: true,
	}}, nil
}

// DescribeNamespace is part of the WorkflowService.
func (f *Frontend) DescribeNamespace(context.Context, *workflowservice.DescribeNamespaceRequest) (*workflowservice.DescribeNamespaceResponse, error) {
	return &workflowservice.DescribeNamespaceResponse{NamespaceInfo: &namespacepb.NamespaceInfo{Name: "nava"}}, nil
}

// wait blocks a poll until take returns something.
func wait[T any](ctx context.Context, f *Frontend, take func() *T) *T {
	for {
		f.Mu.Lock()
		r, changed := take(), f.Changed
		f.Mu.Unlock()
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

// PollWorkflowTaskQueue is part of the WorkflowService.
func (f *Frontend) PollWorkflowTaskQueue(ctx context.Context, _ *workflowservice.PollWorkflowTaskQueueRequest) (*workflowservice.PollWorkflowTaskQueueResponse, error) {
	r := wait(ctx, f, func() *workflowservice.PollWorkflowTaskQueueResponse {
		if !f.TaskDue || f.Started != 0 || f.Closed {
			return nil
		}
		f.TaskDue = false
		scheduled := f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowTaskScheduledEventAttributes{WorkflowTaskScheduledEventAttributes: &historypb.WorkflowTaskScheduledEventAttributes{TaskQueue: &taskqueuepb.TaskQueue{Name: "tq"}}}
		})
		f.Started = f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_STARTED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowTaskStartedEventAttributes{WorkflowTaskStartedEventAttributes: &historypb.WorkflowTaskStartedEventAttributes{ScheduledEventId: scheduled}}
		})
		events := f.Events
		if f.Sticky {
			events = events[f.LastStart:]
		}
		h, _ := proto.Clone(&historypb.History{Events: events}).(*historypb.History)
		return &workflowservice.PollWorkflowTaskQueueResponse{
			TaskToken: []byte("workflow"), WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: f.ID, RunId: f.RunID},
			WorkflowType: &commonpb.WorkflowType{Name: f.Type}, PreviousStartedEventId: f.LastStart, StartedEventId: f.Started, Attempt: 1,
			History: h, ScheduledTime: timestamppb.Now(), StartedTime: timestamppb.Now(),
		}
	})
	if r == nil {
		return &workflowservice.PollWorkflowTaskQueueResponse{}, nil
	}
	return r, nil
}

// RespondWorkflowTaskFailed is part of the WorkflowService.
func (f *Frontend) RespondWorkflowTaskFailed(_ context.Context, r *workflowservice.RespondWorkflowTaskFailedRequest) (*workflowservice.RespondWorkflowTaskFailedResponse, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.TaskFails = append(f.TaskFails, r)
	// A server records the first failure and retries for ever. The tests need
	// no more than a few.
	f.Events = f.Events[:f.Started-2]
	f.Started = 0
	f.TaskDue = len(f.TaskFails) < 3
	f.Notify()
	return &workflowservice.RespondWorkflowTaskFailedResponse{}, nil
}

// RespondWorkflowTaskCompleted is part of the WorkflowService.
func (f *Frontend) RespondWorkflowTaskCompleted(_ context.Context, r *workflowservice.RespondWorkflowTaskCompletedRequest) (*workflowservice.RespondWorkflowTaskCompletedResponse, error) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.LastStart, f.Started = f.Started, 0
	done := f.add(enumspb.EVENT_TYPE_WORKFLOW_TASK_COMPLETED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_WorkflowTaskCompletedEventAttributes{WorkflowTaskCompletedEventAttributes: &historypb.WorkflowTaskCompletedEventAttributes{
			ScheduledEventId: f.LastStart - 1, StartedEventId: f.LastStart, SdkMetadata: r.GetSdkMetadata(),
		}}
	})
	for _, c := range r.GetCommands() {
		n := len(f.Events)
		f.command(c, done)
		if len(f.Events) > n { // not if the next run has begun
			f.Events[n].UserMetadata = c.GetUserMetadata()
		}
	}
	if r.GetForceCreateNewWorkflowTask() {
		f.TaskDue = true
	}
	f.Notify()
	return &workflowservice.RespondWorkflowTaskCompletedResponse{}, nil
}

func (f *Frontend) command(c *commandpb.Command, done int64) {
	switch c.GetCommandType() {
	case enumspb.COMMAND_TYPE_SCHEDULE_ACTIVITY_TASK:
		a := c.GetScheduleActivityTaskCommandAttributes()
		id := f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, scheduledEvent(a, done))
		f.queueActivity(id, a)
	case enumspb.COMMAND_TYPE_START_TIMER:
		a := c.GetStartTimerCommandAttributes()
		f.Timers[a.GetTimerId()] = f.add(enumspb.EVENT_TYPE_TIMER_STARTED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_TimerStartedEventAttributes{TimerStartedEventAttributes: &historypb.TimerStartedEventAttributes{
				TimerId: a.GetTimerId(), StartToFireTimeout: a.GetStartToFireTimeout(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_CANCEL_TIMER:
		id := c.GetCancelTimerCommandAttributes().GetTimerId()
		f.add(enumspb.EVENT_TYPE_TIMER_CANCELED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_TimerCanceledEventAttributes{TimerCanceledEventAttributes: &historypb.TimerCanceledEventAttributes{
				TimerId: id, StartedEventId: f.Timers[id], WorkflowTaskCompletedEventId: done,
			}}
		})
		delete(f.Timers, id)
	case enumspb.COMMAND_TYPE_RECORD_MARKER:
		a := c.GetRecordMarkerCommandAttributes()
		f.add(enumspb.EVENT_TYPE_MARKER_RECORDED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_MarkerRecordedEventAttributes{MarkerRecordedEventAttributes: &historypb.MarkerRecordedEventAttributes{
				MarkerName: a.GetMarkerName(), Details: a.GetDetails(), Failure: a.GetFailure(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION:
		f.Closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionCompletedEventAttributes{WorkflowExecutionCompletedEventAttributes: &historypb.WorkflowExecutionCompletedEventAttributes{
				Result: c.GetCompleteWorkflowExecutionCommandAttributes().GetResult(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_FAIL_WORKFLOW_EXECUTION:
		f.Closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{
				Failure: c.GetFailWorkflowExecutionCommandAttributes().GetFailure(), WorkflowTaskCompletedEventId: done,
			}}
		})
	case enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION:
		a := c.GetContinueAsNewWorkflowExecutionCommandAttributes()
		f.Closed = true
		f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW, func(e *historypb.HistoryEvent) {
			e.Attributes = &historypb.HistoryEvent_WorkflowExecutionContinuedAsNewEventAttributes{WorkflowExecutionContinuedAsNewEventAttributes: &historypb.WorkflowExecutionContinuedAsNewEventAttributes{
				WorkflowType: a.GetWorkflowType(), Input: a.GetInput(), Header: a.GetHeader(), WorkflowTaskTimeout: a.GetWorkflowTaskTimeout(), WorkflowTaskCompletedEventId: done,
			}}
		})
		if f.Chain {
			f.next(a)
		}
	default:
		f.t.Errorf("the test frontend doesn't know the command %s", c.GetCommandType())
	}
}

// next begins the run that a continue-as-new asks for.
func (f *Frontend) next(a *commandpb.ContinueAsNewWorkflowExecutionCommandAttributes) {
	f.Past = append(f.Past, &historypb.History{Events: f.Events})
	f.RunID, f.Events, f.Closed, f.LastStart, f.Started = newRunID(), nil, false, 0, 0
	f.add(enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, startedEvent(f.ID, a.GetWorkflowType().GetName(), "", a.GetInput()))
	started := f.Events[0].GetWorkflowExecutionStartedEventAttributes()
	started.Header, started.WorkflowTaskTimeout = a.GetHeader(), a.GetWorkflowTaskTimeout()
	f.setRunIDs()
	f.TaskDue = true
}

// setRunIDs puts the run's id into its first event. The SDK seeds a workflow's
// random streams, and so ADK's ids, with it.
func (f *Frontend) setRunIDs() {
	started := f.Events[0].GetWorkflowExecutionStartedEventAttributes()
	started.OriginalExecutionRunId, started.FirstExecutionRunId = f.RunID, f.RunID
}

// lose runs the activity again if its answer is to be lost. Hold Mu.
func (f *Frontend) lose(token []byte) bool {
	var scheduled int64
	if _, err := fmt.Sscanf(string(token), "%d", &scheduled); err != nil {
		f.t.Error(err)
	}
	a := f.Events[scheduled-1].GetActivityTaskScheduledEventAttributes()
	if f.Lose == nil || !f.Lose(a.GetActivityType().GetName(), f.Attempts[scheduled]) {
		return false
	}
	f.queueAgain(scheduled, a)
	return true
}

func (f *Frontend) queueAgain(scheduled int64, a *historypb.ActivityTaskScheduledEventAttributes) {
	f.queueActivity(scheduled, &commandpb.ScheduleActivityTaskCommandAttributes{
		ActivityId: a.GetActivityId(), ActivityType: a.GetActivityType(), Header: a.GetHeader(), Input: a.GetInput(),
		StartToCloseTimeout: a.GetStartToCloseTimeout(), RetryPolicy: a.GetRetryPolicy(),
	})
	f.Notify()
}

// RecordActivityTaskHeartbeat does nothing: no activity times out here.
func (f *Frontend) RecordActivityTaskHeartbeat(context.Context, *workflowservice.RecordActivityTaskHeartbeatRequest) (*workflowservice.RecordActivityTaskHeartbeatResponse, error) {
	return &workflowservice.RecordActivityTaskHeartbeatResponse{}, nil
}

func scheduledEvent(a *commandpb.ScheduleActivityTaskCommandAttributes, done int64) func(*historypb.HistoryEvent) {
	return func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{
			ActivityId: a.GetActivityId(), ActivityType: a.GetActivityType(), TaskQueue: a.GetTaskQueue(), Header: a.GetHeader(), Input: a.GetInput(),
			StartToCloseTimeout: a.GetStartToCloseTimeout(), RetryPolicy: a.GetRetryPolicy(), WorkflowTaskCompletedEventId: done,
		}}
	}
}

func (f *Frontend) queueActivity(scheduled int64, a *commandpb.ScheduleActivityTaskCommandAttributes) {
	f.Attempts[scheduled]++
	f.Activities = append(f.Activities, &workflowservice.PollActivityTaskQueueResponse{
		TaskToken: fmt.Appendf(nil, "%d", scheduled), WorkflowNamespace: "nava", WorkflowType: &commonpb.WorkflowType{Name: f.Type},
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: f.ID, RunId: f.RunID}, ActivityType: a.GetActivityType(), ActivityId: a.GetActivityId(),
		Header: a.GetHeader(), Input: a.GetInput(), Attempt: f.Attempts[scheduled], RetryPolicy: a.GetRetryPolicy(),
		ScheduledTime: timestamppb.Now(), StartedTime: timestamppb.Now(), CurrentAttemptScheduledTime: timestamppb.Now(),
		StartToCloseTimeout: a.GetStartToCloseTimeout(), ScheduleToCloseTimeout: durationpb.New(time.Hour),
	})
}

// PollActivityTaskQueue is part of the WorkflowService.
func (f *Frontend) PollActivityTaskQueue(ctx context.Context, _ *workflowservice.PollActivityTaskQueueRequest) (*workflowservice.PollActivityTaskQueueResponse, error) {
	r := wait(ctx, f, func() *workflowservice.PollActivityTaskQueueResponse {
		if len(f.Activities) == 0 || f.Hold {
			return nil
		}
		a := f.Activities[0]
		f.Activities = f.Activities[1:]
		return a
	})
	if r == nil {
		return &workflowservice.PollActivityTaskQueueResponse{}, nil
	}
	return r, nil
}

// activityStarted records the start of the activity that token names.
func (f *Frontend) activityStarted(token []byte) (scheduled, started int64) {
	if _, err := fmt.Sscanf(string(token), "%d", &scheduled); err != nil {
		f.t.Error(err)
	}
	return scheduled, f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{
			ScheduledEventId: scheduled, Attempt: f.Attempts[scheduled],
		}}
	})
}

// RespondActivityTaskCompleted is part of the WorkflowService.
func (f *Frontend) RespondActivityTaskCompleted(_ context.Context, r *workflowservice.RespondActivityTaskCompletedRequest) (*workflowservice.RespondActivityTaskCompletedResponse, error) {
	f.LockIdle()
	defer f.Mu.Unlock()
	if f.lose(r.GetTaskToken()) {
		return &workflowservice.RespondActivityTaskCompletedResponse{}, nil
	}
	scheduled, started := f.activityStarted(r.GetTaskToken())
	f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, completedEvent(scheduled, started, r.GetResult()))
	f.ScheduleTask()
	return &workflowservice.RespondActivityTaskCompletedResponse{}, nil
}

func completedEvent(scheduled, started int64, result *commonpb.Payloads) func(*historypb.HistoryEvent) {
	return func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{
			Result: result, ScheduledEventId: scheduled, StartedEventId: started,
		}}
	}
}

// RespondActivityTaskFailed is part of the WorkflowService.
func (f *Frontend) RespondActivityTaskFailed(_ context.Context, r *workflowservice.RespondActivityTaskFailedRequest) (*workflowservice.RespondActivityTaskFailedResponse, error) {
	f.LockIdle()
	defer f.Mu.Unlock()
	scheduled, started := f.activityStarted(r.GetTaskToken())
	a := f.Events[scheduled-1].GetActivityTaskScheduledEventAttributes()
	f.add(enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED, func(e *historypb.HistoryEvent) {
		e.Attributes = &historypb.HistoryEvent_ActivityTaskFailedEventAttributes{ActivityTaskFailedEventAttributes: &historypb.ActivityTaskFailedEventAttributes{
			Failure: r.GetFailure(), ScheduledEventId: scheduled, StartedEventId: started, RetryState: enumspb.RETRY_STATE_NON_RETRYABLE_FAILURE,
		}}
	})
	// A retry: the server records no failed attempt but the last.
	if n := a.GetRetryPolicy().GetMaximumAttempts(); !r.GetFailure().GetApplicationFailureInfo().GetNonRetryable() && f.Attempts[scheduled] < n {
		f.Events = f.Events[:len(f.Events)-2]
		f.queueAgain(scheduled, a)
		return &workflowservice.RespondActivityTaskFailedResponse{}, nil
	}
	f.ScheduleTask()
	return &workflowservice.RespondActivityTaskFailedResponse{}, nil
}

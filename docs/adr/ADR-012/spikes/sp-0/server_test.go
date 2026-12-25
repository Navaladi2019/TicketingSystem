package spike

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/temporaltls"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The tests against temporal-server/cmd/server, the server production runs,
// with its Authorizer, mTLS and in-memory SQLite. NAVA_SPIKE_SERVER is the
// binary, NAVA_SPIKE_SERVER_CONFIG is temporal-server/config and
// NAVA_SPIKE_CERTS is a directory cmd/devcerts wrote. It listens on :7233.

const serverAddr = "127.0.0.1:7233"

func tlsOf(cn string) (*tls.Config, error) {
	return temporaltls.Load(config.TemporalTLS{
		CertFile: filepath.Join(st.certs, cn+".pem"), KeyFile: filepath.Join(st.certs, cn+".key"),
		CAFile: filepath.Join(st.certs, "ca.pem"), ServerName: "localhost",
	})
}

func dialAs(cn string, o client.Options) (client.Client, error) {
	tc, err := tlsOf(cn)
	if err != nil {
		return nil, err
	}
	o.HostPort, o.Namespace, o.ConnectionOptions.TLS = serverAddr, "nava", tc
	return client.Dial(o)
}

func startServer(bin string, quiet log.Logger) (stop func(), err error) {
	st.addr, st.server = serverAddr, &syncBuf{}
	if st.certs, err = filepath.Abs(os.Getenv("NAVA_SPIKE_CERTS")); err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "--config", os.Getenv("NAVA_SPIKE_SERVER_CONFIG"), "--env", "development", "--bootstrap")
	cmd.Env = append(os.Environ(), "NAVA_TEMPORAL_CERT_DIR="+filepath.ToSlash(st.certs),
		"NAVA_TEMPORAL_FRONTEND_BIND_IP=127.0.0.1", "NAVA_TEMPORAL_METRICS_ADDR=127.0.0.1:0")
	cmd.Stdout, cmd.Stderr = st.server, st.server
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop = func() { _ = cmd.Process.Kill(); <-done }
	for end := time.Now().Add(patience); ; time.Sleep(time.Second) {
		select {
		case <-done:
			return nil, fmt.Errorf("temporal-server exited: %s", tail(st.server.String()))
		default:
		}
		// The read-only identity reads and ends runs; the relay starts and signals.
		if st.bare, err = dialAs("nava-operator", client.Options{Logger: quiet}); err == nil {
			_, err = st.bare.WorkflowService().DescribeNamespace(context.Background(),
				&workflowservice.DescribeNamespaceRequest{Namespace: "nava"})
		}
		if err == nil {
			st.relay, err = dialAs("nava-relay", client.Options{
				Logger: quiet, ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
			})
		}
		if err == nil {
			return stop, nil
		}
		if time.Now().After(end) {
			stop()
			return nil, fmt.Errorf("temporal-server not ready: %w: %s", err, tail(st.server.String()))
		}
	}
}

func tail(s string) string { return s[max(0, len(s)-4000):] }

func devServerOnly(t *testing.T, why string) {
	t.Helper()
	if st.certs != "" {
		t.Skip("dev server only: " + why)
	}
}

// deniedFor waits for the Authorizer's log line that names id and reason.
func deniedFor(t *testing.T, id, reason string) {
	t.Helper()
	eventually(t, "server denial "+reason+" for "+id, func() bool {
		for _, l := range strings.Split(st.server.String(), "\n") {
			if strings.Contains(l, id) && strings.Contains(l, reason) {
				return true
			}
		}
		return false
	})
}

// requireNoServerDenial fails t if the Authorizer refused any call while t ran.
func requireNoServerDenial(t *testing.T) {
	t.Helper()
	if st.server == nil {
		return
	}
	before := len(st.server.String())
	t.Cleanup(func() {
		lines := strings.Split(st.server.String()[before:], "\n")
		t.Logf("SERVER %d log lines while the sample ran", len(lines))
		for _, l := range lines {
			if strings.Contains(l, "Temporal API call denied") {
				t.Errorf("server denial: %s", l)
			}
		}
	})
}

func exists(t *testing.T, id string) bool {
	t.Helper()
	_, err := st.bare.DescribeWorkflowExecution(t.Context(), id, "")
	var nf *serviceerror.NotFound
	if err != nil && !errors.As(err, &nf) {
		t.Fatal(err)
	}
	return err == nil
}

// (b), server policy: what the server itself refuses, with no guard in the way.
func TestServerPolicy(t *testing.T) {
	if st.certs == "" {
		t.Skip("needs NAVA_SPIKE_SERVER")
	}
	agentID := func(tenant uuid.UUID) string { return adkhost.ChildID(tenant, uuid.New()) }

	t.Run("no other identity starts or signals an agent", func(t *testing.T) {
		for _, cn := range []string{"nava-core", "nava-operator", "nava-offboard", "nava-worker", "nava-unknown"} {
			tc, err := tlsOf(cn)
			if err != nil {
				t.Fatal(err)
			}
			// A raw stub: the SDK client's own first call could be the one refused.
			conn, err := grpc.NewClient(serverAddr, grpc.WithTransportCredentials(credentials.NewTLS(tc)))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			ws, id := workflowservice.NewWorkflowServiceClient(conn), agentID(uuid.New())
			_, err = ws.StartWorkflowExecution(t.Context(), &workflowservice.StartWorkflowExecutionRequest{
				Namespace: "nava", WorkflowId: id, WorkflowType: &commonpb.WorkflowType{Name: claimcheck.WorkflowType},
				TaskQueue: &taskqueuepb.TaskQueue{Name: queueCur}, RequestId: uuid.NewString(),
			})
			if grpcstatus.Code(err) != codes.PermissionDenied {
				t.Errorf("%s start: %v", cn, err)
			}
			_, err = ws.SignalWorkflowExecution(t.Context(), &workflowservice.SignalWorkflowExecutionRequest{
				Namespace: "nava", WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: id}, SignalName: adkhost.WakeSignal,
			})
			if grpcstatus.Code(err) != codes.PermissionDenied {
				t.Errorf("%s signal: %v", cn, err)
			}
		}
	})

	t.Run("the relay cannot start one", func(t *testing.T) {
		tenant := uuid.New()
		id, ctx := agentID(tenant), workerguard.ContextWithTenant(t.Context(), tenant)
		o := client.StartWorkflowOptions{ID: id, TaskQueue: queueCur}
		var pd *serviceerror.PermissionDenied
		if _, err := st.relay.ExecuteWorkflow(ctx, o, claimcheck.WorkflowType, adkhost.Start{RunID: uuid.New()}); !errors.As(err, &pd) {
			t.Errorf("start: %v", err)
		}
		if _, err := st.relay.SignalWithStartWorkflow(ctx, id, adkhost.WakeSignal, adkhost.Wake{OutboxID: uuid.New()}, o,
			claimcheck.WorkflowType, adkhost.Start{RunID: uuid.New()}); !errors.As(err, &pd) {
			t.Errorf("signal with start: %v", err)
		}
		deniedFor(t, id, "workflow_type_not_allowed")
	})

	t.Run("a worker cannot poll another pin's queue", func(t *testing.T) {
		c, err := dialAs("nava-worker", client.Options{Logger: log.NewStructuredLogger(nopSlog())})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, err = c.WorkflowService().PollWorkflowTaskQueue(t.Context(), &workflowservice.PollWorkflowTaskQueueRequest{
			Namespace: "nava", TaskQueue: &taskqueuepb.TaskQueue{Name: queuePrev, Kind: enumspb.TASK_QUEUE_KIND_NORMAL},
		})
		var pd *serviceerror.PermissionDenied
		if !errors.As(err, &pd) {
			t.Errorf("poll: %v", err)
		}
	})

	// An interpreter with no guard at all, so only the server can refuse.
	a, b := uuid.New(), uuid.New()
	for _, tc := range []struct{ name, child, queue, reason string }{
		{"control: own tenant and pin", agentID(a), queueCur, ""},
		{"another tenant", agentID(b), queueCur, "command_cross_tenant"},
		{"another pin's queue", agentID(a), queuePrev, "task_queue_not_allowed"},
		{"the interpreter's queue", agentID(a), "nava-tq", "task_queue_not_allowed"},
		{"an id of another kind", "t:" + a.String() + ":wf:" + uuid.NewString(), queueCur, "workflow_type_not_allowed"},
	} {
		t.Run("child: "+tc.name, func(t *testing.T) {
			c, err := dialAs("nava-worker", client.Options{
				Logger: log.NewStructuredLogger(nopSlog()), WorkerHeartbeatInterval: -1,
				ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			w := worker.New(c, "nava-tq", worker.Options{})
			w.RegisterWorkflowWithOptions(func(ctx workflow.Context, _ adkhost.Start) error {
				ctx = workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{WorkflowID: tc.child, TaskQueue: tc.queue})
				return workflow.ExecuteChildWorkflow(ctx, claimcheck.WorkflowType, adkhost.Start{RunID: uuid.New()}).
					GetChildWorkflowExecution().Get(ctx, nil)
			}, workflow.RegisterOptions{Name: adkhost.ParentType})
			if err := w.Start(); err != nil {
				t.Fatal(err)
			}
			defer w.Stop()
			parent := "t:" + a.String() + ":nava.interpreter:" + uuid.NewString()
			ctx := workerguard.ContextWithTenant(t.Context(), a)
			if _, err := st.relay.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: parent, TaskQueue: "nava-tq"},
				adkhost.ParentType, adkhost.Start{RunID: uuid.New()}); err != nil {
				t.Fatal(err)
			}
			defer func() {
				for _, id := range []string{parent, tc.child} {
					_ = st.bare.TerminateWorkflow(context.Background(), id, "", "test cleanup")
				}
			}()
			if tc.reason == "" {
				eventually(t, "the allowed child starts", func() bool { return exists(t, tc.child) })
				return
			}
			deniedFor(t, tc.child, tc.reason)
			if exists(t, tc.child) {
				t.Error("the refused child was started")
			}
		})
	}
}

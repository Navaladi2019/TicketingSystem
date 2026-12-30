// Package runchecktest is an in-process Temporal frontend for tests of
// runcheck and its adapter. Production code never imports it.
package runchecktest

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"

	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"google.golang.org/grpc"
)

// Response is the describe call's.
type Response = workflowservice.DescribeWorkflowExecutionResponse

// Request is the describe call's.
type Request = workflowservice.DescribeWorkflowExecutionRequest

// Frontend answers DescribeWorkflowExecution and nothing else. An error it
// returns reaches the caller through gRPC and the SDK, as a real one does.
type Frontend struct {
	workflowservice.UnimplementedWorkflowServiceServer

	// Answer is called with the workflow id of every describe.
	Answer func(ctx context.Context, workflowID string) (*Response, error)

	mu   sync.Mutex
	asks []*Request
}

// DescribeWorkflowExecution records req and answers with Answer.
func (f *Frontend) DescribeWorkflowExecution(ctx context.Context, req *Request) (*Response, error) {
	f.mu.Lock()
	f.asks = append(f.asks, req)
	f.mu.Unlock()
	resp, err := f.Answer(ctx, req.GetExecution().GetWorkflowId())
	if err != nil {
		return nil, serviceerror.ToStatus(err).Err()
	}
	return resp, nil
}

// Asks are the describes so far.
func (f *Frontend) Asks() []*Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Request(nil), f.asks...)
}

// Dial serves f until the test ends and returns a client of it.
func Dial(t *testing.T, f *Frontend) client.Client {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	workflowservice.RegisterWorkflowServiceServer(srv, f)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	c, err := client.NewLazyClient(client.Options{HostPort: lis.Addr().String(), Namespace: "nava",
		Logger: tlog.NewStructuredLogger(slog.New(slog.DiscardHandler))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

package temporalruns_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/Navaladi2019/TicketingSystem/internal/offboard"
	"github.com/Navaladi2019/TicketingSystem/internal/offboard/temporalruns"
)

const tenantText = "0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90"

func tenantA() uuid.UUID { return uuid.MustParse(tenantText) }
func tenantB() uuid.UUID { return uuid.MustParse("7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f") }

var _ offboard.TenantRuns = (*temporalruns.Runs)(nil)

// frontend is an in-process Temporal frontend that, like ours, serves the
// nava-offboard certificate List and Terminate and nothing else: any other
// call, the SDK's own GetSystemInfo included, is recorded and refused.
type frontend struct {
	workflowservice.UnimplementedWorkflowServiceServer

	mu         sync.Mutex
	pages      [][]string // one list response each
	lists      []*workflowservice.ListWorkflowExecutionsRequest
	terminates []*workflowservice.TerminateWorkflowExecutionRequest
	other      []string
	err        error
}

func (f *frontend) ListWorkflowExecutions(_ context.Context, req *workflowservice.ListWorkflowExecutionsRequest) (*workflowservice.ListWorkflowExecutionsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists = append(f.lists, req)
	if f.err != nil {
		return nil, serviceerror.ToStatus(f.err).Err()
	}
	page := 0
	if tok := req.GetNextPageToken(); len(tok) > 0 {
		page = int(tok[0])
	}
	resp := &workflowservice.ListWorkflowExecutionsResponse{}
	if page < len(f.pages) {
		for _, id := range f.pages[page] {
			resp.Executions = append(resp.Executions, &workflowpb.WorkflowExecutionInfo{Execution: &commonpb.WorkflowExecution{WorkflowId: id, RunId: "run"}})
		}
	}
	if page+1 < len(f.pages) {
		resp.NextPageToken = []byte{byte(page + 1)}
	}
	return resp, nil
}

func (f *frontend) TerminateWorkflowExecution(_ context.Context, req *workflowservice.TerminateWorkflowExecutionRequest) (*workflowservice.TerminateWorkflowExecutionResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminates = append(f.terminates, req)
	if f.err != nil {
		return nil, serviceerror.ToStatus(f.err).Err()
	}
	return &workflowservice.TerminateWorkflowExecutionResponse{}, nil
}

// start serves f over mTLS and returns the adapter dialing it.
func start(t *testing.T, f *frontend) *temporalruns.Runs {
	t.Helper()
	pair, pool := selfSigned(t)
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{pair}, ClientCAs: pool,
			ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS12})),
		grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			if m := info.FullMethod; !strings.HasSuffix(m, "/ListWorkflowExecutions") && !strings.HasSuffix(m, "/TerminateWorkflowExecution") {
				f.mu.Lock()
				f.other = append(f.other, m)
				f.mu.Unlock()
				return nil, serviceerror.ToStatus(serviceerror.NewPermissionDenied("Request unauthorized.", "")).Err()
			}
			return h(ctx, req)
		}))
	workflowservice.RegisterWorkflowServiceServer(srv, f)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	r, err := temporalruns.Dial(lis.Addr().String(), &tls.Config{Certificates: []tls.Certificate{pair}, RootCAs: pool,
		ServerName: "localhost", MinVersion: tls.VersionTLS12}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

// selfSigned is one certificate that is its own CA, for both ends.
func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "nava-offboard"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// The query is written out here, not built: the server's allow-list matches
// this string and nothing else (temporal-server/authz, offboardListQuery).
func TestListOpenSendsTheAllowListedQueryAndReadsEveryPage(t *testing.T) {
	a := "t:" + tenantText + ":"
	f := &frontend{pages: [][]string{{a + "1", a + "2"}, {a + "2", a + "3"}, {}}}
	got, err := start(t, f).ListOpen(ctx(t), tenantA())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{a + "1", a + "2", a + "3"}; !slices.Equal(got, want) {
		t.Errorf("ListOpen = %v, want %v", got, want)
	}
	if len(f.lists) != 3 {
		t.Fatalf("%d list calls, want 3", len(f.lists))
	}
	const want = "WorkflowId STARTS_WITH 't:0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90:' AND ExecutionStatus = 'Running'"
	for i, req := range f.lists {
		if req.GetNamespace() != "nava" || req.GetQuery() != want {
			t.Errorf("list %d: namespace %q, query %q; want nava, %q", i, req.GetNamespace(), req.GetQuery(), want)
		}
	}
	if len(f.other) != 0 {
		t.Errorf("the adapter also called %v, which the server refuses", f.other)
	}
}

// A listed id of another tenant means the list is wrong: an error, not a skip.
func TestListOpenRefusesAForeignID(t *testing.T) {
	f := &frontend{pages: [][]string{{"t:" + tenantText + ":1", "t:" + tenantB().String() + ":1"}}}
	if got, err := start(t, f).ListOpen(ctx(t), tenantA()); !errors.Is(err, offboard.ErrForeignWorkflowID) || got != nil {
		t.Errorf("ListOpen = %v, %v; want nil, ErrForeignWorkflowID", got, err)
	}
}

func TestTerminateNamesTheIDWithNoRunID(t *testing.T) {
	f := &frontend{}
	id := "t:" + tenantText + ":nava.interpreter:1"
	if err := start(t, f).Terminate(ctx(t), tenantA(), id, "offboarding"); err != nil {
		t.Fatal(err)
	}
	if len(f.terminates) != 1 {
		t.Fatalf("%d terminate calls, want 1", len(f.terminates))
	}
	req := f.terminates[0]
	if req.GetNamespace() != "nava" || req.GetWorkflowExecution().GetWorkflowId() != id || req.GetReason() != "offboarding" ||
		req.GetWorkflowExecution().GetRunId() != "" || req.GetFirstExecutionRunId() != "" || len(req.GetLinks()) != 0 {
		t.Errorf("request = %v; want namespace nava, id %s, reason offboarding, no run id, no links", req, id)
	}
	if len(f.other) != 0 {
		t.Errorf("the adapter also called %v, which the server refuses", f.other)
	}
}

// The server cannot tell tenants apart for this certificate, so the adapter
// refuses before any call.
func TestTerminateRefusesAForeignIDWithoutACall(t *testing.T) {
	f := &frontend{}
	r := start(t, f)
	for name, id := range map[string]string{
		"other tenant (t:<B>:)":    "t:" + tenantB().String() + ":1",
		"longer tenant (t:<A>x:)":  "t:" + tenantText + "x:1",
		"upper-case tenant":        "t:" + strings.ToUpper(tenantText) + ":1",
		"no rest separator":        "t:" + tenantText,
		"Temporal's own workflow":  "temporal-sys-scheduler:nightly",
		"prefix not at the start":  "x:t:" + tenantText + ":1",
		"empty (a whole-list try)": "",
	} {
		if err := r.Terminate(ctx(t), tenantA(), id, "offboarding"); !errors.Is(err, offboard.ErrForeignWorkflowID) {
			t.Errorf("%s: err = %v, want ErrForeignWorkflowID", name, err)
		}
	}
	if err := r.Terminate(ctx(t), uuid.Nil, "t:"+uuid.Nil.String()+":1", "offboarding"); err == nil {
		t.Error("the nil tenant was accepted by Terminate")
	}
	if _, err := r.ListOpen(ctx(t), uuid.Nil); err == nil {
		t.Error("the nil tenant was accepted by ListOpen")
	}
	if len(f.terminates)+len(f.lists) != 0 {
		t.Errorf("the server was called: %v %v", f.terminates, f.lists)
	}
}

func TestTerminateOnAnEndedRunSucceeds(t *testing.T) {
	f := &frontend{}
	r := start(t, f)
	id := "t:" + tenantText + ":1"
	for _, msg := range []string{"workflow execution already completed", "workflow execution not found"} { // server v1.29.7 history consts
		f.err = serviceerror.NewNotFound(msg)
		if err := r.Terminate(ctx(t), tenantA(), id, "offboarding"); err != nil {
			t.Errorf("%s: err = %v, want nil", msg, err)
		}
	}
}

// Anything else is an error: a refused certificate or a missing namespace must
// never read as "already ended".
func TestOtherErrorsAreReturned(t *testing.T) {
	f := &frontend{}
	r := start(t, f)
	for name, e := range map[string]error{
		"denied":            serviceerror.NewPermissionDenied("Request unauthorized.", ""),
		"no namespace":      serviceerror.NewNamespaceNotFound("nava"),
		"invalid argument":  serviceerror.NewInvalidArgument("bad"),
		"failed precondion": serviceerror.NewFailedPrecondition("no"),
	} {
		f.err = e
		if err := r.Terminate(ctx(t), tenantA(), "t:"+tenantText+":1", "offboarding"); err == nil {
			t.Errorf("%s: Terminate returned nil", name)
		}
		if _, err := r.ListOpen(ctx(t), tenantA()); err == nil {
			t.Errorf("%s: ListOpen returned nil", name)
		}
	}
	f.err = serviceerror.NewPermissionDenied("Request unauthorized.", "")
	var denied *serviceerror.PermissionDenied
	if err := r.Terminate(ctx(t), tenantA(), "t:"+tenantText+":1", "offboarding"); !errors.As(err, &denied) {
		t.Errorf("the cause is lost: %v", err)
	}
}

// The identity is the certificate, so there is no plaintext mode.
func TestDialNeedsTLSAndAnAddress(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	if _, err := temporalruns.Dial("127.0.0.1:7233", nil, log); err == nil {
		t.Error("no TLS config accepted")
	}
	if _, err := temporalruns.Dial("127.0.0.1:7233", &tls.Config{MinVersion: tls.VersionTLS12}, log); err == nil {
		t.Error("a TLS config with no client certificate accepted")
	}
	if _, err := temporalruns.Dial("", &tls.Config{Certificates: make([]tls.Certificate, 1), MinVersion: tls.VersionTLS12}, log); err == nil {
		t.Error("no address accepted: the SDK would dial localhost:7233")
	}
}

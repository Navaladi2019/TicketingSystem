// Package spike holds the SP-0 tests (TICK-1339): the same sample on Google
// ADK and on our own loop, against a Temporal dev server, a real PostgreSQL
// under FORCE RLS and worker processes the tests kill. Run it with
//
//	go test -count=1 -p 1 -v .
//
// It needs Docker, or NAVA_SPIKE_PG set to a superuser URL of a throwaway
// PostgreSQL. NAVA_SPIKE_CUR and NAVA_SPIKE_PREV name worker binaries already
// built from go.mod and go.prev.mod. NAVA_SPIKE_SERVER runs the tests against
// our own Temporal server and its Authorizer instead (server_test.go). docs/quality/ai-loop-host-spike.md maps each test to a
// criterion.
package spike

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

const (
	patience = 3 * time.Minute // the host may be busy
	hostADK  = "adk"
	hostLoop = "loop"
	// One queue per pin (D3-ADK (5)).
	queueCur  = "nava-agent-gadk1.0.0-adk2.8.0"
	queuePrev = "nava-agent-gadk1.0.0-adk2.7.1"
)

type stack struct {
	addr, pg  string // pg is the worker role's URL
	super     *pgxpool.Pool
	db        *rows.DB
	relay     client.Client // carries the header, as nava-relay does
	bare      client.Client // no propagator: no header
	cur, prev string        // worker binaries, one per ADK pin
	certs     string        // devcerts directory; set only against the real server
	server    *syncBuf      // the real server's log
}

var st stack

func TestMain(m *testing.M) {
	code, err := setup(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup:", err)
		code = 1
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "aispike")
	if err != nil {
		return 1, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	super := os.Getenv("NAVA_SPIKE_PG")
	if super == "" {
		name := "aispike-" + uuid.NewString()[:8]
		if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-e", "POSTGRES_PASSWORD=spike",
			"-p", "127.0.0.1::5432", "postgres:16.10").CombinedOutput(); err != nil {
			return 1, fmt.Errorf("docker run: %w: %s", err, out)
		}
		defer func() { _ = exec.Command("docker", "rm", "-f", name).Run() }()
		out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
		if err != nil {
			return 1, err
		}
		super = "postgres://postgres:spike@" + strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]) + "/postgres?sslmode=disable"
	}
	if st.super, err = pgxpool.New(ctx, super); err != nil {
		return 1, err
	}
	for start := time.Now(); st.super.Ping(ctx) != nil; time.Sleep(500 * time.Millisecond) {
		if time.Since(start) > patience {
			return 1, fmt.Errorf("postgres not ready")
		}
	}
	db := "aispike_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	for _, q := range []string{"DROP ROLE IF EXISTS spike_worker", "CREATE DATABASE " + db} {
		if _, err := st.super.Exec(ctx, q); err != nil {
			return 1, err
		}
	}
	u, err := url.Parse(super)
	if err != nil {
		return 1, err
	}
	u.Path = "/" + db
	st.super.Close()
	if st.super, err = pgxpool.New(ctx, u.String()); err != nil {
		return 1, err
	}
	if _, err := st.super.Exec(ctx, rows.Schema, pgx.QueryExecModeSimpleProtocol); err != nil {
		return 1, fmt.Errorf("schema: %w", err)
	}
	u.User = url.UserPassword("spike_worker", "spike")
	st.pg = u.String()
	pool, err := pgxpool.New(ctx, st.pg)
	if err != nil {
		return 1, err
	}
	st.db = &rows.DB{Pool: pool}

	exe := ""
	if filepath.Separator == '\\' {
		exe = ".exe"
	}
	for _, b := range []struct {
		out      *string
		mod, env string
	}{{&st.cur, "go.mod", "NAVA_SPIKE_CUR"}, {&st.prev, "go.prev.mod", "NAVA_SPIKE_PREV"}} {
		if *b.out = os.Getenv(b.env); *b.out != "" {
			continue
		}
		*b.out = filepath.Join(dir, "spikeworker-"+strings.TrimSuffix(b.mod, ".mod")+exe)
		cmd := exec.Command("go", "build", "-modfile="+b.mod, "-o", *b.out, "./cmd/spikeworker")
		if out, err := cmd.CombinedOutput(); err != nil {
			return 1, fmt.Errorf("build %s: %w: %s", b.mod, err, out)
		}
	}

	quiet := log.NewStructuredLogger(nopSlog())
	if bin := os.Getenv("NAVA_SPIKE_SERVER"); bin != "" {
		stop, err := startServer(bin, quiet)
		if err != nil {
			return 1, err
		}
		defer stop()
		return m.Run(), nil
	}
	srv, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{
		ExistingPath:  os.Getenv("NAVA_TEMPORAL_CLI"),
		ClientOptions: &client.Options{Namespace: "nava", Logger: quiet},
		LogLevel:      "error", Stdout: io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		return 1, fmt.Errorf("temporal dev server: %w", err)
	}
	defer func() { _ = srv.Stop() }()
	st.addr = srv.FrontendHostPort()
	opts := client.Options{HostPort: st.addr, Namespace: "nava", Logger: quiet}
	if st.bare, err = client.Dial(opts); err != nil {
		return 1, err
	}
	opts.ContextPropagators = []workflow.ContextPropagator{workerguard.Propagator{}}
	if st.relay, err = client.Dial(opts); err != nil {
		return 1, err
	}
	return m.Run(), nil
}

// --- worker processes ---------------------------------------------------------

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type proc struct {
	cmd      *exec.Cmd
	out, log syncBuf
	done     chan struct{}
}

func startWorker(t *testing.T, bin, host, queue string, extra ...string) *proc {
	t.Helper()
	p := &proc{done: make(chan struct{})}
	args := []string{"-host", host, "-addr", st.addr, "-pg", st.pg, "-queue", queue, "-certs", st.certs}
	p.cmd = exec.Command(bin, append(args, extra...)...)
	p.cmd.Stdout, p.cmd.Stderr = &p.out, &p.log
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		p.kill()
		if t.Failed() {
			l := p.log.String()
			t.Logf("worker %s %s log:\n%s", host, queue, l[max(0, len(l)-6000):])
		}
	})
	eventually(t, "worker ready", func() bool {
		select {
		case <-p.done:
			t.Fatalf("worker exited: %s", p.log.String())
		default:
		}
		return strings.Contains(p.out.String(), "ready")
	})
	return p
}

// kill is a process death: no graceful stop, no completed activities.
func (p *proc) kill() { _ = p.cmd.Process.Kill(); <-p.done }

func (p *proc) waitCrash(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(patience):
		t.Fatalf("worker did not reach its crash point: %s", p.log.String())
	}
	if c := p.cmd.ProcessState.ExitCode(); c != 3 {
		t.Fatalf("worker exit code %d, want the crash code 3", c)
	}
}

// errors returns the ERROR lines: guard denials and claim-check alerts.
func (p *proc) errors() (out []string) {
	for _, l := range strings.Split(p.log.String(), "\n") {
		if strings.Contains(l, `"level":"ERROR"`) {
			out = append(out, l)
		}
	}
	return out
}

func replay(t *testing.T, bin, host string, h *historypb.History) (r struct {
	ADK, Error   string
	Loads, Saves int64
}, logs string,
) {
	t.Helper()
	b, err := protojson.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "h.json")
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-host", host, "-pg", st.pg, "-replay", f)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("replay: %v: %s", err, errb.String())
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("replay report %q: %v", out.String(), err)
	}
	return r, errb.String()
}

// --- runs ---------------------------------------------------------------------

type sample struct {
	host           string
	tenant         uuid.UUID
	id             uuid.UUID
	parent, target string // the started workflow, and the one a wake goes to
}

func start(t *testing.T, host string, r rows.Run) sample {
	t.Helper()
	s := sample{host: host, tenant: uuid.New(), id: uuid.New()}
	s.parent = "t:" + s.tenant.String() + ":nava.interpreter:" + uuid.NewString()
	s.target = s.parent
	if host == hostADK {
		s.target = adkhost.ChildID(s.tenant, s.id)
	}
	r.ID = s.id
	r.Ticket = "printer on fire " + model.TicketCanary
	if err := st.db.CreateRun(t.Context(), s.tenant, s.target, r); err != nil {
		t.Fatal(err)
	}
	ctx := workerguard.ContextWithTenant(t.Context(), s.tenant)
	if _, err := st.relay.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: s.parent, TaskQueue: "nava-tq"},
		adkhost.ParentType, adkhost.Start{RunID: s.id}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, id := range []string{s.parent, s.target} {
			if t.Failed() {
				dump(t, id)
			}
			_ = st.bare.TerminateWorkflow(context.Background(), id, "", "test cleanup")
		}
	})
	return s
}

// startOn starts a nava.agent run on queue itself, with no parent.
func startOn(t *testing.T, queue string) sample {
	t.Helper()
	s := sample{host: hostADK, tenant: uuid.New(), id: uuid.New()}
	s.target = adkhost.ChildID(s.tenant, s.id)
	s.parent = s.target
	if err := st.db.CreateRun(t.Context(), s.tenant, s.target, rows.Run{ID: s.id, Ticket: "printer on fire " + model.TicketCanary}); err != nil {
		t.Fatal(err)
	}
	ctx := workerguard.ContextWithTenant(t.Context(), s.tenant)
	if _, err := st.relay.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: s.target, TaskQueue: queue},
		"nava.agent", adkhost.Start{RunID: s.id}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.bare.TerminateWorkflow(context.Background(), s.target, "", "test cleanup") })
	return s
}

func (s sample) row(t *testing.T) rows.Run {
	t.Helper()
	r, err := st.db.RunOf(t.Context(), s.tenant, s.target)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (s sample) waitPending(t *testing.T, tool string) {
	t.Helper()
	eventually(t, tool+" waits for approval", func() bool {
		all, err := st.db.Suggestions(t.Context(), s.tenant, s.id)
		for _, x := range all {
			if err == nil && x.Tool == tool && x.Decision == rows.Pending {
				return true
			}
		}
		return false
	})
}

// wake is the relay's doorbell: an id, never the decision.
func (s sample) wake(t *testing.T) {
	t.Helper()
	ctx := workerguard.ContextWithTenant(t.Context(), s.tenant)
	if err := st.relay.SignalWorkflow(ctx, s.target, "", adkhost.WakeSignal, adkhost.Wake{OutboxID: uuid.New()}); err != nil {
		t.Fatal(err)
	}
}

func (s sample) decide(t *testing.T, tool, decision string) {
	t.Helper()
	s.waitPending(t, tool)
	if err := st.db.Decide(t.Context(), s.tenant, s.id, tool, decision); err != nil {
		t.Fatal(err)
	}
	s.wake(t)
}

func (s sample) waitStatus(t *testing.T, want string) rows.Run {
	t.Helper()
	eventually(t, "run "+want, func() bool { return s.row(t).Status == want })
	// The parent closes too.
	eventually(t, "parent closed", func() bool { return status(t, s.parent) != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING })
	return s.row(t)
}

func status(t *testing.T, id string) enumspb.WorkflowExecutionStatus {
	t.Helper()
	d, err := st.bare.DescribeWorkflowExecution(t.Context(), id, "")
	if err != nil {
		return enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED
	}
	return d.GetWorkflowExecutionInfo().GetStatus()
}

// count reads one integer as the superuser.
func (s sample) count(t *testing.T, sql string) (n int) {
	t.Helper()
	if err := st.super.QueryRow(t.Context(), sql, s.tenant).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (s sample) effects(t *testing.T, tool string) int {
	return s.count(t, `SELECT count(*) FROM effect WHERE tenant_id = $1 AND tool = '`+tool+`'`)
}

func (s sample) modelCalls(t *testing.T) int {
	return s.count(t, `SELECT count(*) FROM model_call WHERE tenant_id = $1`)
}

// chain returns the history of every run of id, oldest first.
func chain(t *testing.T, id string) (out []*historypb.History) {
	t.Helper()
	d, err := st.bare.DescribeWorkflowExecution(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	run := d.GetWorkflowExecutionInfo().GetExecution().GetRunId()
	for run != "" {
		h := &historypb.History{}
		it := st.bare.GetWorkflowHistory(t.Context(), id, run, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for it.HasNext() {
			ev, err := it.Next()
			if err != nil {
				t.Fatal(err)
			}
			h.Events = append(h.Events, ev)
		}
		out = append([]*historypb.History{h}, out...)
		run = h.Events[0].GetWorkflowExecutionStartedEventAttributes().GetContinuedExecutionRunId()
	}
	return out
}

func (s sample) histories(t *testing.T) []*historypb.History {
	t.Helper()
	hs := chain(t, s.parent)
	if s.target != s.parent {
		hs = append(hs, chain(t, s.target)...)
	}
	return hs
}

// requireNoText scans the encoded bytes of every history, so payload data is
// seen raw and not as base64.
func requireNoText(t *testing.T, hs []*historypb.History) {
	t.Helper()
	for i, h := range hs {
		b, err := proto.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range model.Canaries() {
			if bytes.Contains(b, []byte(c)) {
				t.Errorf("history %d holds %s", i, c)
			}
		}
	}
}

// dump logs the last events of a failed test's run.
func dump(t *testing.T, id string) {
	it := st.bare.GetWorkflowHistory(context.Background(), id, "", false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var lines []string
	for it.HasNext() {
		ev, err := it.Next()
		if err != nil {
			t.Logf("history of %s: %v", id, err)
			return
		}
		l := protojson.Format(ev)
		lines = append(lines, l[:min(len(l), 700)])
	}
	t.Logf("history of %s, %d events, last:\n%s", id, len(lines), strings.Join(lines[max(0, len(lines)-6):], "\n"))
}

func scheduled(hs []*historypb.History, activity string) (n int) {
	for _, h := range hs {
		for _, e := range h.Events {
			if e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() == activity {
				n++
			}
		}
	}
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

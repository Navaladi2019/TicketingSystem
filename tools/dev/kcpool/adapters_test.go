package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is not a test: the tests below run this binary as the
// InstaBox CLI (KCPOOL_INSTABOX) to exercise the real adapters without a network.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("KCPOOL_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if log := os.Getenv("KCPOOL_HELPER_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		_, _ = fmt.Fprintln(f, strings.Join(args, " "))
		_ = f.Close()
	}
	if os.Getenv("KCPOOL_HELPER_FAIL") == args[0] {
		_, _ = fmt.Fprintln(os.Stderr, "failed with key "+os.Getenv("INSTABOX_API_KEY"))
		os.Exit(1)
	}
	switch args[0] {
	case "ls":
		out := os.Getenv("KCPOOL_HELPER_LS")
		if out == "" {
			out = `[{"name":"b1","state":"running","cooldownUntil":null}]`
		}
		fmt.Println(out)
	case "exec":
		code, _ := strconv.Atoi(os.Getenv("KCPOOL_HELPER_EXIT"))
		timedOut := os.Getenv("KCPOOL_HELPER_TIMEOUT") == "1"
		fmt.Printf(`{"stdout":"ok\n","stderr":"","exitCode":%d,"timedOut":%v}`+"\n", code, timedOut)
	case "port-forward":
		for _, a := range args[2:] {
			l, _, _ := strings.Cut(a, ":")
			ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+l)
			if err != nil {
				os.Exit(3)
			}
			defer func() { _ = ln.Close() }()
		}
		time.Sleep(time.Minute)
	case "echo":
		fmt.Println(strings.Join(args[1:], " "), os.Getenv("KCPOOL_X"))
		if os.Getenv("KCPOOL_HELPER_EXIT") != "" {
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func helperEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{"KCPOOL_HELPER=1", "KCPOOL_INSTABOX=" + exe + " -test.run=TestHelperProcess --", "INSTABOX_API_KEY=ibk_secret1", "INSTABOX_API_KEY_2=ibk_secret2"}, extra...)
}

func TestInstaboxAdapterAgainstAFakeCLI(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	ib := newInstabox(helperEnv(t, "KCPOOL_HELPER_LOG="+log, `KCPOOL_HELPER_LS=[{"name":"idle","state":"suspended","cooldownUntil":null},{"name":"up","state":"running","cooldownUntil":"2026-12-04T10:05:00Z"}]`))
	info, err := ib.Inspect(t.Context(), 1)
	if err != nil || !info.Reachable || info.Box == nil || info.Box.Name != "up" || info.Box.CooldownUntil.IsZero() {
		t.Fatalf("a running box wins: %+v %v", info, err)
	}
	if err := ib.Create(t.Context(), 2, "nava-dev-2"); err != nil {
		t.Fatal(err)
	}
	if err := ib.Resume(t.Context(), 1, "up"); err != nil {
		t.Fatal(err)
	}
	if err := ib.Stop(t.Context(), 1, "up"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	for _, want := range []string{"create --name nava-dev-2 --template agent-browser", "resume up", "stop up"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing call %q in:\n%s", want, b)
		}
	}
	// A stopped box is started, not resumed.
	ib = newInstabox(helperEnv(t, "KCPOOL_HELPER_LOG="+log, `KCPOOL_HELPER_LS=[{"name":"s","state":"stopped","cooldownUntil":null}]`))
	if err := ib.Resume(t.Context(), 1, "s"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "start s") {
		t.Errorf("stopped box not started:\n%s", b)
	}
	if empty := newInstabox(helperEnv(t, "KCPOOL_HELPER_LS=[]")); true {
		if i, err := empty.Inspect(t.Context(), 1); err != nil || i.Box != nil || !i.Reachable {
			t.Fatalf("empty account: %+v %v", i, err)
		}
	}
}

func TestInstaboxErrorsCarryNoKey(t *testing.T) {
	ib := newInstabox(helperEnv(t, "KCPOOL_HELPER_FAIL=ls"))
	_, err := ib.Inspect(t.Context(), 2)
	if err == nil || !strings.Contains(err.Error(), "[key]") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error must be scrubbed: %v", err)
	}
	if err := newInstabox(helperEnv(t, "KCPOOL_HELPER_FAIL=create")).Create(t.Context(), 1, "x"); err == nil {
		t.Fatal("want error")
	}
	if _, err := newInstabox(helperEnv(t, "KCPOOL_HELPER_FAIL=resume")).Inspect(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if err := newInstabox(helperEnv(t, "KCPOOL_HELPER_FAIL=resume")).Resume(t.Context(), 1, "b1"); err == nil {
		t.Fatal("want error")
	}
	if _, err := newInstabox(helperEnv(t, "KCPOOL_HELPER_LS=nope")).Inspect(t.Context(), 1); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestBoxMachineRunSyncAndExitCodes(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	ib := newInstabox(helperEnv(t, "KCPOOL_HELPER_LOG="+log))
	m := box{ib: ib, account: 1, name: "b1"}
	if m.Dir() != remoteDir {
		t.Fatal(m.Dir())
	}
	out, err := m.Run(t.Context(), Cmd{Args: []string{"docker", "inspect", "-f", "{{.State}}"}, Env: []string{"A=1"}, Timeout: 20 * time.Minute})
	if err != nil || out != "ok\n" {
		t.Fatalf("%q %v", out, err)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "--timeout 600") || !strings.Contains(string(b), "--env A=1") || !strings.Contains(string(b), "'{{.State}}'") {
		t.Fatalf("exec arguments: %s", b)
	}
	if _, err := newBoxWith(t, "KCPOOL_HELPER_EXIT=7").Run(t.Context(), Cmd{Args: []string{"x"}}); err == nil || !strings.Contains(err.Error(), "exit status 7") {
		t.Fatalf("exit code lost: %v", err)
	}
	if _, err := newBoxWith(t, "KCPOOL_HELPER_TIMEOUT=1").Run(t.Context(), Cmd{Args: []string{"x"}, Timeout: 5 * time.Second}); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout lost: %v", err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "f.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Sync(t.Context(), root, []string{"f.yaml", "d"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "cp -p "+filepath.Join(root, "f.yaml")+" b1:"+remoteDir+"/f.yaml") || !strings.Contains(string(b), "cp -r -p ") || !strings.Contains(string(b), "b1:"+remoteDir+"/d") {
		t.Fatalf("sync calls:\n%s", b)
	}
	if err := m.Sync(t.Context(), root, []string{"missing"}); err == nil {
		t.Fatal("missing path accepted")
	}
}

func newBoxWith(t *testing.T, kv string) box {
	t.Helper()
	return box{ib: newInstabox(helperEnv(t, kv)), account: 1, name: "b1"}
}

func TestForwarderStartAliveStop(t *testing.T) {
	ib := newInstabox(helperEnv(t))
	f := forwarder{ib: ib, logDir: t.TempDir(), net: netOps{}}
	var port int
	{
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port = l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
	}
	pid, start, err := f.Start(t.Context(), 1, "b1", [][2]int{{port, 18081}}, "kc-t")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Alive(pid, start) || !(netOps{}).Listening(port) || (netOps{}).Free(port) {
		t.Fatal("forward not up")
	}
	f.Stop(pid, "not its start time") // a reused pid is left alone
	if !f.Alive(pid, start) {
		t.Fatal("Stop with the wrong start time killed the process")
	}
	f.Stop(pid, start)
	for i := 0; i < 100 && f.Alive(pid, start); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if f.Alive(pid, start) {
		t.Fatal("forward still alive after Stop")
	}
	if f.Alive(0, "") {
		t.Fatal("pid 0 is not a forward")
	}
	f.Stop(0, "")
}

func TestForwarderReportsAForwardThatNeverListens(t *testing.T) {
	ib := newInstabox(helperEnv(t, "KCPOOL_HELPER_FAIL=port-forward"))
	f := forwarder{ib: ib, logDir: t.TempDir(), net: neverListening{}}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, _, err := f.Start(ctx, 1, "b1", [][2]int{{1, 2}}, "kc-t"); err == nil {
		t.Fatal("want error")
	}
}

type neverListening struct{}

func (neverListening) Free(int) bool      { return true }
func (neverListening) Listening(int) bool { return false }

func TestLocalMachineRunsCommands(t *testing.T) {
	exe, _ := os.Executable()
	var live bytes.Buffer
	m := local{root: t.TempDir(), environ: []string{"KCPOOL_HELPER=1"}}
	out, err := m.Run(t.Context(), Cmd{Args: []string{exe, "-test.run=TestHelperProcess", "--", "echo", "hi"}, Env: []string{"KCPOOL_X=1"}, Timeout: time.Minute, Stream: &live})
	if err != nil || !strings.Contains(out, "hi 1") || !strings.Contains(live.String(), "hi 1") {
		t.Fatalf("%q %q %v", out, live.String(), err)
	}
	if _, err := (local{root: t.TempDir(), environ: []string{"KCPOOL_HELPER=1", "KCPOOL_HELPER_EXIT=1"}}).Run(t.Context(), Cmd{Args: []string{exe, "-test.run=TestHelperProcess", "--", "echo"}}); err == nil {
		t.Fatal("exit status lost")
	}
	if m.Dir() != m.root || m.Sync(t.Context(), "", nil) != nil {
		t.Fatal("local Dir/Sync")
	}
	h := hostMachines{ib: newInstabox(nil), root: "r"}
	if _, ok := h.Machine(0, "").(local); !ok {
		t.Fatal("account 0 is local")
	}
	if b, ok := h.Machine(2, "x").(box); !ok || b.account != 2 {
		t.Fatal("account 2 is a box")
	}
}

func TestWaitHealthyTimesOut(t *testing.T) {
	r := newRig(t, []int{1}, 3, 2)
	r.app.HealthWait = 0
	m := unhealthy{}
	if err := r.app.waitHealthy(t.Context(), m, []string{"c"}); err == nil || !strings.Contains(err.Error(), "did not become healthy") {
		t.Fatalf("%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.app.HealthWait = time.Hour
	r.app.Sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	if err := r.app.waitHealthy(ctx, m, []string{"c"}); err == nil {
		t.Fatal("cancelled wait returned nil")
	}
	if tail(strings.Repeat("x", 5000)) == strings.Repeat("x", 5000) {
		t.Fatal("tail must clip")
	}
}

type unhealthy struct{}

func (unhealthy) Dir() string                                  { return "" }
func (unhealthy) Sync(context.Context, string, []string) error { return nil }
func (unhealthy) Run(context.Context, Cmd) (string, error)     { return "starting\n", nil }

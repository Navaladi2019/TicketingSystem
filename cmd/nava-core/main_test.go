package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/health"
)

// syncBuffer is a bytes.Buffer safe for the server goroutine and the test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The run tests are not parallel: run calls telemetry.RouteErrors, which sets
// OTel's process-wide error handler, so parallel runs would route each
// other's OTel errors into the wrong log buffer.

// freeAddr returns a loopback address with a port that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	a, _ := freeAddrs(t)
	return a
}

// freeAddrs holds both ports before it frees either, so they differ.
//
// The host is a random 127.x.y.z, not 127.0.0.1. The ports are free until run
// listens, seconds later under -race, and on 127.0.0.1 a test server of another
// package could take one and answer in nava-core's place (TICK-1973).
func freeAddrs(t *testing.T) (a, b string) {
	t.Helper()
	var r [3]byte
	_, _ = rand.Read(r[:]) // never fails
	host := net.IPv4(127, 1+r[0]%254, r[1], 1+r[2]%254).String()
	var addrs [2]string
	for i := range addrs {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Close() }()
		addrs[i] = ln.Addr().String()
	}
	return addrs[0], addrs[1]
}

// TICK-1973: a server on 127.0.0.1 with the same port, as another package's
// test may open before run listens, does not answer for nava-core.
func TestFreeAddrsAreOutOfReachOfOtherTestServers(t *testing.T) {
	_, admin := freeAddrs(t)
	_, port, err := net.SplitHostPort(admin)
	if err != nil {
		t.Fatal(err)
	}
	other, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Skipf("the port is in use on 127.0.0.1: %v", err)
	}
	defer func() { _ = other.Close() }()
	assertClosed(t, "admin", admin)
}

// get returns the status of GET url, retrying while the listener comes up.
func get(t *testing.T, url string) int {
	t.Helper()
	code, _ := getBody(t, url)
	return code
}

// getBody is get, with the response body.
func getBody(t *testing.T, url string) (code int, body string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			b, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("GET %s: read body: %v", url, err)
			}
			return resp.StatusCode, string(b)
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s: %v", url, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertClosed fails if anything still accepts connections on addr.
func assertClosed(t *testing.T, name, addr string) {
	t.Helper()
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr)
	if err == nil {
		_ = conn.Close()
		t.Errorf("the %s listener %s still accepts connections after run returned", name, addr)
	}
}

// logLines returns the msg of each JSON log line, prefixed with its listener
// attribute when it has one ("public: nava-core shutting down").
func logLines(t *testing.T, out string) []string {
	t.Helper()
	var lines []string
	for l := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		var rec struct{ Msg, Listener string }
		if err := json.Unmarshal([]byte(l), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q", l)
		}
		if rec.Listener != "" {
			rec.Msg = rec.Listener + ": " + rec.Msg
		}
		lines = append(lines, rec.Msg)
	}
	return lines
}

// readerDSN is a reader DSN nothing listens on: run opens the pool without
// connecting.
const readerDSN = "postgres://nava_audit_reader:pw@127.0.0.1:1/nava?sslmode=disable"

// runWith returns run bound to env instead of the process environment, with
// the audit reader's DSN set unless env names it (ADR-004-A1 A1-6).
func runWith(env map[string]string) func(context.Context, *syncBuffer) error {
	if _, ok := env[config.AuditReaderDatabaseURLKey]; !ok {
		env[config.AuditReaderDatabaseURLKey] = readerDSN
	}
	if _, ok := env["NAVA_FIRST_PARTY_CLIENTS"]; !ok {
		env["NAVA_FIRST_PARTY_CLIENTS"] = "nava-web"
	}
	var lookup config.LookupFunc = func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	return func(ctx context.Context, out *syncBuffer) error { return run(ctx, lookup, out) }
}

// ADR-007 D2 (TICK-813): with no first-party client every request would be
// refused, so nava-core does not start without NAVA_FIRST_PARTY_CLIENTS.
func TestRunRefusesWithoutFirstPartyClients(t *testing.T) {
	public, admin := freeAddrs(t)
	start := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin, "NAVA_FIRST_PARTY_CLIENTS": ""})
	var out syncBuffer
	err := start(t.Context(), &out)
	if err == nil || !strings.Contains(err.Error(), "NAVA_FIRST_PARTY_CLIENTS: required") {
		t.Fatalf("run = %v, want the missing first-party clients config error", err)
	}
}

// TestRunSignalDrainsBothServers starts run for real: /metrics answers only on
// the admin listener, and a signal shuts down both listeners before
// telemetry is flushed.
func TestRunSignalDrainsBothServers(t *testing.T) {
	public, admin := freeAddrs(t)
	start := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin})

	ctx, cancel := context.WithCancel(t.Context())
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- start(ctx, &out) }()

	if code := get(t, "http://"+admin+"/metrics"); code != http.StatusOK {
		t.Errorf("admin /metrics = %d, want 200", code)
	}
	for _, p := range []string{"/healthz", "/readyz"} {
		if code := get(t, "http://"+public+p); code != http.StatusNotFound {
			t.Errorf("public %s = %d, want 404", p, code)
		}
	}
	// No database is configured, so the admin probes fail closed.
	if code := get(t, "http://"+admin+"/healthz"); code != http.StatusServiceUnavailable {
		t.Errorf("admin /healthz with no database = %d, want 503", code)
	}
	if code := get(t, "http://"+admin+"/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("admin /readyz with no database = %d, want 503", code)
	}
	if code := get(t, "http://"+public+"/metrics"); code != http.StatusNotFound {
		t.Errorf("public /metrics = %d, want 404", code)
	}
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("run did not return after cancel")
	}
	assertClosed(t, "public", public)
	assertClosed(t, "admin", admin)

	logs := out.String()
	lines := logLines(t, logs)
	flushed := slices.Index(lines, "telemetry shut down")
	if flushed < 0 {
		t.Fatalf("telemetry.Shutdown was not called during shutdown:\n%s", logs)
	}
	for _, want := range []string{"public: nava-core shutting down", "admin: nava-core shutting down"} {
		if i := slices.Index(lines, want); i < 0 || i > flushed {
			t.Errorf("no %q line before the telemetry flush:\n%s", want, logs)
		}
	}
	if !strings.Contains(logs, `"trace_export":false`) {
		t.Errorf("trace export is on with no endpoint:\n%s", logs)
	}
}

// TestRunListenFailureShutsDownBoth occupies one listener's port, so its
// ListenAndServe fails: run must drain the other listener too, flush
// telemetry and return the listen error.
func TestRunListenFailureShutsDownBoth(t *testing.T) {
	for _, failing := range []string{"public", "admin"} {
		t.Run(failing, func(t *testing.T) {
			taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = taken.Close() }()
			healthy := freeAddr(t)
			addrs := map[string]string{"public": healthy, "admin": healthy}
			addrs[failing] = taken.Addr().String()
			other := "admin"
			if failing == "admin" {
				other = "public"
			}
			start := runWith(map[string]string{"NAVA_HTTP_ADDR": addrs["public"], "NAVA_ADMIN_ADDR": addrs["admin"]})

			var out syncBuffer
			done := make(chan error, 1)
			go func() { done <- start(t.Context(), &out) }()

			select {
			case err := <-done:
				if err == nil {
					t.Fatal("run returned nil, want the listen error")
				}
			case <-time.After(20 * time.Second):
				t.Fatal("run did not return after a listener failed: the other one kept serving")
			}
			assertClosed(t, other, healthy)

			logs := out.String()
			lines := logLines(t, logs)
			for _, want := range []string{
				failing + ": nava-core serve failed",
				failing + ": nava-core shutting down",
				other + ": nava-core shutting down",
				"telemetry shut down",
			} {
				if !slices.Contains(lines, want) {
					t.Errorf("no %q line; the shutdown path was skipped:\n%s", want, logs)
				}
			}
		})
	}
}

// ADR-004-A1 A1-6: without NAVA_AUDIT_READER_DATABASE_URL nava-core refuses
// to start, with a config error that names the key, before it listens.
func TestRunRefusesWithoutAuditReaderDSN(t *testing.T) {
	public, admin := freeAddrs(t)
	start := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin, config.AuditReaderDatabaseURLKey: ""})
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), &out) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "NAVA_AUDIT_READER_DATABASE_URL: required") {
			t.Fatalf("run = %v, want the missing reader DSN config error", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("run started without the audit reader DSN")
	}
	assertClosed(t, "public", public)
	assertClosed(t, "admin", admin)
}

func TestServePanicDrainsTheServer(t *testing.T) {
	t.Parallel()
	var out syncBuffer
	log := slog.New(slog.NewJSONHandler(&out, nil))
	srv := &http.Server{Addr: "127.0.0.1:0", ReadHeaderTimeout: time.Second}

	err := serve(t.Context(), log, srv, func() error { panic("boom") }, time.Second)
	if err == nil || !strings.Contains(err.Error(), "panic: boom") {
		t.Fatalf("serve = %v, want the recovered panic", err)
	}
	logs := out.String()
	if !strings.Contains(logs, `"level":"ERROR","msg":"nava-core serve failed"`) {
		t.Errorf("the panic was not logged at ERROR by the process logger:\n%s", logs)
	}
	if !strings.Contains(logs, `"msg":"nava-core shutting down"`) {
		t.Errorf("no shutdown line:\n%s", logs)
	}
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("ListenAndServe after serve = %v, want ErrServerClosed: Shutdown was skipped", err)
	}
}

func TestRecoveredTurnsPanicIntoError(t *testing.T) {
	t.Parallel()
	err := recovered(func() error { panic("boom") })
	if err == nil {
		t.Fatal("recovered returned nil for a panic")
	}
	if msg := err.Error(); !strings.Contains(msg, "panic: boom") || !strings.Contains(msg, "main_test.go") {
		t.Errorf("error = %q, want the panic value and a stack reaching the panic", msg)
	}

	want := errors.New("plain")
	if got := recovered(func() error { return want }); !errors.Is(got, want) {
		t.Errorf("recovered = %v, want fn's own error passed through", got)
	}
}

// TICK-778 (S17): the first allocation after a restart went over the 200 ms
// budget (ADR-005 A5) because the allocator pool had no connection yet. A
// freshly started nava-core must not report ready until its allocator pool
// holds a live connection. Here the API database answers (its probe is
// stubbed) and the allocator pool's server refuses: /readyz must stay 503.
func TestRunNotReadyUntilTheAllocatorPoolIsWarm(t *testing.T) {
	prev := healthPostgres
	t.Cleanup(func() { healthPostgres = prev })
	healthPostgres = func(context.Context, string) (health.Check, func(), error) {
		return health.Check{Name: "postgres", Critical: true, Probe: func(context.Context) error { return nil }}, func() {}, nil
	}
	public, admin := freeAddrs(t)
	start := runWith(map[string]string{
		"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin,
		"NAVA_DATABASE_URL":           "postgres://nava_app:pw@127.0.0.1:1/nava?sslmode=disable",
		"NAVA_ALLOCATOR_DATABASE_URL": "postgres://nava_app:pw@127.0.0.1:1/nava_alloc?sslmode=disable",
		"NAVA_OIDC_ISSUERS":           "http://127.0.0.1:1/realms/nava",
	})
	ctx, cancel := context.WithCancel(t.Context())
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- start(ctx, &out) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("run did not return after cancel")
		}
	})

	// Several monitor rounds (1 s apart): ready in any of them is the bug.
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if code := get(t, "http://"+admin+"/readyz"); code == http.StatusOK {
			t.Fatalf("/readyz = 200 with a cold allocator pool, want 503 until it holds a connection:\n%s", out.String())
		}
	}
}

// ADR-017 D16 (TICK-1515): nava-portal is reserved for outside users, so
// nava-core does not start when NAVA_FIRST_PARTY_CLIENTS names it, and opens
// no listener.
func TestRunRefusesThePortalClientIDAsFirstParty(t *testing.T) {
	for _, list := range []string{"nava-portal", "nava-web,nava-portal"} {
		public, admin := freeAddrs(t)
		start := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin, "NAVA_FIRST_PARTY_CLIENTS": list})
		var out syncBuffer
		err := start(t.Context(), &out)
		if err == nil || !strings.Contains(err.Error(), "NAVA_FIRST_PARTY_CLIENTS") || !strings.Contains(err.Error(), "nava-portal") {
			t.Fatalf("%q: run = %v, want the reserved-client config error", list, err)
		}
		assertClosed(t, "public", public)
		assertClosed(t, "admin", admin)
	}
}

// ADR-017 E1-5 (TICK-1726): with a portal domain nava-core needs the key of
// guests' codes. Without a good one it opens no listener, and the error names
// the variable, never a value.
func TestRunRefusesABadPortalCodeKey(t *testing.T) {
	session := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32)))
	for name, key := range map[string]string{"missing": "", "malformed": "enotdmFsdWU=", "the session key": session} {
		public, admin := freeAddrs(t)
		start := runWith(map[string]string{
			"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin,
			"NAVA_PORTAL_DOMAIN": "portal.test", "NAVA_TRUSTED_PROXIES": "127.0.0.1/32",
			"NAVA_PORTAL_SESSION_KEY": session, "NAVA_PORTAL_CODE_KEY": key,
		})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var out syncBuffer
		err := start(ctx, &out)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "NAVA_PORTAL_CODE_KEY: ") {
			t.Errorf("%s: run = %v, want NAVA_PORTAL_CODE_KEY named", name, err)
			continue
		}
		if key != "" && (strings.Contains(err.Error(), key) || strings.Contains(out.String(), key)) {
			t.Errorf("%s: the error or the log holds the value", name)
		}
		assertClosed(t, "public", public)
		assertClosed(t, "admin", admin)
	}
}

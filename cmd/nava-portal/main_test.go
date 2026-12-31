package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// freeAddrs holds both ports before it frees either, so they differ.
// The host is a random 127.x.y.z, so that no other package's test server on
// 127.0.0.1 can take a port and answer before run listens (TICK-1973).
func freeAddrs(t *testing.T) (a, b string) {
	t.Helper()
	var r [3]byte
	_, _ = rand.Read(r[:]) // never fails
	host := net.IPv4(127, 1+r[0]%254, r[1], 1+r[2]%254).String()
	var addrs [2]string
	for i := range addrs {
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		addrs[i] = l.Addr().String()
	}
	return addrs[0], addrs[1]
}

func env(m map[string]string) config.LookupFunc {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func settings(t *testing.T) map[string]string {
	t.Helper()
	addr, admin := freeAddrs(t)
	return map[string]string{
		"NAVA_PORTAL_ADDR": addr, "NAVA_ADMIN_ADDR": admin,
		"NAVA_PORTAL_DATABASE_URL": "postgres://nava_portal:db-secret@127.0.0.1:1/nava",
		"NAVA_PORTAL_DOMAIN":       "portal.test", "NAVA_TRUSTED_PROXIES": "127.0.0.1/32",
		"NAVA_PORTAL_SESSION_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
		"NAVA_PORTAL_CODE_KEY":    base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))),
		"NAVA_PORTAL_SMTP_ADDR":   "127.0.0.1:1", "NAVA_PORTAL_MAIL_FROM": "no-reply@portal.test",
	}
}

// The service starts and stops cleanly with its database down: it is not
// ready, and a visitor gets a 500.
func TestRunWithoutADatabase(t *testing.T) {
	t.Parallel()
	m := settings(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, env(m), &out) }()

	client := &http.Client{Timeout: 10 * time.Second}
	get := func(url, host string) int {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			r.Host = host
		}
		resp, err := client.Do(r)
		if err != nil {
			return 0
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for end := time.Now().Add(20 * time.Second); get("http://"+m["NAVA_ADMIN_ADDR"]+"/readyz", "") == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not listening: %s", out.String())
		}
	}
	for end := time.Now().Add(20 * time.Second); get("http://"+m["NAVA_ADMIN_ADDR"]+"/readyz", "") != http.StatusServiceUnavailable; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("ready without a database")
		}
	}
	if got := get("http://"+m["NAVA_PORTAL_ADDR"]+"/portal/config", "acme.portal.test"); got != http.StatusInternalServerError {
		t.Errorf("config = %d, want 500", got)
	}
	// The support page is mounted behind the same checks.
	if got := get("http://"+m["NAVA_PORTAL_ADDR"]+"/portal/", "nava.test"); got != http.StatusNotFound {
		t.Errorf("the page on a host that is no portal = %d, want 404", got)
	}
	if got := get("http://"+m["NAVA_PORTAL_ADDR"]+"/portal/config", "nava.test"); got != http.StatusNotFound {
		t.Errorf("a host that is no portal = %d, want 404", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("run: %v", err)
	}
	if strings.Contains(out.String(), "db-secret") {
		t.Error("the log holds the database password")
	}
}

func TestRunRefusesABadSetting(t *testing.T) {
	t.Parallel()
	m := settings(t)
	m["NAVA_PORTAL_MAIL_FROM"] = "nobody"
	if err := run(t.Context(), env(m), new(syncBuffer)); err == nil || !strings.Contains(err.Error(), "NAVA_PORTAL_MAIL_FROM") {
		t.Errorf("err = %v, want NAVA_PORTAL_MAIL_FROM named", err)
	}
}

// The service as it runs refuses a company at an address that is not public,
// and the local stack's exception opens only the host it names.
func TestCompaniesArePublicOnly(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	standIn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer standIn.Close()
	for name, dev := range map[string]string{"production": "", "with a stand-in company": "standin.test:8443=" + standIn.Listener.Addr().String()} {
		m := settings(t)
		if dev != "" {
			m["NAVA_PORTAL_ORIGIN_SCHEME"], m["NAVA_PORTAL_DEV_IDP_HOSTS"] = "http", dev
		}
		cfg, err := config.LoadPortalService(env(m))
		if err != nil {
			t.Fatal(err)
		}
		tel, err := telemetry.New(t.Context(), config.Telemetry{})
		if err != nil {
			t.Fatal(err)
		}
		companies, err := newCompanies(tel, cfg)
		if err != nil {
			t.Fatal(err)
		}
		at := func(issuer string) error {
			_, err := companies.SignInPage(t.Context(), portal.Company{TenantID: uuid.New(), ID: uuid.New(), Issuer: issuer, ClientID: "x"}, portal.Attempt{RedirectURI: "https://a.portal.test/cb"})
			return err
		}
		for _, issuer := range []string{"https://127.0.0.1", "https://10.0.0.1", "https://169.254.169.254", "https://[::1]:8443", "https://localhost:8443"} {
			if err := at(issuer); !errors.Is(err, telemetry.ErrEgressRefused) || !errors.Is(err, portal.ErrCompanyUnreachable) {
				t.Errorf("%s: %s: err = %v, want it refused", name, issuer, err)
			}
		}
		if dev != "" {
			if err := at("http://standin.test:8443/realms/standin-company"); err == nil || asked.Load() != 1 {
				t.Errorf("the stand-in company was asked %d times, want once: err = %v", asked.Load(), err)
			}
		}
	}
}

func TestRunRefusesABadSecretsDirectory(t *testing.T) {
	t.Parallel()
	m := settings(t)
	m["NAVA_PORTAL_CLIENT_SECRETS_DIR"] = t.TempDir() + "/none"
	if err := run(t.Context(), env(m), new(syncBuffer)); err == nil || !strings.Contains(err.Error(), "NAVA_PORTAL_CLIENT_SECRETS_DIR") {
		t.Errorf("err = %v, want NAVA_PORTAL_CLIENT_SECRETS_DIR named", err)
	}
}

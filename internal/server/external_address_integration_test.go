//go:build integration

// TICK-1836 (ADR-017-E5 E5-2), CI-X30: which switches reach a person whose
// address at their company changed. She signs in through the real nava-portal
// handler, an administrator uses the switch through nava-core, and her next
// request goes to nava-core.

package server_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

type noMail struct{}

func (noMail) Enqueue(context.Context, mail.Message) bool { return true }

// companySignIn is nava-portal beside a sessionEnv, with a fake company as
// tenant A's own sign-in.
type companySignIn struct {
	*sessionEnv
	portal     http.Handler
	company    *oidctest.Company
	connection string
	requests   int
}

func newCompanySignIn(t *testing.T) *companySignIn {
	t.Helper()
	c := &companySignIn{sessionEnv: newSessionEnv(t), company: oidctest.New(t)}
	id := c.addConnection(t, c.a.id, nil, true, false)
	c.setConnection(t, id, "issuer = '"+c.company.Issuer+"', client_id = '"+oidctest.ClientID+"', admits_new_people = true")
	c.connection = id.String()

	files, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(files)
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("c"), 32))
	codes, err := portal.ParseCodeKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	guests, err := guestcode.ParseKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := oidc.OpenSecrets("")
	if err != nil {
		t.Fatal(err)
	}
	companies, err := oidc.New(oidc.Options{Client: oidctest.Client(t, c.company), Secrets: secrets})
	if err != nil {
		t.Fatal(err)
	}
	c.portal, err = portal.NewHandler(portal.Options{
		Pool: roleLoginPool(t, "nava_portal", 5), Hosts: portalConfig(t).Rules, SessionKey: c.key, CodeKey: codes, GuestKey: guests, PuzzleBits: 4, NewCodesPerDay: 2000,
		Mail: noMail{}, Companies: companies, Registry: reg, Log: slog.New(slog.DiscardHandler), Telemetry: tel,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// get is one request of a browser to nava-portal, each from another network so
// none meets the ceiling. It returns the redirect and the cookies it set.
func (c *companySignIn) get(t *testing.T, path string, cookies []*http.Cookie) (string, []*http.Cookie) {
	t.Helper()
	c.requests++
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	r.Host, r.RemoteAddr = portalHostA, portalProxy
	r.Header.Set("X-Real-IP", fmt.Sprintf("198.18.%d.1", c.requests))
	for _, k := range cookies {
		r.AddCookie(k)
	}
	w := httptest.NewRecorder()
	c.portal.ServeHTTP(w, r)
	if w.Code != http.StatusFound {
		t.Fatalf("GET %s = %d %s", path, w.Code, w.Body)
	}
	return w.Header().Get("Location"), w.Result().Cookies()
}

// signInAs signs subject in at the company in a new browser and returns its
// session cookie.
func (c *companySignIn) signInAs(t *testing.T, subject, address string) string {
	t.Helper()
	page, cookies := c.get(t, "/portal/sso/start?connection="+c.connection, nil)
	q := c.company.Approve(t, page, map[string]any{"sub": subject, "email": address})
	to, set := c.get(t, "/portal/sso/callback/"+c.connection+"?"+q.Encode(), cookies)
	for _, k := range set {
		if k.Name == portalcookie.Cookie("x").Name && k.Value != "" {
			return k.Value
		}
	}
	t.Fatalf("%s as %s: sent to %s without a session", subject, address, to)
	return ""
}

func (c *companySignIn) me(t *testing.T, cookie string) int {
	t.Helper()
	return c.send(t, portalReq{path: "/api/v1/me", cookie: cookie}).Code
}

// Ana has two browsers: she signed in as ana@old in the first and later as
// ana@new in the second. Each row is a row of E5-2's table.
func TestCurrentDomainDecides(t *testing.T) {
	c := newCompanySignIn(t)
	const settings = `{"enabled": true, "methods": {"email": true, "oidc": true}, "registration": "open", "blocked_domains": [%s]}`
	block := func(domain string) { c.oaMustPut(t, fmt.Sprintf(settings, domain)) }
	block("")
	for i, row := range []struct {
		name    string
		before  func(old, now string) func() // sets up, and returns the switch
		earlier bool                         // the switch comes before she signs in as ana@new
		want    int                          // both browsers' next request
		state   string
	}{
		{name: "new: company off", want: http.StatusUnauthorized, state: "active", before: func(_, now string) func() {
			company := c.oaAddCustomer(t, now, now)
			return func() { c.switchCustomerOff(t, company) }
		}},
		{name: "new: blocked", want: http.StatusUnauthorized, state: "active", before: func(_, now string) func() {
			return func() { block(`"` + now + `"`) }
		}},
		{name: "new: removed", want: http.StatusUnauthorized, state: "pending", before: func(_, now string) func() {
			company := c.oaAddCustomer(t, now, now)
			return func() { c.oaSetDomains(t, company) }
		}},
		{name: "new: removed, with an invitation", want: http.StatusOK, state: "active", before: func(_, now string) func() {
			company := c.oaAddCustomer(t, now, now)
			c.oaInvite(t, "ana@"+now)
			return func() { c.oaSetDomains(t, company) }
		}},
		{name: "new: removed earlier", earlier: true, want: http.StatusOK, state: "active", before: func(_, now string) func() {
			company := c.oaAddCustomer(t, now, now)
			return func() { c.oaSetDomains(t, company) }
		}},
		{name: "old: company off", want: http.StatusOK, state: "active", before: func(old, _ string) func() {
			company := c.oaAddCustomer(t, old, old)
			return func() { c.switchCustomerOff(t, company) }
		}},
		{name: "old: blocked", want: http.StatusOK, state: "active", before: func(old, _ string) func() {
			return func() { block(`"` + old + `"`) }
		}},
		{name: "old: removed", want: http.StatusOK, state: "active", before: func(old, _ string) func() {
			company := c.oaAddCustomer(t, old, old)
			return func() { c.oaSetDomains(t, company) }
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			ana, old, now := fmt.Sprintf("ana-%d", i), fmt.Sprintf("old-%d.example", i), fmt.Sprintf("new-%d.example", i)
			flip := row.before(old, now)
			browsers := map[string]string{"first": c.signInAs(t, ana, "ana@"+old)}
			if row.earlier {
				flip()
			}
			browsers["second"] = c.signInAs(t, ana, "ana@"+now)
			for name, cookie := range browsers {
				if got := c.me(t, cookie); got != http.StatusOK {
					t.Fatalf("the %s browser before the switch = %d, want 200", name, got)
				}
			}
			if !row.earlier {
				flip()
			}
			for name, cookie := range browsers {
				if got := c.me(t, cookie); got != row.want {
					t.Errorf("the %s browser = %d, want %d", name, got, row.want)
				}
			}
			var state string
			if err := c.super.QueryRow(t.Context(), "SELECT state FROM external_identity WHERE tenant_id = $1 AND subject = $2", c.a.id, ana).Scan(&state); err != nil || state != row.state {
				t.Errorf("she is %s, %v; want %s", state, err, row.state)
			}
			if row.want == http.StatusOK {
				if got := c.me(t, c.signInAs(t, ana, "ana@"+now)); got != http.StatusOK {
					t.Errorf("signed in again = %d, want 200", got)
				}
			}
			block("")
		})
	}
}

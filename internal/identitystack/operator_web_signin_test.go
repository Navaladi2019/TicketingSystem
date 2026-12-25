//go:build identitystack

package identitystack

// CI-12, web part (ADR-016 D12, S65): no operator token through
// nava-operator-web without the code, without PKCE, with a wrong redirect URI,
// for a user who is no operator, or silently from a live customer session.

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const operatorWebClient = "nava-operator-web"

// operatorWebRedirect is the app's address on this stack: the development
// realm accepts NAVA_OPERATOR_PORT's, 18082 by default.
func operatorWebRedirect() string {
	port := os.Getenv("NAVA_OPERATOR_PORT")
	if port == "" {
		port = "18082"
	}
	return "http://localhost:" + port + "/"
}

// operatorWebSignIn drives the browser flow: it posts the password form, then
// the code form with totp. It returns the authorization code, or "" when
// Keycloak never redirected back with one.
func operatorWebSignIn(t *testing.T, c *http.Client, user, pass, totp string) (code, verifier string) {
	t.Helper()
	return operatorWebSignInAt(t, operatorRealm, c, user, pass, totp)
}

func operatorWebSignInAt(t *testing.T, realm string, c *http.Client, user, pass, totp string) (code, verifier string) {
	t.Helper()
	var final *url.URL
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), operatorWebRedirect()) {
			final = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}
	q := url.Values{"client_id": {operatorWebClient}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {operatorWebRedirect()}}
	verifier = addPKCE(q)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet,
		baseURL()+"/realms/"+realm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
	_, page := do(t, c, req)
	for range 3 {
		m := pickerForm.FindSubmatch(page)
		if final != nil || m == nil {
			break
		}
		form := url.Values{}
		switch body := string(page); {
		case strings.Contains(body, `name="password"`):
			form.Set("username", user)
			form.Set("password", pass)
		case strings.Contains(body, `name="otp"`) && totp != "":
			form.Set("otp", totp)
		default:
			return "", verifier
		}
		post, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, html.UnescapeString(string(m[1])), strings.NewReader(form.Encode()))
		post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_, page = do(t, c, post)
	}
	if final == nil {
		return "", verifier
	}
	return final.Query().Get("code"), verifier
}

func exchangeOperatorWebCode(t *testing.T, code, verifier string) (int, map[string]any) {
	t.Helper()
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {operatorWebClient}, "code": {code}, "redirect_uri": {operatorWebRedirect()}}
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	return tokenForm(t, operatorRealm, form)
}

func TestOperatorWebSignIn(t *testing.T) {
	now := func() string { return totpNow(operatorTOTPSecret, time.Now()) }

	// The control: without it every refusal below would prove nothing.
	user, pass := newOperatorRealmUser(t, true)
	code, verifier := operatorWebSignIn(t, newJarClient(t), user, pass, now())
	if code == "" {
		t.Fatal("control: an operator with password and code got no authorization code")
	}
	status, out := exchangeOperatorWebCode(t, code, verifier)
	if status != http.StatusOK {
		t.Fatalf("control: exchange: %d %v", status, out)
	}
	if aud := claims(t, out["access_token"].(string))["aud"]; !strings.Contains(fmt.Sprint(aud), "nava-operator-api") {
		t.Errorf("aud = %v, want nava-operator-api", aud)
	}

	t.Run("no code", func(t *testing.T) {
		u, p := newOperatorRealmUser(t, true)
		if c, _ := operatorWebSignIn(t, newJarClient(t), u, p, ""); c != "" {
			t.Error("password alone gave an authorization code")
		}
	})
	t.Run("wrong code", func(t *testing.T) {
		u, p := newOperatorRealmUser(t, true)
		wrong := "000000"
		if wrong == now() {
			wrong = "000001"
		}
		if c, _ := operatorWebSignIn(t, newJarClient(t), u, p, wrong); c != "" {
			t.Error("a wrong code gave an authorization code")
		}
	})
	t.Run("not an operator", func(t *testing.T) {
		u, p := newOperatorRealmUser(t, false)
		if c, _ := operatorWebSignIn(t, newJarClient(t), u, p, now()); c != "" {
			t.Error("a user without nava-operator got an authorization code")
		}
	})
	t.Run("without PKCE", func(t *testing.T) {
		authorize := authorizeErrorIn(t, operatorRealm, operatorWebRedirect())
		if e := authorize(operatorWebClient, false); e == "" {
			t.Error("authorization without a code challenge was accepted")
		}
		u, p := newOperatorRealmUser(t, true)
		c, _ := operatorWebSignIn(t, newJarClient(t), u, p, now())
		if status, out := exchangeOperatorWebCode(t, c, ""); status == http.StatusOK {
			t.Errorf("exchange without a verifier: %d, token %v", status, out["access_token"] != nil)
		}
	})
	t.Run("wrong redirect URI", func(t *testing.T) {
		for _, redirect := range []string{operatorWebRedirect() + "callback", "http://localhost:9/cb", "https://evil.test/"} {
			q := url.Values{"client_id": {operatorWebClient}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {redirect}}
			addPKCE(q)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet,
				baseURL()+"/realms/"+operatorRealm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
			if status, _ := do(t, newJarClient(t), req); status != http.StatusBadRequest {
				t.Errorf("%s: HTTP %d, want 400", redirect, status)
			}
		}
	})
	t.Run("password grant", func(t *testing.T) {
		u, p := newOperatorRealmUser(t, true)
		f := operatorForm(u, p, now())
		f.Set("client_id", operatorWebClient)
		if status, _ := tokenForm(t, operatorRealm, f); status == http.StatusOK {
			t.Error("the password grant gave a token")
		}
	})
	t.Run("live customer session", func(t *testing.T) {
		c := newJarClient(t)
		if res := orgPicker(t, c, baseURL(), "nava", "nava-web", "alice@tenant-a.test", "dev-only-alice", "tenant-a"); res.Token == "" {
			t.Fatalf("control: no customer session: %s", res.Page)
		}
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		q := url.Values{"client_id": {operatorWebClient}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {operatorWebRedirect()}, "prompt": {"none"}}
		addPKCE(q)
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet,
			baseURL()+"/realms/"+operatorRealm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		loc, err := resp.Location()
		if err != nil || loc.Query().Get("error") != "login_required" || loc.Query().Get("code") != "" {
			t.Errorf("silent sign-in from a customer session: %d %v", resp.StatusCode, loc)
		}
	})
}

// A session of the operator's own never skips the password or the code.
func TestOperatorWebSignInAsksEveryTime(t *testing.T) {
	user, pass := newOperatorRealmUser(t, true)
	c := newJarClient(t)
	if code, _ := operatorWebSignIn(t, c, user, pass, totpNow(operatorTOTPSecret, time.Now())); code == "" {
		t.Fatal("control: no authorization code")
	}
	if code, _ := operatorWebSignIn(t, c, "", "", ""); code != "" {
		t.Error("a second sign-in was silent")
	}
}

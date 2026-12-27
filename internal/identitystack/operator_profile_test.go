//go:build identitystack

package identitystack

// ADR-029 D3a (TICK-1776): an operator's token carries their name and email,
// and the operator can change neither. Tests 1 to 4 of D3a run on four realms:
// both shipped files, and both files as they were before (testdata), upgraded
// with tools/realm-upgrade --lock-operator-profile.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const (
	productionOperatorsRealm = "../../deploy/keycloak/realm-nava-operators.production.json"
	preP29OperatorsRealm     = "testdata/realm-nava-operators-pre-p29.json"
	preP29ProductionRealm    = "testdata/realm-nava-operators.production-pre-p29.json"
	operatorProfileScope     = "nava-operator-profile"
	lockOperatorProfile      = "--lock-operator-profile"
)

// importOperatorsRealm imports an operators' realm file under another name.
// The production file differs only where a test on plain HTTP cannot run: TLS,
// a code used twice, and the redirect URI the installer sets.
func importOperatorsRealm(t *testing.T, name, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(name)) // Keycloak's ids are global, see importRealmAs
	text := strings.ReplaceAll(string(raw), fixedIDPrefix, hex.EncodeToString(sum[:4])+fixedIDPrefix[8:])
	text = strings.ReplaceAll(text, "/realms/"+operatorRealm+"/", "/realms/"+name+"/")
	var r map[string]any
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatal(err)
	}
	r["realm"], r["id"] = name, name
	r["sslRequired"], r["otpPolicyCodeReusable"] = "external", true
	find(r["clients"], "clientId", operatorWebClient)["redirectUris"] = []string{operatorWebRedirect()}
	adminRealm(t, name, http.MethodDelete, "", nil)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL()+"/admin/realms", jsonBody(r))
	req.Header.Set("Authorization", "Bearer "+masterToken(t))
	req.Header.Set("Content-Type", "application/json")
	if code, b := do(t, newClient(t), req); code != http.StatusCreated {
		t.Fatalf("import %s from %s: %d %s", name, file, code, b)
	}
	t.Cleanup(func() { adminRealm(t, name, http.MethodDelete, "", nil) })
}

// inEachLockedRealm runs f in the four realms that must behave the same.
func inEachLockedRealm(t *testing.T, f func(t *testing.T, realm string)) {
	t.Helper()
	for name, tc := range map[string]struct {
		file    string
		upgrade bool
	}{
		"development":          {shippedOperatorsRealm, false},
		"production":           {productionOperatorsRealm, false},
		"development-upgraded": {preP29OperatorsRealm, true},
		"production-upgraded":  {preP29ProductionRealm, true},
	} {
		t.Run(name, func(t *testing.T) {
			realm := "p29-" + name
			importOperatorsRealm(t, realm, tc.file)
			if tc.upgrade {
				mustLock(t, realm)
			}
			f(t, realm)
		})
	}
}

func lockProfile(t *testing.T, realm string) (string, error) {
	t.Helper()
	return runUpgradeWith(t, "nava", []string{lockOperatorProfile}, "OPERATORS_REALM="+realm)
}

func mustLock(t *testing.T, realm string) string {
	t.Helper()
	out, err := lockProfile(t, realm)
	if err != nil {
		t.Fatalf("%s: %v\n%s", lockOperatorProfile, err, out)
	}
	return out
}

// mustAdmin calls the admin API of realm, fails on a refusal, and decodes the
// answer into out unless it is nil.
func mustAdmin(t *testing.T, realm, method, path string, body, out any) {
	t.Helper()
	code, b := adminRealm(t, realm, method, path, body)
	if code >= http.StatusMultipleChoices {
		t.Fatalf("%s %s%s: %d %s", method, realm, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s%s: %v: %s", method, realm, path, err, b)
		}
	}
}

type profileOperator struct{ id, user, pass string }

// newProfileOperator creates an operator through the admin API, as an
// administrator does, so the realm's default role applies. fields overrides
// the profile; a nil value leaves the field out.
func newProfileOperator(t *testing.T, realm string, fields map[string]any) profileOperator {
	t.Helper()
	o := profileOperator{user: "p29-" + uuid.NewString()[:8], pass: "p29-pass-" + uuid.NewString()}
	rep := map[string]any{
		"username": o.user, "email": o.user + "@nava.test", "firstName": "Pat", "lastName": "Nine",
		"enabled": true, "emailVerified": true, "credentials": []map[string]any{
			{"type": "password", "value": o.pass, "temporary": false},
			{"type": "otp", "secretData": `{"value":"` + operatorTOTPSecret + `"}`,
				"credentialData": `{"subType":"totp","digits":6,"period":30,"algorithm":"HmacSHA1"}`},
		},
	}
	maps.Copy(rep, fields)
	maps.DeleteFunc(rep, func(_ string, v any) bool { return v == nil })
	mustAdmin(t, realm, http.MethodPost, "/users", rep, nil)
	var us []struct{ ID string }
	mustAdmin(t, realm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(o.user), nil, &us)
	if len(us) != 1 {
		t.Fatalf("%d users named %s", len(us), o.user)
	}
	o.id = us[0].ID
	var role map[string]any
	mustAdmin(t, realm, http.MethodGet, "/roles/nava-operator", nil, &role)
	mustAdmin(t, realm, http.MethodPost, "/users/"+o.id+"/role-mappings/realm", []any{role}, nil)
	return o
}

// profileFields are the fields an operator must not be able to change.
var profileFields = []string{"email", "firstName", "lastName", "username"} //nolint:gochecknoglobals // read-only test fixture

// profileOf reads the fields through the admin API.
func profileOf(t *testing.T, realm, id string) map[string]string {
	t.Helper()
	var u map[string]any
	mustAdmin(t, realm, http.MethodGet, "/users/"+id, nil, &u)
	out := map[string]string{}
	for _, f := range profileFields {
		out[f], _ = u[f].(string)
	}
	return out
}

// forged is a value for field that Keycloak would store if it could be edited.
func forged(field string) string {
	v := "forged" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r - '0' + 'g'
		}
		return r
	}, uuid.NewString()[:8])
	if field == "email" {
		v += "@evil.test"
	}
	return v
}

// browserSignIn is the outcome of a sign-in through the login pages.
type browserSignIn struct {
	code, verifier string
	actions        int // forms shown after the password and the code
	page           string
}

// signInWithAction signs o in at client with password and code, with the
// application-initiated action if it is not empty. Every other form Keycloak
// shows is answered with post, whether or not it offers those fields.
func signInWithAction(t *testing.T, c *http.Client, realm, client, redirect, action string, o profileOperator, post map[string]string) browserSignIn {
	t.Helper()
	var final *url.URL
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), redirect) && (req.URL.Query().Has("code") || req.URL.Query().Has("error")) {
			final = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}
	q := url.Values{"client_id": {client}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {redirect}}
	if action != "" {
		q.Set("kc_action", action)
	}
	res := browserSignIn{verifier: addPKCE(q)}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, baseURL()+"/realms/"+realm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
	_, page := do(t, c, req)
	for range 6 {
		m := pickerForm.FindSubmatch(page)
		if final != nil || m == nil {
			break
		}
		form := url.Values{}
		switch body := string(page); {
		case strings.Contains(body, `name="password"`):
			form.Set("username", o.user)
			form.Set("password", o.pass)
		case strings.Contains(body, `name="otp"`):
			form.Set("otp", totpNow(operatorTOTPSecret, time.Now()))
		default:
			res.actions++
			for k, v := range post {
				form.Set(k, v)
			}
		}
		p, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, html.UnescapeString(string(m[1])), strings.NewReader(form.Encode()))
		p.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_, page = do(t, c, p)
	}
	res.page = string(page)
	if final != nil {
		res.code = final.Query().Get("code")
	}
	return res
}

func webSignIn(t *testing.T, realm, action string, o profileOperator, post map[string]string) browserSignIn {
	t.Helper()
	return signInWithAction(t, newClient(t), realm, operatorWebClient, operatorWebRedirect(), action, o, post)
}

// operatorTokens signs o in through both operator clients.
func operatorTokens(t *testing.T, realm string, o profileOperator) map[string]map[string]any {
	t.Helper()
	status, cli := tokenForm(t, realm, operatorForm(o.user, o.pass, totpNow(operatorTOTPSecret, time.Now())))
	if status != http.StatusOK {
		t.Fatalf("nava-operator-cli sign-in: %d %v", status, cli)
	}
	res := webSignIn(t, realm, "", o, nil)
	status, web := tokenForm(t, realm, url.Values{"grant_type": {"authorization_code"}, "client_id": {operatorWebClient},
		"code": {res.code}, "redirect_uri": {operatorWebRedirect()}, "code_verifier": {res.verifier}})
	if status != http.StatusOK {
		t.Fatalf("nava-operator-web sign-in: %d %v, last page %.400s", status, web, res.page)
	}
	return map[string]map[string]any{"nava-operator-cli": cli, operatorWebClient: web}
}

func clientNamed(t *testing.T, realm, id string) map[string]any {
	t.Helper()
	var cs []map[string]any
	mustAdmin(t, realm, http.MethodGet, "/clients?clientId="+id, nil, &cs)
	if len(cs) != 1 {
		t.Fatalf("%d clients %s in %s", len(cs), id, realm)
	}
	return cs[0]
}

func giveAccountRoles(t *testing.T, realm, user string) {
	t.Helper()
	acc := clientNamed(t, realm, "account")["id"].(string)
	var roles []map[string]any
	for _, r := range []string{"manage-account", "view-profile"} {
		var role map[string]any
		mustAdmin(t, realm, http.MethodGet, "/clients/"+acc+"/roles/"+r, nil, &role)
		roles = append(roles, role)
	}
	mustAdmin(t, realm, http.MethodPost, "/users/"+user+"/role-mappings/clients/"+acc, roles, nil)
}

// openAccountAPI undoes the closed account console for o, so only the user
// profile stands between o and the fields.
func openAccountAPI(t *testing.T, realm string, o profileOperator) {
	t.Helper()
	console := clientNamed(t, realm, "account-console")
	console["enabled"] = true
	id := console["id"].(string)
	mustAdmin(t, realm, http.MethodPut, "/clients/"+id, console, nil)
	var scopes []map[string]any
	mustAdmin(t, realm, http.MethodGet, "/client-scopes", nil, &scopes)
	mustAdmin(t, realm, http.MethodPut, "/clients/"+id+"/default-client-scopes/"+find(asAny(scopes), "name", "roles")["id"].(string), nil, nil)
	giveAccountRoles(t, realm, o.id)
}

// setUpdateEmail turns the "update email" action on or off. While it is on,
// Keycloak itself refuses the email in the account API and "update profile",
// which would hide a missing lock, so those are tried with it off.
func setUpdateEmail(t *testing.T, realm string, on bool) {
	t.Helper()
	var action map[string]any
	mustAdmin(t, realm, http.MethodGet, "/authentication/required-actions/UPDATE_EMAIL", nil, &action)
	action["enabled"] = on
	mustAdmin(t, realm, http.MethodPut, "/authentication/required-actions/UPDATE_EMAIL", action, nil)
}

func asAny(in []map[string]any) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// accountAPI calls the account API of realm as the console does.
func accountAPI(t *testing.T, realm, tok, method string, body any) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), method, baseURL()+"/realms/"+realm+"/account/", jsonBody(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	return do(t, newClient(t), req)
}

func operatorConsoleSignIn(t *testing.T, realm string, o profileOperator) (string, string) {
	t.Helper()
	redirect := publicURL() + "/realms/" + realm + "/account/"
	res := signInWithAction(t, newClient(t), realm, "account-console", redirect, "", o, nil)
	if res.code == "" {
		return "", res.page
	}
	status, out := tokenForm(t, realm, url.Values{"grant_type": {"authorization_code"}, "client_id": {"account-console"},
		"code": {res.code}, "redirect_uri": {redirect}, "code_verifier": {res.verifier}})
	if status != http.StatusOK {
		t.Fatalf("account-console exchange: %d %v", status, out)
	}
	return out["access_token"].(string), ""
}

// editRoutes tries to change one field at a time, so a refusal of one never
// hides that another can be edited. It returns the routes that changed a field.
func editRoutes(t *testing.T, realm string, o profileOperator, api bool) []string {
	t.Helper()
	var changed []string
	try := func(route, field string, send func(map[string]string)) {
		before := profileOf(t, realm, o.id)
		post := maps.Clone(before)
		post[field] = forged(field)
		send(post)
		after := profileOf(t, realm, o.id)
		if !maps.Equal(before, after) {
			changed = append(changed, route+" "+field)
		}
	}
	tok := ""
	if api {
		var page string
		if tok, page = operatorConsoleSignIn(t, realm, o); tok == "" {
			t.Fatalf("control: no account-console token: %.400s", page)
		}
		if code, b := accountAPI(t, realm, tok, http.MethodGet, nil); code != http.StatusOK {
			t.Fatalf("control: the account API is not open: %d %s", code, b)
		}
	}
	setUpdateEmail(t, realm, false)
	for _, f := range profileFields {
		if api {
			try("account API", f, func(post map[string]string) {
				code, b := accountAPI(t, realm, tok, http.MethodPost, post)
				t.Logf("account API %s: %d %.200s", f, code, b)
			})
		}
		try("UPDATE_PROFILE", f, func(post map[string]string) {
			res := webSignIn(t, realm, "UPDATE_PROFILE", o, post)
			t.Logf("UPDATE_PROFILE %s: %d form(s), signed in %v", f, res.actions, res.code != "")
		})
	}
	setUpdateEmail(t, realm, true)
	try("UPDATE_EMAIL", "email", func(post map[string]string) {
		res := webSignIn(t, realm, "UPDATE_EMAIL", o, post)
		t.Logf("UPDATE_EMAIL: %d form(s), signed in %v", res.actions, res.code != "")
	})
	return changed
}

// The control: in the realm as it was, each route changes each field. Without
// it, "unchanged" below would prove nothing.
func TestOperatorProfileRoutesWorkWithoutTheLock(t *testing.T) {
	const realm = "p29-control"
	importOperatorsRealm(t, realm, preP29OperatorsRealm)
	o := newProfileOperator(t, realm, nil)
	openAccountAPI(t, realm, o)
	got := editRoutes(t, realm, o, true)
	for _, want := range []string{
		"account API email", "account API firstName", "account API lastName",
		"UPDATE_PROFILE email", "UPDATE_PROFILE firstName", "UPDATE_PROFILE lastName", "UPDATE_EMAIL email",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("control: %s changed nothing in an unlocked realm; changed: %v", want, got)
		}
	}
}

// D3a test 1.
func TestOperatorCannotChangeTheirProfile(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		o := newProfileOperator(t, realm, nil)
		if got := editRoutes(t, realm, o, false); len(got) != 0 {
			t.Errorf("as shipped, the operator changed their profile by: %v", got)
		}
		openAccountAPI(t, realm, o)
		if got := editRoutes(t, realm, o, true); len(got) != 0 {
			t.Errorf("with the account API and both actions on, the operator changed their profile by: %v", got)
		}
	})
}

// D3a test 2. The same holds for a missing name: an operator who could fill
// it in could pose as a colleague.
func TestOperatorCannotChooseAMissingEmailOrName(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		for name, missing := range map[string][]string{"email": {"email"}, "name": {"firstName", "lastName"}} {
			t.Run("no "+name, func(t *testing.T) {
				setUpdateEmail(t, realm, false)
				fields := map[string]any{}
				for _, f := range missing {
					fields[f] = nil
				}
				o := newProfileOperator(t, realm, fields)
				signIn := func(when string) browserSignIn {
					post := profileOf(t, realm, o.id)
					for _, f := range missing {
						post[f] = forged(f)
					}
					res := webSignIn(t, realm, "", o, post)
					t.Logf("%s: %d form(s), signed in %v", when, res.actions, res.code != "")
					for f, got := range profileOf(t, realm, o.id) {
						if slices.Contains(missing, f) && got != "" {
							t.Errorf("%s: the operator chose %s %q", when, f, got)
						}
					}
					return res
				}
				if first := signIn("first sign-in"); name == "email" && first.code == "" {
					t.Errorf("an operator without an email could not sign in: %.600s", first.page)
				}
				// An administrator asks for the details at the next sign-in.
				ask := func(actions ...string) {
					mustAdmin(t, realm, http.MethodPut, "/users/"+o.id, map[string]any{"requiredActions": actions}, nil)
				}
				ask("UPDATE_PROFILE", "VERIFY_PROFILE")
				signIn("asked to update the profile")
				setUpdateEmail(t, realm, true)
				ask("UPDATE_EMAIL")
				signIn("asked to update the email")
			})
		}
	})
}

// D3a test 3.
func TestOperatorAccountConsoleIsClosed(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		o := newProfileOperator(t, realm, nil)
		for client, out := range operatorTokens(t, realm, o) {
			for _, m := range []string{http.MethodGet, http.MethodPost} {
				if code, b := accountAPI(t, realm, out["access_token"].(string), m, map[string]string{"email": forged("email")}); code != http.StatusUnauthorized && code != http.StatusForbidden {
					t.Errorf("%s account API with a %s token: %d %.200s, want 401 or 403", m, client, code, b)
				}
			}
		}
		if tok, _ := operatorConsoleSignIn(t, realm, o); tok != "" {
			t.Error("the operator signed in to the account console")
		}
		// The page, in a browser that holds the operator's session.
		c := newClient(t)
		if res := signInWithAction(t, c, realm, operatorWebClient, operatorWebRedirect(), "", o, nil); res.code == "" {
			t.Fatalf("control: no session: %.400s", res.page)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL()+"/realms/"+realm+"/account/", nil)
		if _, page := do(t, c, req); strings.Contains(string(page), o.user) || strings.Contains(string(page), "Pat") {
			t.Errorf("the account page shows the operator's data: %.600s", page)
		}
		// Keycloak still serves the console's empty page. The sign-in that page
		// starts is refused, with the operator's session in the browser.
		q := url.Values{"client_id": {"account-console"}, "response_type": {"code"}, "scope": {"openid"},
			"redirect_uri": {publicURL() + "/realms/" + realm + "/account/"}}
		addPKCE(q)
		req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL()+"/realms/"+realm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
		if code, page := do(t, c, req); code != http.StatusBadRequest {
			t.Errorf("the account console's sign-in answers %d, want 400: %.400s", code, page)
		}
	})
}

func TestOperatorTokensCarryNameAndEmail(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		o := newProfileOperator(t, realm, nil)
		for client, out := range operatorTokens(t, realm, o) {
			access := claims(t, out["access_token"].(string))
			if access["name"] != "Pat Nine" || access["email"] != o.user+"@nava.test" {
				t.Errorf("%s access token: name %v, email %v", client, access["name"], access["email"])
			}
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL()+"/realms/"+realm+"/protocol/openid-connect/userinfo", nil)
			req.Header.Set("Authorization", "Bearer "+out["access_token"].(string))
			status, b := do(t, newClient(t), req)
			var info map[string]any
			if status != http.StatusOK || json.Unmarshal(b, &info) != nil {
				t.Fatalf("%s userinfo: %d %s", client, status, b)
			}
			for where, got := range map[string]map[string]any{"ID token": claims(t, out["id_token"].(string)), "userinfo": info} {
				if got["name"] != nil || got["email"] != nil {
					t.Errorf("%s %s carries the name or the email", client, where)
				}
			}
		}
		// A client added later does not get the scope by itself.
		mustAdmin(t, realm, http.MethodPost, "/clients", map[string]any{"clientId": "p29-new", "publicClient": true}, nil)
		if s := sortedStrings(clientNamed(t, realm, "p29-new")["defaultClientScopes"]) + sortedStrings(clientNamed(t, realm, "p29-new")["optionalClientScopes"]); strings.Contains(s, operatorProfileScope) {
			t.Errorf("a new client gets %s", s)
		}
	})
}

// The real token of the development operator, through the platform's adapter.
func TestResolveOperatorReadsTheRealProfile(t *testing.T) {
	tok := operatorRealmToken(t)
	op, err := stackAdapter(t, tok).ResolveOperator(t.Context(), tok)
	if err != nil {
		t.Fatal(err)
	}
	if op.PrincipalID != stackOperatorID || op.Issuer != claims(t, tok)["iss"] || op.Name != "Op Erator" || op.Email != "operator@nava.test" {
		t.Errorf("operator = %q %q %q %q", op.PrincipalID, op.Issuer, op.Name, op.Email)
	}
}

// Closing the account console leaves what the runbook relies on: the sign-in
// itself still asks for a new password and offers to set up a code
// (docs/operator/operators-realm.md, "A lost phone or code").
func TestOperatorCanStillSetUpPasswordAndCode(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		o := newProfileOperator(t, realm, map[string]any{"credentials": nil})
		mustAdmin(t, realm, http.MethodPut, "/users/"+o.id+"/reset-password", map[string]any{"type": "password", "value": o.pass, "temporary": true}, nil)
		if res := webSignIn(t, realm, "", o, nil); !strings.Contains(res.page, `name="totp"`) && !strings.Contains(res.page, `name="password-new"`) {
			t.Fatalf("a temporary password and no code: neither is asked for: %.600s", res.page)
		}
		o.pass += "-new" // production refuses a password used before
		mustAdmin(t, realm, http.MethodPut, "/users/"+o.id+"/reset-password", map[string]any{"type": "password", "value": o.pass, "temporary": false}, nil)
		mustAdmin(t, realm, http.MethodPut, "/users/"+o.id, map[string]any{"requiredActions": []string{}}, nil)
		if res := webSignIn(t, realm, "", o, nil); !strings.Contains(res.page, `name="totp"`) || res.code != "" {
			t.Errorf("no code set up: signed in %v, last page %.600s", res.code != "", res.page)
		}
	})
}

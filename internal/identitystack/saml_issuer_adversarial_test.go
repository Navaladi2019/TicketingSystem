//go:build identitystack

package identitystack

// TICK-1936: a tenant's SAML provider is pinned by its own name (Keycloak's
// idpEntityId). Some providers sign for all their customers with one key, so a
// valid signature alone does not say which company an answer is for. The test
// plays the provider: it signs every answer with the certificate the tenant was
// set up with, and changes only the issuer.

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

const (
	samlSSOURL = "https://idp.example.org/sso"
	webCB      = "http://localhost:9/cb"
)

// samlSigner is the provider's signing key and its certificate (base64 DER, the
// form metadata carries).
type samlSigner struct {
	key  *rsa.PrivateKey
	cert string
}

func newSAMLSigner(t *testing.T) samlSigner {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "shared-saml-provider"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return samlSigner{key: key, cert: base64.StdEncoding.EncodeToString(der)}
}

type samlAuthnRequest struct {
	ID     string `xml:"ID,attr"`
	ACS    string `xml:"AssertionConsumerServiceURL,attr"`
	Issuer string `xml:"Issuer"`
}

// samlAnswer is who an answer says it is from. With outer empty the whole
// response is signed and both issuers are issuer. With outer set only the
// assertion is signed, as many providers do: the person signing in can then
// write any issuer on the response around it, and outer is what they wrote.
type samlAnswer struct{ issuer, outer string }

// response is a signed SAML response to req. The XML is written in its
// exclusive canonical form (sorted attributes, no self-closing tags, each
// namespace declared where it is first used), so the digest is of the text itself.
func (s samlSigner) response(t *testing.T, req samlAuthnRequest, from samlAnswer, email string) string {
	t.Helper()
	ts := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("2006-01-02T15:04:05.000Z") }
	id, assertionID, now, until := "_"+uuid.NewString(), "_"+uuid.NewString(), ts(0), ts(5*time.Minute)
	outer := from.outer
	if outer == "" {
		outer = from.issuer
	}
	attr := func(name, value string) string {
		return `<saml:Attribute Name="` + name + `"><saml:AttributeValue>` + value + `</saml:AttributeValue></saml:Attribute>`
	}
	head := `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" Destination="` + req.ACS + `" ID="` + id +
		`" InResponseTo="` + req.ID + `" IssueInstant="` + now + `" Version="2.0">` +
		`<saml:Issuer xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">` + outer + `</saml:Issuer>`
	status := `<samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"></samlp:StatusCode></samlp:Status>`
	assertionHead := `<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="` + assertionID + `" IssueInstant="` + now + `" Version="2.0">` +
		`<saml:Issuer>` + from.issuer + `</saml:Issuer>`
	assertionTail := `<saml:Subject>` +
		`<saml:NameID Format="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress">` + email + `</saml:NameID>` +
		`<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData InResponseTo="` + req.ID +
		`" NotOnOrAfter="` + until + `" Recipient="` + req.ACS + `"></saml:SubjectConfirmationData></saml:SubjectConfirmation></saml:Subject>` +
		`<saml:Conditions NotBefore="` + ts(-time.Minute) + `" NotOnOrAfter="` + until + `"><saml:AudienceRestriction><saml:Audience>` + req.Issuer +
		`</saml:Audience></saml:AudienceRestriction></saml:Conditions>` +
		`<saml:AuthnStatement AuthnInstant="` + now + `" SessionIndex="_` + uuid.NewString() + `"><saml:AuthnContext><saml:AuthnContextClassRef>` +
		`urn:oasis:names:tc:SAML:2.0:ac:classes:Password</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>` +
		`<saml:AttributeStatement>` + attr("email_verified", "true") + `</saml:AttributeStatement></saml:Assertion>`
	const end = `</samlp:Response>`

	if from.outer != "" {
		return head + status + assertionHead + s.signature(t, assertionID, assertionHead+assertionTail) + assertionTail + end
	}
	tail := status + assertionHead + assertionTail + end
	return head + s.signature(t, id, head+tail) + tail
}

// signature is the enveloped signature of the element with the given ID, whose
// text without the signature is signed.
func (s samlSigner) signature(t *testing.T, id, signed string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(signed))
	const c14n = `Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"`
	info := `<ds:SignedInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:CanonicalizationMethod ` + c14n + `></ds:CanonicalizationMethod>` +
		`<ds:SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"></ds:SignatureMethod>` +
		`<ds:Reference URI="#` + id + `"><ds:Transforms>` +
		`<ds:Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"></ds:Transform><ds:Transform ` + c14n + `></ds:Transform>` +
		`</ds:Transforms><ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"></ds:DigestMethod>` +
		`<ds:DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</ds:DigestValue></ds:Reference></ds:SignedInfo>`
	sum := sha256.Sum256([]byte(info))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return `<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` + info + `<ds:SignatureValue>` +
		base64.StdEncoding.EncodeToString(sig) + `</ds:SignatureValue></ds:Signature>`
}

// scripts are the page parts that are no text for a reader.
var scripts = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>`)

// profileForm is the action of Keycloak's "Update Account Information" page.
var profileForm = regexp.MustCompile(`<form[^>]*id="kc-(?:idp-review|update)-profile-form"[^>]*action="([^"]+)"`)

// samlOutcome is what one browser got: the code's token when it signed in, else
// the text of the last page; session says whether Keycloak keeps a signed-in
// session for that browser.
type samlOutcome struct {
	token, page string
	session     bool
}

// samlSignIn starts nava-web's sign-in with the tenant's SAML provider hinted,
// and answers Keycloak's request with a response from the given issuer for email.
func samlSignIn(t *testing.T, idpAlias string, s samlSigner, from samlAnswer, email string) samlOutcome {
	t.Helper()
	c := newInNetClient(t)
	var stopped *url.URL
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if u := req.URL.String(); strings.HasPrefix(u, samlSSOURL) || strings.HasPrefix(u, webCB) {
			stopped = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}
	authorize := func(extra url.Values) (string, []byte) {
		q := url.Values{"client_id": {"nava-web"}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {webCB}}
		verifier := addPKCE(q)
		for k, v := range extra {
			q[k] = v
		}
		stopped = nil
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, pinnedIssuer(t)+"/protocol/openid-connect/auth?"+q.Encode(), nil)
		_, b := do(t, c, req)
		return verifier, b
	}

	verifier, page := authorize(url.Values{"kc_idp_hint": {idpAlias}})
	if stopped == nil || stopped.Query().Get("SAMLRequest") == "" {
		t.Fatalf("Keycloak sent no SAML request to the provider: %v %.400s", stopped, page)
	}
	raw, err := base64.StdEncoding.DecodeString(stopped.Query().Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var ar samlAuthnRequest
	if err := xml.Unmarshal(doc, &ar); err != nil || ar.ID == "" || ar.ACS == "" || ar.Issuer == "" {
		t.Fatalf("SAML request %s: %+v %v", doc, ar, err)
	}
	form := url.Values{
		"SAMLResponse": {base64.StdEncoding.EncodeToString([]byte(s.response(t, ar, from, email)))},
		"RelayState":   {stopped.Query().Get("RelayState")},
	}
	stopped = nil
	post, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ar.ACS, strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_, body := do(t, c, post)
	// The answer carries no names, and no mapper reads any, so Keycloak asks a
	// new person for them once.
	if m := profileForm.FindSubmatch(body); stopped == nil && m != nil && bytes.Contains(body, []byte(`name="firstName"`)) {
		names := url.Values{"email": {email}, "firstName": {"Test"}, "lastName": {"Person"}}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, html.UnescapeString(string(m[1])), strings.NewReader(names.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_, body = do(t, c, req)
	}

	out := samlOutcome{page: strings.Join(strings.Fields(html.UnescapeString(pageText.ReplaceAllString(scripts.ReplaceAllString(string(body), " "), " "))), " ")}
	if stopped != nil && stopped.Query().Get("code") != "" {
		out.token = inNetToken(t, c, url.Values{
			"grant_type": {"authorization_code"}, "client_id": {"nava-web"}, "redirect_uri": {webCB},
			"code": {stopped.Query().Get("code")}, "code_verifier": {verifier},
		})
	}
	// prompt=none answers from the browser's session alone: a code when there is
	// one, login_required when there is none.
	if _, b := authorize(url.Values{"prompt": {"none"}}); stopped == nil {
		t.Fatalf("prompt=none did not return to the client: %.400s", b)
	}
	out.session = stopped.Query().Get("code") != ""
	if got := stopped.Query().Get("error"); !out.session && got != "login_required" {
		t.Fatalf("prompt=none: error %q, want login_required", got)
	}
	return out
}

func idpInstance(t *testing.T, alias string) (idp, cfg map[string]any) {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodGet, "/identity-provider/instances/"+url.PathEscape(alias), nil)
	if code != http.StatusOK || json.Unmarshal(b, &idp) != nil {
		t.Fatalf("IdP %s: %d %s", alias, code, b)
	}
	cfg, _ = idp["config"].(map[string]any)
	return idp, cfg
}

func TestSAMLAnswerFromAnotherIssuerIsRefused(t *testing.T) {
	for name, issuer := range map[string]string{
		"urn":         "urn:example:acme:login",
		"web address": "https://login.example.org/acme?tenant=7",
	} {
		t.Run(name, func(t *testing.T) {
			op := identity.Operator{PrincipalID: "live-op-" + uuid.NewString()}
			key := uuid.NewString()
			tenant := onboard.TenantID(op.PrincipalID, key)
			alias, idpAlias := onboard.Alias(tenant), keycloak.TenantIdPAlias(tenant)
			cleanupTenantOrg(t, tenant, alias)
			domain := "saml-" + tenant.String()[:8] + ".test"
			admin, stranger := "admin@"+domain, "stranger@"+domain
			deleteUserAfter(t, admin)
			deleteUserAfter(t, stranger)

			signer := newSAMLSigner(t)
			specs := onboard.NewSpecs()
			dir := newDirectory(t, newRegistry(), true, specs.Source)
			st := &resumeStore{domains: map[string]uuid.UUID{}}
			svc, err := onboard.New(onboard.Options{
				Store: st, Directory: dir, Finder: dir, Domains: st, ACL: noACL{}, Actions: noActions{}, Index: noIndex{}, Specs: specs, Resolver: publicResolver{},
				Issuer: baseURL() + "/realms/nava", Log: slog.New(slog.DiscardHandler),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Onboard(t.Context(), op, key, []byte("h"), onboard.Request{
				AdminEmail: admin, EmailDomains: []string{domain},
				IdP: onboard.IdPRequest{ProviderID: "saml", DisplayName: "SAML", Config: map[string]string{
					"entityId": pinnedIssuer(t), "idpEntityId": issuer,
					"singleSignOnServiceUrl": samlSSOURL, "signingCertificate": signer.cert,
				}},
			}); err != nil {
				t.Fatalf("onboard: %v", err)
			}
			if _, cfg := idpInstance(t, idpAlias); cfg["idpEntityId"] != issuer || cfg["validateSignature"] != "true" {
				t.Fatalf("Keycloak holds idpEntityId %q, validateSignature %v, want %q and true", cfg["idpEntityId"], cfg["validateSignature"], issuer)
			}

			const other = "urn:example:another-company:login"
			// The second one is the stronger attack: only the assertion is signed, and
			// the attacker has written the customer's provider on the unsigned
			// response. Keycloak's check of the assertion's own issuer must refuse it.
			whole, assertionOnly := samlAnswer{issuer: other}, samlAnswer{issuer: other, outer: issuer}
			for _, from := range []samlAnswer{whole, assertionOnly} {
				got := samlSignIn(t, idpAlias, signer, from, stranger)
				if got.token != "" || got.session || kcUserByEmail(t, stranger) != "" {
					t.Fatalf("answer %+v signed in: token %t, session %t, user %q", from, got.token != "", got.session, kcUserByEmail(t, stranger))
				}
				t.Logf("answer %+v, idpEntityId set: refused, %.200s", from, got.page)
			}

			// The right issuer signs in, in both forms: the refusals above are not
			// Keycloak rejecting the form of the answer.
			if got := samlSignIn(t, idpAlias, signer, samlAnswer{issuer: issuer, outer: issuer}, admin); got.token == "" || !got.session {
				t.Fatalf("the right issuer, only the assertion signed, did not sign in: session %t, last page %.600s", got.session, got.page)
			}
			if got := samlSignIn(t, idpAlias, signer, samlAnswer{issuer: issuer}, admin); got.token == "" || !got.session || kcUserByEmail(t, admin) == "" {
				t.Fatalf("the right issuer did not sign in: session %t, last page %.600s", got.session, got.page)
			}

			// The control: the same wrong issuer, with only idpEntityId taken away.
			// It signs in, so the refusal above comes from that setting. Should
			// a Keycloak upgrade refuse this too, the setting is no longer what
			// protects the tenant: read the change before touching this test.
			idp, cfg := idpInstance(t, idpAlias)
			delete(cfg, "idpEntityId")
			if code, b := adminRealm(t, "nava", http.MethodPut, "/identity-provider/instances/"+url.PathEscape(idpAlias), idp); code != http.StatusNoContent {
				t.Fatalf("remove idpEntityId: %d %s", code, b)
			}
			if _, cfg := idpInstance(t, idpAlias); fmt.Sprint(cfg["idpEntityId"]) != "<nil>" && cfg["idpEntityId"] != "" {
				t.Fatalf("idpEntityId is still %v", cfg["idpEntityId"])
			}
			if got := samlSignIn(t, idpAlias, signer, whole, stranger); got.token == "" || !got.session || kcUserByEmail(t, stranger) == "" {
				t.Fatalf("control: without idpEntityId the wrong issuer was refused too: session %t, last page %.600s", got.session, got.page)
			}
			t.Log("control: wrong issuer, no idpEntityId: signed in, account created")
		})
	}
}

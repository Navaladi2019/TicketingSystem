package externalaccess

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

func found(t *testing.T, err error) []string {
	t.Helper()
	var bad *InvalidError
	if !errors.As(err, &bad) {
		t.Fatalf("err = %v, want an *InvalidError", err)
	}
	out := []string{}
	for _, p := range bad.Problems {
		out = append(out, p.Pointer+" "+p.Rule)
	}
	return out
}

// The contract's own document is the default: every key present, none null but
// the two that may be.
func TestDefaultsAreTheContract(t *testing.T) {
	t.Parallel()
	const want = `{"enabled":false,"methods":{"email":false,"oidc":false,"guest":false},"registration":"invite_only","blocked_domains":[],"public_domains":false,"types":{},"support":{"name":"","contact":""},"terms_url":"","privacy_url":"","consent":{"version":"","text":""},"banner":"","registration_notice_group":null,"new_codes_per_day":null}`
	got, err := json.Marshal(Defaults())
	if err != nil || string(got) != want {
		t.Errorf("Defaults = %s, %v", got, err)
	}
	for _, doc := range []string{`{}`, want} {
		s, err := DecodeSettings(json.RawMessage(doc), DefaultNewCodesPerDay)
		if err != nil || !reflect.DeepEqual(s, Defaults()) {
			t.Errorf("DecodeSettings(%s) = %+v, %v, want the defaults", doc, s, err)
		}
	}
}

func TestDecodeSettingsNormalises(t *testing.T) {
	t.Parallel()
	s, err := DecodeSettings(json.RawMessage(`{"enabled":true,"methods":{"email":true},"registration":"open",
		"blocked_domains":["Bad.Example","a.example"],"types":{"ticket":{"read":["note"]}},
		"support":{"name":"  Acme Help "},"terms_url":"https://acme.example/terms","consent":{"version":"1","text":"a\nb"},
		"registration_notice_group":"11111111-2222-4333-8444-555555555555","new_codes_per_day":0}`), 10)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.BlockedDomains, []string{"a.example", "bad.example"}) || s.Support.Name != "Acme Help" ||
		s.RegistrationNoticeGroup == nil || s.NewCodesPerDay == nil || *s.NewCodesPerDay != 0 {
		t.Errorf("settings = %+v", s)
	}
	if got := s.Types["ticket"]; !slices.Equal(got.Read, []string{"note"}) || got.Write == nil || len(got.Write) != 0 {
		t.Errorf("ticket = %#v", got)
	}
}

func TestDecodeSettingsTakesTheServedMethods(t *testing.T) {
	t.Parallel()
	for doc, want := range map[string]Methods{
		`{"methods":{"email":true}}`:               {Email: true},
		`{"methods":{"oidc":true}}`:                {OIDC: true},
		`{"methods":{"email":true,"oidc":true}}`:   {Email: true, OIDC: true},
		`{"methods":{"oidc":false,"guest":false}}`: {},
	} {
		s, err := DecodeSettings(json.RawMessage(doc), DefaultNewCodesPerDay)
		if err != nil || s.Methods != want {
			t.Errorf("DecodeSettings(%s) = %+v, %v, want %+v", doc, s.Methods, err, want)
		}
	}
}

func TestDecodeSettingsRefuses(t *testing.T) {
	t.Parallel()
	long := func(n int) string { return strings.Repeat("a", n) }
	tests := []struct{ name, doc, want string }{
		{"no body", ``, " type"},
		{"not an object", `[]`, " type"},
		{"null", `null`, " type"},
		{"repeated key", `{"enabled":true,"enabled":false}`, " type"},
		{"unknown key", `{"enable":true}`, " unknown_member"},
		{"null flag", `{"enabled":null}`, "/enabled type"},
		{"string flag", `{"public_domains":"yes"}`, "/public_domains type"},
		{"unknown method", `{"methods":{"sms":true}}`, "/methods unknown_member"},
		{"guest before S72", `{"methods":{"guest":true}}`, "/methods/guest method_not_available"},
		{"registration", `{"registration":"anyone"}`, "/registration enum"},
		{"blocked address", `{"blocked_domains":["a@b.example"]}`, "/blocked_domains/0 domain"},
		{"blocked twice", `{"blocked_domains":["b.example","B.example"]}`, "/blocked_domains/1 unique"},
		{"blocked number", `{"blocked_domains":[1]}`, "/blocked_domains/0 type"},
		{"too many blocked", `{"blocked_domains":["a.example"` + strings.Repeat(`,"a.example"`, 1000) + `]}`, "/blocked_domains max_items"},
		{"types list", `{"types":[]}`, "/types type"},
		{"type member", `{"types":{"ticket":{"see":[]}}}`, "/types/ticket unknown_member"},
		{"field twice", `{"types":{"ticket":{"read":["a","a"]}}}`, "/types/ticket/read/1 unique"},
		{"odd type key is not echoed", `{"types":{"a/<b>":{"read":[1]}}}`, "/types/read/0 type"},
		{"support name length", `{"support":{"name":"` + long(129) + `"}}`, "/support/name max_length"},
		{"support name control", `{"support":{"name":"a\u202eb"}}`, "/support/name characters"},
		{"http link", `{"terms_url":"http://acme.example"}`, "/terms_url https_url"},
		{"script link", `{"privacy_url":"javascript:alert(1)"}`, "/privacy_url https_url"},
		{"link with a login", `{"privacy_url":"https://u:p@acme.example"}`, "/privacy_url https_url"},
		{"consent without version", `{"consent":{"text":"ok"}}`, "/consent/version required"},
		{"banner length", `{"banner":"` + long(1001) + `"}`, "/banner max_length"},
		{"group", `{"registration_notice_group":"support"}`, "/registration_notice_group uuid"},
		{"codes below 0", `{"new_codes_per_day":-1}`, "/new_codes_per_day range"},
		{"codes over the operator's", `{"new_codes_per_day":11}`, "/new_codes_per_day range"},
		{"codes fraction", `{"new_codes_per_day":1.5}`, "/new_codes_per_day type"},
	}
	for _, tt := range tests {
		_, err := DecodeSettings(json.RawMessage(tt.doc), 10)
		if got := found(t, err); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	_, err := DecodeSettings(json.RawMessage(`{"registration":"x","banner":1}`), 10)
	if got := found(t, err); len(got) != 2 {
		t.Errorf("two problems reported as %q", got)
	}
}

func TestDecodeCustomer(t *testing.T) {
	t.Parallel()
	in, err := DecodeCustomer(json.RawMessage(`{"name":" Acme\u200d ","domains":["B.example","a.example"]}`))
	if err != nil || in.Name != "Acme\u200d" || !in.Enabled || !slices.Equal(in.Domains, []string{"a.example", "b.example"}) {
		t.Errorf("DecodeCustomer = %+v, %v", in, err)
	}
	for doc, want := range map[string]string{
		`{}`:                                   "/name required",
		`{"name":"  "}`:                        "/name required",
		`{"name":"a","id":"x"}`:                " unknown_member",
		`{"name":"a","enabled":1}`:             "/enabled type",
		`{"name":"a","domains":null}`:          "/domains type",
		`{"name":"a","domains":["localhost"]}`: "/domains/0 domain",
	} {
		_, err := DecodeCustomer(json.RawMessage(doc))
		if got := found(t, err); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q, want %q", doc, got, want)
		}
	}
}

func TestDecodeInvitation(t *testing.T) {
	t.Parallel()
	in, err := DecodeInvitation(json.RawMessage(`{"email":"Ann+Tag@Acme.example","customer_id":null,"expires_at":"2030-01-02T03:04:05Z"}`))
	if err != nil || in.Email != "ann+tag@acme.example" || in.CustomerID != nil || in.ExpiresAt == nil {
		t.Errorf("DecodeInvitation = %+v, %v", in, err)
	}
	for doc, want := range map[string]string{
		``:                              " type",
		`{}`:                            "/email required",
		`{"email":null}`:                "/email type",
		`{"email":"ann"}`:               "/email email",
		`{"email":"a@b.example","x":1}`: " unknown_member",
		`{"email":"a@b.example","customer_id":"1"}`:       "/customer_id uuid",
		`{"email":"a@b.example","expires_at":"tomorrow"}`: "/expires_at date-time",
	} {
		_, err := DecodeInvitation(json.RawMessage(doc))
		if got := found(t, err); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q, want %q", doc, got, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	t.Parallel()
	address, domain, err := NormalizeEmail("Ann.Lee+x@Mail.Acme.example")
	if err != nil || address != "ann.lee+x@mail.acme.example" || domain != "mail.acme.example" {
		t.Errorf("NormalizeEmail = %q, %q, %v", address, domain, err)
	}
	for _, v := range []string{
		"", "ann", "@acme.example", "ann@", "ann@localhost", "a@b@acme.example", `"a b"@acme.example`, "a b@acme.example",
		".ann@acme.example", "ann..lee@acme.example", "ann@acme.example\n", "<ann@acme.example>", "ann@-acme.example",
		"ann@bücher.example", "\u212aim@acme.example", strings.Repeat("a", 65) + "@acme.example",
		"a@" + strings.Repeat("a", 64) + ".example",
	} {
		if _, _, err := NormalizeEmail(v); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("NormalizeEmail(%q) = %v, want refused", v, err)
		}
	}
}

func TestPublicMailDomain(t *testing.T) {
	t.Parallel()
	if !PublicMailDomain("gmail.com") || PublicMailDomain("acme.example") || PublicMailDomain("mail.gmail.com") {
		t.Error("PublicMailDomain is wrong for gmail.com, acme.example or mail.gmail.com")
	}
}

// An entry shows that a free text was set or changed, never the text.
func TestAuditedSettingsHoldNoFreeText(t *testing.T) {
	t.Parallel()
	before, after := Defaults(), Defaults()
	before.Support, before.Banner = Support{Name: "Ann Lee", Contact: "ann@acme.example"}, "secret-a"
	after.Support, after.Consent = Support{Name: "Bo Ray", Contact: "ann@acme.example"}, Consent{Version: "v1x", Text: "secret-b"}
	after.TermsURL, after.PrivacyURL = "https://acme.example/ann", "https://acme.example/bo"
	b, a := auditedSettings(before, after)
	out, err := json.Marshal([]Settings{b, a})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Ann", "Bo", "ann@", "/ann", "secret", "v1x", "https"} {
		if strings.Contains(string(out), text) {
			t.Errorf("the audited settings hold %q: %s", text, out)
		}
	}
	if a.Support.Name == b.Support.Name || a.Support.Contact != b.Support.Contact || a.Banner != "" || b.Banner == "" || a.Consent.Text == "" {
		t.Errorf("a change does not show: before %+v, after %+v", b, a)
	}
	if after.Support.Name != "Bo Ray" {
		t.Error("the settings to store were changed")
	}
}

// Issue TICK-1537, from the S69 review: an exposed type whose required field
// outside users cannot fill is reported, and what the server fills is not.
func TestRequiredGaps(t *testing.T) {
	t.Parallel()
	def, err := metadata.CompileNew(metadata.Definition{
		Key: "ticket", NumberPrefix: "TKT", NumberingMode: metadata.NumberingGaps,
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,
			"required":["state","requester","site","floor","desk","level"],
			"properties":{"state":{"type":"string","enum":["new"]},"requester":{"type":"string","format":"uuid"},
			"site":{"type":"string"},"floor":{"type":"string"},"desk":{"type":"string"},"level":{"type":"string","default":"low"},"note":{"type":"string"}}}`),
		FixedColumns: map[string]string{"state": "state", "requester": "requester_id"},
		States:       metadata.StateModel{Initial: "new", States: []string{"new"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	readOnly, unlisted := requiredGaps(TypeSettings{Read: []string{"site", "floor"}, Write: []string{"site"}}, def)
	if got := fmt.Sprint(readOnly, unlisted); got != "[floor] [desk]" {
		t.Errorf("requiredGaps = %s, want [floor] [desk]", got)
	}
}

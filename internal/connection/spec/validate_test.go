package spec

import (
	"fmt"
	"strings"
	"testing"
)

func TestValidateAccepts(t *testing.T) {
	t.Parallel()
	wantProblems(t, valid())
	for _, base := range goodBases() {
		d := valid()
		d.BaseURL = base
		if p := Validate(d); p != nil {
			t.Errorf("base %q: %v", base, p)
		}
	}
	for _, path := range goodTemplates() {
		d := valid()
		d.Operations[0].Path = path
		if p := Validate(d); p != nil {
			t.Errorf("template %q: %v", path, p)
		}
	}
}

func goodBases() []string {
	return []string{
		"https://api.example.com", "https://api.example.com/", "https://API.Example.com:443/v1",
		"https://api.example.com:8443/v1/", "https://xn--bcher-kva.example/a/b", "https://93.184.216.34/x",
		"https://[2606:4700::1111]:8443/x", "https://api.example.com/rest/api/3",
	}
}

// badBases are refused by D2.
func badBases() []string {
	return []string{
		"", "api.example.com", "//api.example.com", "http://api.example.com", "ftp://api.example.com", "https:api.example.com",
		"https://", "https:///v1", "https://:443", "https://api.example.com:", "https://api.example.com:80",
		"https://api.example.com:0443", "https://api.example.com:99999", "https://api.example.com:443:443",
		"https://user@api.example.com", "https://user:pw@api.example.com", "https://@api.example.com",
		"https://api.example.com?x=1", "https://api.example.com/v1?", "https://api.example.com/v1#", "https://api.example.com#f",
		"https://{host}.example.com", "https://api.example.com/{v}", "https://*.example.com",
		"https://api.example.com/a%2fb", "https://api%2eexample.com", "https://api.example.com/%2e%2e",
		`https://api.example.com\v1`, `https://api.example.com/a\b`, `https:\\api.example.com`,
		"https://api.example.com/.", "https://api.example.com/..", "https://api.example.com/../x", "https://api.example.com/a/./b",
		"https://api.example.com//v1", "https://api.example.com/v1//",
		"https://api.example.com/a b", " https://api.example.com", "https://api.example.com ", "https://api.example.com/\n",
		"https://api.example.com/\x00", "https://api.example.com/\x7f", "https://api.example.com/\xff",
		"https://api..example.com", "https://api.example.com.", "https://.example.com", "https://-a.example.com",
		"https://a_b.example.com", "https://api.example.com/v1;foo", "https://api.example.com/;", "https://api.example.com/..;/x",
		"https://api.example.com;x", "https://bücher.example", "https://2130706433", "https://127.1", "https://0x7f.0x1",
		"https://010.0.0.1", "https://[::1%25eth0]", "https://[::1", "https://[1.2.3.4]", "https://::1",
		"https://" + strings.Repeat("a", 64) + ".com", "https://" + strings.Repeat("a.", 127) + "com",
	}
}

func goodTemplates() []string {
	return []string{"/issues", "/issues/{id}", "/{a}/{b}", "/a.b/v1.0/x", "/...", "/users/@me", "/a:batch", "/bücher und", "/a+b", "/a;b", "/" + strings.Repeat("a", 1023)}
}

// badTemplates are refused by D3 and D4.
func badTemplates() []string {
	return []string{
		"", "/", "issues", "@attacker.net/x", ".attacker.net/x", ":8443/x", "//attacker.net/x", "https://attacker.net/x",
		"{id}", "?x=1", "#x",
		"/../admin", "/a/..", "/./a", "/a//b", "/a/", `/a\b`, `/\attacker.net`, "/%2e%2e/admin", "/a%2fb", "/a%",
		"/a?x=1", "/a#x", "/a\nb", "/a\x00", "/a\x7f", "/a\u0085", "/a\xff",
		"/a{id}", "/{id}b", "/{id}{x}", "/{}", "/{id", "/id}", "/{{id}}", "/{a b}", "/{a-b}", "/{é}", "/{id}/{id}",
		"/{" + strings.Repeat("a", 65) + "}",
		"/..;", "/..;a=b/x", "/a/.;", "/;", "/;a=b/x", // E1-3
		"/" + strings.Repeat("a", 1024),                              // E1-4
		"/a\u200bb", "/a\u200f", "/\u202eb", "/a\u00adb", "/\ufeffa", // invisible: category Cf
	}
}

func TestValidateBaseURL(t *testing.T) {
	t.Parallel()
	for _, base := range badBases() {
		t.Run(fmt.Sprintf("%q", base), func(t *testing.T) {
			t.Parallel()
			d := valid()
			d.BaseURL = base
			wantProblems(t, d, Problem{"/base_url", RuleBaseURL})
		})
	}
}

func TestValidateTemplate(t *testing.T) {
	t.Parallel()
	for _, path := range badTemplates() {
		t.Run(fmt.Sprintf("%q", path), func(t *testing.T) {
			t.Parallel()
			d := valid()
			d.Operations[1].Path = path
			wantProblems(t, d, Problem{"/operations/1/path", RulePathTemplate})
		})
	}
}

// refusedNames is RFC-051's "Refused header names", spelled out.
func refusedNames() []string {
	return []string{
		"Connection", "Keep-Alive", "Proxy-Connection", "TE", "Trailer", "Transfer-Encoding", "Upgrade", "HTTP2-Settings",
		"Accept-Encoding", "Host", "Content-Length", "Cookie", "Authorization",
		"Proxy-Authorization", "Proxy-Authenticate", "Proxy-Anything",
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Anything", "X-Real-IP",
		"X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override",
		"traceparent", "tracestate", "baggage", "b3", "X-B3-TraceId", "X-B3-Sampled", "uber-trace-id",
		"X-Cloud-Trace-Context", "X-Amzn-Trace-Id",
		"Idempotency-Key", "X-Idempotency-Key",
	}
}

func spellings(name string) []string {
	return []string{name, strings.ToLower(name), strings.ToUpper(name), strings.ReplaceAll(name, "-", "_")}
}

func TestRefusedHeaderNames(t *testing.T) {
	t.Parallel()
	for _, listed := range refusedNames() {
		for _, name := range spellings(listed) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				d := valid()
				d.AuthScheme, d.AuthConfig = AuthNone, AuthConfig{}
				d.Operations[1].Headers = map[string]string{name: "x"}
				wantProblems(t, d, Problem{"/operations/1/headers/" + name, RuleHeaderRefused})

				d = valid()
				d.AuthConfig.Header = name
				if listed == "Authorization" && !strings.Contains(name, "_") {
					wantProblems(t, d)
				} else {
					wantProblems(t, d, Problem{"/auth_config/header", RuleHeaderRefused})
				}

				d = valid()
				d.Operations[1].RepeatMode, d.Operations[1].IdempotencyHeader = Keyed, name
				if strings.HasSuffix(listed, "Idempotency-Key") {
					wantProblems(t, d)
				} else {
					wantProblems(t, d, Problem{"/operations/1/idempotency_header", RuleHeaderRefused})
				}
			})
		}
	}
}

func TestValidateHeaders(t *testing.T) {
	t.Parallel()
	const at = "/operations/1/headers/"
	tests := []struct {
		name   string
		change func(*Definition)
		want   []Problem
	}{
		{"the connection's own credential header", func(d *Definition) {
			d.AuthConfig = AuthConfig{Header: "X-Api-Key"}
			d.Operations[1].Headers = map[string]string{"x-api-key": "x"}
		}, []Problem{{at + "x-api-key", RuleHeaderRefused}}},
		{"its idempotency header, of another operation", func(d *Definition) {
			d.Operations[0].RepeatMode, d.Operations[0].IdempotencyHeader = Keyed, "X-Request-Key"
			d.Operations[1].Headers = map[string]string{"x-request-key": "x"}
		}, []Problem{{at + "x-request-key", RuleHeaderRefused}}},
		{"credential and idempotency in one header", func(d *Definition) {
			d.AuthConfig = AuthConfig{Header: "X-Key"}
			d.Operations[1].RepeatMode, d.Operations[1].IdempotencyHeader = Keyed, "x-key"
		}, []Problem{{"/operations/1/idempotency_header", RuleHeaderRefused}}},
		{"not a header name", func(d *Definition) {
			d.Operations[1].Headers = map[string]string{"": "x", "X A": "x", "X-A:": "x", "X\r\nHost": "x", "Hést": "x"}
		}, []Problem{
			{at, RuleHeaderName}, {at + "H\u00e9st", RuleHeaderName}, {at + "X\r\nHost", RuleHeaderName},
			{at + "X A", RuleHeaderName}, {at + "X-A:", RuleHeaderName},
		}},
		{"pointer is escaped", func(d *Definition) {
			d.Operations[1].Headers = map[string]string{"X/~": "x"}
		}, []Problem{{at + "X~1~0", RuleHeaderName}}},
		{"same name twice", func(d *Definition) {
			d.Operations[1].Headers = map[string]string{"X-A": "1", "x-a": "2"}
		}, []Problem{{at + "x-a", RuleDuplicate}}},
		{"control characters in a value", func(d *Definition) {
			d.Operations[1].Headers = map[string]string{"X-1": "a\r\nHost: b", "X-2": "a\x00", "X-3": "a\nb", "X-4": "é", "X-5": " a", "X-6": "a "}
		}, []Problem{
			{at + "X-1", RuleHeaderValue}, {at + "X-2", RuleHeaderValue}, {at + "X-3", RuleHeaderValue},
			{at + "X-4", RuleHeaderValue}, {at + "X-5", RuleHeaderValue}, {at + "X-6", RuleHeaderValue},
		}},
		{"ordinary headers", func(d *Definition) {
			d.Operations[1].Headers = map[string]string{"Accept": "application/json", "X-Version": "2 beta", "X-Proxy": "a"}
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := valid()
			tt.change(&d)
			wantProblems(t, d, tt.want...)
		})
	}
}

func TestValidateAuth(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		scheme AuthScheme
		config AuthConfig
		want   []Problem
	}{
		{"none", AuthNone, AuthConfig{}, nil},
		{"none with settings", AuthNone, AuthConfig{Header: "X-A", Prefix: "p", Username: "u"}, []Problem{
			{"/auth_config/header", RuleNotAllowed}, {"/auth_config/prefix", RuleNotAllowed}, {"/auth_config/username", RuleNotAllowed},
		}},
		{"header without prefix", AuthHeader, AuthConfig{Header: "X-Api-Key"}, nil},
		{"header without name", AuthHeader, AuthConfig{}, []Problem{{"/auth_config/header", RuleRequired}}},
		{"header with bad name", AuthHeader, AuthConfig{Header: "X A"}, []Problem{{"/auth_config/header", RuleHeaderName}}},
		{"header with bad prefix", AuthHeader, AuthConfig{Header: "X-A", Prefix: "a\r\nb"}, []Problem{{"/auth_config/prefix", RuleHeaderValue}}},
		{"prefix ending in a space", AuthHeader, AuthConfig{Header: "X-A", Prefix: "Bearer "}, []Problem{{"/auth_config/prefix", RuleHeaderValue}}},
		{"header with user name", AuthHeader, AuthConfig{Header: "X-A", Username: "u"}, []Problem{{"/auth_config/username", RuleNotAllowed}}},
		{"basic", AuthBasic, AuthConfig{Username: "bot@example.com"}, nil},
		{"basic without user name", AuthBasic, AuthConfig{}, []Problem{{"/auth_config/username", RuleRequired}}},
		{"basic with colon", AuthBasic, AuthConfig{Username: "a:b"}, []Problem{{"/auth_config/username", RuleUsername}}},
		{"basic with control character", AuthBasic, AuthConfig{Username: "a\nb"}, []Problem{{"/auth_config/username", RuleUsername}}},
		{"basic with invisible character", AuthBasic, AuthConfig{Username: "a\u200bb"}, []Problem{{"/auth_config/username", RuleUsername}}},
		{"basic with header settings", AuthBasic, AuthConfig{Username: "u", Header: "X-A", Prefix: "p"}, []Problem{
			{"/auth_config/header", RuleNotAllowed}, {"/auth_config/prefix", RuleNotAllowed},
		}},
		{"missing", "", AuthConfig{}, []Problem{{"/auth_scheme", RuleAuthScheme}}},
		{"unknown", "oauth2", AuthConfig{}, []Problem{{"/auth_scheme", RuleAuthScheme}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := valid()
			d.AuthScheme, d.AuthConfig = tt.scheme, tt.config
			wantProblems(t, d, tt.want...)
		})
	}
}

func TestValidateOperation(t *testing.T) {
	t.Parallel()
	const at = "/operations/1/"
	tests := []struct {
		name   string
		change func(*Operation) // of a POST
		want   []Problem
	}{
		{"once", func(o *Operation) { o.RepeatMode = Once }, nil},
		{"once on GET", func(o *Operation) { o.Method, o.RepeatMode = "GET", Once }, nil},
		{"repeatable PUT", func(o *Operation) { o.Method, o.RepeatMode = "PUT", Repeatable }, nil},
		{"repeatable DELETE", func(o *Operation) { o.Method, o.RepeatMode = "DELETE", Repeatable }, nil},
		{"repeatable POST", func(o *Operation) { o.RepeatMode = Repeatable }, []Problem{{at + "repeat_mode", RuleRepeatableMethod}}},
		{"repeatable PATCH", func(o *Operation) { o.Method, o.RepeatMode = "PATCH", Repeatable }, []Problem{{at + "repeat_mode", RuleRepeatableMethod}}},
		{"unknown mode", func(o *Operation) { o.RepeatMode = "always" }, []Problem{{at + "repeat_mode", RuleRepeatMode}}},
		{"keyed", func(o *Operation) { o.RepeatMode, o.IdempotencyHeader = Keyed, "Idempotency-Key" }, nil},
		{"keyed without header", func(o *Operation) { o.RepeatMode = Keyed }, []Problem{{at + "idempotency_header", RuleRequired}}},
		{"keyed with bad header", func(o *Operation) { o.RepeatMode, o.IdempotencyHeader = Keyed, "a b" }, []Problem{{at + "idempotency_header", RuleHeaderName}}},
		{"once with an idempotency header", func(o *Operation) { o.IdempotencyHeader = "Idempotency-Key" }, []Problem{{at + "idempotency_header", RuleNotAllowed}}},
		{"repeatable with an idempotency header", func(o *Operation) { o.Method, o.IdempotencyHeader = "GET", "X-Key" }, []Problem{{at + "idempotency_header", RuleNotAllowed}}},
		{"no method", func(o *Operation) { o.Method = "" }, []Problem{{at + "method", RuleMethod}}},
		{"lower-case method", func(o *Operation) { o.Method = "post" }, []Problem{{at + "method", RuleMethod}}},
		{"CONNECT", func(o *Operation) { o.Method = "CONNECT" }, []Problem{{at + "method", RuleMethod}}},
		{"TRACE", func(o *Operation) { o.Method = "TRACE" }, []Problem{{at + "method", RuleMethod}}},
		{"no request type", func(o *Operation) { o.RequestType = "" }, []Problem{{at + "request_type", RuleRequestType}}},
		{"unknown request type", func(o *Operation) { o.RequestType = "xml" }, []Problem{{at + "request_type", RuleRequestType}}},
		{"deadline 1", func(o *Operation) { o.DeadlineSeconds = 1 }, nil},
		{"deadline 30", func(o *Operation) { o.DeadlineSeconds = 30 }, nil},
		{"deadline 31", func(o *Operation) { o.DeadlineSeconds = 31 }, []Problem{{at + "deadline_seconds", RuleDeadlineOutOfRange}}},
		{"deadline that overflows a Duration", func(o *Operation) { o.DeadlineSeconds = 1 << 55 }, []Problem{{at + "deadline_seconds", RuleDeadlineOutOfRange}}},
		{"deadline -1", func(o *Operation) { o.DeadlineSeconds = -1 }, []Problem{{at + "deadline_seconds", RuleDeadlineOutOfRange}}},
		{"query names", func(o *Operation) { o.Query = []string{"filter[a]", "$top", "é"} }, nil},
		{"bad query names", func(o *Operation) { o.Query = []string{"", "a\nb", "\xff", "a", "a"} }, []Problem{
			{at + "query/0", RuleQueryName}, {at + "query/1", RuleQueryName}, {at + "query/2", RuleQueryName}, {at + "query/4", RuleDuplicate},
		}},
		{"invisible character in a query name", func(o *Operation) { o.Query = []string{"a\u200bb", "a\u200f"} }, []Problem{
			{at + "query/0", RuleQueryName}, {at + "query/1", RuleQueryName},
		}},
		{"50 query names", func(o *Operation) { o.Query = manyNames(50) }, nil},
		{"51 query names", func(o *Operation) { o.Query = manyNames(51) }, []Problem{{at + "query", RuleTooManyQueryNames}}},
		{"40,000 bad query names", func(o *Operation) { o.Query = make([]string, 40_000) }, []Problem{{at + "query", RuleTooManyQueryNames}}},
		{"no key", func(o *Operation) { o.Key = "" }, []Problem{{at + "key", RuleOperationKey}}},
		{"bad key", func(o *Operation) { o.Key = "a b" }, []Problem{{at + "key", RuleOperationKey}}},
		{"long key", func(o *Operation) { o.Key = strings.Repeat("a", 65) }, []Problem{{at + "key", RuleOperationKey}}},
		{"key used twice", func(o *Operation) { o.Key = "get_issue" }, []Problem{{at + "key", RuleDuplicate}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := valid()
			tt.change(&d.Operations[1])
			wantProblems(t, d, tt.want...)
		})
	}
}

func manyNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("q%d", i)
	}
	return names
}

func TestValidateOperationLimit(t *testing.T) {
	t.Parallel()
	d := valid()
	d.Operations = nil
	for i := range 50 {
		d.Operations = append(d.Operations, Operation{Key: fmt.Sprintf("op%d", i), Method: "GET", Path: "/x", RequestType: RequestNone})
	}
	wantProblems(t, d)
	d.Operations = append(d.Operations, Operation{Key: "op50", Method: "GET", Path: "/x", RequestType: RequestNone})
	wantProblems(t, d, Problem{"/operations", RuleTooManyOperations})
}

func TestValidateReportsEveryProblem(t *testing.T) {
	t.Parallel()
	d := valid()
	d.BaseURL = "http://api.example.com"
	d.AuthConfig.Header = "Cookie"
	d.Operations[0].Path = "@attacker.net/x"
	d.Operations[1].Headers = map[string]string{"Host": "a"}
	d.Operations[1].RepeatMode = Repeatable
	wantProblems(
		t, d,
		Problem{"/base_url", RuleBaseURL},
		Problem{"/auth_config/header", RuleHeaderRefused},
		Problem{"/operations/0/path", RulePathTemplate},
		Problem{"/operations/1/headers/Host", RuleHeaderRefused},
		Problem{"/operations/1/repeat_mode", RuleRepeatableMethod},
	)
}

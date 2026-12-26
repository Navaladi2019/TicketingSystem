package spec

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Problem is one refused position. Pointer is an RFC 6901 pointer into the
// Definition's JSON. Its last part can be a header name that the admin entered;
// a refused value is never in a Problem.
type Problem struct {
	Pointer string
	Rule    string
}

// Rules a Problem can name.
const (
	RuleRequired           = "required"
	RuleNotAllowed         = "not_allowed" // a setting that its scheme or mode doesn't use
	RuleBaseURL            = "base_url"
	RuleAuthScheme         = "auth_scheme"
	RuleUsername           = "username"
	RuleTooManyOperations  = "too_many_operations"
	RuleOperationKey       = "operation_key"
	RuleDuplicate          = "duplicate"
	RuleMethod             = "method"
	RulePathTemplate       = "path_template"
	RuleQueryName          = "query_name"
	RuleTooManyQueryNames  = "too_many_query_names"
	RuleHeaderName         = "header_name"
	RuleHeaderRefused      = "header_refused"
	RuleHeaderValue        = "header_value"
	RuleRequestType        = "request_type"
	RuleRepeatMode         = "repeat_mode"
	RuleRepeatableMethod   = "repeatable_method"
	RuleDeadlineOutOfRange = "deadline_out_of_range"
)

const maxNameLen = 64 // operation keys and placeholder names

// Validate returns every problem of the definition, or nil. In a list over its
// limit it doesn't look at the single entries.
func Validate(d Definition) []Problem {
	var c checker
	if _, ok := parseBase(d.BaseURL); !ok {
		c.add("/base_url", RuleBaseURL)
	}
	c.auth(d.AuthScheme, d.AuthConfig)
	if len(d.Operations) > MaxOperations {
		c.add("/operations", RuleTooManyOperations)
		return c.problems
	}

	credential := headerKey(d.AuthConfig.Header)
	own := map[string]bool{credential: true}
	for _, op := range d.Operations {
		own[headerKey(op.IdempotencyHeader)] = true
	}
	delete(own, "") // settings that are not set

	keys := map[string]bool{}
	for i, op := range d.Operations {
		at := "/operations/" + strconv.Itoa(i)
		switch {
		case !validName(op.Key, "-_"):
			c.add(at+"/key", RuleOperationKey)
		case keys[op.Key]:
			c.add(at+"/key", RuleDuplicate)
		}
		keys[op.Key] = true
		c.request(at, op)
		c.fixedHeaders(at+"/headers/", op.Headers, own)
		c.sending(at, op, credential)
	}
	return c.problems
}

type checker struct {
	problems []Problem
}

func (c *checker) add(pointer, rule string) {
	c.problems = append(c.problems, Problem{Pointer: pointer, Rule: rule})
}

func (c *checker) notAllowed(pointer, value string) {
	if value != "" {
		c.add(pointer, RuleNotAllowed)
	}
}

func (c *checker) auth(scheme AuthScheme, a AuthConfig) {
	const header, prefix, username = "/auth_config/header", "/auth_config/prefix", "/auth_config/username"
	switch scheme {
	case AuthNone:
		c.notAllowed(header, a.Header)
		c.notAllowed(prefix, a.Prefix)
		c.notAllowed(username, a.Username)
	case AuthHeader:
		c.settingHeader(header, a.Header, headerKey(a.Header) != "authorization" && refusedHeader(a.Header))
		if !validHeaderValue(a.Prefix) {
			c.add(prefix, RuleHeaderValue)
		}
		c.notAllowed(username, a.Username)
	case AuthBasic:
		c.notAllowed(header, a.Header)
		c.notAllowed(prefix, a.Prefix)
		switch {
		case a.Username == "":
			c.add(username, RuleRequired)
		case strings.Contains(a.Username, ":") || !cleanText(a.Username):
			c.add(username, RuleUsername)
		}
	default:
		c.add("/auth_scheme", RuleAuthScheme)
	}
}

// settingHeader checks a header name that a setting must give.
func (c *checker) settingHeader(pointer, name string, refused bool) {
	switch {
	case name == "":
		c.add(pointer, RuleRequired)
	case !validHeaderName(name):
		c.add(pointer, RuleHeaderName)
	case refused:
		c.add(pointer, RuleHeaderRefused)
	}
}

// request checks method, path and query names.
func (c *checker) request(at string, op Operation) {
	switch op.Method {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodPost, http.MethodPatch:
	default:
		c.add(at+"/method", RuleMethod)
	}
	if _, ok := parseTemplate(op.Path); !ok {
		c.add(at+"/path", RulePathTemplate)
	}
	if len(op.Query) > MaxQueryNames {
		c.add(at+"/query", RuleTooManyQueryNames)
		return
	}
	seen := map[string]bool{}
	for i, name := range op.Query {
		pointer := at + "/query/" + strconv.Itoa(i)
		switch {
		case name == "" || !cleanText(name):
			c.add(pointer, RuleQueryName)
		case seen[name]:
			c.add(pointer, RuleDuplicate)
		}
		seen[name] = true
	}
}

// fixedHeaders checks the headers of one operation. own holds the connection's
// credential header and idempotency headers.
func (c *checker) fixedHeaders(at string, headers map[string]string, own map[string]bool) {
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		pointer := at + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
		key := headerKey(name)
		switch {
		case !validHeaderName(name):
			c.add(pointer, RuleHeaderName)
		case own[key] || refusedHeader(name):
			c.add(pointer, RuleHeaderRefused)
		case seen[key]:
			c.add(pointer, RuleDuplicate)
		case !validHeaderValue(headers[name]):
			c.add(pointer, RuleHeaderValue)
		}
		seen[key] = true
	}
}

// sending checks request type, repeat mode and deadline.
func (c *checker) sending(at string, op Operation, credential string) {
	if op.RequestType != RequestJSON && op.RequestType != RequestNone {
		c.add(at+"/request_type", RuleRequestType)
	}
	mode := op.EffectiveRepeatMode()
	switch mode {
	case Once, Keyed:
	case Repeatable:
		if !repeatableMethod(op.Method) {
			c.add(at+"/repeat_mode", RuleRepeatableMethod)
		}
	default:
		c.add(at+"/repeat_mode", RuleRepeatMode)
	}
	key := headerKey(op.IdempotencyHeader)
	if mode == Keyed {
		c.settingHeader(at+"/idempotency_header", op.IdempotencyHeader,
			key == credential || !idempotencyName(key) && refusedHeader(op.IdempotencyHeader))
	} else {
		c.notAllowed(at+"/idempotency_header", op.IdempotencyHeader)
	}
	if op.DeadlineSeconds < 0 || op.DeadlineSeconds > int(MaxDeadline/time.Second) {
		c.add(at+"/deadline_seconds", RuleDeadlineOutOfRange)
	}
}

// headerKey is the form in which header names are compared. Many servers read
// "_" and "-" as the same character, so X_Forwarded_For is X-Forwarded-For.
func headerKey(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "-")
}

// idempotencyName reports the names that make Go's HTTP client resend a POST
// by itself (A1-6).
func idempotencyName(key string) bool {
	return key == "idempotency-key" || key == "x-idempotency-key"
}

// refusedHeader reports whether the name is on RFC-051's list "Refused header
// names", which ADR-023-E1 extends.
func refusedHeader(name string) bool {
	key := headerKey(name)
	switch key {
	case "connection", "keep-alive", "te", "trailer", "transfer-encoding", "upgrade", "http2-settings", // hop by hop
		"accept-encoding", "host", "content-length", "cookie", "authorization",
		"forwarded", "x-real-ip", "x-http-method-override", "x-http-method", "x-method-override",
		"traceparent", "tracestate", "baggage", "b3", "uber-trace-id", "x-cloud-trace-context", "x-amzn-trace-id": // tracing
		return true
	}
	return idempotencyName(key) ||
		strings.HasPrefix(key, "proxy-") || strings.HasPrefix(key, "x-forwarded-") || strings.HasPrefix(key, "x-b3-")
}

// validHeaderName reports whether name is an RFC 9110 token.
func validHeaderName(name string) bool {
	return name != "" && only(name, "!#$%&'*+-.^_`|~")
}

// validHeaderValue accepts printable ASCII without a space at either end.
func validHeaderValue(v string) bool {
	return strings.TrimSpace(v) == v && !strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' })
}

func validName(s, extra string) bool {
	return s != "" && len(s) <= maxNameLen && only(s, extra)
}

// only reports whether s has nothing but ASCII letters, digits and extra.
func only(s, extra string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') &&
			!strings.ContainsRune(extra, r)
	})
}

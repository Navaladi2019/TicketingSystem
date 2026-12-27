// Package spec decides which addresses, paths, headers and values an app's
// connection to an outside system may have, and builds the URL of a call
// (ADR-023-A1, ADR-023-E1, RFC-051 D2 to D4, D6, D10). Nothing else may decide
// this. The package uses no database and no network.
//
// Validate runs before a definition is stored. BuildURL runs before every call
// and trusts neither the stored definition nor the app's values: it applies the
// address and path rules again, builds the URL from parts, and then compares
// the finished URL with the base URL.
package spec

import (
	"maps"
	"net/http"
	"slices"
	"time"
)

// Limits of RFC-051 §4.
const (
	MaxOperations    = 50
	MaxQueryNames    = 50   // per operation
	MaxTemplateBytes = 1024 // of one path template
	DefaultDeadline  = 10 * time.Second
	MaxDeadline      = 30 * time.Second
)

// AuthScheme is how a call proves who it is (A1-10). The credential itself is
// never part of a Definition.
type AuthScheme string

// Authentication schemes.
const (
	AuthNone   AuthScheme = "none"
	AuthHeader AuthScheme = "header"
	AuthBasic  AuthScheme = "basic"
)

// RequestType is the kind of body an operation sends.
type RequestType string

// Request types.
const (
	RequestJSON RequestType = "json"
	RequestNone RequestType = "none"
)

// RepeatMode says whether a call may be sent again (A1-6).
type RepeatMode string

// Repeat modes.
const (
	Repeatable RepeatMode = "repeatable"
	Keyed      RepeatMode = "keyed"
	Once       RepeatMode = "once"
)

// Definition is what an admin enters for one connection, without its
// credential. Its JSON is the API body; AuthConfig and Operations are also the
// auth_config and operations columns of app_connection.
type Definition struct {
	BaseURL    string      `json:"base_url"`
	AuthScheme AuthScheme  `json:"auth_scheme"`
	AuthConfig AuthConfig  `json:"auth_config"`
	Operations []Operation `json:"operations"`
}

// AuthConfig holds the settings of the scheme; a setting of another scheme is
// refused.
type AuthConfig struct {
	// Header is the header that carries the credential (scheme header).
	Header string `json:"header,omitempty"`
	// Prefix, when set, is sent before the credential with one space between
	// them, as in "Bearer <credential>" (scheme header).
	Prefix string `json:"prefix,omitempty"`
	// Username is the user name of scheme basic. The password is the credential.
	Username string `json:"username,omitempty"`
}

// Operation is one call that a connection allows.
type Operation struct {
	Key    string `json:"key"`
	Method string `json:"method"`
	// Path is a template such as "/issues/{id}", below the base path.
	Path string `json:"path"`
	// Query lists the query names that a call may give a value for.
	Query []string `json:"query,omitempty"`
	// Headers are sent with every call. They are stored in clear.
	Headers     map[string]string `json:"headers,omitempty"`
	RequestType RequestType       `json:"request_type"`
	// RepeatMode may be left out; read it through EffectiveRepeatMode.
	RepeatMode RepeatMode `json:"repeat_mode,omitempty"`
	// IdempotencyHeader is the header in which the outside system expects an
	// idempotency key. Only for, and required by, repeat mode keyed.
	IdempotencyHeader string `json:"idempotency_header,omitempty"`
	// DeadlineSeconds limits one attempt; 0 means the default. Read it through
	// Deadline.
	DeadlineSeconds int `json:"deadline_seconds,omitempty"`
}

// EffectiveRepeatMode returns the repeat mode, or the method's default when
// none is set. A method that isn't known to be safe to repeat defaults to Once.
func (o Operation) EffectiveRepeatMode() RepeatMode {
	switch {
	case o.RepeatMode != "":
		return o.RepeatMode
	case repeatableMethod(o.Method):
		return Repeatable
	default:
		return Once
	}
}

// Deadline returns the time limit of one attempt.
func (o Operation) Deadline() time.Duration {
	if o.DeadlineSeconds == 0 {
		return DefaultDeadline
	}
	return time.Duration(o.DeadlineSeconds) * time.Second
}

// repeatableMethod reports whether HTTP defines a repeat of the method as
// having no further effect.
func repeatableMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

// NeedsCredential reports whether changing a connection from old to updated
// must come with a new credential value: whenever the change could give the
// stored credential a new use, form or place (ADR-023-E1, E1-1). Texts are
// compared exactly. A definition with scheme none has no credential to protect.
func NeedsCredential(old, updated Definition) bool {
	if updated.AuthScheme == AuthNone {
		return false
	}
	if old.BaseURL != updated.BaseURL || old.AuthScheme != updated.AuthScheme || old.AuthConfig != updated.AuthConfig {
		return true
	}
	before := make(map[string]Operation, len(old.Operations))
	for _, op := range old.Operations {
		before[op.Key] = op
	}
	for _, op := range updated.Operations {
		was, ok := before[op.Key]
		if !ok || was.Method != op.Method || was.Path != op.Path || was.RequestType != op.RequestType ||
			!maps.Equal(was.Headers, op.Headers) {
			return true
		}
		if slices.ContainsFunc(op.Query, func(name string) bool { return !slices.Contains(was.Query, name) }) {
			return true
		}
	}
	return false
}

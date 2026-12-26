// Package spec decides which addresses, paths, headers and values an app's
// connection to an outside system may have, and builds the URL of a call
// (ADR-023-A1, RFC-051 D2 to D4, D6, D10). Nothing else may decide this. The
// package uses no database and no network.
//
// Validate runs before a definition is stored. BuildURL runs before every call
// and trusts neither the stored definition nor the app's values: it applies the
// address and path rules again, builds the URL from parts, and then compares
// the finished URL with the base URL.
package spec

import (
	"net/http"
	"time"
)

// Limits of RFC-051 §4.
const (
	MaxOperations   = 50
	DefaultDeadline = 10 * time.Second
	MaxDeadline     = 30 * time.Second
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
// must come with a new credential value: for another base URL, an added
// operation or a changed path template (A1-2, A1-3). Any textual difference in
// the base URL counts. It looks only at where a credential would be sent, so
// the caller handles scheme none, which has no credential, and a connection
// whose credential is missing.
func NeedsCredential(old, updated Definition) bool {
	if old.BaseURL != updated.BaseURL {
		return true
	}
	paths := make(map[string]string, len(old.Operations))
	for _, op := range old.Operations {
		paths[op.Key] = op.Path
	}
	for _, op := range updated.Operations {
		if path, ok := paths[op.Key]; !ok || path != op.Path {
			return true
		}
	}
	return false
}

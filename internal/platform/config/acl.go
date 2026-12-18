package config

import (
	"fmt"
	"strconv"
	"time"
)

// The platform-wide byte limit on an access policy's rules and masks (ADR-010
// amendment A1, A1-2a): measured on the jsonb text form, so that the route and
// the database count the same bytes.
const (
	// DefaultACLMaxDocumentBytes is 32 KiB.
	DefaultACLMaxDocumentBytes = 32768
	// MinACLMaxDocumentBytes is the lowest setting, 16 KiB.
	MinACLMaxDocumentBytes = 16384
	// MaxACLMaxDocumentBytes is the highest setting, 128 KiB: the database's
	// own ceiling (acl_versions_bytes_rules_check and _masks_check).
	MaxACLMaxDocumentBytes = 131072
)

// ACL configures the access-policy publish path.
type ACL struct {
	// MaxDocumentBytes is NAVA_ACL_MAX_DOCUMENT_BYTES, an integer from 16,384
	// to 131,072; unset is 32,768. nava-core does not start on any other
	// value. It is not a public setting: no route accepts or returns it,
	// except as the limit in a document_too_large problem's detail.
	MaxDocumentBytes int
	// ChangeRequestTTL is NAVA_ACCESS_REQUEST_TTL: how long an access change
	// request may wait for its approval (ADR-012-A1 A1-8), a Go duration from
	// 1h to 720h; unset is 168h (7 days).
	ChangeRequestTTL time.Duration
}

// The bounds and default of NAVA_ACCESS_REQUEST_TTL.
const (
	DefaultAccessRequestTTL = 7 * 24 * time.Hour
	MinAccessRequestTTL     = time.Hour
	MaxAccessRequestTTL     = 30 * 24 * time.Hour
)

// accessRequestTTL reads NAVA_ACCESS_REQUEST_TTL. Errors name the variable
// only.
func (r *reader) accessRequestTTL() time.Duration {
	const key = "NAVA_ACCESS_REQUEST_TTL"
	v, ok := r.lookup(key)
	if !ok || v == "" {
		return DefaultAccessRequestTTL
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < MinAccessRequestTTL || d > MaxAccessRequestTTL {
		r.errs = append(r.errs, fmt.Errorf("%s: want a duration from %s to %s", key, MinAccessRequestTTL, MaxAccessRequestTTL))
		return DefaultAccessRequestTTL
	}
	return d
}

// acl reads the access-policy variables. Errors name the variable only.
func (r *reader) acl() ACL {
	const key = "NAVA_ACL_MAX_DOCUMENT_BYTES"
	ttl := r.accessRequestTTL()
	v, ok := r.lookup(key)
	if !ok || v == "" {
		return ACL{MaxDocumentBytes: DefaultACLMaxDocumentBytes, ChangeRequestTTL: ttl}
	}
	n, err := strconv.Atoi(v)
	if err != nil || strconv.Itoa(n) != v || n < MinACLMaxDocumentBytes || n > MaxACLMaxDocumentBytes {
		r.errs = append(r.errs, fmt.Errorf("%s: want an integer from %d to %d", key, MinACLMaxDocumentBytes, MaxACLMaxDocumentBytes))
		return ACL{MaxDocumentBytes: DefaultACLMaxDocumentBytes, ChangeRequestTTL: ttl}
	}
	return ACL{MaxDocumentBytes: n, ChangeRequestTTL: ttl}
}

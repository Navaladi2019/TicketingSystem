// Package other is a sibling of platformtest under internal/audit/platform:
// only platformtest is allowed, so a future reader here is reported.
package other

const q = "SELECT * FROM platform_audit_log" // want `platform_audit_log outside`

var _ = q

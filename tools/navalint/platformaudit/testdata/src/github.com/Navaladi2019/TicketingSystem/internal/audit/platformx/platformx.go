// Package platformx only shares a prefix with internal/audit/platform.
package platformx

const q = "SELECT 1 FROM platform_audit_log" // want `platform_audit_log outside`

var _ = q

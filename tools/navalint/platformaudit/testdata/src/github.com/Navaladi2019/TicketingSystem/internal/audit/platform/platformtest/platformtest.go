// Package platformtest is T-A3-1's fixture helper: inside the allowed set
// as a subpackage of internal/audit/platform.
package platformtest

const insertSQL = "INSERT INTO platform_audit_log (id) VALUES ($1)"

var _ = insertSQL

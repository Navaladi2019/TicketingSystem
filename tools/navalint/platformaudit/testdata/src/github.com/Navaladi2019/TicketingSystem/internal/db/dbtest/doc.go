// Package dbtest's non-test files are not exempt.
package dbtest

const q = "SELECT 1 FROM platform_audit_log" // want `platform_audit_log outside`

var _ = q

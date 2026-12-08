// Package read stands for the tenant reader, which must never name the table.
package read

const q = "SELECT * FROM audit_log UNION ALL SELECT * FROM platform_audit_log" // want `platform_audit_log outside`

var _ = q

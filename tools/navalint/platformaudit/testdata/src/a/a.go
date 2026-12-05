// Package a is a fixture package outside the allowed set: every spelling of
// the table in a constant is reported.
package a

const plain = "SELECT count(*) FROM platform_audit_log" // want `platform_audit_log outside internal/audit/platform`

const qualified = `INSERT INTO public.platform_audit_log (id) VALUES ($1)` // want `platform_audit_log outside`

const quoted = `SELECT 1 FROM "platform_audit_log"` // want `platform_audit_log outside`

const upper = "TRUNCATE PLATFORM_AUDIT_LOG" // want `platform_audit_log outside`

const bare = "platform_audit_log" // want `platform_audit_log outside`

const folded = "FROM platform_" + "audit_log WHERE true" // want `platform_audit_log outside`

func use() []string {
	return []string{"x", "DELETE FROM platform_audit_log"} // want `platform_audit_log outside`
}

// Not the table: another identifier that contains its name, and comments.
// platform_audit_log in a comment is fine.
const (
	constraintName = "platform_audit_log_commit_key"
	triggerName    = "platform_audit_log_append_only"
	migration      = "20261204120000_platform_audit_log.sql"
	other          = "audit_log"
	prefixed       = "xplatform_audit_log"
)

var _ = []string{plain, qualified, quoted, upper, bare, folded, constraintName, triggerName, migration, other, prefixed}

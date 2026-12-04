//go:build lintfixture

package lintfixture

// ReadPlatformAudit names the platform audit sink outside
// internal/audit/platform, cmd/nava-onboard and internal/db/catalog
// (ADR-004-A3 A3-8, TICK-1267). The navalint platformaudit analyzer must
// report it.
const ReadPlatformAudit = "SELECT action, subject_key FROM platform_audit_log"

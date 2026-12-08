package platform

const insertSQL = "INSERT INTO platform_audit_log (id) VALUES ($1)"

var _ = insertSQL

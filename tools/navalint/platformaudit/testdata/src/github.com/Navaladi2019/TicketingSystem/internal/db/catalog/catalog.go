package catalog

const q = "SELECT polname FROM pg_policy WHERE polrelid = 'platform_audit_log'::regclass"

var _ = q

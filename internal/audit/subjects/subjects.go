// Package subjects is the subject-type registry of ADR-004 R2.
// audit_log's audit_log_subject_type_check mirrors it exactly; a new subject
// type is a platform migration (I8) that changes both in the same pull
// request, and the integration test TestP510bSubjectTypesMirrorRegistry
// fails on any drift. Each configuration epic registers its own types
// (ADR-004 Consequences).
//
// It is a leaf package with no platform imports, so both internal/audit and
// internal/db/audited (run by internal/db/migrate) can use it without a
// dependency from db/ back to audit (TICK-428).
package subjects

import "slices"

// Type is what an audit entry is about: audit_log.subject_type.
type Type string

// The registered subject types.
const (
	// Record is a record of any entity type (domain record).
	Record Type = "record"
	// CascadeKey is a suppressed or rejected cascade start, keyed by the
	// UUIDv5 cascade key K(T, O, R, D) (ADR-004-E1 R2a).
	CascadeKey Type = "cascade_key"
	// EntityDefinition is an entity type and its published versions (S8;
	// domain config).
	EntityDefinition Type = "entity_definition"
	// ACLPolicy is an entity type's access policy and its published versions
	// (S10, P3-35; domain config): subject_id is the entity definition id,
	// version_before and version_after are ACL versions. Its own subject so
	// the ACL chain never shares a (subject, version) key with the entity
	// type's schema versions (contract amendment A3).
	ACLPolicy Type = "acl_policy"
	// NumberFormat is a number format and its published versions (S18,
	// P6-06, ADR-005 §3.7 C12; domain config): subject_id is the format id,
	// version_before and version_after are format versions.
	NumberFormat Type = "number_format"
	// TenantSetting is a tenant-level setting such as tenants.time_zone
	// (S18, TICK-854, ADR-005 §3.6; domain config): subject_id is the tenant
	// id, version_before and version_after are NULL (settings are not
	// versioned), and content_sha256 is the SHA-256 of the after document,
	// e.g. {"time_zone": "Asia/Kolkata"} (R3).
	TenantSetting Type = "tenant_setting"
	// TenantLimits is a tenant's limits row, tenant_limits (S22, TICK-751,
	// ADR-006 D12; domain config): subject_id is the tenant id,
	// version_before and version_after are NULL, and content_sha256 is the
	// SHA-256 of the after document, e.g.
	// {"filterable_fields_per_type": 10, "reason": "..."} (R3).
	TenantLimits Type = "tenant_limits"
	// Comment is one comment or work note on a record (S12, TICK-902,
	// D-3-24; domain record): subject_id is the comment id,
	// entity_definition_id that of the record.
	Comment Type = "comment"
	// RecordLink is one link between two records (S12, TICK-902, D-3-24;
	// domain record): subject_id is the link id, entity_definition_id that
	// of the source record.
	RecordLink Type = "record_link"
	// EmbeddingClient is one tenant's opt-in to one host app,
	// embedding_client (S23, TICK-810, ADR-007 D13; domain config):
	// subject_id is the row's id, version_before and version_after are its
	// version.
	EmbeddingClient Type = "embedding_client"
	// WorkflowDefinition is a workflow definition and its published
	// versions (S11b, P3-40; domain config): subject_id is the workflow
	// definition id, version_before and version_after are its versions.
	WorkflowDefinition Type = "workflow_definition"
	// AuditExport is one export of the log (R19; domain audit).
	AuditExport Type = "audit_export"
	// AuditChain is a tenant's chain head, the subject of chain:reseed (R17;
	// domain audit).
	AuditChain Type = "audit_chain"
	// ErasureRequest is one erasure request; its audit/erase entries list
	// the entries it erased (R23; domain audit).
	ErasureRequest Type = "erasure_request"
	// AccessChangeRequest is one request to widen an entity type's access
	// policy or to turn the two-person setting off, access_change_request
	// (S53, TICK-1419, ADR-012-A1 A1-8; domain config): subject_id is the
	// request id. Its creation and each decision (approve, reject, withdraw)
	// is one entry; an approval's publish is a separate acl_policy entry.
	AccessChangeRequest Type = "access_change_request"
	// DateSweep is a tenant's date-sweep chain, date_sweep_head (ADR-019
	// D11, annex 2; TICK-1575), the subject of the restart route: subject_id
	// is the tenant's id.
	DateSweep Type = "date_sweep"
	// ExternalAccessSettings is a tenant's outside-access settings,
	// external_access_settings (S69, TICK-1512, ADR-017 D14; domain config):
	// subject_id is the tenant id, version_before and version_after are the
	// row's version.
	ExternalAccessSettings Type = "external_access_settings"
	// ExternalCustomer is a company whose people sign in from outside, and its
	// accepted mail domains: external_customer and external_customer_domain
	// (S70, TICK-1534, ADR-017-E2 E2-2; domain config): subject_id is the
	// customer id, version_before and version_after are its version.
	ExternalCustomer Type = "external_customer"
	// ExternalUser is one outside user, an external principal and its
	// identities (S70, TICK-1534, ADR-017-E2 E2-2; domain config): subject_id
	// is the principal id.
	ExternalUser Type = "external_user"
	// ExternalInvitation is one invitation to an outside user,
	// external_invitation (S70, TICK-1534, ADR-017-E2 E2-2; domain config):
	// subject_id is the invitation id.
	ExternalInvitation Type = "external_invitation"
	// ExternalConnection is the link between a tenant's support page and one
	// company's sign-in system, external_connection (S71, TICK-1639,
	// ADR-017-E2 E2-2; domain config): subject_id is the connection id,
	// version_before and version_after are its version.
	ExternalConnection Type = "external_connection"
	// TenantSecret is one stored secret, tenant_secret (S85, TICK-1664,
	// ADR-023 D8; domain config): subject_id is the secret id, version_before
	// and version_after are its version. The entry holds kind and version only.
	TenantSecret Type = "tenant_secret"
	// TenantAdapter is a tenant's setting of one built-in connector,
	// tenant_adapter (S85, TICK-1664, ADR-023 D16; domain config): subject_id is
	// the row's id, version_before and version_after are its version.
	TenantAdapter Type = "tenant_adapter"
	// EntityActions is an entity type's action document and its published
	// versions, entity_action_versions (S80, TICK-1644, ADR-019-A3; domain
	// config): subject_id is the entity definition id, version_before and
	// version_after are versions of the document. Its own subject, as
	// ACLPolicy.
	EntityActions Type = "entity_actions"
	// ActionRun is one run of an action on a record (S80, TICK-1644, ADR-019
	// D12; domain record): subject_id is the record id, so erasing a record
	// finds its actions too.
	ActionRun Type = "action_run"
	// WorkflowRun is one run of a workflow on a record (S89, TICK-1958, ADR-024
	// D11; domain record): subject_id is the run's id, workflow_ref.outbox_id.
	// The entry names the record, and neither the workflow nor a step.
	WorkflowRun Type = "workflow_run"
	// TenantAISettings is a tenant's AI settings, tenant_ai_settings (S37,
	// TICK-1348, ADR-012 D7; domain config): subject_id is the tenant id,
	// version_before and version_after are its row_version.
	TenantAISettings Type = "tenant_ai_settings"
	// AIModelConfig is a model a tenant has set up and its versions,
	// ai_model_config (S37, TICK-1348, ADR-012 D7; domain config): subject_id is
	// the model's id, version_before and version_after are its versions.
	AIModelConfig Type = "ai_model_config"
	// AgentVersion is one published version of an agent, agent_version (S37,
	// TICK-1348, ADR-012 D10; domain config): subject_id is the row's id.
	AgentVersion Type = "agent_version"
	// AppInstallation is one installed app or agent and its API keys,
	// app_installation and scoped_token (S20, TICK-1684, ADR-025 D15; domain
	// config): subject_id is the installation id, version_before and
	// version_after are its version.
	AppInstallation Type = "app_installation"
)

// All returns every registered subject type, sorted.
func All() []Type {
	out := []Type{
		Record,
		CascadeKey,
		EntityDefinition,
		ACLPolicy,
		NumberFormat,
		TenantSetting,
		TenantLimits,
		Comment,
		RecordLink,
		EmbeddingClient,
		WorkflowDefinition,
		AuditExport,
		AuditChain,
		ErasureRequest,
		AccessChangeRequest,
		DateSweep,
		ExternalAccessSettings,
		ExternalCustomer,
		ExternalUser,
		ExternalInvitation,
		ExternalConnection,
		TenantSecret,
		TenantAdapter,
		EntityActions,
		ActionRun,
		WorkflowRun,
		TenantAISettings,
		AIModelConfig,
		AgentVersion,
		AppInstallation,
	}
	slices.Sort(out)
	return out
}

// Valid reports whether s is a registered subject type.
func (s Type) Valid() bool { return slices.Contains(All(), s) }

// PlatformType is what a platform audit entry is about:
// platform_audit_log.subject_type (ADR-004-A3 A3-4). It is a separate list
// from Type: platform_audit_log_subject_type_check mirrors it exactly, a new
// platform subject type is a platform migration (I8) that changes both, and
// the integration test TestTick1266PlatformSubjectsMirrorCheck fails on any
// drift.
type PlatformType string

// The registered platform subject types.
const (
	// PlatformEmbeddingClientRegistry is one host app in
	// embedding_client_registry (ADR-007 D13): subject_key is its client_id.
	PlatformEmbeddingClientRegistry PlatformType = "embedding_client_registry"
	// PlatformTenant is a tenant's existence, lifecycle state or identity
	// binding (ADR-004-A3 A3-1): subject_key is tenants.id as lower-case text.
	PlatformTenant PlatformType = "tenant"
)

// Platform returns every registered platform subject type, sorted.
func Platform() []PlatformType {
	out := []PlatformType{PlatformEmbeddingClientRegistry, PlatformTenant}
	slices.Sort(out)
	return out
}

// Valid reports whether s is a registered platform subject type.
func (s PlatformType) Valid() bool { return slices.Contains(Platform(), s) }

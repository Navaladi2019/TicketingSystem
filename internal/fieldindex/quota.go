package fieldindex

// Default quotas (ADR-006 D12).
//
// A promoted field (slot set, ADR-006-A3) is still a flagged field: it has
// its registry row, so it counts against DefaultPerTypeLimit and TenantLimit
// like any other (A3-3), and PromotedTenantLimit bounds it on top. Publish
// counts the new version's flags per type (ADR-015 D9) and registry rows per
// tenant, whatever their storage (internal/entitytypes, registerFilterable); TestPublishSixthFlagCountsPromotedFields pins it.
const (
	// DefaultPerTypeLimit is the most flagged fields one entity type may have
	// when the tenant has no tenant_limits row. An operator may raise a
	// tenant's limit up to 10 (TICK-751); publish reads it through
	// tenantlimits.PerType, which this package cannot import (the metadata
	// package imports it and may not depend on a database driver).
	DefaultPerTypeLimit = 5
	// TenantLimit is the most flagged fields a tenant may have across all its
	// entity types.
	TenantLimit = 50
	// PromotedTenantLimit is the most promoted fields (slot set) a tenant may
	// have across all its entity types (ADR-006-A3 A3-3, rev 1 N-4). Per type
	// the limit is the slots of each value type (ValueType.Slots).
	PromotedTenantLimit = 10
)

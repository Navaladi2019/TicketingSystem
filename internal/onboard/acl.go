package onboard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The default incident ACL (PLAN-003 S10, P3-35). Record authorization fails
// closed, so a tenant whose incident type has no published ACL version can
// read and write nothing. Onboarding publishes version 1 of this default for
// the seeded `incident` template; `nava-onboard reconcile-default-acl` gives
// the same version to a tenant that was onboarded or seeded before it
// existed. Both go through authz.PolicyStore.PublishIfNone, so a type that
// already has a version is never touched and a re-run changes nothing.

// IncidentKey is the entity type the default ACL is published for.
const IncidentKey = "incident"

// ServiceDeskGroupName is the name of the group the default ACL gives the
// service desk's access to, a child of the tenant's group tree.
const ServiceDeskGroupName = "service-desk"

// The ids of the default rules.
const (
	RuleAdmins      = "default-admins"
	RuleServiceDesk = "default-service-desk"
	RuleRequester   = "default-requester"
	// RuleRequesterNew lets a requester create and edit its own incident while
	// it is new (A3): without it the requester could read but never raise one.
	RuleRequesterNew = "default-requester-new"
	// RuleRequesterReopen and RuleRequesterCancel let a requester reopen a
	// resolved incident and cancel one that is not yet closed, and nothing
	// else (ADR-007-A2, ADR-010-A6): transition rules, never write grants.
	RuleRequesterReopen = "default-requester-reopen"
	RuleRequesterCancel = "default-requester-cancel"
)

// RequesterFields are the fields a requester writes on their own new incident
// (ADR-010-A7 A7-7). The handler, the team, the priority, the requester and the
// state are the admins' and the service desk's.
func RequesterFields() []string { return []string{"short_description", "description"} }

// DefaultIncidentRules is the default incident ACL v1: the tenant admins read
// and write everything, the service-desk group reads and writes the incidents
// assigned to one of its own groups, a requester reads the incidents it raised
// and, while their state is new, writes RequesterFields of them (ADR-010-A7).
// The admins and the service desk
// also hold internal (S12, D-3-22): they read and add work notes on the
// incidents they can read; no requester rule grants it. An unassigned incident is
// triaged by the admins group (M1 has no null condition). A requester may also
// reopen their resolved incident and cancel one that is new or in progress, as
// transition rules (ADR-007-A2); a tenant onboarded before them keeps the
// version it has (PublishIfNone). There are no masks.
// A tenant with no service-desk group (serviceDesk
// empty) gets no service-desk rule: a rule that names no group matches no one.
func DefaultIncidentRules(admins uuid.UUID, serviceDesk []uuid.UUID) []authz.Rule {
	rules := []authz.Rule{{
		ID: RuleAdmins, Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Groups: []uuid.UUID{admins}},
	}}
	if len(serviceDesk) > 0 {
		rules = append(rules, authz.Rule{
			ID: RuleServiceDesk, Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Groups: serviceDesk},
			Where: []authz.Cond{{Column: metadata.ColumnAssignmentGroupID, Op: authz.CondIn, Caller: authz.CallerMyGroups}},
		})
	}
	return append(rules,
		authz.Rule{ID: RuleRequester, Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}},
		authz.Rule{ID: RuleRequesterNew, Ops: []string{authz.OpRead, authz.OpWrite}, Fields: RequesterFields(), Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondEq, Values: []string{"new"}}}},
		// "Reopen" and "Cancel request" (plan D-8A2-8). Each has an explicit
		// where: a transition rule with no where would match every state.
		authz.Rule{ID: RuleRequesterReopen, Ops: []string{authz.OpTransition}, To: []string{"in_progress"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondIn, Values: []string{"resolved"}}}},
		authz.Rule{ID: RuleRequesterCancel, Ops: []string{authz.OpTransition}, To: []string{"cancelled"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondIn, Values: []string{"new", "in_progress"}}}})
}

// WithoutUnreachableTransitions drops the transition rules with a target that
// is not one of states, the tenant's current state model. A rule whose target
// is missing would be refused by the publish check and take the whole default
// with it, leaving the tenant with no ACL.
func WithoutUnreachableTransitions(rules []authz.Rule, states []string) []authz.Rule {
	out := make([]authz.Rule, 0, len(rules))
	for _, r := range rules {
		if slices.Contains(r.Ops, authz.OpTransition) && slices.ContainsFunc(r.To, func(to string) bool { return !slices.Contains(states, to) }) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// WithoutUnknownFields cuts each rule's fields down to properties, the
// top-level properties of the tenant's current schema, for the same reason: an
// unknown name would be refused and take the whole default with it. A rule left
// with no field is dropped, never published without the list, which would let
// its subject write every field.
func WithoutUnknownFields(rules []authz.Rule, properties []string) []authz.Rule {
	out := make([]authz.Rule, 0, len(rules))
	for _, r := range rules {
		if r.Fields != nil {
			r.Fields = slices.DeleteFunc(slices.Clone(r.Fields), func(f string) bool { return !slices.Contains(properties, f) })
			if len(r.Fields) == 0 {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// ACLPublisher publishes the default incident ACL of one tenant.
type ACLPublisher interface {
	// PublishDefaultIncident publishes version 1 when the tenant's incident
	// type has none, and reports whether it did. Idempotent.
	PublishDefaultIncident(ctx context.Context, tenantID uuid.UUID) (published bool, err error)
}

// ACLReconciler brings a tenant's incident ACL up to the default.
type ACLReconciler interface {
	ACLPublisher
	// LimitRequesterFields adds RequesterFields to the requester's write rule
	// of a default that onboarding itself published and nobody replaced, and
	// reports whether it did (ADR-010-A7 A7-8). Idempotent.
	// authz.ErrNoListedField when the tenant's schema has none of the fields,
	// *authz.ConflictError when another publish came first.
	LimitRequesterFields(ctx context.Context, tenantID uuid.UUID) (upgraded bool, err error)
}

// ACLStore is the PostgreSQL ACLReconciler. Its pool logs in as nava_app, the
// role that writes acl_versions (db/audited-tables.yaml), and every statement
// runs in the tenant's own transaction, so row-level security scopes it.
type ACLStore struct{ Pool *pgxpool.Pool }

var _ ACLReconciler = ACLStore{}

// aclPublisher is who onboarding publishes as. LimitRequesterFields finds its
// own versions by it, so both steps must use the same one.
func aclPublisher() authz.Publisher {
	return authz.Publisher{System: "onboarding", Source: audit.SourceOnboarding}
}

const (
	adminGroupSQL = `SELECT group_id FROM tenant_admin_group WHERE tenant_id = $1`
	// A tombstoned group (deleted_at set) is not a group of the tenant any more.
	serviceDeskSQL = `SELECT id FROM groups WHERE tenant_id = $1 AND path = $2 AND deleted_at IS NULL`
)

// PublishDefaultIncident implements ACLPublisher. The admins group is read
// from tenant_admin_group (the group onboarding recorded, whichever id group
// sync gave it), the service-desk group from groups by its path. The version
// and its audit entry are written in one transaction.
func (s ACLStore) PublishDefaultIncident(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	var published bool
	err := tenancy.InTenantTx(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var admins uuid.UUID
		if err := tx.QueryRow(ctx, adminGroupSQL, tenantID).Scan(&admins); errors.Is(err, pgx.ErrNoRows) {
			// Never a default without the admins rule (A5): the tenant gets
			// nothing and stays fail-closed.
			return ErrNoTenantAdmin
		} else if err != nil {
			return err
		}
		var serviceDesk []uuid.UUID
		var id uuid.UUID
		err := tx.QueryRow(ctx, serviceDeskSQL, tenantID, identity.TenantGroupPrefix(tenantID)+ServiceDeskGroupName).Scan(&id)
		switch {
		case err == nil:
			serviceDesk = []uuid.UUID{id}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// A tenant on an older incident model has no "cancelled": a rule
		// whose target the model lacks would fail the whole publish, so it
		// is left out (the tenant's admin adds it, I8). The same for a field
		// the schema lacks.
		properties, states, err := authz.PolicyStore{}.CurrentNames(ctx, tx, IncidentKey)
		if err != nil {
			return err
		}
		var err2 error
		published, err2 = authz.PolicyStore{}.PublishIfNone(ctx, tx, IncidentKey, aclPublisher(),
			WithoutUnknownFields(WithoutUnreachableTransitions(DefaultIncidentRules(admins, serviceDesk), states), properties), nil)
		return err2
	})
	if err != nil {
		if errors.Is(err, ErrNoTenantAdmin) {
			return false, err
		}
		return false, fmt.Errorf("onboard: default acl: %w", err)
	}
	return published, nil
}

// LimitRequesterFields implements ACLReconciler, in one tenant transaction.
func (s ACLStore) LimitRequesterFields(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	// The stored policy's name is the one the rule's id converts to.
	policy := authz.ConvertFormat1([]authz.Rule{{ID: RuleRequesterNew}}).Policies[0].Name
	var upgraded bool
	if err := tenancy.InTenantTx(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var err error
		upgraded, err = authz.PolicyStore{}.LimitWriteFields(ctx, tx, IncidentKey, aclPublisher(), policy, RequesterFields())
		return err
	}); err != nil {
		return false, fmt.Errorf("onboard: limit the requester's fields: %w", err)
	}
	return upgraded, nil
}

// ACLReconcileSummary counts the outcome of ReconcileDefaultACLs.
type ACLReconcileSummary struct{ Published, Upgraded, Unchanged, Failed int }

// ReconcileDefaultACLs gives each tenant's incident type the default ACL when
// it has none, and else limits the requester's write rule of a default that is
// still onboarding's own to RequesterFields, one tenant at a time. A tenant
// whose schema has none of those fields is left as it is, with a warning, and
// so is one whose ACL someone else published meanwhile. One tenant's failure is logged and
// counted and does not stop the others; the returned error is non-nil when any
// failed, so the job exits non-zero.
func ReconcileDefaultACLs(ctx context.Context, acl ACLReconciler, log *slog.Logger, tenants []uuid.UUID) (ACLReconcileSummary, error) {
	var sum ACLReconcileSummary
	for _, id := range tenants {
		published, err := acl.PublishDefaultIncident(ctx, id)
		upgraded := false
		if err == nil && !published {
			upgraded, err = acl.LimitRequesterFields(ctx, id)
		}
		if _, conflict := errors.AsType[*authz.ConflictError](err); conflict {
			err = nil
		} else if errors.Is(err, authz.ErrNoListedField) {
			err = nil
			log.WarnContext(ctx, "default acl not upgraded: the incident schema has none of the requester's fields",
				slog.String("tenant_id", id.String()))
		}
		switch {
		case err != nil:
			sum.Failed++
			log.ErrorContext(ctx, "default acl reconcile failed",
				slog.String("tenant_id", id.String()), slog.Any("error", err))
		case published:
			sum.Published++
			log.InfoContext(ctx, "default acl published", slog.String("tenant_id", id.String()))
		case upgraded:
			sum.Upgraded++
			log.InfoContext(ctx, "default acl upgraded: requester write fields limited", slog.String("tenant_id", id.String()))
		default:
			sum.Unchanged++
		}
	}
	if sum.Failed > 0 {
		return sum, fmt.Errorf("onboard: default acl reconcile failed for %d of %d tenants", sum.Failed, len(tenants))
	}
	return sum, nil
}

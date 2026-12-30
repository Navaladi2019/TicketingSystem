package onboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The ready-made actions "Assign to team" and "Assign to person" (ADR-019
// A3-11, TICK-1647). Onboarding writes them as version 1 of each seeded type's
// action document; `nava-onboard reconcile-default-actions` does the same for
// a tenant that is older than they are. A type that has any version keeps it,
// also when its administrator removed every action.

// ActionsResult is what became of one type's ready-made actions.
type ActionsResult int

// The results. ActionsFailed comes with an error.
const (
	ActionsFailed ActionsResult = iota
	ActionsPublished
	ActionsUnchanged // the type has a document
	ActionsSkipped   // the tenant lacks the type, or the type has no team or person field
)

// ActionsPublisher writes the ready-made actions of one tenant.
type ActionsPublisher interface {
	// PublishDefaultActions writes them for one type that has no action
	// document yet. Idempotent.
	PublishDefaultActions(ctx context.Context, tenantID uuid.UUID, entityKey string) (ActionsResult, error)
}

// ActionsReconciler is what ReconcileDefaultActions needs.
type ActionsReconciler interface {
	ActionsPublisher
	// TenantExists reports whether the tenant has a row, whatever its state.
	TenantExists(ctx context.Context, tenantID uuid.UUID) (bool, error)
}

// ActionsStore is the PostgreSQL ActionsReconciler. Its pool logs in as
// nava_app. Each type is written in a transaction of its own: one transaction
// for several types could deadlock with another that takes them in another
// order.
type ActionsStore struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	by   actionstore.System
}

var _ ActionsReconciler = ActionsStore{}

// NewOnboardingActions writes as onboarding: its audit entries say so.
func NewOnboardingActions(pool *pgxpool.Pool, log *slog.Logger) ActionsStore {
	return ActionsStore{pool, log, actionstore.System{Name: "onboarding", Source: audit.SourceOnboarding}}
}

// NewReconcileActions writes as the operator command.
func NewReconcileActions(pool *pgxpool.Pool, log *slog.Logger) ActionsStore {
	return ActionsStore{pool, log, actionstore.System{Name: "reconcile-default-actions", Source: audit.SourceSystem}}
}

// PublishDefaultActions implements ActionsPublisher.
func (s ActionsStore) PublishDefaultActions(ctx context.Context, tenantID uuid.UUID, entityKey string) (ActionsResult, error) {
	skipped := "" // why
	result := ActionsFailed
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		store := actionstore.Store{}
		cur, err := store.Lock(ctx, tx, entityKey)
		if errors.Is(err, actionstore.ErrNotFound) {
			result, skipped = ActionsSkipped, "the tenant has no such type"
			return nil
		}
		if err != nil {
			return err
		}
		if cur.Version > 0 {
			result = ActionsUnchanged
			return nil
		}
		def, _, err := entitytypes.Store{}.Current(ctx, tx, entityKey)
		if err != nil {
			return fmt.Errorf("read entity type: %w", err)
		}
		doc, ok, err := defaultActions(def)
		if err != nil {
			return err
		}
		if !ok {
			result, skipped = ActionsSkipped, "the type has no field for the team or none for the person"
			return nil
		}
		result = ActionsPublished
		_, err = store.Publish(ctx, tx, cur, actionstore.Input{Document: doc, System: &s.by})
		return err
	})
	if refused, ok := errors.AsType[*actionstore.InvalidError](err); ok {
		err = fmt.Errorf("%w: %+v", err, refused.Problems) // pointers and rules, no values
	}
	if err != nil {
		return ActionsFailed, fmt.Errorf("onboard: default actions of %s: %w", entityKey, err)
	}
	if skipped != "" {
		s.log.WarnContext(ctx, "default actions skipped: "+skipped,
			slog.String("tenant_id", tenantID.String()), slog.String("entity_type", entityKey))
	}
	return result, nil
}

// TenantExists implements ActionsReconciler.
func (s ActionsStore) TenantExists(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	var exists bool
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1)`, tenantID).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("onboard: read tenant: %w", err)
	}
	return exists, nil
}

// defaultActions is the action document for a type, with the type's own names
// of its team and person fields. ok is false when it lacks one of the two.
func defaultActions(def *metadata.Compiled) (doc []byte, ok bool, err error) {
	var team, person string
	for field, column := range def.FixedColumns() {
		switch column {
		case metadata.ColumnAssignmentGroupID:
			team = field
		case metadata.ColumnAssigneeID:
			person = field
		}
	}
	if team == "" || person == "" {
		return nil, false, nil
	}
	type object = map[string]any
	id := func(ref string) object { return object{"type": "string", "format": "uuid", "x-nava-ref": ref} }
	params := func(properties object, required ...string) object {
		return object{"type": "object", "additionalProperties": false, "required": required, "properties": properties}
	}
	set := func(field, from string, value any) object { return object{"set": object{"field": field, from: value}} }
	doc, err = json.Marshal(object{"format": "nava.actions/v1", "actions": object{
		"assign_to_team": object{
			"title":  "Assign to team",
			"params": params(object{"team": id("group")}, "team"),
			// The person may not be in the new team.
			"edits": []object{set(team, "param", "team"), set(person, "value", nil)},
		},
		"assign_to_person": object{
			"title":    "Assign to person",
			"params":   params(object{"team": id("group"), "person": id("principal")}, "team", "person"),
			"criteria": object{"in_group_param": object{"principal": "person", "group": "team"}},
			"edits":    []object{set(team, "param", "team"), set(person, "param", "person")},
		},
	}})
	return doc, err == nil, err
}

// ActionsReconcileSummary counts types, not tenants. A type of a tenant that
// doesn't exist or can't be read is a failed one.
type ActionsReconcileSummary struct{ Published, Unchanged, Skipped, Failed int }

// publishDefaultActions tries every seeded type of one tenant, whatever fails.
// Each error in the result is one type's.
func publishDefaultActions(ctx context.Context, pub ActionsPublisher, tenantID uuid.UUID, done func(entityKey string, r ActionsResult, err error)) {
	for _, key := range metadata.TemplateKeys() {
		r, err := pub.PublishDefaultActions(ctx, tenantID, key)
		done(key, r, err)
	}
}

// ReconcileDefaultActions gives the seeded types of each tenant the ready-made
// actions, where a type has no action document. A failure is logged and
// counted and stops neither the tenant's other types nor the other tenants;
// the returned error is non-nil when anything failed, so the command exits
// non-zero.
func ReconcileDefaultActions(ctx context.Context, store ActionsReconciler, log *slog.Logger, tenants []uuid.UUID) (ActionsReconcileSummary, error) {
	var sum ActionsReconcileSummary
	types := len(metadata.TemplateKeys())
	for _, id := range tenants {
		tenant := slog.String("tenant_id", id.String())
		exists, err := store.TenantExists(ctx, id)
		if err == nil && !exists {
			err = ErrUnknownTenant
		}
		if err != nil {
			sum.Failed += types
			log.ErrorContext(ctx, "default actions reconcile failed for the whole tenant", tenant, slog.Any("error", err))
			continue
		}
		publishDefaultActions(ctx, store, id, func(key string, r ActionsResult, err error) {
			entityType := slog.String("entity_type", key)
			switch {
			case err != nil:
				sum.Failed++
				log.ErrorContext(ctx, "default actions reconcile failed", tenant, entityType, slog.Any("error", err))
			case r == ActionsPublished:
				sum.Published++
				log.InfoContext(ctx, "default actions published", tenant, entityType)
			case r == ActionsSkipped:
				sum.Skipped++
			default:
				sum.Unchanged++
			}
		})
	}
	if sum.Failed > 0 {
		return sum, fmt.Errorf("onboard: default actions reconcile failed for %d of %d types", sum.Failed, types*len(tenants))
	}
	return sum, nil
}

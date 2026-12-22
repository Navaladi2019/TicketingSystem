package authz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// PolicyStore is the PostgreSQL PolicyReader: the newest acl_versions row of
// the entity type, read in the caller's transaction, so under its tenant's
// RLS, with the tenant taken from the transaction, never from a caller.
type PolicyStore struct{}

var _ PolicyReader = PolicyStore{}

// currentPolicySQL is a backward primary-key probe on acl_versions_pkey
// (docs/data/acl-tables.md).
const currentPolicySQL = `
SELECT a.entity_definition_id, a.version, a.rules, a.masks
FROM entity_definitions d
JOIN acl_versions a ON a.tenant_id = d.tenant_id AND a.entity_definition_id = d.id
WHERE d.tenant_id = $1 AND d.key = $2
ORDER BY a.version DESC
LIMIT 1`

// Current returns the entity type's newest published policy, or nil when it
// has none (or the tenant has no such type). A stored rule list that does not
// decode is an error, never an empty policy. A policy QueuePolicy prefetched
// in tx is returned without a round trip.
func (PolicyStore) Current(ctx context.Context, tx pgx.Tx, entityKey string) (*Policy, error) {
	if v, ok := tenancy.Recall(tx, policyKey{entityKey}); ok {
		return v.(*Policy), nil //nolint:forcetypeassert // only QueuePolicy stores under policyKey
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	return scanPolicy(tx.QueryRow(ctx, currentPolicySQL, tenant, entityKey), entityKey)
}

// policyKey is the tx memo key of an entity type's prefetched policy.
type policyKey struct{ entity string }

// QueuePolicy queues the read of the entity type's newest published policy
// on b, a batch the caller sends in tx (TICK-648). When the batch runs the
// policy goes in tx's memo (tenancy.Remember), and Current, so every ACL
// check and Policy in the rest of tx, uses it with no round trip. Publish
// drops it, so a transaction that publishes reads the new version.
func (PolicyStore) QueuePolicy(ctx context.Context, tx pgx.Tx, b *pgx.Batch, entityKey string) error {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("authz: %w", err)
	}
	b.Queue(currentPolicySQL, tenant, entityKey).QueryRow(func(row pgx.Row) error {
		pol, err := scanPolicy(row, entityKey)
		if err != nil {
			return err
		}
		tenancy.Remember(tx, policyKey{entityKey}, pol)
		return nil
	})
	return nil
}

func scanPolicy(row pgx.Row, entityKey string) (*Policy, error) {
	var (
		pol          = Policy{EntityType: entityKey}
		rules, masks []byte
	)
	err := row.Scan(&pol.EntityDefinitionID, &pol.Version, &rules, &masks)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // nil policy is the contract's "none published" (fail closed)
	}
	if err != nil {
		return nil, fmt.Errorf("authz: read acl: %w", err)
	}
	doc, err := Decode(rules)
	if err != nil {
		return nil, fmt.Errorf("authz: decode acl %d rules: %w", pol.Version, err)
	}
	pol.Document = doc
	if err := decodeStrict(masks, &pol.Masks); err != nil {
		return nil, fmt.Errorf("authz: decode acl %d masks: %w", pol.Version, err)
	}
	return &pol, nil
}

func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// sharesSQL reads the record's shares that name p, matched on the
// (principal_kind, principal_id) pair (AR-S10-01), as CompileRead does.
const sharesSQL = `
SELECT coalesce(array_agg(principal_id ORDER BY principal_id), '{}') FROM record_shares
WHERE tenant_id = $1 AND record_id = $2
  AND ((principal_kind = 'user' AND principal_id = $3::uuid)
    OR (principal_kind = 'group' AND principal_id = ANY($4::uuid[])))`

// SharesFor is Row.SharedWith for p: the principal ids of the record's
// shares that name p, a user share for p's id or a group share for one of
// p's groups. It reads in tx, under the transaction's tenant. A principal
// with no id (a system writer) has no shares.
func SharesFor(ctx context.Context, tx pgx.Tx, p identity.Principal, recordID uuid.UUID) ([]uuid.UUID, error) {
	if p.PrincipalID == uuid.Nil {
		return nil, nil
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	var ids []uuid.UUID
	if err := tx.QueryRow(ctx, sharesSQL, tenant, recordID, p.PrincipalID, UUIDTexts(p.Groups)).Scan(&ids); err != nil {
		return nil, fmt.Errorf("authz: read shares: %w", err)
	}
	return ids, nil
}

// QueueSharesFor queues SharesFor on b, a batch the caller sends in tx: when
// it runs, *dst is the record's shares that name p. A principal with no id
// has none, and nothing is queued.
func QueueSharesFor(ctx context.Context, tx pgx.Tx, b *pgx.Batch, p identity.Principal, recordID uuid.UUID, dst *[]uuid.UUID) error {
	*dst = nil
	if p.PrincipalID == uuid.Nil {
		return nil
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("authz: %w", err)
	}
	b.Queue(sharesSQL, tenant, recordID, p.PrincipalID, UUIDTexts(p.Groups)).QueryRow(func(row pgx.Row) error {
		if err := row.Scan(dst); err != nil {
			return fmt.Errorf("authz: read shares: %w", err)
		}
		return nil
	})
	return nil
}

// PolicyPrefetcher is a PolicyReader that can queue its read on a batch.
// PolicyStore is one.
type PolicyPrefetcher interface {
	QueuePolicy(ctx context.Context, tx pgx.Tx, b *pgx.Batch, entityKey string) error
}

// ACL is the S10 Authorizer: it reads the entity type's current policy with
// Policies, in the caller's transaction, and decides with Allows. Definitions
// reads the entity type's current definition, for the computed category
// masks (ADR-015 D7, category.go); without it a check that needs them fails.
type ACL struct {
	Policies    PolicyReader
	Definitions DefinitionReader
}

var _ Authorizer = ACL{}

// QueuePolicy queues the read of the policy every later check of entity in
// tx uses (PolicyStore.QueuePolicy), after the same tenant check the checks
// make: for a principal of another tenant, or a PolicyReader that cannot
// queue, it queues nothing and the checks read and refuse as before.
func (a ACL) QueuePolicy(ctx context.Context, tx pgx.Tx, b *pgx.Batch, p identity.Principal, entity string) error {
	pf, ok := a.Policies.(PolicyPrefetcher)
	if !ok {
		return nil
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("authz: %w", err)
	}
	if p.TenantID == uuid.Nil || p.TenantID != tenant {
		return nil
	}
	return pf.QueuePolicy(ctx, tx, b, entity)
}

// CanRead implements Authorizer.
func (a ACL) CanRead(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r Row) error {
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) || errors.Is(err, errTypeHidden) {
		return ErrNotVisible
	}
	if err != nil {
		return err
	}
	if pol, err = ResolveUnder(ctx, tx, pol, p, r); err != nil {
		return err
	}
	if _, _, ok := Allows(pol, p, OpRead, r); !ok {
		return ErrNotVisible
	}
	return nil
}

// CanWrite implements Authorizer.
func (a ACL) CanWrite(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before, after *Row, written []string) error {
	if after == nil {
		return fmt.Errorf("authz: CanWrite needs the after row")
	}
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) || errors.Is(err, errTypeHidden) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	rows := []Row{*after}
	if before != nil {
		rows = append(rows, *before)
	}
	if pol, err = ResolveUnder(ctx, tx, pol, p, rows...); err != nil {
		return err
	}
	return checkWrite(pol, p, rows, written)
}

var errOtherTenant = errors.New("authz: principal of another tenant")

// policy reads the policy after checking that p belongs to the transaction's
// tenant: p's groups and id are only meaningful there. When p may not read a
// field, the policy comes back with the computed category masks (ADR-015 D7):
// a copy, the published one is not changed. A principal who reads every field
// reads the selector, and then the computed masks admit it, so its policy
// needs no definition read. A definition that cannot be read is an error.
func (a ACL) policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*Policy, error) {
	pol, err := a.published(ctx, tx, p, entity)
	if err != nil || len(MaskedFields(pol, p)) == 0 {
		return pol, err
	}
	selector, fields, err := categoryOf(ctx, tx, a.Definitions, entity)
	if err != nil {
		return nil, err
	}
	return withCategoryMasks(pol, selector, fields), nil
}

// published is policy without the computed masks.
func (a ACL) published(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*Policy, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if p.TenantID == uuid.Nil || p.TenantID != tenant {
		return nil, errOtherTenant
	}
	pol, err := a.Policies.Current(ctx, tx, entity)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if p.Kind == identity.PrincipalKindExternal {
		return a.bindExternal(ctx, tx, entity, pol)
	}
	return pol, nil
}

// CanWriteFields implements Authorizer: the mask write check (P3-33), beside
// the CanWrite row check, which it does not change (A1). before is the stored
// payload (nil on a create), after the caller's data (before merged with
// patch, without defaults) and patch the caller's merge patch (nil on a
// create). It returns *ErrFieldNotWritable for a field p may not write,
// ErrForbidden for a principal of another tenant, and a wrapped error when it
// could not decide.
func (a ACL) CanWriteFields(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before, after, patch map[string]any) error {
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	return CheckWriteFields(pol, p, before, after, patch)
}

// UnreadableFields returns, sorted, those of fields that p may not read
// under entity's current policy, computed category masks included (ADR-015
// D7). Another tenant's principal: ErrForbidden. A nil policy: all of them.
// A name with no mask is readable.
func (a ACL) UnreadableFields(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, fields []string) ([]string, error) {
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range fields {
		if pol == nil || !Readable(pol, p, f) {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// MaskSource gives the read side the policy the shaping layer applies: the
// records handlers Shape every body with it, and the audit timeline masks
// each record entry's diff with ReadMasks.
type MaskSource interface {
	// Policy is the entity type's current policy for p, read in tx; nil when
	// none is published. A principal of another tenant is ErrNotVisible.
	Policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*Policy, error)
	// ReadMasks maps each entity definition of the transaction's tenant whose
	// current policy masks a field from p to what the audit log hides from
	// p. A principal of another tenant is ErrNotVisible.
	ReadMasks(ctx context.Context, tx pgx.Tx, p identity.Principal) (map[uuid.UUID]ReadMask, error)
}

// ReadMask is what one entity type's current policy hides from a reader of
// the audit log.
type ReadMask struct {
	// Fields are the top-level properties p may not read, computed category
	// masks included, sorted.
	Fields []string
	// Category is set only when p may not read the type's category selector
	// (ADR-015 D7): the selector and every category field, sorted. A record
	// entry whose diff touches one of them is redacted whole (amends ADR-004
	// R7).
	Category []string
}

var _ MaskSource = ACL{}

// Policy implements MaskSource.
func (a ACL) Policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*Policy, error) {
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) {
		return nil, ErrNotVisible
	}
	return pol, err
}

// currentMasksSQL is the masks of every entity type's newest ACL version in
// the tenant, with the type's key: one backward walk of acl_versions_pkey per
// definition.
const currentMasksSQL = `
SELECT DISTINCT ON (a.entity_definition_id) a.entity_definition_id, d.key, a.version, a.masks
FROM acl_versions a
JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.entity_definition_id
WHERE a.tenant_id = $1
ORDER BY a.entity_definition_id, a.version DESC`

// typeMasks is one entity type's newest ACL version, as ReadMasks reads it.
type typeMasks struct {
	key string
	pol Policy
}

// ReadMasks implements MaskSource. It reads under the transaction's tenant,
// never one a caller names. A stored mask list that does not decode, or a
// definition that cannot be read for the computed category masks, is an
// error, never "no masks". The definitions are read on tx (nava_app), so the
// audit reader's pool needs no grant on them.
func (a ACL) ReadMasks(ctx context.Context, tx pgx.Tx, p identity.Principal) (map[uuid.UUID]ReadMask, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if p.TenantID == uuid.Nil || p.TenantID != tenant {
		return nil, ErrNotVisible
	}
	var masked []typeMasks
	err = func() error {
		rows, err := tx.Query(ctx, currentMasksSQL, tenant)
		if err != nil {
			return fmt.Errorf("authz: read acl masks: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				t     typeMasks
				masks []byte
			)
			if err := rows.Scan(&t.pol.EntityDefinitionID, &t.key, &t.pol.Version, &masks); err != nil {
				return fmt.Errorf("authz: scan acl masks: %w", err)
			}
			if err := decodeStrict(masks, &t.pol.Masks); err != nil {
				return fmt.Errorf("authz: decode acl %d masks: %w", t.pol.Version, err)
			}
			if p.Kind == identity.PrincipalKindExternal || len(MaskedFields(&t.pol, p)) > 0 {
				masked = append(masked, t)
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("authz: read acl masks: %w", err)
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}
	// The definitions are read after the rows are closed: tx has one
	// connection.
	out := make(map[uuid.UUID]ReadMask, len(masked))
	if p.Kind == identity.PrincipalKindExternal {
		return a.externalReadMasks(ctx, tx, p, masked, out)
	}
	for _, t := range masked {
		selector, fields, err := categoryOf(ctx, tx, a.Definitions, t.key)
		if err != nil {
			return nil, err
		}
		pol := withCategoryMasks(&t.pol, selector, fields)
		rm := ReadMask{Fields: MaskedFields(pol, p)}
		if selector != "" && !Readable(pol, p, selector) {
			rm.Category = append([]string{selector}, fields...)
			slices.Sort(rm.Category)
		}
		out[t.pol.EntityDefinitionID] = rm
	}
	return out, nil
}

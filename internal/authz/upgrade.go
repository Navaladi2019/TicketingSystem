package authz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// ErrNoListedField means the entity type's current schema has none of the
// fields LimitWriteFields was given, so there is no list to add.
var ErrNoListedField = errors.New("authz: the schema has none of the listed fields")

// publishedBySQL is whether a system publisher published ACL version $3 of
// definition $2: no principal, and the audit entry of exactly that version
// names the publisher and its source. A NULL published_by alone is not enough,
// as other system publishers leave it NULL too (ADR-010-A7 A7-8). It reads
// audit_log_subject.
const publishedBySQL = `
SELECT EXISTS (
    SELECT 1 FROM audit_log l
    WHERE l.tenant_id = $1 AND l.subject_type = $4 AND l.subject_id = $2 AND l.action = $5
      AND l.version_after = $3 AND l.source = $6 AND l.actor_system = $7)`

// LimitWriteFields publishes the next version of the entity type's ACL, equal
// to the current one but for fields on the policy named policy, and reports
// whether it did (ADR-010-A7 A7-8). It does so only when by, a system
// publisher, published the current version itself, and that policy grants write
// on every field. fields is cut down to the current schema's top-level
// properties; ErrNoListedField when none is left. It holds the definition's
// row lock from before it reads the version, so a concurrent publish either is
// the version it judges or waits for it.
func (PolicyStore) LimitWriteFields(ctx context.Context, tx pgx.Tx, entityKey string, by Publisher, policy string, fields []string) (bool, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return false, fmt.Errorf("authz: %w", err)
	}
	var def uuid.UUID
	if err := tx.QueryRow(ctx, lockDefinitionSQL, tenant, entityKey).Scan(&def); errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNoEntityType
	} else if err != nil {
		return false, fmt.Errorf("authz: lock entity type: %w", err)
	}
	cur, err := newest(ctx, tx, tenant, def)
	if err != nil {
		return false, err
	}
	if cur == nil || cur.PublishedBy != nil || by.Principal != nil {
		return false, nil
	}
	at := slices.IndexFunc(cur.Document.Policies, func(np NamedPolicy) bool { return np.Name == policy })
	if at < 0 || cur.Document.Policies[at].Fields != nil || !slices.Contains(cur.Document.Policies[at].Ops, OpWrite) {
		return false, nil
	}
	var own bool
	if err := tx.QueryRow(ctx, publishedBySQL, tenant, def, int64(cur.Version), string(audit.SubjectACLPolicy), string(audit.ActionPublish),
		string(by.Source), by.System).Scan(&own); err != nil {
		return false, fmt.Errorf("authz: read the publish entry: %w", err)
	}
	if !own {
		return false, nil
	}
	properties, _, err := currentNames(ctx, tx, tenant, def)
	if err != nil {
		return false, err
	}
	fields = slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return !slices.Contains(properties, f) })
	if len(fields) == 0 {
		return false, ErrNoListedField
	}
	prep, err := withFields(cur, at, fields)
	if err != nil {
		return false, err
	}
	if _, err := PublishPrepared(ctx, tx, entityKey, cur.Version, by, prep); err != nil {
		return false, err
	}
	return true, nil
}

// withFields is cur with fields on its policy at index at, through the checks
// of a publish (Prepare). The rest of the document was checked when it was
// published.
func withFields(cur *Published, at int, fields []string) (*Prepared, error) {
	doc := cur.Document
	doc.Policies = slices.Clone(doc.Policies)
	for i := range doc.Policies {
		doc.Policies[i].LegacyID = "" // a stored format-1 row: not stored, as in Prepare
	}
	doc.Policies[at].Fields = fields
	rules, err := Encode(doc)
	if err != nil {
		return nil, fmt.Errorf("authz: encode policy: %w", err)
	}
	body, err := policyDoc(rules, cur.MasksJSON)
	if err != nil {
		return nil, fmt.Errorf("authz: encode policy: %w", err)
	}
	prep, problems := Prepare(json.RawMessage(body), DefaultMaxDocumentBytes)
	if len(problems) > 0 {
		return nil, &InvalidPolicyError{Problems: problems}
	}
	return prep, nil
}

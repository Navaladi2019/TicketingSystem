package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// The hidden category (ADR-015 D7). A principal who may not read an entity
// type's category selector may not read or write any of its category fields,
// nor write the selector. It holds through computed masks: for each mask m on
// the selector, one mask on every category field and one on the selector,
// each with Read and Write both m.Read. Masks on one field combine with AND
// (mask.go), so a real mask on a category field still counts.
//
// The computed masks are added on read, to a copy of the published policy,
// in the three places that judge masks: ACL.policy (every read, query and
// write check), ACL.ReadMasks (the audit timeline and export) and the
// explainer (CategoryMasks). They are never stored: PolicyStore.Current and
// PolicyStore.Newest return the published masks only, so an admin's GET then
// PUT of the access rules saves none of them.

// DefinitionReader reads an entity type's current compiled definition in the
// caller's transaction. entitytypes.Store is one; authz cannot import it
// (entitytypes imports authz), so it is injected where an ACL is built.
type DefinitionReader interface {
	Current(ctx context.Context, tx pgx.Tx, entityKey string) (*metadata.Compiled, int, error)
}

// errNoDefinitions is an ACL with masks to compute and no DefinitionReader:
// a wiring defect, answered as a failed check (fail closed), never as "no
// computed masks".
var errNoDefinitions = errors.New("authz: no definition reader to compute category masks")

// categoryOf returns the selector and the category fields of entity's
// current definition; "" and nil for a type without categories. D6 never
// removes either, so the current version names every one a record can hold.
func categoryOf(ctx context.Context, tx pgx.Tx, defs DefinitionReader, entity string) (selector string, fields []string, err error) {
	if defs == nil {
		return "", nil, errNoDefinitions
	}
	def, _, err := defs.Current(ctx, tx, entity)
	if err != nil {
		return "", nil, fmt.Errorf("authz: read definition %s for category masks: %w", entity, err)
	}
	if def == nil {
		return "", nil, fmt.Errorf("authz: definition %s for category masks: none", entity)
	}
	return def.Selector(), def.CategoryFields(), nil
}

// withCategoryMasks returns pol plus the computed masks of selector and
// fields. pol itself is never changed (it may be shared through the
// transaction's memo): when there is something to add the result is a copy
// with its own mask list; otherwise it is pol.
func withCategoryMasks(pol *Policy, selector string, fields []string) *Policy {
	if pol == nil || selector == "" {
		return pol
	}
	var extra []Mask
	for _, m := range pol.Masks {
		if m.Field != selector {
			continue
		}
		read := Subject{Groups: slices.Clone(m.Read.Groups), Users: slices.Clone(m.Read.Users)}
		extra = append(extra, Mask{Field: selector, Read: read, Write: read})
		for _, f := range fields {
			extra = append(extra, Mask{Field: f, Read: read, Write: read})
		}
	}
	if len(extra) == 0 {
		return pol
	}
	out := *pol
	out.Masks = append(slices.Clone(pol.Masks), extra...)
	return &out
}

// hasMasks reports whether pol has any mask, so a selector mask is possible.
func hasMasks(pol *Policy) bool { return pol != nil && len(pol.Masks) > 0 }

// CategoryMasks returns pol with the computed masks of entity's current
// definition, read with defs in tx: the explainer's form of ACL.policy, for
// a policy read with PolicyStore.Current directly. pol is not changed. A
// definition that cannot be read is an error, never "no computed masks".
func CategoryMasks(ctx context.Context, tx pgx.Tx, defs DefinitionReader, pol *Policy, entity string) (*Policy, error) {
	if !hasMasks(pol) {
		return pol, nil
	}
	selector, fields, err := categoryOf(ctx, tx, defs, entity)
	if err != nil {
		return nil, err
	}
	return withCategoryMasks(pol, selector, fields), nil
}

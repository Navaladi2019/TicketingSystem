package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Outside users' fields (ADR-017 D9, TICK-1514). For a principal of kind
// external a field is readable (writable) only when it is on the type's read
// (write) list in the tenant's external_access_settings AND every mask on it
// admits the caller (Readable, Writable). The lists are bound onto a copy of
// the policy by BindExternal; an outside user whose policy has none bound
// reads and writes nothing (fail closed).

// externalFields is what BindExternal bound: the tenant's lists for one
// type, less what an outside user may never read or write.
type externalFields struct {
	read, write []string
}

// BindExternal returns a copy of pol carrying the outside-user lists read and
// write of the type def describes, with these taken out whatever the tenant
// listed:
//   - the properties mapped to assignee_id and assignment_group_id, from both
//     lists: an outside user never sees or changes who works the ticket;
//   - the property mapped to requester_id, from write: a create always names
//     the caller (the pipeline's default) and nothing changes it later. It
//     stays readable when listed: the own-tickets floor (D8) makes it the
//     caller's own id on every record the caller can read;
//   - the category fields, from both lists, when the category selector is
//     not on the read list (ADR-015 D7: a field of a category the caller
//     cannot see is hidden with it).
//
// pol itself is never changed (it may be shared through the transaction's
// memo). A nil pol stays nil: it already denies every read and write.
func BindExternal(pol *Policy, read, write []string, def *metadata.Compiled) *Policy {
	if pol == nil {
		return nil
	}
	never := map[string]bool{}
	requester := ""
	for prop, col := range def.FixedColumns() {
		switch col {
		case metadata.ColumnAssigneeID, metadata.ColumnAssignmentGroupID:
			never[prop] = true
		case metadata.ColumnRequesterID:
			requester = prop
		}
	}
	if sel := def.Selector(); sel != "" && !slices.Contains(read, sel) {
		for _, f := range def.CategoryFields() {
			never[f] = true
		}
	}
	keep := func(list []string, drop func(string) bool) []string {
		out := []string{}
		for _, f := range list {
			if !never[f] && !drop(f) {
				out = append(out, f)
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	readable := keep(read, func(string) bool { return false })
	props := def.PropertyTypes()
	for _, c := range SystemColumns() {
		if _, isProp := props[c]; !isProp && !slices.Contains(readable, c) {
			readable = append(readable, c)
		}
	}
	slices.Sort(readable)
	out := *pol
	out.external = &externalFields{
		read:  readable,
		write: keep(write, func(f string) bool { return f == requester }),
	}
	return &out
}

// SystemColumns returns the record columns that are not data properties and name
// no person: an outside user may sort and page by them (the list's default
// sort is updated_at), so BindExternal puts them on the read list. Masks on
// them still apply. A property of the same name is not one of them: it
// follows the tenant's list.
func SystemColumns() []string { return []string{"created_at", "number", "updated_at"} }

// errTypeHidden marks, beside ErrNoEntityType, a type the tenant does not
// expose to outside users. CanRead answers it as ErrNotVisible, CanWrite and
// CanTransition as ErrForbidden, so a link to a record of a hidden type reads
// like a link to a record that does not exist.
var errTypeHidden = errors.New("authz: entity type not exposed to outside users")

// externalAdmits reports whether the bound lists let p read (or write) field.
// It is the whole answer for anyone but an outside user.
func externalAdmits(pol *Policy, p identity.Principal, field string, write bool) bool {
	if p.Kind != identity.PrincipalKindExternal {
		return true
	}
	if pol == nil || pol.external == nil {
		return false
	}
	if write {
		return slices.Contains(pol.external.write, field)
	}
	return slices.Contains(pol.external.read, field)
}

// bindExternal binds the tenant's outside-user lists of entity onto pol for an
// outside user, read in tx on every request (never cached). A type the
// tenant does not expose, or every type while access is off, is
// errTypeHidden (an ErrNoEntityType): the type-scoped handlers have already
// answered it as an unknown type; a linked record of such a type reaches here
// and CanRead hides it (ErrNotVisible).
func (a ACL) bindExternal(ctx context.Context, tx pgx.Tx, entity string, pol *Policy) (*Policy, error) {
	s, err := externalaccess.Load(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	ts, ok := s.Type(entity)
	if !ok {
		return nil, fmt.Errorf("%w: %w", errTypeHidden, ErrNoEntityType)
	}
	if a.Definitions == nil {
		return nil, errNoDefinitions
	}
	def, _, err := a.Definitions.Current(ctx, tx, entity)
	if err != nil {
		return nil, fmt.Errorf("authz: read definition %s for outside-user fields: %w", entity, err)
	}
	if def == nil {
		return nil, ErrNoEntityType
	}
	return BindExternal(pol, ts.Read, ts.Write, def), nil
}

// externalHidden lists, sorted, the properties of def an outside user may not
// read under pol: every property but the readable ones.
func externalHidden(pol *Policy, p identity.Principal, def *metadata.Compiled) []string {
	out := []string{}
	for prop := range def.PropertyTypes() {
		if !Readable(pol, p, prop) {
			out = append(out, prop)
		}
	}
	for _, f := range def.CategoryFields() {
		if !Readable(pol, p, f) {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// externalReadMasks is ReadMasks for an outside user: for every entity type
// with a published ACL, every property it may not read is hidden from the
// audit timeline, so its history shows no field the tenant did not list. A
// type the tenant does not expose (or every type while access is off) hides
// every property.
func (a ACL) externalReadMasks(ctx context.Context, tx pgx.Tx, p identity.Principal, types []typeMasks, out map[uuid.UUID]ReadMask) (map[uuid.UUID]ReadMask, error) {
	s, err := externalaccess.Load(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if a.Definitions == nil {
		return nil, errNoDefinitions
	}
	for _, t := range types {
		def, _, err := a.Definitions.Current(ctx, tx, t.key)
		if err != nil {
			return nil, fmt.Errorf("authz: read definition %s for outside-user fields: %w", t.key, err)
		}
		if def == nil {
			return nil, fmt.Errorf("authz: definition %s for outside-user fields: none", t.key)
		}
		ts, _ := s.Type(t.key) // not exposed: empty lists, every property hidden
		pol := withCategoryMasks(BindExternal(&t.pol, ts.Read, ts.Write, def), def.Selector(), def.CategoryFields())
		rm := ReadMask{Fields: externalHidden(pol, p, def)}
		if sel := def.Selector(); sel != "" && !Readable(pol, p, sel) {
			rm.Category = append([]string{sel}, def.CategoryFields()...)
			slices.Sort(rm.Category)
		}
		out[t.pol.EntityDefinitionID] = rm
	}
	return out, nil
}

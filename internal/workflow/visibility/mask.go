package visibility

import (
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Mask is what a reader may not see of one record type. The zero value hides
// everything.
type Mask struct {
	pol *authz.Policy
	// hidden reports whether the reader may not see a top-level property.
	hidden func(field string) bool
	// some says that at least one property is hidden.
	some bool
	// fixed maps a property to the record column that stores it.
	fixed map[string]string
}

// MaskOf is p's mask under pol, which must have the computed category masks:
// authz.ACL.Policy returns it so. fixed is the record type's
// metadata.Compiled.FixedColumns. A nil pol hides everything.
func MaskOf(pol *authz.Policy, p identity.Principal, fixed map[string]string) Mask {
	if pol == nil {
		return Mask{}
	}
	return Mask{
		pol:    pol,
		hidden: func(field string) bool { return !authz.Readable(pol, p, field) },
		// An outside user reads a list of fields: whatever is not on it is hidden.
		some:  p.Kind == identity.PrincipalKindExternal || len(authz.MaskedFields(pol, p)) > 0,
		fixed: fixed,
	}
}

// MaskOfAnyone hides every field that some mask of pol hides from somebody.
// pol must have the computed category masks (authz.CategoryMasks).
func MaskOfAnyone(pol *authz.Policy, fixed map[string]string) Mask {
	if pol == nil {
		return Mask{}
	}
	return Mask{
		pol: pol,
		hidden: func(field string) bool {
			return slices.ContainsFunc(pol.Masks, func(m authz.Mask) bool { return m.Field == field })
		},
		some:  len(pol.Masks) > 0,
		fixed: fixed,
	}
}

// property reports whether the reader may not see the property.
func (m Mask) property(name string) bool { return m.hidden == nil || m.hidden(name) }

// anything reports whether anything at all is hidden from the reader.
func (m Mask) anything() bool { return m.hidden == nil || m.some }

// column reports whether the reader may not see a record column. A column that
// no property maps to can't be judged by its name, so any hidden field hides it.
func (m Mask) column(name string) bool {
	mapped := false
	for property, column := range m.fixed {
		if column != name {
			continue
		}
		if m.property(property) {
			return true
		}
		mapped = true
	}
	return !mapped && m.anything()
}

// policy reports whether the answer of a policy test tells something hidden: a
// column the policy can read, or the one that holds the person the test is
// about. who is the step's; unless it names one, it can be either.
func (m Mask) policy(ref def.PolicyRef, who string) bool {
	if m.pol == nil || ref.EntityType != m.pol.EntityType {
		return true
	}
	columns, ok := authz.PolicyColumns(m.pol, ref.Name)
	if !ok {
		return true
	}
	if who != def.WhoAssignee {
		columns = append(columns, metadata.ColumnRequesterID)
	}
	if who != def.WhoRequester {
		columns = append(columns, metadata.ColumnAssigneeID)
	}
	return slices.ContainsFunc(columns, m.column)
}

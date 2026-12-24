package platform

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
)

// Detail is the typed state of one platform subject (ADR-004-A3 A3-12). It is
// sealed: RegistryDetail and TenantDetail are the only implementations, one
// per subject type, and none has a field for an email address, a secret or a
// token (PA-8, asserted by reflection in the tests). A new field is a review
// of that rule, not a free addition.
type Detail interface {
	subjectType() subjects.PlatformType
}

// RegistryDetail is one embedding_client_registry row as an entry records it.
type RegistryDetail struct {
	ClientID    string `json:"client_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Kind        string `json:"kind,omitempty"`
	State       string `json:"state,omitempty"`
	// TenantID is the tenant an integration client was bound to at
	// registration (TICK-822); empty for a browser client.
	TenantID string `json:"tenant_id,omitempty"`
}

func (RegistryDetail) subjectType() subjects.PlatformType {
	return subjects.PlatformEmbeddingClientRegistry
}

// TenantDetail is a tenant's lifecycle state and identity binding as an entry
// records it. EmailDomains are domain names (example.com), never addresses.
type TenantDetail struct {
	State        string   `json:"state,omitempty"`
	Issuer       string   `json:"issuer,omitempty"`
	OrgID        string   `json:"org_id,omitempty"`
	IdPAliases   []string `json:"idp_aliases,omitempty"`
	EmailDomains []string `json:"email_domains,omitempty"`
	// FreedEmailDomains are the domains a cancelled setup gave up (ADR-018
	// D8). They are on the After side: an entry keeps no removed value.
	FreedEmailDomains []string   `json:"freed_email_domains,omitempty"`
	AdminGroupID      *uuid.UUID `json:"admin_group_id,omitempty"`
	AuditorGroupID    *uuid.UUID `json:"auditor_group_id,omitempty"`
	// DisplayName is the tenant's optional display name (ADR-013-E1 E1-6),
	// set at onboarding. A label an operator typed, never an address or secret.
	DisplayName string `json:"display_name,omitempty"`
	// AccessTwoPerson is the tenant's two-person setting, on the entry of an
	// operator override (ADR-012-A1 A1-12, TICK-1422).
	AccessTwoPerson *bool `json:"access_two_person,omitempty"`
	// ReasonCode and Reference are the operator's reason code and ticket id of a
	// suspend, a reactivate (ADR-016 D4, D10) or a cancel (ADR-018 D8); both come from a closed list or a
	// strict pattern, and are checked for secret shapes like the rest.
	ReasonCode string `json:"reason_code,omitempty"`
	Reference  string `json:"reference,omitempty"`
	// Reason is why an operator made the change: a sentence the operator
	// typed, checked for secret shapes like the rest of the detail.
	Reason string `json:"reason,omitempty"`
	// PortalAddress is the host the tenant's support page got, and
	// RetiredPortalAddress the one it gave up for good (ADR-017 D7).
	PortalAddress        string `json:"portal_address,omitempty"`
	RetiredPortalAddress string `json:"retired_portal_address,omitempty"`
}

func (TenantDetail) subjectType() subjects.PlatformType { return subjects.PlatformTenant }

// Change is an entry's detail: the subject before and after the change. A nil
// side is the subject's absence ({}): Before is nil for a create, After for a
// delete. The zero Change stores no detail (NULL).
type Change struct {
	Before, After Detail
}

// IsZero reports whether c carries no detail.
func (c Change) IsZero() bool { return c.Before == nil && c.After == nil }

// emptyDoc is the document of an absent side.
const emptyDoc = `{}`

// patch returns c as the RFC 6902 patch from Before to After (jsondiff), or
// nil for the zero Change. Each non-nil side must be the detail type of t.
func (c Change) patch(t subjects.PlatformType) ([]byte, error) {
	if c.IsZero() {
		return nil, nil
	}
	before, err := encodeSide("detail.before", c.Before, t)
	if err != nil {
		return nil, err
	}
	after, err := encodeSide("detail.after", c.After, t)
	if err != nil {
		return nil, err
	}
	p, err := jsondiff.Diff(before, after)
	if err != nil {
		return nil, fmt.Errorf("platform: diff detail: %w", err)
	}
	return p, nil
}

// encodeSide encodes one side of a Change. Only RegistryDetail and
// TenantDetail, as values or non-nil pointers, are accepted: a type declared
// elsewhere that embeds one satisfies Detail through the promoted method but
// could carry extra fields (an email, a token), so any other dynamic type is
// refused before SQL (PA-8).
func encodeSide(field string, d Detail, t subjects.PlatformType) (json.RawMessage, error) {
	var typed Detail
	switch v := d.(type) {
	case nil:
		return json.RawMessage(emptyDoc), nil
	case RegistryDetail:
		typed = v
	case TenantDetail:
		typed = v
	case *RegistryDetail:
		if v == nil {
			return nil, invalid(field, "a nil detail pointer; leave the side nil for an absent subject")
		}
		typed = *v
	case *TenantDetail:
		if v == nil {
			return nil, invalid(field, "a nil detail pointer; leave the side nil for an absent subject")
		}
		typed = *v
	default:
		return nil, invalid(field, "not a RegistryDetail or TenantDetail")
	}
	if typed.subjectType() != t {
		return nil, invalid(field, "its detail type is not the one of the entry's subject type")
	}
	b, err := json.Marshal(typed)
	if err != nil {
		return nil, fmt.Errorf("platform: encode %s: %w", field, err)
	}
	return b, nil
}

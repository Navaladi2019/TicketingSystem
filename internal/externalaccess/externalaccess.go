// Package externalaccess holds the rules about which ticket types and fields
// outside users may reach (ADR-017 D14, D17; ADR-017-E1 E1-6). This part is
// the publish-time check of a ticket type against a tenant's
// external_access_settings document. nava-core's entity type publish calls it,
// and the settings API (S70) calls it too, so both refuse the same things.
package externalaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Violation codes. They are the problem codes external_unique_field and
// external_requester_missing.
const (
	CodeUniqueField      = "external_unique_field"
	CodeRequesterMissing = "external_requester_missing"
)

// TypeSettings is one ticket type's entry of the settings document: the
// fields outside users may read and may write.
type TypeSettings struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
	// CompanyShared is RFC-059's switch of the type (spike).
	CompanyShared bool `json:"company_shared,omitempty"`
}

// Sign-in methods, as external_identity.method holds them.
const (
	MethodEmail = "email"
	MethodOIDC  = "oidc"
	MethodGuest = "guest"
)

// Who may register (Settings.Registration).
const (
	RegistrationInviteOnly = "invite_only"
	RegistrationApproval   = "approval"
	RegistrationOpen       = "open"
)

// Methods says which sign-in methods are on.
type Methods struct {
	Email bool `json:"email"`
	OIDC  bool `json:"oidc"`
	Guest bool `json:"guest"`
}

// Support is how the tenant's staff appear to outside users.
type Support struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
}

// Consent is the text an outside user accepts when signing in. Empty text asks
// for none.
type Consent struct {
	Version string `json:"version"`
	Text    string `json:"text"`
}

// Settings is one tenant's external_access_settings document (TICK-1537 has
// the contract), read by nava-core and nava-portal. No row is everything off,
// invite-only and no type listed.
type Settings struct {
	// CompanySharing is RFC-059's tenant switch (spike).
	CompanySharing bool                    `json:"company_sharing,omitempty"`
	Enabled        bool                    `json:"enabled"`
	Methods        Methods                 `json:"methods"`
	Registration   string                  `json:"registration"`
	BlockedDomains []string                `json:"blocked_domains"`
	PublicDomains  bool                    `json:"public_domains"`
	Types          map[string]TypeSettings `json:"types"`
	Support        Support                 `json:"support"`
	TermsURL       string                  `json:"terms_url"`
	PrivacyURL     string                  `json:"privacy_url"`
	Consent        Consent                 `json:"consent"`
	Banner         string                  `json:"banner"`
	// RegistrationNoticeGroup is the group told about new registrations.
	RegistrationNoticeGroup *uuid.UUID `json:"registration_notice_group"`
	// NewCodesPerDay is nil for the operator's limit.
	NewCodesPerDay *int `json:"new_codes_per_day"`
}

// ParseSettings reads a settings document. A missing key, or an empty doc,
// takes the contract's default. An unknown key is ignored: the settings write
// refuses one.
func ParseSettings(doc []byte) (Settings, error) {
	s := Settings{Registration: RegistrationInviteOnly}
	if len(bytes.TrimSpace(doc)) == 0 {
		return s, nil
	}
	if !bytes.HasPrefix(bytes.TrimSpace(doc), []byte("{")) {
		return Settings{}, errors.New("externalaccess: settings document is not an object")
	}
	if err := json.Unmarshal(doc, &s); err != nil {
		return Settings{}, fmt.Errorf("externalaccess: settings document: %w", err)
	}
	return s, nil
}

// MethodOn reports whether outside users may sign in, and stay signed in, by
// method: access is on and so is the method.
func (s Settings) MethodOn(method string) bool {
	if !s.Enabled {
		return false
	}
	switch method {
	case MethodEmail:
		return s.Methods.Email
	case MethodOIDC:
		return s.Methods.OIDC
	case MethodGuest:
		return s.Methods.Guest
	}
	return false
}

// DomainBlocked reports whether the mail domain is on the tenant's block list.
// It matches the whole domain, ignoring case; a subdomain is another domain.
func (s Settings) DomainBlocked(domain string) bool {
	return slices.ContainsFunc(s.BlockedDomains, func(b string) bool { return strings.EqualFold(b, domain) })
}

// Violation is one refusal. Field is the schema property it is about; it is
// empty when the whole type is (CodeRequesterMissing).
type Violation struct {
	Code  string
	Field string
}

// Check returns what refuses publishing the compiled schema of typeKey under
// these settings, sorted by field, or nil. A type the settings do not list is
// never refused. A listed type is refused when:
//   - a property marked x-nava-unique is on its write list (D17), or
//   - no property maps to the requester column, so its tickets would have no
//     owner (E1-6).
//
// It does not look at Enabled: both rules hold while outside access is off.
func Check(s Settings, typeKey string, c *metadata.Compiled) []Violation {
	ts, listed := s.Types[typeKey]
	if !listed {
		return nil
	}
	var out []Violation
	for _, f := range c.UniqueFields() {
		if slices.Contains(ts.Write, f) {
			out = append(out, Violation{Code: CodeUniqueField, Field: f})
		}
	}
	if !slices.Contains(mapValues(c.FixedColumns()), metadata.ColumnRequesterID) {
		out = append(out, Violation{Code: CodeRequesterMissing})
	}
	return out
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

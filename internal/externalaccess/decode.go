package externalaccess

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictjson"
)

// Problem is one thing wrong with a request document: a JSON pointer and a
// rule, never the value.
type Problem struct {
	Pointer string
	Rule    string
}

// InvalidError refuses a document. Nothing was written.
type InvalidError struct{ Problems []Problem }

func (e *InvalidError) Error() string { return "externalaccess: invalid document" }

func refuse(pointer, rule string) *InvalidError {
	return &InvalidError{Problems: []Problem{{Pointer: pointer, Rule: rule}}}
}

// RuleMethodNotAvailable refuses a sign-in method this release does not serve.
const RuleMethodNotAvailable = "method_not_available"

// The limits of the free texts, in characters, and of the lists.
const (
	MaxNameRunes    = 128
	maxContactRunes = 254
	maxVersionRunes = 64
	maxConsentRunes = 20000
	maxBannerRunes  = 1000
	maxURLBytes     = 2048
	maxBlocked      = 1000
	maxDomains      = 200
)

// typeKeyPattern is a type key plain enough to repeat in an answer.
var typeKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// typePointer points at a type's entry, or at the whole list when its key is
// not a plain one: a request's text is not echoed.
func typePointer(key string) string {
	if !typeKeyPattern.MatchString(key) {
		return "/types"
	}
	return "/types/" + key
}

// decoder reads one document and keeps every problem it finds.
type decoder struct{ problems []Problem }

func (d *decoder) bad(pointer, rule string) {
	d.problems = append(d.problems, Problem{pointer, rule})
}

func compareProblems(a, b Problem) int { return strings.Compare(a.Pointer, b.Pointer) }

// object reads an object with only the known members. An unknown one is
// refused at the object; its name is the caller's text, so it is not echoed.
func (d *decoder) object(raw json.RawMessage, at string, known ...string) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if strictjson.Unmarshal(raw, &m) != nil || m == nil {
		d.bad(at, "type")
		return nil
	}
	for name := range m {
		if len(known) > 0 && !slices.Contains(known, name) {
			d.bad(at, "unknown_member")
			break
		}
	}
	return m
}

// value reads a present, non-null member into to. It reports whether it did.
func (d *decoder) value(m map[string]json.RawMessage, name, at string, to any) bool {
	raw, ok := m[name]
	if !ok {
		return false
	}
	if string(raw) == "null" || json.Unmarshal(raw, to) != nil {
		d.bad(at+"/"+name, "type")
		return false
	}
	return true
}

func (d *decoder) text(m map[string]json.RawMessage, name, at string, maxRunes int, multiline bool, to *string) {
	var v string
	if !d.value(m, name, at, &v) {
		return
	}
	v = strings.TrimSpace(v)
	switch {
	case utf8.RuneCountInString(v) > maxRunes:
		d.bad(at+"/"+name, "max_length")
	case !plainText(v, multiline):
		d.bad(at+"/"+name, "characters")
	default:
		*to = v
	}
}

// plainText refuses control and invisible formatting characters, which can
// hide or reorder what a reader sees; a multi-line text may hold line breaks
// and tabs.
func plainText(v string, multiline bool) bool {
	for _, r := range v {
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if r == '\u200c' || r == '\u200d' { // joiners some scripts need
			continue
		}
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}

func (d *decoder) link(m map[string]json.RawMessage, name string, to *string) {
	var v string
	if !d.value(m, name, "", &v) || v == "" {
		return
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(v) > maxURLBytes || !plainText(v, false) {
		d.bad("/"+name, "https_url")
		return
	}
	*to = v
}

// domains reads a list of mail domains, normalised, with no repeat.
func (d *decoder) domains(m map[string]json.RawMessage, name string, limit int, to *[]string) {
	var in []json.RawMessage
	if !d.value(m, name, "", &in) {
		return
	}
	at := "/" + name
	if len(in) > limit {
		d.bad(at, "max_items")
		return
	}
	out := make([]string, 0, len(in))
	for i, raw := range in {
		var v string
		item := at + "/" + strconv.Itoa(i)
		if string(raw) == "null" || json.Unmarshal(raw, &v) != nil {
			d.bad(item, "type")
			continue
		}
		n, err := NormalizeDomain(v)
		switch {
		case err != nil:
			d.bad(item, "domain")
		case slices.Contains(out, n):
			d.bad(item, "unique")
		default:
			out = append(out, n)
		}
	}
	slices.Sort(out)
	*to = out
}

// fields reads one type's read or write list, with no repeat.
func (d *decoder) fields(m map[string]json.RawMessage, name, at string) []string {
	out := []string{}
	var in []json.RawMessage
	if !d.value(m, name, at, &in) {
		return out
	}
	for i, raw := range in {
		var v string
		item := at + "/" + name + "/" + strconv.Itoa(i)
		switch {
		case string(raw) == "null" || json.Unmarshal(raw, &v) != nil:
			d.bad(item, "type")
		case slices.Contains(out, v):
			d.bad(item, "unique")
		default:
			out = append(out, v)
		}
	}
	return out
}

// DecodeSettings reads a request's settings document. A missing key takes its
// value from Defaults and an unknown one is refused. maxNewCodes is the
// operator's limit on new_codes_per_day. It checks everything that needs no
// database; PutSettings checks the types, the fields and the group. A refusal
// is an *InvalidError.
func DecodeSettings(raw json.RawMessage, maxNewCodes int) (Settings, error) {
	s := Defaults()
	d := &decoder{}
	m := d.object(raw, "", "enabled", "methods", "registration", "blocked_domains", "public_domains", "types",
		"support", "terms_url", "privacy_url", "consent", "banner", "registration_notice_group", "new_codes_per_day")
	d.value(m, "enabled", "", &s.Enabled)
	d.value(m, "public_domains", "", &s.PublicDomains)
	if v, ok := m["methods"]; ok {
		d.methods(v, &s.Methods)
	}
	if d.value(m, "registration", "", &s.Registration) &&
		!slices.Contains([]string{RegistrationInviteOnly, RegistrationApproval, RegistrationOpen}, s.Registration) {
		d.bad("/registration", "enum")
	}
	d.domains(m, "blocked_domains", maxBlocked, &s.BlockedDomains)
	if v, ok := m["types"]; ok {
		types := d.object(v, "/types")
		for key, raw := range types {
			at := typePointer(key)
			t := d.object(raw, at, "read", "write")
			s.Types[key] = TypeSettings{Read: d.fields(t, "read", at), Write: d.fields(t, "write", at)}
		}
	}
	if v, ok := m["support"]; ok {
		o := d.object(v, "/support", "name", "contact")
		d.text(o, "name", "/support", MaxNameRunes, false, &s.Support.Name)
		d.text(o, "contact", "/support", maxContactRunes, false, &s.Support.Contact)
	}
	d.link(m, "terms_url", &s.TermsURL)
	d.link(m, "privacy_url", &s.PrivacyURL)
	if v, ok := m["consent"]; ok {
		o := d.object(v, "/consent", "version", "text")
		d.text(o, "version", "/consent", maxVersionRunes, false, &s.Consent.Version)
		d.text(o, "text", "/consent", maxConsentRunes, true, &s.Consent.Text)
		if s.Consent.Text != "" && s.Consent.Version == "" {
			d.bad("/consent/version", "required") // sign-in compares the version accepted with this one
		}
	}
	d.text(m, "banner", "", maxBannerRunes, true, &s.Banner)
	d.limits(m, maxNewCodes, &s)
	if len(d.problems) > 0 {
		slices.SortFunc(d.problems, compareProblems)
		return Settings{}, &InvalidError{Problems: d.problems}
	}
	return s, nil
}

func (d *decoder) methods(raw json.RawMessage, to *Methods) {
	o := d.object(raw, "/methods", "email", "oidc", "guest")
	d.value(o, "email", "/methods", &to.Email)
	if d.value(o, "oidc", "/methods", &to.OIDC) && to.OIDC {
		d.bad("/methods/oidc", RuleMethodNotAvailable) // S71
	}
	if d.value(o, "guest", "/methods", &to.Guest) && to.Guest {
		d.bad("/methods/guest", RuleMethodNotAvailable) // S72
	}
}

// id reads a UUID; nil when it is not one.
func (d *decoder) id(raw json.RawMessage, at string) *uuid.UUID {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if id, err := uuid.Parse(text); err == nil {
			return &id
		}
	}
	d.bad(at, "uuid")
	return nil
}

// limits reads the two nullable members.
func (d *decoder) limits(m map[string]json.RawMessage, maxNewCodes int, s *Settings) {
	if v, ok := m["registration_notice_group"]; ok && string(v) != "null" {
		s.RegistrationNoticeGroup = d.id(v, "/registration_notice_group")
	}
	if v, ok := m["new_codes_per_day"]; ok && string(v) != "null" {
		var n int
		switch {
		case json.Unmarshal(v, &n) != nil:
			d.bad("/new_codes_per_day", "type")
		case n < 0 || n > maxNewCodes:
			d.bad("/new_codes_per_day", "range")
		default:
			s.NewCodesPerDay = &n
		}
	}
}

// CustomerInput is the body of a customer company's POST and PUT.
type CustomerInput struct {
	Name    string
	Enabled bool
	Domains []string // normalised, sorted, no repeat
}

// DecodeCustomer reads {name, enabled, domains}. enabled is true and domains
// empty when absent. A refusal is an *InvalidError.
func DecodeCustomer(raw json.RawMessage) (CustomerInput, error) {
	in := CustomerInput{Enabled: true, Domains: []string{}}
	d := &decoder{}
	m := d.object(raw, "", "name", "enabled", "domains")
	d.text(m, "name", "", MaxNameRunes, false, &in.Name)
	if len(d.problems) == 0 && in.Name == "" {
		d.bad("/name", "required")
	}
	d.value(m, "enabled", "", &in.Enabled)
	d.domains(m, "domains", maxDomains, &in.Domains)
	if len(d.problems) > 0 {
		return CustomerInput{}, &InvalidError{Problems: d.problems}
	}
	return in, nil
}

package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// txTenant is the tenant every rowTx runs as, unless noTenant is set.
const txTenant = "6f1c1e0e-3a4b-4c5d-8e9f-0a1b2c3d4e5f"

// rowTx answers Load's two queries: the transaction's tenant (tenancy.TenantOf)
// and the settings row, which it answers only for that tenant's id.
type rowTx struct {
	pgx.Tx
	doc      []byte
	err      error
	noTenant bool
}

func (r rowTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if sql != loadSQL {
		return tenantRow{none: r.noTenant}
	}
	if len(args) != 1 || fmt.Sprint(args[0]) != txTenant {
		return rowTx{err: pgx.ErrNoRows}
	}
	return r
}

func (r rowTx) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*[]byte) = r.doc
	return nil
}

// tenantRow is the answer to the transaction's tenant query.
type tenantRow struct{ none bool }

func (t tenantRow) Scan(dest ...any) error {
	if t.none {
		*dest[0].(*string) = ""
		return nil
	}
	*dest[0].(*string) = txTenant
	return nil
}

// Load filters by the transaction's own tenant, and a transaction with no
// tenant is an error, never "no settings".
func TestLoadFiltersByTheTransactionsTenant(t *testing.T) {
	t.Parallel()
	s, err := Load(t.Context(), rowTx{doc: []byte(`{"enabled": true, "types": {"ticket": {}}}`)})
	if err != nil || len(s.ExposedTypes()) != 1 {
		t.Fatalf("Load = %+v, %v: the row of the transaction's tenant was not read", s, err)
	}
	if _, err := Load(t.Context(), rowTx{doc: []byte(`{"enabled": true}`), noTenant: true}); err == nil {
		t.Error("Load with no tenant set returned settings")
	}
}

// Access off with types listed: Load returns every type as stored, and
// nothing is exposed to outside users.
func TestLoadKeepsTypesWhileAccessIsOff(t *testing.T) {
	t.Parallel()
	s, err := Load(t.Context(), rowTx{doc: []byte(`{"enabled": false, "types": {"ticket": {"read": ["subject"], "write": ["subject"]}, "change": {}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if s.Enabled || len(s.Types) != 2 || !slices.Equal(s.Types["ticket"].Read, []string{"subject"}) || !slices.Equal(s.Types["ticket"].Write, []string{"subject"}) {
		t.Errorf("Load = %+v, want both types as stored", s)
	}
	if _, ok := s.Types["change"]; !ok {
		t.Error("Load dropped the type with no lists")
	}
	if got := s.ExposedTypes(); len(got) != 0 || got == nil {
		t.Errorf("ExposedTypes while off = %#v, want empty", got)
	}
	if _, ok := s.Type("ticket"); ok {
		t.Error("Type(ticket) while off = true, want false")
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()
	s, err := Load(t.Context(), rowTx{err: pgx.ErrNoRows})
	if err != nil || s.Enabled || len(s.Types) != 0 || len(s.ExposedTypes()) != 0 {
		t.Errorf("no row = %+v, %v; want the zero settings", s, err)
	}
	s, err = Load(t.Context(), rowTx{doc: []byte(`{"enabled": true, "a_later_key": ["code"], "types": {"ticket": {"read": ["state"]}, "change": {}}}`)})
	if err != nil {
		t.Fatalf("a row with a key S70 adds: %v, want it ignored", err)
	}
	if got := s.ExposedTypes(); !slices.Equal(got, []string{"change", "ticket"}) {
		t.Errorf("ExposedTypes = %v", got)
	}
	if ts, ok := s.Type("ticket"); !ok || !slices.Equal(ts.Read, []string{"state"}) {
		t.Errorf("Type(ticket) = %+v, %v", ts, ok)
	}
	if _, ok := s.Type("problem"); ok {
		t.Error("an unlisted type is exposed")
	}
	boom := errors.New("connection reset")
	if _, err := Load(t.Context(), rowTx{err: boom}); !errors.Is(err, boom) {
		t.Errorf("a failed read = %v, want it wrapped", err)
	}
	if _, err := Load(t.Context(), rowTx{doc: []byte(`{"enabled": 1}`)}); err == nil {
		t.Error("a document with a wrong type loaded")
	}
}

// The document of TICK-1537: every key is read, and a missing one takes the
// contract's default, so the shorter document of S69 still loads.
func TestParseSettingsReadsTheWholeDocument(t *testing.T) {
	t.Parallel()
	group := "11111111-2222-4333-8444-555555555555"
	s, err := ParseSettings([]byte(`{"enabled": true, "methods": {"email": true, "oidc": false, "guest": false},
		"registration": "approval", "blocked_domains": ["bad.example"], "public_domains": true,
		"types": {"ticket": {"read": ["a"], "write": ["b"]}}, "support": {"name": "Acme Help", "contact": "+1"},
		"terms_url": "https://t", "privacy_url": "https://p", "consent": {"version": "2", "text": "ok"},
		"banner": "Down", "registration_notice_group": "` + group + `", "new_codes_per_day": 5}`))
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || !s.Methods.Email || s.Registration != RegistrationApproval || !s.PublicDomains || s.Support != (Support{Name: "Acme Help", Contact: "+1"}) ||
		s.TermsURL != "https://t" || s.PrivacyURL != "https://p" || s.Consent != (Consent{Version: "2", Text: "ok"}) || s.Banner != "Down" ||
		s.RegistrationNoticeGroup == nil || s.RegistrationNoticeGroup.String() != group || s.NewCodesPerDay == nil || *s.NewCodesPerDay != 5 {
		t.Errorf("ParseSettings = %+v", s)
	}
	for _, doc := range []string{"", `{"enabled": true, "types": {}}`} {
		s, err := ParseSettings([]byte(doc))
		if err != nil || s.Registration != RegistrationInviteOnly || s.Methods != (Methods{}) || s.PublicDomains || s.NewCodesPerDay != nil {
			t.Errorf("ParseSettings(%q) = %+v, %v, want the defaults", doc, s, err)
		}
	}
}

func TestMethodOn(t *testing.T) {
	t.Parallel()
	all := Methods{Email: true, OIDC: true, Guest: true}
	for method, only := range map[string]Methods{MethodEmail: {Email: true}, MethodOIDC: {OIDC: true}, MethodGuest: {Guest: true}} {
		if !(Settings{Enabled: true, Methods: only}).MethodOn(method) {
			t.Errorf("%s is on alone and MethodOn is false", method)
		}
		if (Settings{Enabled: false, Methods: all}).MethodOn(method) {
			t.Errorf("%s is on while access is off", method)
		}
		off := all
		switch method {
		case MethodEmail:
			off.Email = false
		case MethodOIDC:
			off.OIDC = false
		case MethodGuest:
			off.Guest = false
		}
		if (Settings{Enabled: true, Methods: off}).MethodOn(method) {
			t.Errorf("%s is off and MethodOn is true", method)
		}
	}
	if (Settings{Enabled: true, Methods: all}).MethodOn("password") {
		t.Error("an unknown method is on")
	}
}

func TestDomainBlocked(t *testing.T) {
	t.Parallel()
	s := Settings{BlockedDomains: []string{"Bad.example"}}
	for domain, want := range map[string]bool{"bad.example": true, "BAD.EXAMPLE": true, "good.example": false, "": false, "notbad.example": false} {
		if got := s.DomainBlocked(domain); got != want {
			t.Errorf("DomainBlocked(%q) = %v, want %v", domain, got, want)
		}
	}
}

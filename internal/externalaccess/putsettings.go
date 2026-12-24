package externalaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Definitions reads a type's current compiled definition (entitytypes.Store).
// It must not lock the type's row (Lock).
type Definitions interface {
	Current(ctx context.Context, tx pgx.Tx, key string) (*metadata.Compiled, int, error)
}

// Stored is a tenant's settings with the version of their row, 0 for none.
type Stored struct {
	Settings Settings
	Version  int64
}

// LoadStored reads the settings and their version.
func LoadStored(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (Stored, error) {
	var (
		doc []byte
		out Stored
	)
	err := tx.QueryRow(ctx, `SELECT doc, version FROM external_access_settings WHERE tenant_id = $1`, tenant).Scan(&doc, &out.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Stored{}, fmt.Errorf("externalaccess: read settings: %w", err)
	}
	if out.Settings, err = ParseSettings(doc); err != nil {
		return Stored{}, err
	}
	out.Settings = out.Settings.complete()
	return out, nil
}

// TypeRefusal is what Check refuses in one type of a settings write.
type TypeRefusal struct {
	Key        string
	Settings   TypeSettings
	Violations []Violation
}

// RefusedError means the settings would expose a unique field, or a type
// whose tickets would have no owner. Nothing was written.
type RefusedError struct{ Types []TypeRefusal }

func (e *RefusedError) Error() string { return "externalaccess: settings refused by a ticket type" }

// PutSettings replaces the tenant's settings with next (DecodeSettings) and
// audits the change. notFound is the error defs answers for an unknown type.
// Unchanged settings write nothing.
func PutSettings(ctx context.Context, tx pgx.Tx, tenant, by uuid.UUID, next Settings, match Match, defs Definitions, notFound error) (Stored, error) {
	if !match.Sent {
		return Stored{}, ErrIfMatchRequired
	}
	if err := Lock(ctx, tx, tenant); err != nil {
		return Stored{}, err
	}
	cur, err := LoadStored(ctx, tx, tenant)
	if err != nil {
		return Stored{}, err
	}
	if err := match.check(cur.Version); err != nil {
		return Stored{}, err
	}
	if err := checkTypes(ctx, tx, next, defs, notFound); err != nil {
		return Stored{}, err
	}
	if err := checkNoticeGroup(ctx, tx, tenant, cur.Settings, next); err != nil {
		return Stored{}, err
	}
	if cur.Version > 0 && reflect.DeepEqual(cur.Settings, next) {
		return cur, nil
	}
	doc, err := json.Marshal(next)
	if err != nil {
		return Stored{}, fmt.Errorf("externalaccess: encode settings: %w", err)
	}
	out := Stored{Settings: next, Version: cur.Version + 1}
	c := change{action: audit.ActionCreate, subject: audit.SubjectExternalAccessSettings, id: tenant, by: by, content: next, versionAfter: &out.Version}
	c.before, c.after = auditedSettings(cur.Settings, next)
	q := `INSERT INTO external_access_settings (tenant_id, version, doc) VALUES ($1, $2, $3::text::jsonb)`
	if cur.Version > 0 {
		c.action, c.versionBefore = audit.ActionUpdate, &cur.Version
		q = `UPDATE external_access_settings SET version = $2, doc = $3::text::jsonb WHERE tenant_id = $1`
	}
	if _, err := tx.Exec(ctx, q, tenant, out.Version, string(doc)); err != nil {
		return Stored{}, fmt.Errorf("externalaccess: write settings: %w", err)
	}
	if err := endBlockedSessions(ctx, tx, tenant, cur.Settings.BlockedDomains, next.BlockedDomains); err != nil {
		return Stored{}, err
	}
	return out, c.append(ctx, tx)
}

// auditedSettings is both documents as an audit entry shows them. The free
// texts, which may hold an address or a person's name, are replaced by whether
// they are set and whether they changed; the entry's content hash covers the
// whole document.
func auditedSettings(before, after Settings) (b, a Settings) {
	hide := func(was, is *string) {
		changed := *was != *is
		for _, v := range []*string{was, is} {
			if *v != "" {
				*v = "(set)"
			}
		}
		if changed && *is != "" {
			*is = "(changed)"
		}
	}
	hide(&before.Support.Name, &after.Support.Name)
	hide(&before.Support.Contact, &after.Support.Contact)
	hide(&before.TermsURL, &after.TermsURL)
	hide(&before.PrivacyURL, &after.PrivacyURL)
	hide(&before.Consent.Version, &after.Consent.Version)
	hide(&before.Consent.Text, &after.Consent.Text)
	hide(&before.Banner, &after.Banner)
	return before, after
}

// checkTypes refuses an unknown type or field, then what Check refuses.
func checkTypes(ctx context.Context, tx pgx.Tx, s Settings, defs Definitions, notFound error) error {
	var (
		unknown InvalidError
		refused RefusedError
	)
	for _, key := range slices.Sorted(maps.Keys(s.Types)) {
		at := typePointer(key)
		if !typeKeyPattern.MatchString(key) { // cannot exist, and must not reach the database
			unknown.Problems = append(unknown.Problems, Problem{at, "unknown_type"})
			continue
		}
		def, _, err := defs.Current(ctx, tx, key)
		if errors.Is(err, notFound) {
			unknown.Problems = append(unknown.Problems, Problem{at, "unknown_type"})
			continue
		}
		if err != nil {
			return fmt.Errorf("externalaccess: read type: %w", err)
		}
		props := def.PropertyTypes()
		for name, list := range map[string][]string{"read": s.Types[key].Read, "write": s.Types[key].Write} {
			for i, f := range list {
				if _, ok := props[f]; !ok {
					unknown.Problems = append(unknown.Problems, Problem{at + "/" + name + "/" + strconv.Itoa(i), "unknown_field"})
				}
			}
		}
		if v := Check(s, key, def); len(v) > 0 {
			refused.Types = append(refused.Types, TypeRefusal{Key: key, Settings: s.Types[key], Violations: v})
		}
	}
	if len(unknown.Problems) > 0 {
		slices.SortFunc(unknown.Problems, compareProblems)
		return &unknown
	}
	if len(refused.Types) > 0 {
		return &refused
	}
	return nil
}

// checkNoticeGroup refuses a newly named group that is not a live group of
// the tenant. A group removed since it was named does not block other changes.
func checkNoticeGroup(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, cur, next Settings) error {
	g := next.RegistrationNoticeGroup
	if g == nil || (cur.RegistrationNoticeGroup != nil && *cur.RegistrationNoticeGroup == *g) {
		return nil
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL)`, tenant, *g).Scan(&ok); err != nil {
		return fmt.Errorf("externalaccess: read group: %w", err)
	}
	if !ok {
		return refuse("/registration_notice_group", "unknown_group")
	}
	return nil
}

// endBlockedSessions ends the sessions of everyone at a newly blocked domain.
func endBlockedSessions(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, before, after []string) error {
	added := missingFrom(after, before)
	if len(added) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM external_session s USING external_identity i
WHERE s.tenant_id = $1 AND i.tenant_id = $1 AND i.id = s.identity_id AND i.email_domain = ANY($2::text[])`, tenant, added); err != nil {
		return fmt.Errorf("externalaccess: end sessions of blocked domains: %w", err)
	}
	return nil
}

// missingFrom returns the members of list that are not in other.
func missingFrom(list, other []string) []string {
	out := []string{}
	for _, v := range list {
		if !slices.Contains(other, v) {
			out = append(out, v)
		}
	}
	return out
}

// Warning codes: what the settings allow but probably do not mean.
const (
	WarnNoMethod         = "no_method"
	WarnNoOrgUnit        = "no_org_unit"
	WarnRequiredReadOnly = "required_field_not_writable"
	WarnRequiredUnlisted = "required_field_not_listed"
)

// Warning is one of them. Type and Fields are empty when it is about the
// whole document.
type Warning struct {
	Code   string
	Type   string
	Fields []string
}

// Warnings lists what does not block the settings:
//   - no_method: access is on and nobody can sign in;
//   - no_org_unit: types are listed, and tickets from outside have no org
//     unit, so staff whose access is only by org unit will not see them;
//   - required_field_not_writable: a type always requires a field outside
//     users may not write, so they cannot create such a ticket;
//   - required_field_not_listed: the field is on neither list, so they cannot
//     move one either.
//
// A field the server fills on create (a default, the state, the requester) is
// never reported.
func Warnings(ctx context.Context, tx pgx.Tx, s Settings, defs Definitions, notFound error) ([]Warning, error) {
	out := []Warning{}
	if s.Enabled && s.Methods == (Methods{}) {
		out = append(out, Warning{Code: WarnNoMethod})
	}
	if len(s.Types) > 0 {
		out = append(out, Warning{Code: WarnNoOrgUnit})
	}
	for _, key := range slices.Sorted(maps.Keys(s.Types)) {
		def, _, err := defs.Current(ctx, tx, key)
		if errors.Is(err, notFound) {
			continue // a stored key with no type yet exposes nothing
		}
		if err != nil {
			return nil, fmt.Errorf("externalaccess: read type: %w", err)
		}
		readOnly, unlisted := requiredGaps(s.Types[key], def)
		if len(readOnly) > 0 {
			out = append(out, Warning{WarnRequiredReadOnly, key, readOnly})
		}
		if len(unlisted) > 0 {
			out = append(out, Warning{WarnRequiredUnlisted, key, unlisted})
		}
	}
	return out, nil
}

// requiredGaps returns the always-required fields outside users cannot
// write, apart by whether they may read them.
func requiredGaps(t TypeSettings, def *metadata.Compiled) (readOnly, unlisted []string) {
	cols := def.FixedColumns()
	for _, f := range def.RequiredProperties() {
		col := cols[f]
		if col == metadata.ColumnRequesterID || col == metadata.ColumnState || slices.Contains(def.DefaultKeys(), f) {
			continue
		}
		// Never writable from outside, listed or not (authz.BindExternal).
		staffOnly := col == metadata.ColumnAssigneeID || col == metadata.ColumnAssignmentGroupID
		switch {
		case slices.Contains(t.Write, f) && !staffOnly:
		case slices.Contains(t.Read, f) && !staffOnly:
			readOnly = append(readOnly, f)
		default:
			unlisted = append(unlisted, f)
		}
	}
	return readOnly, unlisted
}

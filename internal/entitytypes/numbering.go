package entitytypes

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
)

// The number-format link of a definition publish (ADR-005 §3.2, §3.3, §3.7
// C8, C10; TICK-673, P6-08). The link is a pinned (format id, format
// version) on the new definition version, with the compiled form
// snapshotted beside it, so a record create never reads the format tables.

// ErrFormatNotFound means the format version the publish names does not
// exist in the tenant. Another tenant's format is the same error: the read
// runs under the tenant's row-level security, and the composite foreign key
// leading with tenant_id is the backstop (C8).
var ErrFormatNotFound = errors.New("entitytypes: number format not found")

// formatFKConstraint is the composite link key of entity_definition_versions.
const formatFKConstraint = "entity_definition_versions_number_format_fkey"

// OverlapError is returned by Publish when the format's compiled template
// could render a number an earlier epoch of the type already issued
// (numbering.Disjoint, ADR-005 §3.3). Template is the clashing epoch's
// template. Nothing is written.
type OverlapError struct{ Template string }

func (e *OverlapError) Error() string {
	return "entitytypes: number format overlaps epoch " + strconv.Quote(e.Template)
}

// The rules a property must meet to appear in a {field:<key>} token of the
// type's number format (ADR-005 §3.4, Sec C5-C7), checked at every publish
// of a type whose new version links a format with field tokens.
const (
	// RuleRequired: the property is in the schema's top-level required.
	RuleRequired = "required"
	// RuleImmutable: the property is "x-nava-immutable": true (P6-13).
	RuleImmutable = "immutable"
	// RuleEnum: the property has an enum of strings, and the format maps
	// every one of them to a code.
	RuleEnum = "enum"
	// RuleMasked: no field mask names the property, and it is not secret
	// (I5): a code in a number would show the value to readers the mask or
	// the secret marker hides it from.
	RuleMasked = "masked"
)

// FieldTokenError is returned by Publish when a property a field token of
// the linked format names breaks Rule. Field is the property key. Nothing
// is written.
type FieldTokenError struct {
	Rule  string
	Field string
	// Format is the template of the linked format that names Field.
	Format string
}

func (e *FieldTokenError) Error() string {
	return "entitytypes: number format field " + strconv.Quote(e.Field) + " breaks the " + e.Rule + " rule"
}

// checkFieldTokens checks every field token of the format the new version
// links (lk) against def, the new version's schema, and the type's current
// ACL masks (ADR-005 §3.4 rules 1-4; §3.2: a shared format is checked per
// linked type, at that type's publish). It runs on every publish, so a
// publish that keeps the link but drops required, immutable or an enum value
// is refused too. Fields are checked in key order, rules in the order above.
//
// Rule 4 is checked conservatively: any field mask on the property refuses
// it. A mask's read subject names groups and users only (authz.Mask), so a
// requester, assignee or share holder who can read the record is always
// outside it; a mask that hid the field from nobody would be no mask.
func checkFieldTokens(ctx context.Context, tx pgx.Tx, key string, def *metadata.Compiled, lk link) error {
	if lk.compiled == nil {
		return nil
	}
	var c numbering.Compiled
	if err := json.Unmarshal([]byte(*lk.compiled), &c); err != nil {
		return fmt.Errorf("entitytypes: stored compiled number format: %w", err)
	}
	if len(c.Fields) == 0 {
		return nil
	}
	pol, err := authz.PolicyStore{}.Current(ctx, tx, key)
	if err != nil {
		return fmt.Errorf("entitytypes: read masks: %w", err)
	}
	var masked []string
	if pol != nil {
		for _, m := range pol.Masks {
			masked = append(masked, m.Field)
		}
	}
	masked = append(masked, def.SecretProperties()...)
	fields := make([]string, 0, len(c.Fields))
	for f := range c.Fields {
		fields = append(fields, f)
	}
	slices.Sort(fields)
	for _, f := range fields {
		switch {
		case !slices.Contains(def.RequiredProperties(), f):
			return &FieldTokenError{Rule: RuleRequired, Field: f, Format: templateText(c)}
		case !slices.Contains(def.ImmutableProperties(), f):
			return &FieldTokenError{Rule: RuleImmutable, Field: f, Format: templateText(c)}
		case !enumMapped(def, f, c.Fields[f]):
			return &FieldTokenError{Rule: RuleEnum, Field: f, Format: templateText(c)}
		case slices.Contains(masked, f):
			return &FieldTokenError{Rule: RuleMasked, Field: f, Format: templateText(c)}
		}
	}
	return nil
}

// enumMapped reports whether the property has a non-empty enum of strings,
// every one of which mapping has a code for: then a create, which
// validates the value against the enum first, always finds its code.
// Extra mapped values are harmless.
func enumMapped(def *metadata.Compiled, field string, mapping map[string]string) bool {
	enum, ok := def.PropertyEnum(field)
	if !ok || len(enum) == 0 {
		return false
	}
	for _, v := range enum {
		s, ok := v.(string)
		if !ok {
			return false
		}
		if _, ok := mapping[s]; !ok {
			return false
		}
	}
	return true
}

// ConflictError is returned by Publish when ExpectedVersion does not hold
// the type's current version. Nothing is written.
type ConflictError struct{ Current int }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("entitytypes: entity type is at version %d", e.Current)
}

// FormatRef is a pinned number-format version.
type FormatRef struct {
	ID      uuid.UUID
	Version int
}

// NumberFormatChange says what a publish does to the type's number-format
// link. The zero value keeps the previous version's link: an unrelated
// publish never changes numbering. Set with a nil Ref unpins (the default
// numbering); Set with a Ref pins that format version.
type NumberFormatChange struct {
	Set bool
	Ref *FormatRef
}

// link is what the new version row stores: all nil is the default.
type link struct {
	id       *uuid.UUID
	version  *int
	compiled *string
}

// resolveLink works out the link of the version about to be written, taking
// or reusing an epoch for a pinned format. It must run after the type's
// row is locked FOR UPDATE (C10).
func resolveLink(ctx context.Context, tx pgx.Tx, tenantID, defID uuid.UUID, prefix string, previous int, ch NumberFormatChange) (link, error) {
	switch {
	case !ch.Set:
		var l link
		if err := tx.QueryRow(ctx, `
SELECT number_format_id, number_format_version, number_compiled::text
FROM entity_definition_versions WHERE definition_id = $1 AND version = $2`, defID, previous).
			Scan(&l.id, &l.version, &l.compiled); err != nil {
			return link{}, fmt.Errorf("entitytypes: read pinned format: %w", err)
		}
		return l, nil
	case ch.Ref == nil:
		return link{}, nil
	}
	var compiledText string
	err := tx.QueryRow(ctx, `
SELECT compiled::text FROM number_format_versions WHERE format_id = $1 AND version = $2`,
		ch.Ref.ID, ch.Ref.Version).Scan(&compiledText)
	if errors.Is(err, pgx.ErrNoRows) {
		return link{}, ErrFormatNotFound
	}
	if err != nil {
		return link{}, fmt.Errorf("entitytypes: read number format: %w", err)
	}
	var c numbering.Compiled
	if err := json.Unmarshal([]byte(compiledText), &c); err != nil {
		return link{}, fmt.Errorf("entitytypes: stored compiled number format: %w", err)
	}
	if c, err = takeEpoch(ctx, tx, tenantID, defID, prefix, c); err != nil {
		return link{}, err
	}
	snap, err := json.Marshal(c)
	if err != nil {
		return link{}, fmt.Errorf("entitytypes: encode compiled number format: %w", err)
	}
	text := string(snap)
	id, version := ch.Ref.ID, ch.Ref.Version
	return link{id: &id, version: &version, compiled: &text}, nil
}

// takeEpoch returns c with its epoch: 0 for the default, the type's existing
// epoch for a template it has used before (re-adopting a template continues
// its counter), else the next one after the disjointness check against every
// epoch of the type, epoch 0 included (§3.3).
//
// The registry stores each epoch's head text, not the character set of the
// token after it (N1), so a stored head is first compared as if a field
// code ([A-Z0-9], the widest set) followed it; only a pair that this
// refuses reads the epoch's snapshot for its real set. An epoch with no
// readable snapshot keeps the widest set, which can only refuse more.
func takeEpoch(ctx context.Context, tx pgx.Tx, tenantID, defID uuid.UUID, prefix string, c numbering.Compiled) (numbering.Compiled, error) {
	if c.Epoch == 0 {
		return c, nil
	}
	head, err := c.HeadOf(prefix) // also refuses a compiled form that does not match its template
	if err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: stored compiled number format: %w", err)
	}
	sum, err := hex.DecodeString(c.CompiledSHA256)
	if err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: compiled hash is not hex: %w", err)
	}
	var epoch int
	switch err := tx.QueryRow(ctx, `
SELECT epoch FROM numbering_epochs WHERE entity_definition_id = $1 AND compiled_sha256 = $2`, defID, sum).Scan(&epoch); {
	case err == nil:
		c.Epoch = epoch
		return c, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return numbering.Compiled{}, fmt.Errorf("entitytypes: read epoch: %w", err)
	}
	zero, err := numbering.Default().HeadOf(prefix)
	if err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: default head: %w", err)
	}
	if !numbering.DisjointHeads(zero, head) {
		return numbering.Compiled{}, &OverlapError{Template: templateText(numbering.Default())}
	}
	rows, err := tx.Query(ctx, `
SELECT compiled_sha256, literal_head FROM numbering_epochs WHERE entity_definition_id = $1 ORDER BY epoch`, defID)
	if err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: read epochs: %w", err)
	}
	type stored struct {
		sum  []byte
		head string
	}
	var suspects []stored
	for rows.Next() {
		var other stored
		if err := rows.Scan(&other.sum, &other.head); err != nil {
			rows.Close()
			return numbering.Compiled{}, fmt.Errorf("entitytypes: scan epoch: %w", err)
		}
		if !numbering.DisjointHeads(numbering.Head{Text: other.head, Next: numbering.NextCode}, head) {
			suspects = append(suspects, other)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: read epochs: %w", err)
	}
	var clash []byte
	for _, s := range suspects {
		other := numbering.Head{Text: s.head, Next: numbering.NextCode}
		if snap, ok := epochSnapshot(ctx, tx, defID, s.sum); ok {
			if h, err := snap.HeadOf(""); err == nil {
				other.Next = h.Next
			}
		}
		if !numbering.DisjointHeads(other, head) {
			clash = s.sum
			break
		}
	}
	if clash != nil {
		return numbering.Compiled{}, &OverlapError{Template: epochTemplate(ctx, tx, defID, clash)}
	}
	if err := tx.QueryRow(ctx, `
SELECT coalesce(max(epoch), 0) + 1 FROM numbering_epochs WHERE entity_definition_id = $1`, defID).Scan(&epoch); err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: next epoch: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO numbering_epochs (tenant_id, entity_definition_id, epoch, compiled_sha256, literal_head)
VALUES ($1, $2, $3, $4, $5)`, tenantID, defID, epoch, sum, head.Text); err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: insert epoch: %w", err)
	}
	c.Epoch = epoch
	return c, nil
}

// templateText is the template text of c: its head, {seq:N} and tail.
func templateText(c numbering.Compiled) string {
	return c.Head + "{seq:" + strconv.Itoa(c.Width) + "}" + c.Tail
}

// epochTemplate names the epoch with the given hash by the template of a
// version that carries its snapshot. The registry stores no template, so a
// version that no longer reads falls back to the hash.
func epochTemplate(ctx context.Context, tx pgx.Tx, defID uuid.UUID, sum []byte) string {
	if c, ok := epochSnapshot(ctx, tx, defID, sum); ok {
		return templateText(c)
	}
	return hex.EncodeToString(sum)
}

// epochSnapshot is the compiled snapshot of the type's epoch with the given
// hash, read from the newest version that carries it; false when no version
// reads. Every epoch's first version carries its snapshot: the publish that
// takes an epoch writes that version in the same transaction.
func epochSnapshot(ctx context.Context, tx pgx.Tx, defID uuid.UUID, sum []byte) (numbering.Compiled, bool) {
	want := hex.EncodeToString(sum)
	rows, err := tx.Query(ctx, `
SELECT number_compiled::text FROM entity_definition_versions
WHERE definition_id = $1 AND number_compiled IS NOT NULL ORDER BY version DESC`, defID)
	if err != nil {
		return numbering.Compiled{}, false
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		var c numbering.Compiled
		if rows.Scan(&text) == nil && json.Unmarshal([]byte(text), &c) == nil && c.CompiledSHA256 == want {
			return c, true
		}
	}
	return numbering.Compiled{}, false
}

// mapFormatFK turns a violation of the format link key into ErrFormatNotFound.
func mapFormatFK(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" && pe.ConstraintName == formatFKConstraint {
		return ErrFormatNotFound
	}
	return err
}

// LinkedBelow returns the keys of the entity types whose current version pins
// a version of format below version, by key: what "re-publish linked types"
// acts on. It reads in the caller's InTenantTx, so only the tenant's types
// appear.
func (Store) LinkedBelow(ctx context.Context, tx pgx.Tx, format uuid.UUID, version int) ([]string, error) {
	rows, err := tx.Query(ctx, `
SELECT d.key
FROM entity_definitions d
JOIN entity_definition_versions v
  ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE v.number_format_id = $1 AND v.number_format_version < $2
ORDER BY d.key`, format, version)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: linked types: %w", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, fmt.Errorf("entitytypes: scan linked type: %w", err)
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("entitytypes: linked types: %w", err)
	}
	return keys, nil
}

// MaskConflictError is returned by CheckMaskCoupling when the ACL the
// transaction holds masks a field that the type's current number format puts
// in the number, for a type some role can read (ADR-005 §3.4, I5). Format is
// the format's template and Field the property key.
type MaskConflictError struct{ Format, Field string }

func (e *MaskConflictError) Error() string {
	return "entitytypes: field " + strconv.Quote(e.Field) + " is masked but number format " + strconv.Quote(e.Format) + " uses it"
}

// CheckMaskCoupling is the re-check of §3.4: after an ACL publish (a mask,
// a rule, a role's mask edit) it refuses a state in which some role can read
// the type while a field mask names a property the type's current number
// format references. It reads the current definition version, so a publish
// that drops the field from the format in the same transaction passes. It
// runs in the transaction of the write: an error rolls the write back.
// Numbers already issued are not touched (AR-TICK-653-01).
func (Store) CheckMaskCoupling(ctx context.Context, tx pgx.Tx, key string, doc authz.Document, masks []authz.Mask) error {
	if len(masks) == 0 || !grantsRead(doc) {
		return nil
	}
	var compiled *string
	err := tx.QueryRow(ctx, `
SELECT v.number_compiled::text
FROM entity_definitions d
JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE d.key = $1`, key).Scan(&compiled)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && compiled == nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("entitytypes: read pinned format: %w", err)
	}
	var c numbering.Compiled
	if err := json.Unmarshal([]byte(*compiled), &c); err != nil {
		return fmt.Errorf("entitytypes: stored compiled number format: %w", err)
	}
	for _, m := range masks {
		if _, used := c.Fields[m.Field]; used {
			return &MaskConflictError{Format: templateText(c), Field: m.Field}
		}
	}
	return nil
}

// grantsRead reports whether any policy of the document grants read. A
// policy whose condition matches no record still counts: the check errs
// towards refusing (§3.4 rule 4 is conservative in the same way).
func grantsRead(doc authz.Document) bool {
	for _, p := range doc.Policies {
		if slices.Contains(p.Ops, authz.OpRead) {
			return true
		}
	}
	return false
}

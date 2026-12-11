package entitytypes

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// SecretInContentError is returned by Create and Publish when the version
// carries a value where a secret belongs (ADR-004 R6, code
// config_secret_in_content). It names the pointer, never the value. Nothing is written once it is returned; the caller's transaction is
// unusable after it.
type SecretInContentError struct {
	// Path is a JSON pointer into the version's document (versionDoc):
	// "/schema/...", "/layout/...", "/categories/...".
	Path string
	// Reason is the fixed secrets.Reason vocabulary.
	Reason string
}

func (e *SecretInContentError) Error() string {
	return "entitytypes: config_secret_in_content: " + e.Reason + " at " + strconv.Quote(e.Path)
}

// SecretPaths returns the pointers, into a version's document (versionDoc), at
// which a value would be a secret: default, const, enum and examples of every top-level property marked
// x-nava-secret or writeOnly. metadata.Compile allows the marker nowhere else
// (no applicator, $defs, items or $ref), so no walk of the schema and no array
// wildcard is needed. A nested or array secret needs an ADR amendment first.
// A category field may not be marked at all (ADR-015 D3).
func SecretPaths(schema json.RawMessage) ([]patchwalk.Pointer, error) {
	var doc struct {
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, fmt.Errorf("entitytypes: secret paths: %w", err)
	}
	out := markedValuePaths(doc.Properties, "schema", "properties")
	slices.Sort(out)
	return out, nil
}

// categorySecretPaths is SecretPaths for a definition's categories: Compile
// refuses a marked category field, but not before CheckSchemaSecrets has named
// the value as a secret.
func categorySecretPaths(categories json.RawMessage) []patchwalk.Pointer {
	var doc struct {
		Items map[string]struct {
			Properties json.RawMessage `json:"properties"`
		} `json:"items"`
	}
	if json.Unmarshal(categories, &doc) != nil {
		return nil // metadata.Compile refuses it
	}
	var out []patchwalk.Pointer
	for key, item := range doc.Items {
		out = append(out, markedValuePaths(item.Properties, "categories", "items", key, "properties")...)
	}
	slices.Sort(out)
	return out
}

// markedValuePaths returns the value keywords of every marked property in
// properties, which is at the pointer segments at.
func markedValuePaths(properties json.RawMessage, at ...string) []patchwalk.Pointer {
	// A properties value, or a property, of another shape is not ours to
	// judge: metadata.Compile refuses it.
	var props map[string]json.RawMessage
	if json.Unmarshal(properties, &props) != nil {
		return nil
	}
	var out []patchwalk.Pointer
	for name, raw := range props {
		var p map[string]any
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		secret, _ := p["x-nava-secret"].(bool)
		wo, _ := p["writeOnly"].(bool)
		if !secret && !wo {
			continue
		}
		for _, kw := range []string{"default", "const", "enum", "examples"} {
			out = append(out, patchwalk.FromSegments(append(slices.Clone(at), name, kw)))
		}
	}
	return out
}

// CheckSchemaSecrets refuses a schema, or categories (nil is none), that holds
// a value at a secret path (R6). It checks the whole schema, not the diff against the previous version: a
// publish that only adds the marker to a property with an existing default
// has a diff that never shows the default. It runs before any version row is
// written, and before metadata.Compile, so a value at a marked property is
// config_secret_in_content and not a generic invalid_definition.
func CheckSchemaSecrets(schema, categories json.RawMessage) error {
	paths, err := SecretPaths(schema)
	if err != nil {
		return nil // not JSON of the expected shape: metadata.Compile reports it
	}
	inCategories := categorySecretPaths(categories)
	if paths = append(paths, inCategories...); len(paths) == 0 {
		return nil
	}
	// Each decoded as one JSON value, so it nests as it is.
	doc := slices.Concat([]byte(`{"schema":`), schema)
	if len(inCategories) > 0 {
		doc = slices.Concat(doc, []byte(`,"categories":`), categories)
	}
	doc = append(doc, '}')
	whole, err := jsondiff.Diff(nil, doc)
	if errors.Is(err, jsondiff.ErrInvalidDocument) {
		return nil // metadata.Compile reports it
	}
	if err != nil {
		return fmt.Errorf("entitytypes: diff schema: %w", err)
	}
	if err := secrets.Check(whole, paths, secrets.DomainConfig); err != nil {
		if sec, ok := errors.AsType[*secrets.ErrSecretInDiff](err); ok {
			return &SecretInContentError{Path: string(sec.Path), Reason: string(sec.Reason)}
		}
		return fmt.Errorf("entitytypes: check schema secrets: %w", err)
	}
	return nil
}

// versionMembers are the members, after the schema's, of both the document a
// version's audit entry diffs and the one its content_sha256 hashes. They read
// the columns of a row v of entity_definition_versions.
const versionMembers = `
  'fixed_columns', v.fixed_columns,
  'states', v.states,
  'layout', v.layout,
  'number_format', CASE WHEN num_nonnulls(v.number_format_id, v.number_format_version, v.number_compiled) > 0
    THEN jsonb_build_object('id', v.number_format_id, 'version', v.number_format_version, 'compiled', v.number_compiled) END`

// versionCategories adds the member categories to a document of versionMembers,
// only when the version has some, so a version without keeps the document, and
// the content_sha256, it had before ADR-015.
const versionCategories = ` || CASE WHEN v.categories IS NULL THEN '{}'::jsonb
    ELSE jsonb_build_object('categories', v.categories::jsonb) END`

// versionSum is the content_sha256 of v's entry (ADR-004 R3): the SHA-256 of
// the version's document, as jsonb text, with the SHA-256 of the schema's exact
// bytes in place of the schema.
const versionSum = `sha256(convert_to((jsonb_build_object(
  'schema_sha256', encode(sha256(convert_to(v.schema::text, 'UTF8')), 'hex'),` + versionMembers + `)` + versionCategories + `)::text, 'UTF8'))`

// versionDocSQL reads a stored version's document and sum; $3, when not
// NULL, is the schema to show in the document in place of the stored one.
const versionDocSQL = `
SELECT (jsonb_build_object('schema', coalesce($3::text, v.schema::text)::jsonb,` + versionMembers + `)` + versionCategories + `)::text, ` + versionSum + `
FROM entity_definition_versions v WHERE v.definition_id = $1 AND v.version = $2`

// seedSumSQL is versionSum of a version onboarding inserts: its schema,
// fixed_columns and states. Seed refuses categories.
const seedSumSQL = `
SELECT ` + versionSum + `
FROM (SELECT $1::text AS schema, $2::jsonb AS fixed_columns, $3::jsonb AS states, NULL::jsonb AS layout,
        NULL::uuid AS number_format_id, NULL::integer AS number_format_version, NULL::jsonb AS number_compiled, NULL::json AS categories) v`

// versionDoc reads what a version's audit entry covers: the document {schema,
// fixed_columns, states, layout, number_format} and any categories, as jsonb text, and its
// content_sha256. The diff is built from these values, never from the request
// body, so diff_sha256 does not depend on the request's formatting (TICK-451).
// schema, when not nil, replaces the stored one in the document.
func versionDoc(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, version int, schema *string) (json.RawMessage, [sha256.Size]byte, error) {
	var (
		doc string
		b   []byte
		sum [sha256.Size]byte
	)
	if err := tx.QueryRow(ctx, versionDocSQL, definitionID, version, schema).Scan(&doc, &b); err != nil {
		return nil, sum, fmt.Errorf("entitytypes: read version document: %w", err)
	}
	copy(sum[:], b)
	return json.RawMessage(doc), sum, nil
}

// previous is the document a publish diff starts from.
type previous struct {
	doc json.RawMessage // jsonb text; nil when collided
	// escaped: doc's schema is the stored one with each NUL escaped
	// (ADR-004-E10).
	escaped bool
	// collided: escaping made two keys of one object equal (E10-5).
	collided bool
}

// previousVersion reads a stored version as the start of a publish diff. A
// version stored before publish refused a NUL (TICK-1121) holds one in its
// schema, which jsonb refuses (22P05): it is escaped in Go (escapeNUL), then
// read back as jsonb text, so diff_sha256 still covers TICK-451's canonical
// bytes. The other columns are jsonb already, so they hold none.
func previousVersion(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, version int) (previous, error) {
	var raw string
	if err := tx.QueryRow(ctx, `
SELECT schema::text FROM entity_definition_versions WHERE definition_id = $1 AND version = $2`,
		definitionID, version).Scan(&raw); err != nil {
		return previous{}, fmt.Errorf("entitytypes: read previous schema: %w", err)
	}
	esc, err := escapeNUL(json.RawMessage(raw))
	if err != nil {
		return previous{}, err
	}
	if esc.Collided {
		return previous{escaped: true, collided: true}, nil
	}
	var escaped *string
	if esc.Escaped {
		s := string(esc.Doc)
		escaped = &s
	}
	doc, _, err := versionDoc(ctx, tx, definitionID, version, escaped)
	return previous{doc: doc, escaped: esc.Escaped}, err
}

// auditVersion writes the config-domain entry of a version just inserted in
// tx: create for version 1, publish after. before is the previous version
// number, or 0 for the first. It returns the entry's id (the causation of a
// schema backfill job, ADR-009 D1).
func auditVersion(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, version int, by uuid.UUID) (uuid.UUID, error) {
	after, sum, err := versionDoc(ctx, tx, definitionID, version, nil)
	if err != nil {
		return uuid.Nil, err
	}
	var before previous
	action := audit.ActionCreate
	var vBefore *int64
	if version > 1 {
		if before, err = previousVersion(ctx, tx, definitionID, version-1); err != nil {
			return uuid.Nil, err
		}
		action = audit.ActionPublish
		vb := int64(version - 1)
		vBefore = &vb
	}
	var diff json.RawMessage
	if before.collided {
		// E10-5: the escaped previous schema would lose a member, so the diff
		// replaces the whole document. It carries after only, so no NUL.
		slog.WarnContext(ctx, "audit_nul_escape_collision", slog.String("definition_id", definitionID.String()), slog.Int("version", version-1))
		diff, err = jsondiff.Diff(json.RawMessage("null"), after)
	} else {
		diff, err = jsondiff.Diff(before.doc, after)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("entitytypes: diff version: %w", err)
	}
	var stored struct {
		Schema json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(after, &stored); err != nil {
		return uuid.Nil, fmt.Errorf("entitytypes: decode version document: %w", err)
	}
	paths, err := SecretPaths(stored.Schema)
	if err != nil {
		return uuid.Nil, err
	}
	va := int64(version)
	e := audit.Entry{
		Domain:         audit.DomainConfig,
		Action:         action,
		SubjectType:    audit.SubjectEntityDefinition,
		SubjectID:      definitionID,
		VersionBefore:  vBefore,
		VersionAfter:   &va,
		Actor:          audit.Actor{PrincipalID: &by},
		Source:         audit.SourceUser,
		ContentSHA256:  &sum,
		Diff:           diff,
		DiffNULEscaped: before.escaped,
		SecretPaths:    paths,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	id, err := audit.Append(ctx, tx, e)
	if err != nil {
		if sec, ok := errors.AsType[*secrets.ErrSecretInDiff](err); ok {
			return uuid.Nil, &SecretInContentError{Path: string(sec.Path), Reason: string(sec.Reason)}
		}
		return uuid.Nil, fmt.Errorf("entitytypes: audit version: %w", err)
	}
	return id, nil
}

// onboardingActor is the system actor of a version onboarding seeded before
// the tenant had a principal (ADR-004 R25, the actor migration A's backfill
// gives the same version).
const onboardingActor = "onboarding"

// auditSeed writes the config create entry of a version 1 Seed just inserted
// in tx (P5-32, TICK-442). It is the entry migration A's backfill gives such
// a version, without backfilled: actor onboarding, source onboarding, no diff.
// nava_onboard has no SELECT on the versions table, so there is no stored
// version to diff against, and content_sha256 (versionSum) is computed from the
// insert's parameters; R3 makes it the config entry's evidence. One entry covers both rows:
// the commit check on each matches the subject, the definition id.
func auditSeed(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, schema, fixedColumns, states string) error {
	var b []byte
	if err := tx.QueryRow(ctx, seedSumSQL, schema, fixedColumns, states).Scan(&b); err != nil {
		return fmt.Errorf("entitytypes: seed audit: hash version: %w", err)
	}
	var sum [sha256.Size]byte
	copy(sum[:], b)
	actor, va := onboardingActor, int64(1)
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        audit.ActionCreate,
		SubjectType:   audit.SubjectEntityDefinition,
		SubjectID:     definitionID,
		VersionAfter:  &va,
		Actor:         audit.Actor{System: &actor},
		Source:        audit.SourceOnboarding,
		ContentSHA256: &sum,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("entitytypes: seed audit: %w", err)
	}
	return nil
}

// auditNumberingMode writes the config update entry of a numbering mode change
// just made in tx (D-3-9). The diff is {"numbering_mode": before} to
// {"numbering_mode": after}; content_sha256 (required for config, R3) hashes
// the after document, the type's numbering configuration as now stored. No
// version moves, so both version fields are NULL.
func auditNumberingMode(ctx context.Context, tx pgx.Tx, definitionID uuid.UUID, before, after metadata.NumberingMode, by uuid.UUID) error {
	doc := func(m metadata.NumberingMode) json.RawMessage {
		return json.RawMessage(`{"numbering_mode":` + strconv.Quote(string(m)) + `}`)
	}
	afterDoc := doc(after)
	diff, err := jsondiff.Diff(doc(before), afterDoc)
	if err != nil {
		return fmt.Errorf("entitytypes: diff numbering mode: %w", err)
	}
	sum := sha256.Sum256(afterDoc)
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        audit.ActionUpdate,
		SubjectType:   audit.SubjectEntityDefinition,
		SubjectID:     definitionID,
		Actor:         audit.Actor{PrincipalID: &by},
		Source:        audit.SourceUser,
		ContentSHA256: &sum,
		Diff:          diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("entitytypes: audit numbering mode: %w", err)
	}
	return nil
}

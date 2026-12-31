// Package entitytypes is the definition store: it reads and creates entity
// types and their published, immutable versions (PLAN-003 D-3-2, D-3-4;
// TICK-343). It owns DefinitionReader, which the record write pipeline
// (P3-10) uses, and the writes the API handlers use. P3-05b (TICK-365)
// adds Publish, which writes version N+1.
//
// Every function takes the caller's transaction, opened by tenancy.InTenantTx,
// so row-level security scopes each query to the tenant of that transaction.
// A key of another tenant is not visible there and reads as ErrNotFound.
package entitytypes

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

var (
	// ErrNotFound means no such entity type or version in the tenant.
	ErrNotFound = errors.New("entitytypes: not found")
	// ErrKeyExists means the tenant already has an entity type with that key.
	ErrKeyExists = errors.New("entitytypes: key exists")
	// ErrPrefixTaken means another entity type of the tenant has that prefix.
	ErrPrefixTaken = errors.New("entitytypes: number prefix taken")
	// ErrNoPublisher means a publish named no principal. published_by is
	// nullable in the table for onboarding's seed (P3-06), so this is the guard.
	// SetNumberingMode returns it too: its config entry needs an actor.
	ErrNoPublisher = errors.New("entitytypes: publish needs a principal")
	// ErrInvalidNumberingMode means a numbering mode other than gaps or
	// gapless (entity_definitions_numbering_mode_check).
	ErrInvalidNumberingMode = errors.New("entitytypes: numbering mode must be gaps or gapless")
	// ErrNotOnboardingSeed means RegisterSeedFilterable found a type that is
	// not an onboarding seed: its current version is not 1, or version 1 was
	// not written by the onboarding seed (published_by_system 'onboarding').
	ErrNotOnboardingSeed = errors.New("entitytypes: not an onboarding seed at version 1")
	errSeedCategories    = errors.New("entitytypes: a seeded definition has no categories")
)

// BreakingError is returned by Publish when the new definition is a breaking
// change of the current version (D-3-5). Paths are JSON pointers into the
// definition (see metadata.Classify).
type BreakingError struct{ Paths []string }

func (e *BreakingError) Error() string {
	return "entitytypes: breaking change at " + strings.Join(e.Paths, ", ")
}

// TriggerRef is one field a current date.due workflow version uses, and the
// key of that workflow.
type TriggerRef struct {
	Field    string
	Workflow string
}

// TriggerReferenceError is returned by Publish when the new version removes,
// stops flagging x-nava-filterable, or gives up format date for a field that
// a current date.due version of a workflow of this entity type uses (ADR-019
// D10). Refs is sorted by field, then workflow key.
type TriggerReferenceError struct{ Refs []TriggerRef }

func (e *TriggerReferenceError) Error() string {
	parts := make([]string, len(e.Refs))
	for i, r := range e.Refs {
		parts[i] = strconv.Quote(r.Field) + " used by workflow " + strconv.Quote(r.Workflow)
	}
	return "entitytypes: date trigger reference: " + strings.Join(parts, ", ")
}

// Unique constraints of entity_definitions (db/migrations).
const (
	keyConstraint    = "entity_definitions_key_key"
	prefixConstraint = "entity_definitions_number_prefix_key"
)

// DefinitionReader reads compiled definitions inside the caller's InTenantTx.
// The record write pipeline (P3-10) consumes it.
type DefinitionReader interface {
	// Version returns version of the entity type, or ErrNotFound.
	Version(ctx context.Context, tx pgx.Tx, entityKey string, version int) (*metadata.Compiled, error)
	// Current returns the current version and its number, or ErrNotFound.
	Current(ctx context.Context, tx pgx.Tx, entityKey string) (*metadata.Compiled, int, error)
}

// Store reads and writes entity types. It holds no state.
type Store struct{}

var _ DefinitionReader = Store{}

// Summary is one row of the entity-type list.
type Summary struct {
	Key            string
	Name           string
	NumberPrefix   string
	NumberingMode  metadata.NumberingMode
	CurrentVersion int
	UpdatedAt      time.Time
}

// Version is one published version, with the schema as the stored bytes.
type Version struct {
	Key          string
	Name         string
	NumberPrefix string
	// NumberingMode is the type's, not the version's (D-3-9): every version
	// read reads the type's current mode.
	NumberingMode metadata.NumberingMode
	Version       int
	// Schema is the exact bytes that were published.
	Schema       json.RawMessage
	SchemaSHA256 [sha256.Size]byte
	FixedColumns map[string]string
	States       metadata.StateModel
	Compat       string
	Current      bool
	PublishedAt  time.Time
	// NumberFormat is the pinned number format, nil for the default numbering.
	NumberFormat *FormatRef
	// NumberCompiled is the compiled snapshot of NumberFormat (the JSON of
	// numbering.Compiled, with the type's epoch), nil for the default.
	NumberCompiled json.RawMessage
	// Layout is the version's form layout (ADR-014), nil for the default
	// rendering. It is kept encoded: every record write reads a Version, and
	// none needs it decoded.
	Layout json.RawMessage
	// Categories is the exact bytes that were published (ADR-015 D1), nil for
	// none.
	Categories json.RawMessage
}

const versionSelect = `
SELECT d.key, d.name, d.number_prefix, d.numbering_mode, d.current_version, v.version, v.schema::text,
       v.schema_sha256, v.fixed_columns, v.states, v.compat, v.published_at,
       v.number_format_id, v.number_format_version, v.number_compiled::text,
       v.layout::text, v.categories::text
FROM entity_definitions d
JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id`

func scanVersion(row pgx.Row) (*Version, error) {
	var (
		v      Version
		schema string
		sum    []byte
		cur    int
		fmtID  *uuid.UUID
		fmtVer *int
		fmtC   *string
		layout *string
		cats   *string
	)
	err := row.Scan(&v.Key, &v.Name, &v.NumberPrefix, &v.NumberingMode, &cur, &v.Version, &schema, &sum, &v.FixedColumns, &v.States, &v.Compat, &v.PublishedAt, &fmtID, &fmtVer, &fmtC, &layout, &cats)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("entitytypes: read version: %w", err)
	}
	if len(sum) != sha256.Size {
		return nil, errors.New("entitytypes: stored schema_sha256 has the wrong length")
	}
	v.Schema = json.RawMessage(schema)
	copy(v.SchemaSHA256[:], sum)
	v.Current = cur == v.Version
	if fmtID != nil && fmtVer != nil {
		v.NumberFormat = &FormatRef{ID: *fmtID, Version: *fmtVer}
	}
	if fmtC != nil {
		v.NumberCompiled = json.RawMessage(*fmtC)
	}
	if layout != nil {
		v.Layout = json.RawMessage(*layout)
	}
	if cats != nil {
		v.Categories = json.RawMessage(*cats)
	}
	return &v, nil
}

// GetVersion returns one version with its stored schema bytes.
func (Store) GetVersion(ctx context.Context, tx pgx.Tx, key string, version int) (*Version, error) {
	if version < 1 {
		return nil, ErrNotFound
	}
	return scanVersion(tx.QueryRow(ctx, versionSelect+` WHERE d.key = $1 AND v.version = $2`, key, version))
}

// PersonFields maps every property that any version of the entity type key
// mapped to requester_id, assignee_id or assignment_group_id to that column.
// An outside user's history is shaped with it (ADR-017-E1 E1-7): an audit
// entry stores its payload under the names of the version it was written
// under, and a later version may have renamed those fields or reused a name.
// A name two versions mapped to different person columns maps to the one
// sorted first (assignee_id, assignment_group_id, then requester_id), so a
// name ever used for the assignee or the group is never shown. No row (an
// unknown type) is an empty map.
func (Store) PersonFields(ctx context.Context, tx pgx.Tx, key string) (map[string]string, error) {
	rows, err := tx.Query(ctx, `
SELECT DISTINCT f.key, f.value
FROM entity_definitions d
JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id
CROSS JOIN LATERAL jsonb_each_text(v.fixed_columns) f
WHERE d.key = $1 AND f.value = ANY($2::text[])
ORDER BY f.key, f.value`, key, []string{metadata.ColumnAssigneeID, metadata.ColumnAssignmentGroupID, metadata.ColumnRequesterID})
	if err != nil {
		return nil, fmt.Errorf("entitytypes: read person fields of %s: %w", key, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var prop, col string
		if err := rows.Scan(&prop, &col); err != nil {
			return nil, fmt.Errorf("entitytypes: scan person fields of %s: %w", key, err)
		}
		if _, seen := out[prop]; !seen {
			out[prop] = col
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("entitytypes: read person fields of %s: %w", key, err)
	}
	return out, nil
}

// GetCurrent returns the current version of the entity type.
func (Store) GetCurrent(ctx context.Context, tx pgx.Tx, key string) (*Version, error) {
	return scanVersion(tx.QueryRow(ctx, versionSelect+` WHERE d.key = $1 AND v.version = d.current_version`, key))
}

// List returns up to limit entity types with key greater than after, by key.
func (Store) List(ctx context.Context, tx pgx.Tx, after string, limit int) ([]Summary, error) {
	rows, err := tx.Query(ctx, `
SELECT key, name, number_prefix, numbering_mode, current_version, updated_at
FROM entity_definitions WHERE key > $1 ORDER BY key LIMIT $2`, after, limit)
	return scanSummaries(rows, err)
}

// ListOnly is List limited to the types keys names (ADR-017 D9: what an
// outside user may see). No keys lists nothing.
func (Store) ListOnly(ctx context.Context, tx pgx.Tx, keys []string, after string, limit int) ([]Summary, error) {
	rows, err := tx.Query(ctx, `
SELECT key, name, number_prefix, numbering_mode, current_version, updated_at
FROM entity_definitions WHERE key = ANY($3::text[]) AND key > $1 ORDER BY key LIMIT $2`, after, limit, keys)
	return scanSummaries(rows, err)
}

func scanSummaries(rows pgx.Rows, err error) ([]Summary, error) {
	if err != nil {
		return nil, fmt.Errorf("entitytypes: list: %w", err)
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		var s Summary
		if err := rows.Scan(&s.Key, &s.Name, &s.NumberPrefix, &s.NumberingMode, &s.CurrentVersion, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("entitytypes: list: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("entitytypes: list: %w", err)
	}
	return out, nil
}

// NewInput is a new entity type, already validated and compiled by the caller.
type NewInput struct {
	Name        string
	PublishedBy uuid.UUID
	// Definition carries Key, NumberPrefix, NumberingMode (empty is gaps)
	// and the exact Schema bytes. Its Layout is not stored: a layout is
	// published (ADR-014 L1).
	Definition metadata.Definition
}

// Create inserts the entity type and its version 1 and returns the stored
// version. It returns ErrKeyExists, ErrPrefixTaken, or *metadata.ErrInvalidDefinition
// when the schema or the categories hold a NUL (metadata.CheckStorable); the key is checked
// first, so a request that clashes on both reports the key, also when two
// creates race (TICK-1160): a transaction-scoped advisory lock per tenant makes
// the second one wait for the first to commit, so its key check sees the row.
// The caller's transaction is unusable after an error.
func (s Store) Create(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in NewInput) (*Version, error) {
	defer tenancy.Forget(tx, currentKey{in.Definition.Key})
	d := in.Definition
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('entity_definitions:create:' || $1::text, 0))`, tenantID); err != nil {
		return nil, fmt.Errorf("entitytypes: serialise create: %w", err)
	}
	var one int
	switch err := tx.QueryRow(ctx, `SELECT 1 FROM entity_definitions WHERE key = $1`, d.Key).Scan(&one); {
	case err == nil:
		return nil, ErrKeyExists
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("entitytypes: check key: %w", err)
	}
	switch err := tx.QueryRow(ctx, `SELECT 1 FROM entity_definitions WHERE number_prefix = $1`, d.NumberPrefix).Scan(&one); {
	case err == nil:
		return nil, ErrPrefixTaken
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("entitytypes: check prefix: %w", err)
	}
	fixed, err := encodeFixedColumns(d.FixedColumns)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: encode fixed columns: %w", err)
	}
	states, err := marshalJSON(d.States)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: encode states: %w", err)
	}
	if err := CheckSchemaSecrets(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	if err := CheckSchemaSecretRequired(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	// The audit entry reads both back as jsonb (TICK-1121).
	if err := metadata.CheckStorable(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	// Flags in version 1 get their registry and backfill rows and count against
	// the quota like those of a publish (ADR-006 D8, D12). The definition is
	// compiled before anything is written, for the external access check.
	compiled, err := metadata.CompileNew(d)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: compile created definition: %w", err)
	}
	// ADR-017 D17, E1-6: a unique field can only be added when a type is
	// created or published, so a create is checked like a publish.
	if err := checkExternalAccess(ctx, tx, tenantID, d.Key, compiled); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(d.Schema)
	defID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("entitytypes: definition id: %w", err)
	}
	verID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("entitytypes: version id: %w", err)
	}
	// A race with a concurrent create surfaces as a unique violation.
	if _, err := tx.Exec(ctx, `
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, numbering_mode, current_version)
VALUES ($1, $2, $3, $4, $5, $6, 1)`, tenantID, defID, d.Key, in.Name, d.NumberPrefix, numberingMode(d.NumberingMode)); err != nil {
		return nil, mapUnique(err)
	}
	// The schema goes in as text cast to json, so the stored bytes are the
	// request bytes; the table CHECK ties schema_sha256 to them. So do the
	// categories.
	categories, categoriesSum := encodeCategories(d.Categories)
	if _, err := tx.Exec(ctx, `
INSERT INTO entity_definition_versions
  (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by,
   categories, categories_sha256)
VALUES ($1, $2, $3, 1, $4::json, $5, $6::jsonb, $7::jsonb, 'initial', $8, $9::json, $10)`,
		tenantID, verID, defID, string(d.Schema), sum[:], string(fixed), string(states), in.PublishedBy,
		categories, categoriesSum); err != nil {
		return nil, fmt.Errorf("entitytypes: insert version: %w", err)
	}
	if err := registerFilterable(ctx, tx, tenantID, defID, 1, nil, compiled); err != nil {
		return nil, err
	}
	if _, err := auditVersion(ctx, tx, defID, 1, in.PublishedBy); err != nil {
		return nil, err
	}
	return s.GetVersion(ctx, tx, d.Key, 1)
}

// SeedInput is one entity type onboarding seeds at version 1. Both ids are
// supplied (UUIDv5 over the tenant and key), so a retry names the same rows.
type SeedInput struct {
	DefinitionID uuid.UUID
	VersionID    uuid.UUID
	Name         string
	// Definition is compiled by the caller (metadata.Compile) before Seed.
	Definition metadata.Definition
}

// Seed inserts the entity type and its version 1 with the ids in in, each as
// INSERT ... ON CONFLICT DO NOTHING, and reports whether it inserted anything.
// It needs INSERT only (nava_onboard has no SELECT on either table, so it reads
// nothing back) and writes published_by NULL and published_by_system
// 'onboarding': the tenant is still provisioning and has no principal. A
// definition that flags x-nava-filterable is seeded like any other; its
// registry rows are RegisterSeedFilterable's, as nava_app. A retry after a
// crash finishes what is missing and never duplicates; on a second run it inserts nothing. When it inserts, it
// also writes the version's config create entry (auditSeed), which the
// commit check on both tables requires from migration B (P5-32) on. The
// caller's transaction must run as the tenant (tenancy.InTenantTx). A
// definition with categories is refused: auditSeed does not cover them.
func (Store) Seed(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in SeedInput) (bool, error) {
	defer tenancy.Forget(tx, currentKey{in.Definition.Key})
	d := in.Definition
	if d.Categories != nil {
		return false, errSeedCategories
	}
	if _, err := metadata.CompileNew(d); err != nil {
		return false, fmt.Errorf("entitytypes: compile seeded definition: %w", err)
	}
	fixed, err := encodeFixedColumns(d.FixedColumns)
	if err != nil {
		return false, fmt.Errorf("entitytypes: encode fixed columns: %w", err)
	}
	states, err := marshalJSON(d.States)
	if err != nil {
		return false, fmt.Errorf("entitytypes: encode states: %w", err)
	}
	sum := sha256.Sum256(d.Schema)
	def, err := tx.Exec(ctx, `
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, numbering_mode, current_version)
VALUES ($1, $2, $3, $4, $5, $6, 1)
ON CONFLICT DO NOTHING`, tenantID, in.DefinitionID, d.Key, in.Name, d.NumberPrefix, numberingMode(d.NumberingMode))
	if err != nil {
		return false, fmt.Errorf("entitytypes: seed definition: %w", err)
	}
	ver, err := tx.Exec(ctx, `
INSERT INTO entity_definition_versions
  (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by, published_by_system)
VALUES ($1, $2, $3, 1, $4::json, $5, $6::jsonb, $7::jsonb, 'initial', NULL, 'onboarding')
ON CONFLICT DO NOTHING`, tenantID, in.VersionID, in.DefinitionID, string(d.Schema), sum[:], string(fixed), string(states))
	if err != nil {
		return false, fmt.Errorf("entitytypes: seed version: %w", err)
	}
	if def.RowsAffected()+ver.RowsAffected() == 0 {
		return false, nil
	}
	if err := auditSeed(ctx, tx, in.DefinitionID, string(d.Schema), string(fixed), string(states)); err != nil {
		return false, err
	}
	return true, nil
}

// RegisterSeedFilterable writes the field-index registry rows, and enqueues
// the backfill, for the fields the seeded type key flags (S22 P7-12). It runs
// as nava_app in the tenant's transaction, after Seed (nava_onboard cannot
// write the registry). It refuses, with ErrNotOnboardingSeed, any type whose
// current version is not 1 or whose version 1 was published by a principal or
// names another system, so it cannot be used to flag an API-published type outside
// Publish. Idempotent: a field that already has a registry row adds nothing,
// so onboarding calls it on every attempt. A version 1 with no publisher at all
// was seeded before published_by_system existed and flags nothing: it returns
// nil. ErrNotFound for an unknown key.
func (s Store) RegisterSeedFilterable(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) error {
	defer tenancy.Forget(tx, currentKey{key})
	var (
		defID   uuid.UUID
		current int
	)
	err := tx.QueryRow(ctx, `SELECT id, current_version FROM entity_definitions WHERE key = $1 FOR UPDATE`, key).Scan(&defID, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("entitytypes: lock definition: %w", err)
	}
	if current != 1 {
		return ErrNotOnboardingSeed
	}
	var system *string
	var by *uuid.UUID
	if err := tx.QueryRow(ctx, `
SELECT published_by_system, published_by FROM entity_definition_versions WHERE definition_id = $1 AND version = 1`,
		defID).Scan(&system, &by); err != nil {
		return fmt.Errorf("entitytypes: read seeded version: %w", err)
	}
	if system == nil && by == nil {
		// Seeded by a build before published_by_system (TICK-1172): that Seed
		// refused flagged definitions, so this version flags nothing and there
		// is nothing to register. A retried onboarding goes on to Activate.
		return nil
	}
	if system == nil || *system != OnboardingSystem || by != nil {
		return ErrNotOnboardingSeed
	}
	v, err := s.GetVersion(ctx, tx, key, 1)
	if err != nil {
		return err
	}
	c, err := compile(v)
	if err != nil {
		return err
	}
	return registerFilterable(ctx, tx, tenantID, defID, 1, nil, c)
}

// OnboardingSystem is the published_by_system word of a version onboarding
// seeded (audit_log.actor_system uses the same word).
const OnboardingSystem = "onboarding"

// PublishInput is the next version of an existing entity type. Definition
// carries Schema, FixedColumns, States, Layout and Categories; its Key, NumberPrefix and
// NumberingMode are ignored, since the stored type owns them.
type PublishInput struct {
	Key         string
	PublishedBy uuid.UUID
	Definition  metadata.Definition
	// ClearLayout removes the form layout. A Definition with no Layout keeps
	// the previous version's otherwise, so a publish that says nothing of the
	// layout never drops it.
	ClearLayout bool
	// ClearCategories removes the categories; Definition.Categories is then
	// nil. It is Breaking on a type that has some. A Definition with no
	// Categories keeps the previous version's otherwise (ADR-015 D6).
	ClearCategories bool
	// NumberFormat changes the pinned number format; its zero value keeps the
	// previous version's (ADR-005 §3.2).
	NumberFormat NumberFormatChange
	// ExpectedVersion, when not empty, holds the versions the caller based the
	// publish on (its If-Match); the type's current version must be one of
	// them, else *ConflictError.
	ExpectedVersion []int
	// AfterBackfillQueued is a test seam: when set and the publish queued a
	// schema backfill job, it runs after the job row and its outbox row are
	// written, and its error fails the publish (ADR-009 CI-1). Nil in production.
	AfterBackfillQueued func() error
}

// Publish writes version N+1 of the entity type and makes it current, and
// returns it. It runs in the caller's transaction and locks the definition
// row, so concurrent publishes queue and number 2..N with no gap or
// duplicate. It returns ErrNoPublisher, ErrNotFound, *metadata.ErrInvalidDefinition
// when the definition does not compile or holds a NUL,
// *metadata.CategoryFieldConflictError when its categories break ADR-015 D2, *metadata.ErrInvalidLayout
// when its layout breaks ADR-014 L2, *BreakingError when the change is
// Breaking, and *FieldTokenError when a field token of the linked number format names a
// property that breaks an ADR-005 §3.4 rule; nothing is written then. The caller's transaction is unusable
// after an error.
func (s Store) Publish(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in PublishInput) (*Version, error) {
	defer tenancy.Forget(tx, currentKey{in.Key})
	if in.PublishedBy == uuid.Nil {
		return nil, ErrNoPublisher
	}
	var (
		defID   uuid.UUID
		prefix  string
		mode    metadata.NumberingMode
		current int
	)
	err := tx.QueryRow(ctx, `
SELECT id, number_prefix, numbering_mode, current_version FROM entity_definitions WHERE key = $1 FOR UPDATE`,
		in.Key).Scan(&defID, &prefix, &mode, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("entitytypes: lock definition: %w", err)
	}
	if len(in.ExpectedVersion) > 0 && !slices.Contains(in.ExpectedVersion, current) {
		return nil, &ConflictError{Current: current}
	}
	prevVersion, err := s.GetVersion(ctx, tx, in.Key, current)
	if err != nil {
		return nil, err
	}
	prev, err := compile(prevVersion)
	if err != nil {
		return nil, err
	}
	d := in.Definition
	d.Key, d.NumberPrefix, d.NumberingMode = in.Key, prefix, mode
	if d.Layout == nil && !in.ClearLayout && prevVersion.Layout != nil {
		if err := json.Unmarshal(prevVersion.Layout, &d.Layout); err != nil {
			return nil, fmt.Errorf("entitytypes: decode stored layout: %w", err)
		}
	}
	if d.Categories == nil && !in.ClearCategories {
		d.Categories = prevVersion.Categories
	}
	if err := CheckSchemaSecrets(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	if err := CheckSchemaSecretRequired(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	// The audit entry reads both back as jsonb (TICK-1121). Compile
	// cannot refuse a NUL: it also loads stored versions, which may hold one.
	if err := metadata.CheckStorable(d.Schema, d.Categories); err != nil {
		return nil, err
	}
	// The layout is checked after Classify: a kept one can name a property the
	// new schema removes, and that publish is refused as Breaking.
	noLayout := d
	noLayout.Layout = nil
	next, err := metadata.CompileNew(noLayout)
	if err != nil {
		return nil, err
	}
	// A date trigger's field comes before the Breaking check: the refusal
	// names the workflow, which the Breaking one cannot. The definition row
	// is locked FOR UPDATE above, and workflowdefs.Publish reads it FOR SHARE
	// before it checks a date.due trigger, so the two cannot pass each other.
	if err := checkTriggerReferences(ctx, tx, tenantID, defID, next); err != nil {
		return nil, err
	}
	if err := checkExternalAccess(ctx, tx, tenantID, in.Key, next); err != nil {
		return nil, err
	}
	class, paths, err := metadata.Classify(prev, next)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: classify: %w", err)
	}
	if class == metadata.Breaking {
		return nil, &BreakingError{Paths: paths}
	}
	if err := next.CheckLayout(d.Layout); err != nil {
		return nil, err
	}
	fixed, err := encodeFixedColumns(d.FixedColumns)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: encode fixed columns: %w", err)
	}
	states, err := marshalJSON(d.States)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: encode states: %w", err)
	}
	layout, err := encodeLayout(d.Layout)
	if err != nil {
		return nil, fmt.Errorf("entitytypes: encode layout: %w", err)
	}
	// The next number follows the highest version, which the row lock makes
	// stable until this transaction ends.
	var number int
	if err := tx.QueryRow(ctx, `
SELECT coalesce(max(version), 0) + 1 FROM entity_definition_versions WHERE definition_id = $1`, defID).Scan(&number); err != nil {
		return nil, fmt.Errorf("entitytypes: next version: %w", err)
	}
	if err := registerFilterable(ctx, tx, tenantID, defID, number, prev, next); err != nil {
		return nil, err
	}
	if err := retireFilterable(ctx, tx, tenantID, defID, number, next, removedFilterable(prev, next)); err != nil {
		return nil, err
	}
	// The epoch is taken after the row lock above, in this transaction (C10).
	lk, err := resolveLink(ctx, tx, tenantID, defID, prefix, current, in.NumberFormat)
	if err != nil {
		return nil, err
	}
	// A field token's property must hold the §3.4 rules in this version.
	if err := checkFieldTokens(ctx, tx, in.Key, next, lk); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(d.Schema)
	categories, categoriesSum := encodeCategories(d.Categories)
	verID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("entitytypes: version id: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO entity_definition_versions
  (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by,
   number_format_id, number_format_version, number_compiled, layout,
   categories, categories_sha256)
VALUES ($1, $2, $3, $4, $5::json, $6, $7::jsonb, $8::jsonb, $9, $10, $11, $12, $13::jsonb, $14::jsonb, $15::json, $16)`,
		tenantID, verID, defID, number, string(d.Schema), sum[:], string(fixed), string(states), class.String(), in.PublishedBy,
		lk.id, lk.version, lk.compiled, layout, categories, categoriesSum); err != nil {
		return nil, mapFormatFK(fmt.Errorf("entitytypes: insert version: %w", err))
	}
	if _, err := tx.Exec(ctx, `
UPDATE entity_definitions SET current_version = $1, updated_at = now() WHERE id = $2`, number, defID); err != nil {
		return nil, fmt.Errorf("entitytypes: set current version: %w", err)
	}
	auditID, err := auditVersion(ctx, tx, defID, number, in.PublishedBy)
	if err != nil {
		return nil, err
	}
	if err := queueBackfill(ctx, tx, tenantID, defID, number, auditID, class, prev, next, in.AfterBackfillQueued); err != nil {
		return nil, err
	}
	return s.GetVersion(ctx, tx, in.Key, number)
}

// SetNumberingModeInput changes an entity type's numbering mode (D-3-9).
type SetNumberingModeInput struct {
	Key  string
	Mode metadata.NumberingMode
	// By is the principal making the change; its config entry names them.
	By uuid.UUID
	// ExpectedVersion, when not empty, holds the versions the caller based the
	// change on (its If-Match); the type's current version must be one of
	// them, else *ConflictError, checked under the row lock.
	ExpectedVersion []int
}

// SetNumberingMode sets the entity type's numbering mode (PLAN-003 D-3-9,
// P3-36g) and reports whether it changed. The type's counter row carries on
// either way, so no record is renumbered. A mode equal to the stored one
// writes nothing. A change writes the config update entry the commit check
// requires (audited-tables.yaml lists numbering_mode), with the mode before
// and after as its diff. It runs in the caller's InTenantTx, so a key of
// another tenant is ErrNotFound, and locks the definition row, so it queues
// behind a concurrent Publish or SetNumberingMode of the same type. It
// returns ErrNoPublisher, ErrInvalidNumberingMode or ErrNotFound with nothing
// written. The caller's transaction is unusable after any other error.
func (Store) SetNumberingMode(ctx context.Context, tx pgx.Tx, in SetNumberingModeInput) (bool, error) {
	defer tenancy.Forget(tx, currentKey{in.Key})
	if in.By == uuid.Nil {
		return false, ErrNoPublisher
	}
	if !in.Mode.Valid() {
		return false, ErrInvalidNumberingMode
	}
	var (
		defID   uuid.UUID
		prev    metadata.NumberingMode
		current int
	)
	err := tx.QueryRow(ctx, `
SELECT id, numbering_mode, current_version FROM entity_definitions WHERE key = $1 FOR UPDATE`, in.Key).Scan(&defID, &prev, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("entitytypes: lock definition: %w", err)
	}
	if len(in.ExpectedVersion) > 0 && !slices.Contains(in.ExpectedVersion, current) {
		return false, &ConflictError{Current: current}
	}
	if prev == in.Mode {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
UPDATE entity_definitions SET numbering_mode = $1, updated_at = now() WHERE id = $2`, string(in.Mode), defID); err != nil {
		return false, fmt.Errorf("entitytypes: set numbering mode: %w", err)
	}
	if err := auditNumberingMode(ctx, tx, defID, prev, in.Mode, in.By); err != nil {
		return false, err
	}
	return true, nil
}

// numberingMode is the mode a new type is stored with: m, or gaps when the
// definition leaves it empty. An invalid m is refused by
// entity_definitions_numbering_mode_check.
func numberingMode(m metadata.NumberingMode) string {
	if m == "" {
		return string(metadata.NumberingGaps)
	}
	return string(m)
}

// marshalJSON is json.Marshal; tests replace it to reach the encode-failure
// branches, which a map of strings and a states slice cannot trigger.
var marshalJSON = json.Marshal //nolint:gochecknoglobals // test seam, replaced only by tests

// encodeFixedColumns encodes a definition's fixed columns as a JSON object.
// A nil map (the request omitted fixed_columns, or sent null) is {}, never
// null: entity_definition_versions_fixed_columns_check accepts only an
// object (TICK-378).
func encodeFixedColumns(m map[string]string) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	return marshalJSON(m)
}

// encodeLayout is the layout column's value: nil (SQL NULL, never a JSON null)
// for the default rendering.
func encodeLayout(l *metadata.Layout) (*string, error) {
	if l == nil {
		return nil, nil //nolint:nilnil // nil is the column's NULL
	}
	b, err := marshalJSON(l)
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
}

// encodeCategories is the categories and categories_sha256 columns' values: the
// published bytes as text, and their checksum. Both are SQL NULL for none.
func encodeCategories(raw json.RawMessage) (*string, []byte) {
	if raw == nil {
		return nil, nil
	}
	s, sum := string(raw), sha256.Sum256(raw)
	return &s, sum[:]
}

func mapUnique(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		switch pe.ConstraintName {
		case keyConstraint:
			return ErrKeyExists
		case prefixConstraint:
			return ErrPrefixTaken
		}
	}
	return fmt.Errorf("entitytypes: insert entity type: %w", err)
}

// Version implements DefinitionReader.
func (s Store) Version(ctx context.Context, tx pgx.Tx, entityKey string, version int) (*metadata.Compiled, error) {
	v, err := s.GetVersion(ctx, tx, entityKey, version)
	if err != nil {
		return nil, err
	}
	return compile(v)
}

// Current implements DefinitionReader. A definition QueueCurrent prefetched
// in tx is returned without a round trip.
func (s Store) Current(ctx context.Context, tx pgx.Tx, entityKey string) (*metadata.Compiled, int, error) {
	if v, ok := tenancy.Recall(tx, currentKey{entityKey}); ok {
		c := v.(current) //nolint:forcetypeassert // only QueueCurrent stores under currentKey
		return c.def, c.version, c.err
	}
	v, err := s.GetCurrent(ctx, tx, entityKey)
	if err != nil {
		return nil, 0, err
	}
	c, err := compile(v)
	if err != nil {
		return nil, 0, err
	}
	return c, v.Version, nil
}

// NumberFormat is the compiled number format
// snapshotted on version of the entity type (ADR-005 §3.1), never read from
// number_formats. For a version QueueCurrent prefetched in tx (every
// record write) it answers from that read, with no round trip; otherwise it
// reads the version row. The snapshot is on the immutable version row, so
// either way it is the one the definition version was published with.
func (Store) NumberFormat(ctx context.Context, tx pgx.Tx, entityKey string, version int) (numbering.Compiled, error) {
	if v, ok := tenancy.Recall(tx, currentKey{entityKey}); ok {
		c := v.(current) //nolint:forcetypeassert // only QueueCurrent stores under currentKey
		if c.err == nil && c.version == version {
			return c.format, c.formatErr
		}
	}
	var text *string
	err := tx.QueryRow(ctx, `
SELECT v.number_compiled::text
FROM entity_definitions d
JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id
WHERE d.key = $1 AND v.version = $2`, entityKey, version).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return numbering.Compiled{}, ErrNotFound
	}
	if err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: read number format: %w", err)
	}
	var raw json.RawMessage
	if text != nil {
		raw = json.RawMessage(*text)
	}
	return numberFormat(&Version{Key: entityKey, Version: version, NumberCompiled: raw})
}

// numberFormat decodes v's number format snapshot: numbering.Default() when
// v links none. A snapshot that does not decode, has no epoch, or is not
// what the compiler makes of its own template is a defect of the store
// (numbering.ErrInvalidCompiled), never a default. The result is unbound.
func numberFormat(v *Version) (numbering.Compiled, error) {
	if v.NumberCompiled == nil {
		return numbering.Default(), nil
	}
	var c numbering.Compiled
	if err := json.Unmarshal(v.NumberCompiled, &c); err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: stored %s v%d number format: %w", v.Key, v.Version, err)
	}
	// Verified unbound: a format with field tokens takes each record's codes
	// only after the create validated it (pipeline, numbering.Bind).
	if err := c.Verify(); err != nil {
		return numbering.Compiled{}, fmt.Errorf("entitytypes: stored %s v%d number format: %w", v.Key, v.Version, err)
	}
	return c, nil
}

// currentKey is the tx memo key of an entity type's prefetched current
// definition; current is what is stored under it.
type currentKey struct{ key string }

type current struct {
	def     *metadata.Compiled
	version int
	err     error // what Current returns: ErrNotFound, or a stored row that does not scan or compile
	// format and formatErr are what NumberFormat of version returns.
	format    numbering.Compiled
	formatErr error
}

// QueueCurrent queues Current's read on b, a batch the caller sends in tx
// (TICK-648). When the batch runs, the compiled definition, or ErrNotFound,
// goes in tx's memo (tenancy.Remember), and every Current of entityKey in the
// rest of tx answers from it with no round trip. Create, Seed and Publish
// drop it, so a transaction that changes the type reads it again. A stored
// version that no longer scans or compiles is not a batch failure: Current
// returns that error, as it would have unbatched. A failed statement fails the
// batch.
func (Store) QueueCurrent(tx pgx.Tx, b *pgx.Batch, entityKey string) {
	b.Queue(versionSelect+` WHERE d.key = $1 AND v.version = d.current_version`, entityKey).
		QueryRow(func(row pgx.Row) error {
			v, err := scanVersion(row)
			if _, ok := errors.AsType[*pgconn.PgError](err); ok {
				return err // the statement failed: so does the batch
			}
			if err != nil {
				// ErrNotFound, or a row that does not scan: Current returns it.
				tenancy.Remember(tx, currentKey{entityKey}, current{err: err})
				return nil
			}
			c, err := compile(v)
			f, ferr := numberFormat(v)
			tenancy.Remember(tx, currentKey{entityKey}, current{def: c, version: v.Version, err: err, format: f, formatErr: ferr})
			return nil
		})
}

// compile compiles a stored version. A stored row that no longer compiles is
// a defect of the store, not of the caller, and is not ErrNotFound.
func compile(v *Version) (*metadata.Compiled, error) {
	key, keyed := compileKey(v)
	if keyed {
		if c, ok := compiled.get(key); ok {
			return c, nil
		}
	}
	c, err := metadata.Compile(metadata.Definition{
		Key: v.Key, Schema: v.Schema, NumberPrefix: v.NumberPrefix, NumberingMode: v.NumberingMode,
		FixedColumns: v.FixedColumns, States: v.States, Categories: v.Categories,
	})
	if err != nil {
		return nil, fmt.Errorf("entitytypes: stored %s v%d does not compile: %v", v.Key, v.Version, err) //nolint:errorlint // %v on purpose: must not match *metadata.ErrInvalidDefinition (a caller 422)
	}
	if keyed {
		c = compiled.put(key, c)
	}
	return c, nil
}

// compiledCap bounds the compile cache; a full cache is emptied, never grown.
const compiledCap = 512

// compiled holds metadata.Compile's result by the hash of everything that
// goes into it (TICK-1245): every list request compiled the stored version
// again, a fifth of the handler's CPU at 8 clients. The key is content, not
// (tenant, key, version), so one tenant's definition can never answer for
// another's. A Compiled is read only, as the QueueCurrent prefetch already
// shares it. Failures are not cached.
//
//nolint:gochecknoglobals // a process-wide cache of an immutable, content-keyed value
var compiled = &compileCache{m: map[[sha256.Size]byte]*metadata.Compiled{}}

type compileCache struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]*metadata.Compiled
}

func (c *compileCache) get(k [sha256.Size]byte) (*metadata.Compiled, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

// put stores v unless an entry exists, and returns the stored one: two
// requests that compile at once get the same value.
func (c *compileCache) put(k [sha256.Size]byte, v *metadata.Compiled) *metadata.Compiled {
	c.mu.Lock()
	defer c.mu.Unlock()
	if have, ok := c.m[k]; ok {
		return have
	}
	if len(c.m) >= compiledCap {
		clear(c.m)
	}
	c.m[k] = v
	return v
}

// compileKey hashes the inputs of metadata.Compile, length-prefixed, with no
// categories distinct from empty ones. The cache is shared by every tenant, so
// an input left out would let one tenant's definition answer for another's
// (ADR-015 D10); TestCompileKeyCoversEveryDefinitionField checks. It
// reports false when an input cannot be encoded, which skips the cache.
func compileKey(v *Version) ([sha256.Size]byte, bool) {
	fixed, err := json.Marshal(v.FixedColumns) // map keys are sorted
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	states, err := json.Marshal(v.States)
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	h := sha256.New()
	for _, p := range [][]byte{[]byte(v.Key), []byte(v.NumberPrefix), []byte(v.NumberingMode), v.Schema, fixed, states} {
		_, _ = fmt.Fprintf(h, "%d:", len(p))
		h.Write(p)
	}
	if v.Categories != nil {
		_, _ = fmt.Fprintf(h, "%d:", len(v.Categories))
		h.Write(v.Categories)
	}
	var k [sha256.Size]byte
	h.Sum(k[:0])
	return k, true
}

// checkTriggerReferences refuses next when a field that a current date.due
// version of a workflow on this entity type names is not a filterable
// format: date property of it (*TriggerReferenceError). A workflow that is
// switched off counts too, deliberately: switching it on again checks nothing
// (ADR-024 D5).
func checkTriggerReferences(ctx context.Context, tx pgx.Tx, tenantID, defID uuid.UUID, next *metadata.Compiled) error {
	rows, err := tx.Query(ctx, `
SELECT d.key, v.body->'trigger'->>'field'
FROM workflow_definitions d
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE d.tenant_id = $1 AND d.entity_definition_id = $2 AND v.trigger_on = 'date.due'`, tenantID, defID)
	if err != nil {
		return fmt.Errorf("entitytypes: read date triggers: %w", err)
	}
	refs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TriggerRef, error) {
		var (
			ref   TriggerRef
			field *string
		)
		err := r.Scan(&ref.Workflow, &field)
		if field != nil {
			ref.Field = *field
		}
		return ref, err
	})
	if err != nil {
		return fmt.Errorf("entitytypes: read date triggers: %w", err)
	}
	ok := next.DateFilterable()
	var bad []TriggerRef
	for _, r := range refs {
		if r.Field != "" && !ok[r.Field] {
			bad = append(bad, r)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	slices.SortFunc(bad, func(a, b TriggerRef) int {
		return cmp.Or(strings.Compare(a.Field, b.Field), strings.Compare(a.Workflow, b.Workflow))
	})
	return &TriggerReferenceError{Refs: bad}
}

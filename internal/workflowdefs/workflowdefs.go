// Package workflowdefs publishes and reads workflow definitions over the P3-40
// tables (PLAN-003 D-3-12, D-3-15; S11b contract D-3-29; TICK-710).
//
// Store is the API side: Publish and Get run in the caller's
// tenancy.InTenantTx, so row-level security scopes every query to the
// caller's tenant and a key of another tenant reads as ErrNotFound. Reader is
// the worker side: interp.DefinitionStore over the same tables, in
// workerguard.InTenantTx.
//
// Publish validates the body with def.Parse, checks every update_record.set
// against the trigger entity's current schema, draws the step ids server-side
// with def.AssignStepIDs (a client never supplies one) and writes one
// immutable version row. It locks the definition row, so concurrent
// publishes queue and number 1..N with no gap or duplicate.
package workflowdefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

var (
	// ErrNotFound means the tenant has no such workflow definition.
	ErrNotFound = errors.New("workflowdefs: not found")
	// ErrNoPublisher means a publish named no principal. published_by is
	// nullable in the table for seeded definitions, so this is the guard.
	ErrNoPublisher = errors.New("workflowdefs: publish needs a principal")
)

// KeyPattern is the shape of a definition key (workflow_definitions_key_check).
var KeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// stepKeyPattern is the shape of a step key (def.validKey).
var stepKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Rules of an InvalidError field. A fixed vocabulary: no rule carries input.
const (
	RuleInvalid       = "invalid"        // def.Parse refused the position
	RuleUnknownEntity = "unknown_entity" // trigger.entity is not an entity type of the tenant
	RuleUnknownField  = "unknown_field"  // update_record.set names a field the schema lacks
	RuleEntityChange  = "entity_change"  // a new version names another trigger entity
	RuleKey           = "key"            // the definition key has the wrong shape
	// RuleEntityTypeMismatch: a condition step's policy names an entity type
	// other than the trigger entity (ADR-010 D9).
	RuleEntityTypeMismatch = "entity_type_mismatch"
	// RuleDateFieldRequired: a date.due trigger's field is not a filterable
	// property of the trigger entity with format: date (ADR-019 D10).
	RuleDateFieldRequired = "date_field_required"
	// RuleNotAvailable: trigger.when uses linked, which is not built yet
	// (ADR-019-A3 A3-4), or a step has a key of checkAvailable.
	RuleNotAvailable = condition.RuleNotAvailable
)

// FieldError is one failing position. Pointer is an RFC 6901 pointer into the
// submitted body in which a step is named by its key, not its position, when
// the step has a valid key ("/steps/approve/set/priority"). It never carries a
// value.
type FieldError struct {
	Pointer string
	Rule    string
}

// InvalidError means the body is not a publishable definition. Nothing is
// written, and the caller's transaction is unusable after it.
type InvalidError struct{ Fields []FieldError }

func (e *InvalidError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = strconv.Quote(f.Pointer) + " " + f.Rule
	}
	return "workflowdefs: invalid definition at " + strings.Join(parts, ", ")
}

// Store reads and publishes workflow definitions. It holds no state beyond
// its one setting.
type Store struct {
	// CountLimit is the most already-due records a date trigger's count
	// reports before it says capped; zero is datesweep.DefaultCountLimit.
	// Tests lower it.
	CountLimit int
}

// PublishInput is one publish.
type PublishInput struct {
	Key         string
	PublishedBy uuid.UUID
	// Body is the request body: a workflow definition in format v1. It is
	// stored as these exact bytes.
	Body []byte
	// DryRun runs every check and the count and writes nothing: the Version
	// returned has only DateTrigger set (nil for another trigger).
	DryRun bool
	// IncludeAlreadyDue asks that the first sweep of a new or changed date
	// trigger has no lower bound, so records already due start. It is refused
	// for another trigger (/trigger/on, invalid) and has no effect on a
	// republish of the same field and offset.
	IncludeAlreadyDue bool
	// FieldMasked, when set, is asked before the count; a masked trigger
	// field is not counted (already_due is nil).
	FieldMasked FieldMasked
}

// DateTrigger is what a publish, or a trial run of it, says about a date.due
// trigger (ADR-019 D11).
type DateTrigger struct {
	// AlreadyDue is the records whose due date is today or earlier and that
	// have not fired for the definition, whether or not when holds, up to the
	// limit. Nil while the field's index is not readable.
	AlreadyDue *datesweep.DueCount
	// Included is true only if this publish set the state to include them.
	Included bool
}

// Version is one published version.
type Version struct {
	Key string
	// Entity is the key of the trigger entity type.
	Entity  string
	Version int
	// Current is true while the definition's current_version is Version.
	Current bool
	// ID is the version id a workflow is pinned to (D-3-12).
	ID uuid.UUID
	// Body is the exact bytes that were published.
	Body        json.RawMessage
	BodySHA256  [sha256.Size]byte
	StepIDs     map[string]uuid.UUID
	PublishedAt time.Time
	// DateTrigger is set by Publish for a date.due version, and is nil for
	// every other trigger and for a Version that Get returns.
	DateTrigger *DateTrigger
}

// SHA256Hex is BodySHA256 in lowercase hex.
func (v *Version) SHA256Hex() string { return hex.EncodeToString(v.BodySHA256[:]) }

const versionSelect = `
SELECT d.key, e.key, v.id, v.version, d.current_version, v.body::text, v.body_sha256, v.step_ids, v.published_at
FROM workflow_definitions d
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id
JOIN entity_definitions e ON e.tenant_id = d.tenant_id AND e.id = d.entity_definition_id`

func scanVersion(row pgx.Row) (*Version, error) {
	var (
		v    Version
		body string
		sum  []byte
		ids  map[string]uuid.UUID
		cur  int
	)
	err := row.Scan(&v.Key, &v.Entity, &v.ID, &v.Version, &cur, &body, &sum, &ids, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: read version: %w", err)
	}
	if len(sum) != sha256.Size {
		return nil, errors.New("workflowdefs: stored body_sha256 has the wrong length")
	}
	v.Body = json.RawMessage(body)
	copy(v.BodySHA256[:], sum)
	v.StepIDs = ids
	v.Current = cur == v.Version
	return &v, nil
}

// GetCurrent returns the current version of the definition, or ErrNotFound.
func (Store) GetCurrent(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (*Version, error) {
	if !KeyPattern.MatchString(key) {
		return nil, ErrNotFound // cannot exist, and must not reach the database
	}
	return scanVersion(tx.QueryRow(ctx, versionSelect+` WHERE d.tenant_id = $1 AND d.key = $2 AND v.version = d.current_version`, tenantID, key))
}

// Publish writes the next version of the definition named key and makes it
// current, creating the definition with version 1 when the tenant has none.
// It runs in the caller's transaction and locks the definition row, so
// concurrent publishes queue and number 1..N with no gap or duplicate.
//
// It returns ErrNoPublisher, or *InvalidError when the key or the body is not
// publishable; nothing is written then, and the caller's transaction is
// unusable after any error. Steps and signals keep the id the previous
// version gave their key and a new key draws a new one (def.AssignStepIDs).
func (s Store) Publish(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in PublishInput) (*Version, error) {
	if in.PublishedBy == uuid.Nil {
		return nil, ErrNoPublisher
	}
	if !KeyPattern.MatchString(in.Key) {
		return nil, &InvalidError{Fields: []FieldError{{Pointer: "/key", Rule: RuleKey}}}
	}
	d, err := def.Parse(in.Body)
	if err != nil {
		if inv, ok := errors.AsType[*def.ErrInvalidDefinition](err); ok {
			fields := parseFields(in.Body, inv.Paths)
			for i := range fields { // one per path, in order
				fields[i].Rule = inv.Rule(inv.Paths[i])
			}
			return nil, &InvalidError{Fields: fields}
		}
		return nil, err
	}

	if bad := append(checkAvailable(d), checkPolicyEntities(d)...); len(bad) > 0 {
		return nil, &InvalidError{Fields: bad}
	}
	isDate := d.Trigger.On == def.OnDateDue
	if in.IncludeAlreadyDue && !isDate {
		return nil, &InvalidError{Fields: []FieldError{{Pointer: "/trigger/on", Rule: RuleInvalid}}}
	}

	// A date.due trigger reads the entity type row FOR SHARE first: entity
	// type publish locks it FOR UPDATE, so a publish of this trigger and an
	// un-flag of its field cannot pass each other.
	entityID, err := entityID(ctx, tx, tenantID, d.Trigger.Entity, isDate)
	if err != nil {
		return nil, err
	}
	compiled, _, err := entitytypes.Store{}.Current(ctx, tx, d.Trigger.Entity)
	if err != nil {
		if errors.Is(err, entitytypes.ErrNotFound) {
			return nil, &InvalidError{Fields: []FieldError{{Pointer: "/trigger/entity", Rule: RuleUnknownEntity}}}
		}
		return nil, fmt.Errorf("workflowdefs: read trigger entity: %w", err)
	}
	bad := checkSets(d, compiled.PropertyTypes())
	bad = append(bad, checkTrigger(d, compiled)...)
	if len(bad) > 0 {
		return nil, &InvalidError{Fields: bad}
	}

	if in.DryRun {
		return s.dryRun(ctx, tx, tenantID, in, d, entityID)
	}

	// Create the definition if it is new. A concurrent first publish of the
	// same key waits on the unique index, does nothing, and queues on the row
	// lock below with every later publish.
	newDefID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: definition id: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
VALUES ($1, $2, $3, $4, 1, $5)
ON CONFLICT (tenant_id, key) DO NOTHING`, tenantID, newDefID, in.Key, entityID, in.PublishedBy); err != nil {
		return nil, fmt.Errorf("workflowdefs: create definition: %w", err)
	}
	var (
		defID    uuid.UUID
		defEntry uuid.UUID
	)
	if err := tx.QueryRow(ctx, `
SELECT id, entity_definition_id FROM workflow_definitions WHERE tenant_id = $1 AND key = $2 FOR UPDATE`, tenantID, in.Key).Scan(&defID, &defEntry); err != nil {
		return nil, fmt.Errorf("workflowdefs: lock definition: %w", err)
	}
	if defEntry != entityID {
		// A definition belongs to one entity type for life (its trigger index
		// and the sink read it so); a new type is a new definition.
		return nil, &InvalidError{Fields: []FieldError{{Pointer: "/trigger/entity", Rule: RuleEntityChange}}}
	}

	// The next number follows the highest version, which the row lock makes
	// stable until this transaction ends.
	var (
		number  int
		prevIDs map[string]uuid.UUID
		prevRaw []byte
	)
	if err := tx.QueryRow(ctx, `
SELECT coalesce(max(version), 0) + 1 FROM workflow_definition_versions WHERE definition_id = $1`, defID).Scan(&number); err != nil {
		return nil, fmt.Errorf("workflowdefs: next version: %w", err)
	}
	if number > 1 {
		var prevBody string
		if err := tx.QueryRow(ctx, `
SELECT step_ids, body::jsonb::text FROM workflow_definition_versions WHERE definition_id = $1 AND version = $2`,
			defID, number-1).Scan(&prevIDs, &prevBody); err != nil {
			return nil, fmt.Errorf("workflowdefs: read previous version: %w", err)
		}
		prevRaw = []byte(prevBody)
	}
	stepIDs, err := def.AssignStepIDs(d, prevIDs)
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: assign step ids: %w", err)
	}
	ids, err := json.Marshal(stepIDs)
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: encode step ids: %w", err)
	}
	sum := sha256.Sum256(in.Body)
	verID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: version id: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO workflow_definition_versions
  (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id, published_by)
VALUES ($1, $2, $3, $4, $5::json, $6, $7::jsonb, $8, $9, $10)`,
		tenantID, verID, defID, number, string(in.Body), sum[:], string(ids), d.Trigger.On, entityID, in.PublishedBy); err != nil {
		return nil, fmt.Errorf("workflowdefs: insert version: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE workflow_definitions SET current_version = $1, updated_at = now() WHERE id = $2`, number, defID); err != nil {
		return nil, fmt.Errorf("workflowdefs: set current version: %w", err)
	}
	var include *bool
	if isDate {
		include = &in.IncludeAlreadyDue
	}
	if err := auditVersion(ctx, tx, defID, number, prevRaw, sum, in.PublishedBy, include); err != nil {
		return nil, err
	}
	dt, err := s.dateState(ctx, tx, tenantID, defID, entityID, d, prevRaw, in.IncludeAlreadyDue, in.FieldMasked)
	if err != nil {
		return nil, err
	}
	out, err := scanVersion(tx.QueryRow(ctx, versionSelect+` WHERE d.tenant_id = $1 AND d.key = $2 AND v.version = $3`, tenantID, in.Key, number))
	if err != nil {
		return nil, err
	}
	out.DateTrigger = dt
	return out, nil
}

// dryRun answers a trial publish: the count a real one would report, and
// nothing written. The definition is read, not created.
func (s Store) dryRun(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in PublishInput, d *def.Definition, entityID uuid.UUID) (*Version, error) {
	defID := uuid.Nil
	var defEntity uuid.UUID
	switch err := tx.QueryRow(ctx, `
SELECT id, entity_definition_id FROM workflow_definitions WHERE tenant_id = $1 AND key = $2`, tenantID, in.Key).Scan(&defID, &defEntity); {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, fmt.Errorf("workflowdefs: read definition: %w", err)
	case defEntity != entityID:
		return nil, &InvalidError{Fields: []FieldError{{Pointer: "/trigger/entity", Rule: RuleEntityChange}}}
	}
	if d.Trigger.On != def.OnDateDue {
		return &Version{}, nil
	}
	already, err := s.count(ctx, tx, tenantID, defID, entityID, d, in.FieldMasked)
	if err != nil {
		return nil, err
	}
	return &Version{DateTrigger: &DateTrigger{AlreadyDue: already}}, nil
}

// FieldMasked reports whether the caller may not read a field of an entity
// type; the already-due count is a count on that field (P3-34).
type FieldMasked func(ctx context.Context, tx pgx.Tx, entity, field string) (bool, error)

// count is the date trigger's already-due count: datesweep.CountDue, the
// query the first sweep reads, for the tenant's today. A field masked from
// the caller is not counted: nil, as for an index that is not ready, so the
// count cannot be used to read the date by moving the offset.
func (s Store) count(ctx context.Context, tx pgx.Tx, tenantID, defID, entityID uuid.UUID, d *def.Definition, masked FieldMasked) (*datesweep.DueCount, error) {
	if masked != nil {
		hidden, err := masked(ctx, tx, d.Trigger.Entity, d.Trigger.Field)
		if err != nil {
			return nil, err
		}
		if hidden {
			return nil, nil
		}
	}
	today, err := tenantToday(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}
	return datesweep.CountDue(ctx, tx, tenantID, defID, entityID, d.Trigger.Field, d.Trigger.OffsetDays(), today, s.CountLimit)
}

// tenantToday is the tenant's current date as midnight UTC.
func tenantToday(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (time.Time, error) {
	var zone string
	if err := tx.QueryRow(ctx, `SELECT time_zone FROM tenants WHERE id = $1`, tenantID).Scan(&zone); err != nil {
		return time.Time{}, fmt.Errorf("workflowdefs: read time zone: %w", err)
	}
	return datesweep.Today(time.Now(), zone)
}

// dateState keeps date_sweep_state in step with the version just written
// (ADR-019 D11), in the publish's transaction. A new date trigger, or a
// changed field or offset, resets the row: sweep_from and swept_through are
// the tenant's today, both NULL with include, and last_completed_at is
// now() either way, so a sweep running with the old state finds it changed
// and does not finish over the reset (P19-04 NB-1). The same field and offset
// leave the row alone. A version with no date trigger deletes it. It then
// starts the tenant's chain for a date trigger. It returns nil for another
// trigger.
func (s Store) dateState(ctx context.Context, tx pgx.Tx, tenantID, defID, entityID uuid.UUID, d *def.Definition, prevBody []byte, include bool, masked FieldMasked) (*DateTrigger, error) {
	if d.Trigger.On != def.OnDateDue {
		if _, err := tx.Exec(ctx, `DELETE FROM date_sweep_state WHERE tenant_id = $1 AND definition_id = $2`, tenantID, defID); err != nil {
			return nil, fmt.Errorf("workflowdefs: delete date sweep state: %w", err)
		}
		return nil, nil
	}
	same := false
	if prevBody != nil {
		if p, err := def.Parse(prevBody); err == nil {
			same = p.Trigger.On == def.OnDateDue && p.Trigger.Field == d.Trigger.Field && p.Trigger.OffsetDays() == d.Trigger.OffsetDays()
		}
	}
	if same {
		if err := tx.QueryRow(ctx, `SELECT true FROM date_sweep_state WHERE tenant_id = $1 AND definition_id = $2`, tenantID, defID).Scan(&same); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("workflowdefs: read date sweep state: %w", err)
		} else if errors.Is(err, pgx.ErrNoRows) {
			same = false
		}
	}
	dt := &DateTrigger{}
	if !same {
		var from *time.Time
		if !include {
			today, err := tenantToday(ctx, tx, tenantID)
			if err != nil {
				return nil, err
			}
			from = &today
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO date_sweep_state (tenant_id, definition_id, sweep_from, swept_through, last_completed_at)
VALUES ($1, $2, $3::date, $3::date, now())
ON CONFLICT (tenant_id, definition_id) DO UPDATE
SET sweep_from = EXCLUDED.sweep_from, swept_through = EXCLUDED.swept_through, last_completed_at = now()`,
			tenantID, defID, from); err != nil {
			return nil, fmt.Errorf("workflowdefs: reset date sweep state: %w", err)
		}
		dt.Included = include
	}
	if err := datesweep.EnsureChain(ctx, tx, tenantID); err != nil {
		return nil, fmt.Errorf("workflowdefs: ensure date sweep chain: %w", err)
	}
	already, err := s.count(ctx, tx, tenantID, defID, entityID, d, masked)
	if err != nil {
		return nil, err
	}
	dt.AlreadyDue = already
	return dt, nil
}

// entityID is the id of the tenant's entity type key; an unknown key is a 422
// at /trigger/entity.
func entityID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, share bool) (uuid.UUID, error) {
	q := `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`
	if share {
		q += ` FOR SHARE`
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, q, tenantID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, &InvalidError{Fields: []FieldError{{Pointer: "/trigger/entity", Rule: RuleUnknownEntity}}}
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("workflowdefs: read trigger entity id: %w", err)
	}
	return id, nil
}

// checkSets reports every update_record.set field the trigger entity's schema
// has no top-level property for. Positions name the step by its key.
func checkSets(d *def.Definition, props map[string]string) []FieldError {
	var bad []FieldError
	for i := range d.Steps {
		s := &d.Steps[i]
		if s.Type != def.TypeUpdateRecord {
			continue
		}
		fields := make([]string, 0, len(s.Set))
		for f := range s.Set {
			fields = append(fields, f)
		}
		slices.Sort(fields)
		for _, f := range fields {
			if _, ok := props[f]; !ok {
				bad = append(bad, FieldError{Pointer: "/steps/" + s.Key + "/set/" + escape(f), Rule: RuleUnknownField})
			}
		}
	}
	return bad
}

// checkTrigger reports a when leaf that names a property the trigger entity
// lacks (/trigger/when/..., unknown_field) and a date.due field that is not a
// filterable property with format: date (/trigger/field, date_field_required).
// A when value of the wrong type is not checked: it is never equal, as in a
// condition step.
func checkTrigger(d *def.Definition, compiled *metadata.Compiled) []FieldError {
	var bad []FieldError
	if d.Trigger.When != nil {
		props := compiled.PropertyTypes()
		for _, ref := range d.Trigger.When.Properties() {
			if _, ok := props[ref.Property]; !ok {
				bad = append(bad, FieldError{Pointer: "/trigger/when" + ref.Pointer, Rule: RuleUnknownField})
			}
		}
	}
	if d.Trigger.On == def.OnDateDue && !compiled.DateFilterable()[d.Trigger.Field] {
		bad = append(bad, FieldError{Pointer: "/trigger/field", Rule: RuleDateFieldRequired})
	}
	return bad
}

// maxFieldErrors caps the problems one refused publish reports.
const maxFieldErrors = 100

// checkAvailable refuses the step keys the engine runs but no version may have
// yet: an end step's result and an update_record step's on_rejected (ADR-024
// D12, D14). Only publish refuses them: a stored version that has them loads
// and runs.
func checkAvailable(d *def.Definition) []FieldError {
	var bad []FieldError
	for _, s := range d.Steps {
		if s.OnRejected != "" {
			bad = append(bad, FieldError{Pointer: "/steps/" + s.Key + "/on_rejected", Rule: RuleNotAvailable})
		}
		if s.Result != "" {
			bad = append(bad, FieldError{Pointer: "/steps/" + s.Key + "/result", Rule: RuleNotAvailable})
		}
	}
	return bad
}

// checkPolicyEntities refuses every condition step whose policy test names an
// entity type other than the trigger entity. It does not look the policy up:
// references resolve at run time (ADR-010 D9).
func checkPolicyEntities(d *def.Definition) []FieldError {
	var bad []FieldError
	for _, s := range d.Steps {
		if s.Type == def.TypeCondition && s.Policy != nil && s.Policy.EntityType != d.Trigger.Entity {
			bad = append(bad, FieldError{Pointer: "/steps/" + s.Key + "/policy/entity_type", Rule: RuleEntityTypeMismatch})
		}
	}
	return bad
}

// parseFields turns def.Parse's index pointers into FieldErrors, naming each
// step by its key when the submitted step has a well-formed one.
func parseFields(body []byte, paths []string) []FieldError {
	// def.Parse sorts and de-duplicates, so the same body always keeps the
	// same first maxFieldErrors.
	paths = paths[:min(len(paths), maxFieldErrors)]
	var doc struct {
		Steps []struct {
			Key any `json:"key"`
		} `json:"steps"`
	}
	_ = json.Unmarshal(body, &doc) // Parse accepted nothing here, so a failure leaves no keys
	out := make([]FieldError, len(paths))
	for i, p := range paths {
		out[i] = FieldError{Pointer: p, Rule: RuleInvalid}
		rest, ok := strings.CutPrefix(p, "/steps/")
		if !ok {
			continue
		}
		idx, tail, _ := strings.Cut(rest, "/")
		n, err := strconv.Atoi(idx)
		if err != nil || n < 0 || n >= len(doc.Steps) {
			continue
		}
		if k, ok := doc.Steps[n].Key.(string); ok && stepKeyPattern.MatchString(k) {
			out[i].Pointer = "/steps/" + k
			if tail != "" {
				out[i].Pointer += "/" + tail
			}
		}
	}
	return out
}

// escape is RFC 6901 escaping of one token.
func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// auditVersion writes the config-domain entry of the version just inserted in
// tx: create for version 1, publish after. Its diff is built from the stored
// jsonb forms, never from the request bytes.
func auditVersion(ctx context.Context, tx pgx.Tx, defID uuid.UUID, version int, prev []byte, sum [sha256.Size]byte, by uuid.UUID, include *bool) error {
	var after string
	if err := tx.QueryRow(ctx, `
SELECT body::jsonb::text FROM workflow_definition_versions WHERE definition_id = $1 AND version = $2`,
		defID, version).Scan(&after); err != nil {
		return fmt.Errorf("workflowdefs: read body as jsonb: %w", err)
	}
	diff, err := jsondiff.Diff(prev, json.RawMessage(after))
	if err != nil {
		return fmt.Errorf("workflowdefs: diff body: %w", err)
	}
	if include != nil {
		// The request's include_already_due is not in the body, so the diff
		// carries it as one more operation, answering "why did old dates
		// fire?". No body member can be named this: the body's top level
		// is closed.
		diff, err = withIncludeOp(diff, *include)
		if err != nil {
			return err
		}
	}
	action := audit.ActionCreate
	var vBefore *int64
	if version > 1 {
		action = audit.ActionPublish
		vb := int64(version - 1)
		vBefore = &vb
	}
	va := int64(version)
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        action,
		SubjectType:   audit.SubjectWorkflowDefinition,
		SubjectID:     defID,
		VersionBefore: vBefore,
		VersionAfter:  &va,
		Actor:         audit.Actor{PrincipalID: &by},
		Source:        audit.SourceUser,
		ContentSHA256: &sum,
		Diff:          diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("workflowdefs: audit: %w", err)
	}
	return nil
}

// withIncludeOp appends {"op":"add","path":"/include_already_due","value":b}
// to an RFC 6902 patch.
func withIncludeOp(diff []byte, b bool) ([]byte, error) {
	var ops []json.RawMessage
	if len(diff) > 0 {
		if err := json.Unmarshal(diff, &ops); err != nil {
			return nil, fmt.Errorf("workflowdefs: read diff: %w", err)
		}
	}
	op, err := json.Marshal(map[string]any{"op": "add", "path": "/include_already_due", "value": b})
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: encode diff: %w", err)
	}
	out, err := json.Marshal(append(ops, op))
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: encode diff: %w", err)
	}
	return out, nil
}

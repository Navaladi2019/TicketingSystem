package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Person is who saved a draft or published a version. DisplayName is nil for
// a principal without one.
type Person struct {
	ID          uuid.UUID
	DisplayName *string
}

// Trigger is what the current version, or the draft of a key that has only a
// draft, starts on. Field and Offset are set for date.due only.
type Trigger struct {
	On            string
	Field, Offset *string
}

// Summary is one workflow of the list. A key that has only a draft has
// CurrentVersion 0, no PublishedAt, and the draft's name, Entity and Trigger.
// Entity and Trigger are each nil where the draft has none or a malformed one.
type Summary struct {
	Key            string
	Name           *string
	Entity         *string
	Enabled        bool
	CurrentVersion int
	PublishedAt    *time.Time
	Trigger        *Trigger
	Draft          *DraftSummary
}

// DraftSummary is the list's view of a draft.
type DraftSummary struct {
	BaseVersion int
	UpdatedAt   time.Time
}

// Both halves of keys are ordered and limited before the union, so a page
// reads at most two pages' worth of index entries. $4 is false for a caller
// who may not read drafts: neither half then sees one, and pages stay full.
// Only a date trigger has a field and an offset, so no other version's body is
// parsed. The draft's body is read only for a key that has only a draft, and as
// text: it may hold U+0000, which json's -> refuses, and one such draft would
// fail the whole page.
const listSQL = `
WITH keys AS (
    SELECT key FROM (
        (SELECT key FROM workflow_definitions WHERE tenant_id = $1 AND key > $2 ORDER BY key LIMIT $3)
        UNION
        (SELECT key FROM workflow_drafts WHERE $4 AND tenant_id = $1 AND key > $2 ORDER BY key LIMIT $3)
    ) k ORDER BY key LIMIT $3
)
SELECT k.key, CASE WHEN d.id IS NULL THEN w.name ELSE v.name END, e.key, coalesce(d.enabled, true), coalesce(d.current_version, 0),
       v.published_at, v.trigger_on, 
       CASE WHEN v.trigger_on = '` + def.OnDateDue + `' THEN v.body->'trigger'->>'field' END,
       CASE WHEN v.trigger_on = '` + def.OnDateDue + `' THEN v.body->'trigger'->>'offset' END,
       w.base_version, w.updated_at, CASE WHEN d.id IS NULL THEN w.body::text END
FROM keys k
LEFT JOIN workflow_definitions d ON d.tenant_id = $1 AND d.key = k.key
LEFT JOIN workflow_definition_versions v ON v.tenant_id = $1 AND v.definition_id = d.id AND v.version = d.current_version
LEFT JOIN entity_definitions e ON e.tenant_id = $1 AND e.id = d.entity_definition_id
LEFT JOIN workflow_drafts w ON $4 AND w.tenant_id = $1 AND w.key = k.key
ORDER BY k.key`

// List returns up to limit workflows with a key after after, by key. Without
// drafts, keys that have only a draft are left out and no Draft is set.
func (Store) List(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, after string, limit int, drafts bool) ([]Summary, error) {
	rows, err := tx.Query(ctx, listSQL, tenantID, after, limit, drafts)
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: list: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Summary, error) {
		var (
			s             Summary
			on            *string
			field, offset *string
			base          *int
			updated       *time.Time
			body          []byte
		)
		err := row.Scan(&s.Key, &s.Name, &s.Entity, &s.Enabled, &s.CurrentVersion, &s.PublishedAt, &on, &field, &offset, &base, &updated, &body)
		if on != nil {
			s.Trigger = &Trigger{On: *on, Field: field, Offset: offset}
		}
		if body != nil {
			s.Entity, s.Trigger = draftTrigger(body)
		}
		if base != nil && updated != nil {
			s.Draft = &DraftSummary{BaseVersion: *base, UpdatedAt: *updated}
		}
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: list: %w", err)
	}
	return out, nil
}

// triggerFieldPattern is schema.json's pattern of a date trigger's field.
var triggerFieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// draftTrigger reads the entity and the trigger of a draft's body, which may
// be no valid definition. Each is nil when a member it needs is missing or
// malformed.
func draftTrigger(body []byte) (entity *string, trigger *Trigger) {
	var doc, members map[string]json.RawMessage
	if json.Unmarshal(body, &doc) != nil || json.Unmarshal(doc["trigger"], &members) != nil {
		return nil, nil
	}
	text := func(name string) (s string) {
		_ = json.Unmarshal(members[name], &s) // "" is malformed for every member
		return s
	}
	if e := text("entity"); KeyPattern.MatchString(e) {
		entity = &e
	}
	t := Trigger{On: text("on")}
	if !slices.Contains(def.Triggers(), t.On) {
		return entity, nil
	}
	if t.On == def.OnDateDue {
		field, offset := text("field"), text("offset")
		if !triggerFieldPattern.MatchString(field) || !def.ValidOffset(offset) {
			return entity, nil
		}
		t.Field, t.Offset = &field, &offset
	}
	return entity, &t
}

// VersionSummary is one version of the versions list. PublishedBy is nil for
// a version nobody published, such as a seeded one.
type VersionSummary struct {
	Version     int
	Current     bool
	Name        *string
	PublishedAt time.Time
	PublishedBy *Person
}

// ListVersions returns up to limit versions of the workflow below before
// (0: from the newest), newest first, or ErrNotFound for a key that was never
// published.
func (Store) ListVersions(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, before, limit int) ([]VersionSummary, error) {
	if !KeyPattern.MatchString(key) {
		return nil, ErrNotFound
	}
	var (
		id      uuid.UUID
		current int
	)
	err := tx.QueryRow(ctx, `SELECT id, current_version FROM workflow_definitions WHERE tenant_id = $1 AND key = $2`, tenantID, key).Scan(&id, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: list versions: %w", err)
	}
	if before == 0 {
		before = math.MaxInt32 // one comparison, so that any plan reads only the page
	}
	rows, err := tx.Query(ctx, `
SELECT v.version, v.name, v.published_at, v.published_by, p.display_name
FROM workflow_definition_versions v
LEFT JOIN principals p ON p.tenant_id = v.tenant_id AND p.id = v.published_by
WHERE v.tenant_id = $1 AND v.definition_id = $2 AND v.version < $3
ORDER BY v.version DESC LIMIT $4`, tenantID, id, before, limit)
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: list versions: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (VersionSummary, error) {
		var (
			v    VersionSummary
			by   *uuid.UUID
			name *string
		)
		err := row.Scan(&v.Version, &v.Name, &v.PublishedAt, &by, &name)
		if by != nil {
			v.PublishedBy = &Person{ID: *by, DisplayName: name}
		}
		v.Current = v.Version == current
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: list versions: %w", err)
	}
	return out, nil
}

// Shown is what the builder shows of a draft or a version and nothing that
// runs reads: names, and the layout as the stored bytes (nil without one).
// Labels and ResultLabels are never nil when read from the store.
type Shown struct {
	Name         *string
	Labels       map[string]string
	ResultLabels map[string]string
	Layout       json.RawMessage
}

// GetVersion returns version n of the workflow, or ErrNotFound.
func (Store) GetVersion(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, n int) (*Version, *Shown, error) {
	if !KeyPattern.MatchString(key) || n < 1 {
		return nil, nil, ErrNotFound
	}
	v, err := scanVersion(tx.QueryRow(ctx, versionSelect+` WHERE d.tenant_id = $1 AND d.key = $2 AND v.version = $3`, tenantID, key, n))
	if err != nil {
		return nil, nil, err
	}
	s, err := versionShown(ctx, tx, tenantID, v.ID)
	return v, s, err
}

// versionShown reads what the builder shows of the version with this id.
func versionShown(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (*Shown, error) {
	var (
		s      Shown
		layout *string
	)
	if err := tx.QueryRow(ctx, `
SELECT name, coalesce(labels, '{}'), coalesce(result_labels, '{}'), layout::text FROM workflow_definition_versions WHERE tenant_id = $1 AND id = $2`,
		tenantID, id).Scan(&s.Name, &s.Labels, &s.ResultLabels, &layout); err != nil {
		return nil, fmt.Errorf("workflowdefs: read version: %w", err)
	}
	if layout != nil {
		s.Layout = json.RawMessage(*layout)
	}
	return &s, nil
}

// nextShown is what the version after prev, with the body d, shows: that of
// draft if set, or else of prev, without the labels d has no use for.
func nextShown(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, prev version, draft *Draft, d *def.Definition) (Shown, error) {
	switch {
	case draft != nil:
		return draft.keptBy(d), nil
	case prev.number == 0:
		return Shown{}.keptBy(d), nil
	}
	s, err := versionShown(ctx, tx, tenantID, prev.id)
	if err != nil {
		return Shown{}, err
	}
	return s.keptBy(d), nil
}

// checkShown refuses a version that shows a secret (ADR-004 R6). The audit
// entry holds only the body, so nothing else looks here. It checks all of s,
// not the change: a version can be older than this check. The error is
// *audit.ErrSecretInDiff, its path the place in {name, labels, result_labels,
// layout}, or one that wraps jsondiff.ErrTooLarge.
func checkShown(s Shown) error {
	doc, err := json.Marshal(map[string]any{"name": s.Name, "labels": s.Labels, "result_labels": s.ResultLabels, "layout": s.Layout})
	if err != nil {
		return fmt.Errorf("workflowdefs: encode names and layout: %w", err)
	}
	diff, err := jsondiff.Diff(nil, doc)
	if err != nil {
		return fmt.Errorf("workflowdefs: names and layout: %w", err)
	}
	if err := secrets.Check(diff, nil, secrets.DomainConfig); err != nil {
		return fmt.Errorf("workflowdefs: names and layout: %w", err)
	}
	return nil
}

// keptBy is s without the labels of steps and results that d does not have.
func (s Shown) keptBy(d *def.Definition) Shown {
	steps, results := map[string]string{}, map[string]string{}
	for i := range d.Steps {
		if l, ok := s.Labels[d.Steps[i].Key]; ok {
			steps[d.Steps[i].Key] = l
		}
		if l, ok := s.ResultLabels[d.Steps[i].Result]; ok && d.Steps[i].Result != "" {
			results[d.Steps[i].Result] = l
		}
	}
	s.Labels, s.ResultLabels = steps, results
	return s
}

// columns encodes the labels and the layout for the database, nil without a
// layout.
func (s Shown) columns() (labels, resultLabels string, layout *string, err error) {
	l, err := json.Marshal(nonNil(s.Labels))
	if err != nil {
		return "", "", nil, fmt.Errorf("workflowdefs: encode labels: %w", err)
	}
	r, err := json.Marshal(nonNil(s.ResultLabels))
	if err != nil {
		return "", "", nil, fmt.Errorf("workflowdefs: encode result labels: %w", err)
	}
	if s.Layout != nil {
		text := string(s.Layout)
		layout = &text
	}
	return string(l), string(r), layout, nil
}

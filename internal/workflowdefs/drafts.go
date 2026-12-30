package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Limits of a draft. The sizes are the CHECKs of workflow_drafts.
const (
	MaxDraftBodyBytes   = 1 << 20
	MaxDraftLayoutBytes = 256 << 10
	MaxDraftLabelsBytes = 64 << 10
	MaxDraftNameChars   = 200
	// MaxDrafts is the most drafts a tenant has at once.
	MaxDrafts = 500
)

// ErrTooManyDrafts means a create found MaxDrafts drafts in the tenant.
var ErrTooManyDrafts = errors.New("workflowdefs: too many drafts")

// Draft is the one saved draft of a workflow, shared by the tenant's admins.
// Body is the bytes that were saved and may be no valid definition.
type Draft struct {
	Key string
	// ID is new for each created draft, so an ETag of a discarded draft never
	// fits the next one.
	ID          uuid.UUID
	Body        json.RawMessage
	BaseVersion int
	Version     int64
	UpdatedBy   Person
	UpdatedAt   time.Time
	Shown
}

// ETag is the draft's entity tag: opaque to a client.
func (d *Draft) ETag() string {
	return `"` + d.ID.String() + "-" + strconv.FormatInt(d.Version, 10) + `"`
}

// DraftConflictError means the draft is not the one the caller named, or a
// create found one. Current is the draft there is.
type DraftConflictError struct{ Current *Draft }

func (e *DraftConflictError) Error() string { return "workflowdefs: the draft has changed" }

// DraftInput is one save. It replaces the whole draft.
type DraftInput struct {
	Key     string
	SavedBy uuid.UUID
	// IfMatch is the ETags the caller accepts; empty creates the draft.
	IfMatch []string
	Body    json.RawMessage
	// BaseVersion is wide so that a number no version can have is refused
	// here and not by the column.
	BaseVersion int64
	Shown
}

// getDraft reads the draft; lock holds its row until the transaction ends. The
// lock is a statement of its own: after a wait for another save, FOR UPDATE on
// the read would see that save's row beside the principal of the one before.
func getDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, lock bool) (*Draft, error) {
	if lock {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM workflow_drafts WHERE tenant_id = $1 AND key = $2 FOR UPDATE`, tenantID, key).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("workflowdefs: lock draft: %w", err)
		}
	}
	var (
		d      = Draft{Key: key}
		body   string
		layout *string
	)
	err := tx.QueryRow(ctx, `
SELECT w.id, w.body::text, w.layout::text, w.name, w.labels, w.result_labels, w.base_version, w.version, w.updated_by, p.display_name, w.updated_at
FROM workflow_drafts w
LEFT JOIN principals p ON p.tenant_id = w.tenant_id AND p.id = w.updated_by
WHERE w.tenant_id = $1 AND w.key = $2`, tenantID, key).Scan(&d.ID, &body, &layout, &d.Name, &d.Labels, &d.ResultLabels, &d.BaseVersion, &d.Version,
		&d.UpdatedBy.ID, &d.UpdatedBy.DisplayName, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("workflowdefs: read draft: %w", err)
	}
	d.Body = json.RawMessage(body)
	if layout != nil {
		d.Layout = json.RawMessage(*layout)
	}
	return &d, nil
}

// GetDraft returns the workflow's draft, or ErrNotFound.
func (Store) GetDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (*Draft, error) {
	if !KeyPattern.MatchString(key) {
		return nil, ErrNotFound
	}
	return getDraft(ctx, tx, tenantID, key, false)
}

// SaveDraft creates the draft, or replaces the one IfMatch names, and returns
// it as GetDraft does. The caller has checked the sizes and the key's shape.
//
// It returns ErrNotFound for an IfMatch without a draft, *DraftConflictError,
// *InvalidError for a base version that is neither 0 nor a published version
// of the key, and ErrTooManyDrafts. Nothing is written then. A draft writes
// no audit entry: it changes nothing that runs (ADR-024 D1).
func (Store) SaveDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in DraftInput) (*Draft, error) {
	create := len(in.IfMatch) == 0
	if create {
		// Creates of one tenant queue here, so two of them can neither both
		// make the key's draft nor both take the last free place.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('workflow_drafts:create:' || $1::text, 0))`, tenantID); err != nil {
			return nil, fmt.Errorf("workflowdefs: lock drafts: %w", err)
		}
	}
	old, err := getDraft(ctx, tx, tenantID, in.Key, true)
	switch {
	case err == nil && (create || !slices.Contains(in.IfMatch, old.ETag())):
		return nil, &DraftConflictError{old}
	case err != nil && (!create || !errors.Is(err, ErrNotFound)):
		return nil, err
	}
	if err := checkBaseVersion(ctx, tx, tenantID, in.Key, in.BaseVersion); err != nil {
		return nil, err
	}
	labels, results, layout, err := in.columns()
	if err != nil {
		return nil, err
	}
	if create {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM workflow_drafts WHERE tenant_id = $1`, tenantID).Scan(&n); err != nil {
			return nil, fmt.Errorf("workflowdefs: count drafts: %w", err)
		}
		if n >= MaxDrafts {
			return nil, ErrTooManyDrafts
		}
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("workflowdefs: draft id: %w", err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO workflow_drafts (tenant_id, key, id, body, layout, name, labels, result_labels, base_version, created_by, updated_by)
VALUES ($1, $2, $3, $4::json, $5::json, $6, $7::jsonb, $8::jsonb, $9, $10, $10)`,
			tenantID, in.Key, id, string(in.Body), layout, in.Name, labels, results, in.BaseVersion, in.SavedBy); err != nil {
			return nil, fmt.Errorf("workflowdefs: create draft: %w", err)
		}
	} else if _, err := tx.Exec(ctx, `
UPDATE workflow_drafts SET body = $3::json, layout = $4::json, name = $5, labels = $6::jsonb, result_labels = $7::jsonb, base_version = $8,
       version = version + 1, updated_by = $9, updated_at = now()
WHERE tenant_id = $1 AND key = $2`,
		tenantID, in.Key, string(in.Body), layout, in.Name, labels, results, in.BaseVersion, in.SavedBy); err != nil {
		return nil, fmt.Errorf("workflowdefs: replace draft: %w", err)
	}
	return getDraft(ctx, tx, tenantID, in.Key, false)
}

// DeleteDraft discards the draft an ETag of ifMatch names. It returns
// ErrNotFound or *DraftConflictError, and deletes nothing then.
func (Store) DeleteDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, ifMatch []string) error {
	old, err := getDraft(ctx, tx, tenantID, key, true)
	if err != nil {
		return err
	}
	if !slices.Contains(ifMatch, old.ETag()) {
		return &DraftConflictError{old}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workflow_drafts WHERE tenant_id = $1 AND key = $2`, tenantID, key); err != nil {
		return fmt.Errorf("workflowdefs: discard draft: %w", err)
	}
	return nil
}

// PublishDraftInput is one publish of a draft.
type PublishDraftInput struct {
	Key         string
	PublishedBy uuid.UUID
	// IfMatch is the ETags the caller accepts.
	IfMatch []string
	// IncludeAlreadyDue and FieldMasked are those of PublishInput.
	IncludeAlreadyDue bool
	FieldMasked       FieldMasked
}

// VersionChangedError means that another version than the draft's base version
// is current. Version is that one; it is 0, without a time, for a workflow
// that does not exist.
type VersionChangedError struct {
	Version     int
	PublishedBy *Person
	PublishedAt *time.Time
}

func (e *VersionChangedError) Error() string {
	return "workflowdefs: version " + strconv.Itoa(e.Version) + " was published since"
}

// versionChanged is the *VersionChangedError for the current version.
func versionChanged(ctx context.Context, tx pgx.Tx, tenantID, defID uuid.UUID, current int) error {
	e := &VersionChangedError{Version: current}
	if current == 0 {
		return e
	}
	var (
		by   *uuid.UUID
		name *string
	)
	if err := tx.QueryRow(ctx, `
SELECT v.published_at, v.published_by, p.display_name
FROM workflow_definition_versions v
LEFT JOIN principals p ON p.tenant_id = v.tenant_id AND p.id = v.published_by
WHERE v.tenant_id = $1 AND v.definition_id = $2 AND v.version = $3`, tenantID, defID, current).Scan(&e.PublishedAt, &by, &name); err != nil {
		return fmt.Errorf("workflowdefs: read current version: %w", err)
	}
	if by != nil {
		e.PublishedBy = &Person{ID: *by, DisplayName: name}
	}
	return e
}

// PublishDraft publishes the draft an ETag of IfMatch names as Publish does,
// with the draft's name, layout and labels, and deletes the draft. Labels of
// steps and results the body does not have are left out.
//
// It returns ErrNoPublisher, ErrNotFound, *DraftConflictError, *InvalidError
// or *VersionChangedError, looked for in this order. The draft's row is locked
// first, so two publishes of one draft make one version, and a save or discard
// of it waits. The caller's transaction must not commit after an error.
func (s Store) PublishDraft(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in PublishDraftInput) (*Version, error) {
	if in.PublishedBy == uuid.Nil {
		return nil, ErrNoPublisher
	}
	draft, err := getDraft(ctx, tx, tenantID, in.Key, true)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(in.IfMatch, draft.ETag()) {
		return nil, &DraftConflictError{draft}
	}
	c, err := s.check(ctx, tx, tenantID, in.Key, draft.Body, in.IncludeAlreadyDue, true)
	if err != nil {
		return nil, err
	}
	if len(c.fields) > 0 {
		return nil, &InvalidError{Fields: c.fields}
	}
	v, err := s.write(ctx, tx, tenantID, PublishInput{
		Key: in.Key, PublishedBy: in.PublishedBy, Body: draft.Body, IncludeAlreadyDue: in.IncludeAlreadyDue, FieldMasked: in.FieldMasked,
	}, c, draft)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workflow_drafts WHERE tenant_id = $1 AND key = $2`, tenantID, in.Key); err != nil {
		return nil, fmt.Errorf("workflowdefs: delete published draft: %w", err)
	}
	return v, nil
}

// checkBaseVersion accepts 0 and the published versions of the tenant's key.
func checkBaseVersion(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, n int64) error {
	if n == 0 {
		return nil
	}
	ok := false
	if n > 0 && n <= math.MaxInt32 {
		if err := tx.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM workflow_definitions d
    JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id
    WHERE d.tenant_id = $1 AND d.key = $2 AND v.version = $3)`, tenantID, key, n).Scan(&ok); err != nil {
			return fmt.Errorf("workflowdefs: read base version: %w", err)
		}
	}
	if !ok {
		return &InvalidError{Fields: []FieldError{{Pointer: "/base_version", Rule: RuleInvalid}}}
	}
	return nil
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// LabelsSize is the length of m as PostgreSQL writes it as jsonb text, which
// is what the CHECKs on labels measure: {"k": "v", "k2": "v2"}, with ", \ and
// control characters escaped and everything else as UTF-8.
func LabelsSize(m map[string]string) int {
	n := 2 + max(0, len(m)-1)*2
	for k, v := range m {
		n += jsonbStringSize(k) + 2 + jsonbStringSize(v)
	}
	return n
}

func jsonbStringSize(s string) int {
	n := 2 + len(s)
	for i := range len(s) {
		switch c := s[i]; {
		case strings.IndexByte("\"\\\b\f\n\r\t", c) >= 0:
			n++
		case c < 0x20:
			n += 5
		}
	}
	return n
}

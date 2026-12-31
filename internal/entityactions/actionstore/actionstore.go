// Package actionstore reads and publishes the versions of a record type's
// action document (table entity_action_versions, ADR-019-A3). What a document
// may say is package entityactions' to decide; this one looks up what that
// package needs to know, and writes.
//
// Everything runs in the caller's READ COMMITTED transaction, under its
// tenant. The caller checks first that the publisher is a tenant admin, or is the
// platform itself (System).
package actionstore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// ErrNotFound means that the tenant has no such type, or the type no such version.
var ErrNotFound = errors.New("actionstore: not found")

// RuleCriterionFieldMasked is the warning about an action whose criteria read
// a field that the type's access rules hide from someone.
const RuleCriterionFieldMasked = "criterion_field_masked"

// MaxReported is the most workflow versions a Report lists.
const MaxReported = 200

// InvalidError is a refused document.
type InvalidError struct{ Problems []entityactions.Problem }

func (e *InvalidError) Error() string { return "actionstore: invalid document" }

// Store reads and publishes. The zero value is ready to use.
type Store struct {
	// Steps gives, for a stored workflow definition body, the keys of the
	// steps that use each action, by action key. Nil means no step uses one:
	// no step can until S82.
	Steps func(body json.RawMessage) map[string][]string
}

// Version is one published version.
type Version struct {
	Version     int
	Document    json.RawMessage // the bytes published
	PublishedBy *uuid.UUID      // nil when no principal published it
	PublishedAt time.Time
}

const selectVersion = `
SELECT v.version, v.doc::text, v.published_by, v.published_at
FROM entity_definitions d
JOIN entity_action_versions v ON v.tenant_id = d.tenant_id AND v.entity_definition_id = d.id
WHERE d.tenant_id = $1 AND d.key = $2`

// Newest returns the type's newest version, or ErrNotFound.
func (Store) Newest(ctx context.Context, tx pgx.Tx, entityKey string) (*Version, error) {
	return readVersion(ctx, tx, selectVersion+` ORDER BY v.version DESC LIMIT 1`, entityKey)
}

// NewestNumber returns the number of the type's newest version alone, or
// ErrNotFound: for a caller that keeps the documents, which never change.
func (Store) NewestNumber(ctx context.Context, tx pgx.Tx, entityKey string) (int32, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return 0, fmt.Errorf("actionstore: %w", err)
	}
	var n int32
	err = tx.QueryRow(ctx, `
SELECT v.version
FROM entity_definitions d
JOIN entity_action_versions v ON v.tenant_id = d.tenant_id AND v.entity_definition_id = d.id
WHERE d.tenant_id = $1 AND d.key = $2 ORDER BY v.version DESC LIMIT 1`, tenant, entityKey).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("actionstore: read newest version number: %w", err)
	}
	return n, nil
}

// Get returns version n of the type, or ErrNotFound.
func (Store) Get(ctx context.Context, tx pgx.Tx, entityKey string, n int32) (*Version, error) {
	return readVersion(ctx, tx, selectVersion+` AND v.version = $3`, entityKey, n)
}

func readVersion(ctx context.Context, tx pgx.Tx, sql string, args ...any) (*Version, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("actionstore: %w", err)
	}
	var v Version
	var doc string
	err = tx.QueryRow(ctx, sql, append([]any{tenant}, args...)...).Scan(&v.Version, &doc, &v.PublishedBy, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("actionstore: read version: %w", err)
	}
	v.Document = json.RawMessage(doc)
	return &v, nil
}

// Locked is a type whose row the transaction holds, so no other publish of
// its actions, fields or access rules runs until the transaction ends.
type Locked struct {
	// Version is the newest version of its actions, 0 for none.
	Version int

	tenant, id uuid.UUID
	key        string
	doc        *string // the newest version as jsonb text
}

// Lock locks the type and then reads its newest version, or returns
// ErrNotFound. The order matters: a READ COMMITTED statement that waited for
// the lock still answers from before the wait, so the version is read by a
// statement of its own. The lock is NO KEY UPDATE, which lets records of the
// type be saved meanwhile.
func (Store) Lock(ctx context.Context, tx pgx.Tx, entityKey string) (*Locked, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("actionstore: %w", err)
	}
	l := &Locked{tenant: tenant, key: entityKey}
	err = tx.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2 FOR NO KEY UPDATE`, tenant, entityKey).Scan(&l.id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("actionstore: lock entity type: %w", err)
	}
	err = tx.QueryRow(ctx, `
SELECT version, doc::jsonb::text FROM entity_action_versions
WHERE tenant_id = $1 AND entity_definition_id = $2 ORDER BY version DESC LIMIT 1`, tenant, l.id).Scan(&l.Version, &l.doc)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("actionstore: read newest version: %w", err)
	}
	return l, nil
}

// Input is a publish of the next version.
type Input struct {
	Document []byte
	// By is the principal who publishes. It isn't read when System is set.
	By uuid.UUID
	// System is set when a part of the platform publishes, not a person. The
	// version then has no publisher; its audit entry names the system.
	System *System
	// Trial makes every check and builds the same answer, and writes nothing.
	Trial bool
}

// System is a part of the platform that publishes, as the audit log names it.
type System struct {
	Name   string
	Source audit.Source
}

// Published is what a publish, or a trial of one, answers.
type Published struct {
	Version  int
	Report   Report
	Warnings []entityactions.Problem
}

// Publish checks the document and, unless it is a trial, writes it as the
// type's next version with its audit entry. A refused document is
// *InvalidError, or *secrets.ErrSecretInDiff when all that is wrong is a
// value that looks like a secret.
func (s Store) Publish(ctx context.Context, tx pgx.Tx, l *Locked, in Input) (*Published, error) {
	doc, problems := entityactions.Parse(in.Document)
	if len(problems) > 0 {
		return nil, &InvalidError{problems}
	}
	// Not in Parse: a run loads stored documents with it, and one stored earlier
	// may be over the limit.
	if jsonnum.WrittenLengthIn(in.Document) > jsonnum.MaxWrittenLength {
		return nil, &InvalidError{[]entityactions.Problem{{Pointer: "", Rule: entityactions.RuleLimitExceeded}}}
	}
	current, _, err := (entitytypes.Store{}).Current(ctx, tx, l.key)
	if err != nil {
		return nil, fmt.Errorf("actionstore: read entity type: %w", err)
	}
	known, err := lookUp(ctx, tx, l, doc.References(current))
	if err != nil {
		return nil, err
	}
	if problems := doc.Check(current, known); len(problems) > 0 {
		return nil, &InvalidError{problems}
	}

	// Compared and audited in jsonb's form, never as the request's bytes.
	var next string
	if err := tx.QueryRow(ctx, `SELECT $1::text::jsonb::text`, string(in.Document)).Scan(&next); err != nil {
		return nil, fmt.Errorf("actionstore: normalise document: %w", err)
	}
	var prev json.RawMessage
	if l.doc != nil {
		prev = json.RawMessage(*l.doc)
	}
	diff, err := jsondiff.Diff(prev, json.RawMessage(next))
	if err != nil {
		return nil, fmt.Errorf("actionstore: diff document: %w", err)
	}
	// audit.Append checks this too, but a trial never gets there.
	if err := secrets.Check(diff, nil, secrets.DomainConfig); err != nil {
		return nil, fmt.Errorf("actionstore: check for secrets: %w", err)
	}

	out := &Published{Version: l.Version + 1}
	if out.Warnings, err = warnings(ctx, tx, l.key, doc); err != nil {
		return nil, err
	}
	changed, err := changedActions(prev, json.RawMessage(next))
	if err != nil {
		return nil, err
	}
	if out.Report, err = s.report(ctx, tx, l, changed); err != nil {
		return nil, err
	}
	if in.Trial {
		return out, nil
	}
	return out, insert(ctx, tx, l, in, diff)
}

func insert(ctx context.Context, tx pgx.Tx, l *Locked, in Input, diff []byte) error {
	sum := sha256.Sum256(in.Document)
	publishedBy, actor, source := &in.By, audit.Actor{PrincipalID: &in.By}, audit.SourceUser
	if s := in.System; s != nil {
		publishedBy, actor, source = nil, audit.Actor{System: &s.Name}, s.Source
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256, published_by)
VALUES ($1, $2, $3, $4::text::json, $5, $6)`, l.tenant, l.id, l.Version+1, string(in.Document), sum[:], publishedBy); err != nil {
		return fmt.Errorf("actionstore: insert version: %w", err)
	}
	var before *int64
	if l.Version > 0 {
		v := int64(l.Version)
		before = &v
	}
	after := int64(l.Version + 1)
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        audit.ActionPublish,
		SubjectType:   subjects.EntityActions,
		SubjectID:     l.id,
		VersionBefore: before,
		VersionAfter:  &after,
		Actor:         actor,
		Source:        source,
		ContentSHA256: &sum,
		Diff:          diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("actionstore: audit: %w", err)
	}
	return nil
}

// lookUp finds which of the references are the tenant's, and which workflows
// are of this type too.
func lookUp(ctx context.Context, tx pgx.Tx, l *Locked, refs entityactions.References) (entityactions.Known, error) {
	known := entityactions.Known{Workflows: map[string]bool{}}
	var err error
	if known.Groups, err = ofTenant(ctx, tx, authz.KindGroup, refs.Groups); err != nil {
		return known, err
	}
	if known.Principals, err = ofTenant(ctx, tx, authz.KindUser, refs.Principals); err != nil {
		return known, err
	}
	if len(refs.Workflows) == 0 {
		return known, nil
	}
	rows, err := tx.Query(ctx, `
SELECT key FROM workflow_definitions WHERE tenant_id = $1 AND entity_definition_id = $2 AND key = ANY($3::text[])`, l.tenant, l.id, refs.Workflows)
	if err != nil {
		return known, fmt.Errorf("actionstore: look up workflows: %w", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return known, fmt.Errorf("actionstore: look up workflows: %w", err)
	}
	for _, k := range keys {
		known.Workflows[k] = true
	}
	return known, nil
}

// ofTenant is the set of these ids that the tenant has.
func ofTenant(ctx context.Context, tx pgx.Tx, kind authz.Kind, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	found := make(map[uuid.UUID]bool, len(ids))
	refs := make([]authz.TenantRef, len(ids))
	for i, id := range ids {
		found[id] = true
		refs[i] = authz.TenantRef{Pointer: strconv.Itoa(i), Kind: kind, ID: id}
	}
	missing, err := authz.NotInTenant(ctx, tx, refs)
	if err != nil {
		return nil, fmt.Errorf("actionstore: look up ids: %w", err)
	}
	for _, m := range missing {
		i, err := strconv.Atoi(m.Pointer)
		if err != nil {
			return nil, fmt.Errorf("actionstore: look up ids: %w", err)
		}
		delete(found, ids[i])
	}
	return found, nil
}

// warnings points to the criteria that read a field with any mask, a
// category's computed ones included, sorted by pointer.
func warnings(ctx context.Context, tx pgx.Tx, entityKey string, doc *entityactions.Document) ([]entityactions.Problem, error) {
	pol, err := authz.PolicyStore{}.Current(ctx, tx, entityKey)
	if err != nil {
		return nil, fmt.Errorf("actionstore: read access rules: %w", err)
	}
	if pol, err = authz.CategoryMasks(ctx, tx, entitytypes.Store{}, pol, entityKey); err != nil {
		return nil, fmt.Errorf("actionstore: read category masks: %w", err)
	}
	if pol == nil {
		return nil, nil
	}
	masked := make([]string, len(pol.Masks))
	for i, m := range pol.Masks {
		masked[i] = m.Field
	}
	var out []entityactions.Problem
	for _, key := range slices.Sorted(maps.Keys(doc.Actions)) { // a key has no character that a pointer escapes
		if len(doc.Actions[key].HiddenFields(masked)) > 0 {
			out = append(out, entityactions.Problem{Pointer: "/actions/" + key + "/criteria", Rule: RuleCriterionFieldMasked})
		}
	}
	return out, nil
}

// changedActions is the set of actions of prev that next changes in any way
// or lacks. Both are jsonb text, in which equal values have equal text, but for
// numbers: 1.0 and 1.00 keep their own, so such an action counts as changed.
func changedActions(prev, next json.RawMessage) (map[string]bool, error) {
	var before, after struct {
		Actions map[string]json.RawMessage `json:"actions"`
	}
	if prev != nil {
		if err := json.Unmarshal(prev, &before); err != nil {
			return nil, fmt.Errorf("actionstore: read previous actions: %w", err)
		}
	}
	if err := json.Unmarshal(next, &after); err != nil {
		return nil, fmt.Errorf("actionstore: read actions: %w", err)
	}
	out := map[string]bool{}
	for key, a := range before.Actions {
		if !bytes.Equal(a, after.Actions[key]) {
			out[key] = true
		}
	}
	return out, nil
}

// Report lists the workflow versions with a step that uses an action which
// the publish changes or removes (D-19-13): current versions first, then by
// key and newest version, at most MaxReported. Total counts them all.
type Report struct {
	Workflows []Usage
	Total     int
}

// Usage is one such workflow version.
type Usage struct {
	Key           string
	Version       int
	Current       bool
	ActionVersion int      // the pin
	Steps         []string // sorted
}

// pinnedSQL reads the body of versions with a pin only. It isn't sorted here:
// a sort would carry every body.
const pinnedSQL = `
SELECT d.key, v.version, v.version = d.current_version, v.action_version, v.body::text
FROM workflow_definition_versions v
JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
WHERE v.tenant_id = $1 AND v.trigger_entity_definition_id = $2 AND v.action_version IS NOT NULL`

func (s Store) report(ctx context.Context, tx pgx.Tx, l *Locked, changed map[string]bool) (Report, error) {
	if s.Steps == nil || len(changed) == 0 {
		return Report{}, nil
	}
	rows, err := tx.Query(ctx, pinnedSQL, l.tenant, l.id)
	if err != nil {
		return Report{}, fmt.Errorf("actionstore: read pinned workflow versions: %w", err)
	}
	defer rows.Close()
	var r Report
	for rows.Next() {
		var u Usage
		var body string
		if err := rows.Scan(&u.Key, &u.Version, &u.Current, &u.ActionVersion, &body); err != nil {
			return Report{}, fmt.Errorf("actionstore: read pinned workflow version: %w", err)
		}
		for action, steps := range s.Steps(json.RawMessage(body)) {
			if changed[action] {
				u.Steps = append(u.Steps, steps...)
			}
		}
		if len(u.Steps) == 0 {
			continue
		}
		slices.Sort(u.Steps)
		u.Steps = slices.Compact(u.Steps)
		r.Workflows = append(r.Workflows, u)
	}
	if err := rows.Err(); err != nil {
		return Report{}, fmt.Errorf("actionstore: read pinned workflow versions: %w", err)
	}
	slices.SortFunc(r.Workflows, func(a, b Usage) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(a.Key, b.Key), cmp.Compare(b.Version, a.Version))
	})
	r.Total = len(r.Workflows)
	r.Workflows = r.Workflows[:min(r.Total, MaxReported)]
	return r, nil
}

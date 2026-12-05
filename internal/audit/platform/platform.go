// Package platform is the writer of the platform audit sink,
// platform_audit_log (ADR-004-A3 A3-12, A3-13; RFC-026 rev 1 §4.3, §4.5).
//
// A platform entry records an operator's or the onboarding flow's change to
// a subject with no tenant to file under: a host app in
// embedding_client_registry, or a tenant's own existence, lifecycle state or
// identity binding. audit_log, its chain, readers and export are untouched;
// tenants never read this table (A3-6).
//
// AppendPlatform writes inside the caller's transaction, which must run as
// nava_onboard (the one role with an INSERT policy, held only by
// cmd/nava-onboard). It never reads app.tenant_id. The actor comes only from
// a sealed Actor, and the detail only from a typed Change, so nothing in a
// request body can set the actor or add a free-form field.
//
// Only this package, cmd/nava-onboard and internal/db/catalog may name the
// table in Go (A3-8, enforced by navalint's platformaudit analyzer).
package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
)

// Action is platform_audit_log.action (platform_audit_log_action_check).
type Action string

// The platform actions.
const (
	ActionCreate      Action = "create"
	ActionUpdate      Action = "update"
	ActionStateChange Action = "state_change"
	ActionDelete      Action = "delete"
)

// Actions returns every platform action.
func Actions() []Action {
	return []Action{ActionCreate, ActionUpdate, ActionStateChange, ActionDelete}
}

// Valid reports whether a is a platform action.
func (a Action) Valid() bool {
	switch a {
	case ActionCreate, ActionUpdate, ActionStateChange, ActionDelete:
		return true
	}
	return false
}

// Source is platform_audit_log.source (platform_audit_log_source_check).
type Source string

// The platform sources: the onboarding flows, and the operator API (system).
const (
	SourceOnboarding Source = "onboarding"
	SourceSystem     Source = "system"
)

// Sources returns every platform source.
func Sources() []Source { return []Source{SourceOnboarding, SourceSystem} }

// Valid reports whether s is a platform source.
func (s Source) Valid() bool { return s == SourceOnboarding || s == SourceSystem }

// MaxSubjectKey is the longest subject_key, in characters
// (platform_audit_log_subject_key_check).
const MaxSubjectKey = 255

// MaxDetailBytes is the largest stored detail
// (platform_audit_log_detail_size_check). A larger one is refused, never cut.
const MaxDetailBytes = 64 << 10

// PlatformEntry is one platform_audit_log entry. There is no tenant_id, no
// occurred_at and no txid: the table has no tenant, and the database sets the
// other two (A3-5).
//
//nolint:revive // the name is fixed by ADR-004-A3 A3-12
type PlatformEntry struct {
	// ID is the entry id; uuid.Nil mints a UUIDv7.
	ID uuid.UUID
	// Actor is OperatorActor(op) or Onboarding(); the zero Actor is refused.
	Actor       Actor
	Action      Action
	SubjectType subjects.PlatformType
	// SubjectKey is the subject's key as text: the client_id, or the tenant
	// id in lower case.
	SubjectKey string
	Source     Source
	// RequestID is the request's id, or "" for none (NULL).
	RequestID string
	// Detail is stored as the RFC 6902 patch from Before to After; the zero
	// Change stores NULL.
	Detail Change
}

// ErrInvalidEntry is wrapped by every refusal of an entry that is wrong in
// itself. The message names the field and the rule, never a value. It is a
// caller bug, not a client error, and nothing reaches the database.
var ErrInvalidEntry = errors.New("platform audit: invalid entry")

// ErrDuplicateEntry is a second entry for the same subject and action in one
// transaction (23505 on platform_audit_log_commit_key). It is joined to the
// database error.
var ErrDuplicateEntry = errors.New("platform audit: duplicate entry for this transaction, subject and action")

// commitKey is the unique constraint a duplicate entry violates.
const commitKey = "platform_audit_log_commit_key"

// insertSQL names the writer columns only: occurred_at and txid take their
// defaults, which the insert assert requires. The detail is bound as text and
// cast, so the json column stores the exact bytes in every pgx exec mode.
const insertSQL = `INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source, request_id, detail)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::json)`

// AppendPlatform writes e as one platform_audit_log entry inside tx, the
// caller's transaction, and returns its id. The entry commits or rolls back
// with the caller's change, and satisfies the registry's commit check
// (A3-9) for (subject_type, subject_key) in that transaction.
//
// In order, and before any statement on tx:
//   - e is validated (actor, enums, key, request id); a wrong entry returns
//     an error wrapping ErrInvalidEntry;
//   - the detail is serialised as an RFC 6902 patch and checked with
//     secrets.Check on the config domain, so secret shapes are refused too
//     (R5, R6); a secret returns *secrets.ErrSecretInDiff;
//   - a detail over MaxDetailBytes returns ErrInvalidEntry.
//
// app.tenant_id is never read or required. A second entry for the same
// subject and action in one transaction returns ErrDuplicateEntry.
func AppendPlatform(ctx context.Context, tx pgx.Tx, e PlatformEntry) (uuid.UUID, error) {
	args, id, err := prepare(e)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, insertSQL, args...); err != nil {
		return uuid.Nil, insertError(err)
	}
	return id, nil
}

// prepare makes every check of AppendPlatform and returns the INSERT's
// arguments and the entry id. It touches no database.
func prepare(e PlatformEntry) ([]any, uuid.UUID, error) {
	if err := e.validate(); err != nil {
		return nil, uuid.Nil, err
	}
	patch, err := e.Detail.patch(e.SubjectType)
	if err != nil {
		return nil, uuid.Nil, err
	}
	var detail *string
	if patch != nil {
		if err := secrets.Check(patch, nil, secrets.DomainConfig); err != nil {
			if errors.Is(err, patchwalk.ErrMalformed) || errors.Is(err, secrets.ErrInvalidInput) {
				return nil, uuid.Nil, fmt.Errorf("%w: detail: %w", ErrInvalidEntry, err)
			}
			return nil, uuid.Nil, err
		}
		if len(patch) > MaxDetailBytes {
			return nil, uuid.Nil, invalid("detail", "over 64 KB")
		}
		s := string(patch)
		detail = &s
	}
	id := e.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return nil, uuid.Nil, fmt.Errorf("platform audit: mint id: %w", err)
		}
	}
	var requestID *string
	if e.RequestID != "" {
		requestID = &e.RequestID
	}
	return []any{id, string(e.Action), string(e.SubjectType), e.SubjectKey, e.Actor.String(), string(e.Source), requestID, detail}, id, nil
}

// validate checks everything about e that needs no database.
func (e PlatformEntry) validate() error {
	switch {
	case e.Actor.IsZero():
		return invalid("actor", "required: OperatorActor or Onboarding")
	case !e.Action.Valid():
		return invalid("action", "not a platform action")
	case !e.SubjectType.Valid():
		return invalid("subject_type", "not a platform subject type")
	case !e.Source.Valid():
		return invalid("source", "not a platform source")
	case e.SubjectKey == "":
		return invalid("subject_key", "required")
	case !utf8.ValidString(e.SubjectKey) || strings.ContainsRune(e.SubjectKey, 0):
		return invalid("subject_key", "not valid UTF-8 text")
	case utf8.RuneCountInString(e.SubjectKey) > MaxSubjectKey:
		return invalid("subject_key", "over 255 characters")
	case !utf8.ValidString(e.RequestID) || strings.ContainsRune(e.RequestID, 0):
		return invalid("request_id", "not valid UTF-8 text")
	}
	return nil
}

func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidEntry, field, rule)
}

// insertError maps a failed INSERT.
func insertError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == commitKey {
		return errors.Join(ErrDuplicateEntry, err)
	}
	return fmt.Errorf("platform audit: insert entry: %w", err)
}

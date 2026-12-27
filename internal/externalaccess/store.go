package externalaccess

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// Every write below runs in the caller's transaction (tenancy.InTenantTx), so
// row-level security limits it to one tenant, and appends its audit entry
// there: if the entry fails, so does the change (ADR-017-E2 E2-2). No entry
// holds an email address, a person's name or a secret.

var (
	// ErrNotFound means the tenant has no such customer, invitation or person.
	// A staff id is not a person here.
	ErrNotFound = errors.New("externalaccess: not found")
	// ErrDomainTaken means another customer of the tenant has the domain.
	ErrDomainTaken = errors.New("externalaccess: domain accepted for another customer")
	// ErrPublicDomain means a public mail domain was newly accepted while
	// public_domains is false.
	ErrPublicDomain = errors.New("externalaccess: public mail domain")
	// ErrAlreadyInvited means the address has a live invitation.
	ErrAlreadyInvited = errors.New("externalaccess: already invited")
	// ErrNotPending means the person approved is not waiting for approval.
	ErrNotPending = errors.New("externalaccess: not pending")
	// ErrIfMatchRequired means a change named no version.
	ErrIfMatchRequired = errors.New("externalaccess: If-Match required")
)

// ConflictError is a change based on a version that is no longer current.
// Nothing was written.
type ConflictError struct{ Current int64 }

func (e *ConflictError) Error() string { return "externalaccess: version conflict" }

// Match is a request's If-Match: whether it reports the version, and whether
// one was sent at all.
type Match struct {
	Sent bool
	Has  func(version int64) bool
}

// check returns ErrIfMatchRequired or a *ConflictError.
func (m Match) check(current int64) error {
	if !m.Sent {
		return ErrIfMatchRequired
	}
	if !m.Has(current) {
		return &ConflictError{Current: current}
	}
	return nil
}

// lockSQL is the tenant's outside-access lock. $1 is the tenant id.
const lockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))`

// Lock takes the tenant's outside-access lock until the transaction ends. An
// entity type publish, every write in this package that reads the settings,
// the domains or the invitations before it decides, and nava-portal's
// verification of a code (which takes it shared) are thereby one after the
// other. A publish holds its type's row when it takes the lock, so a holder
// of the lock must never lock a type's row.
func Lock(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	if _, err := tx.Exec(ctx, lockSQL, tenant); err != nil {
		return fmt.Errorf("externalaccess: lock external access settings: %w", err)
	}
	return nil
}

// change is one config audit entry. before and after are the documents of
// the diff; content, when set, is hashed in place of after. The actor is the
// administrator by or, when set, the operator with that subject.
type change struct {
	action                      audit.Action
	subject                     audit.SubjectType
	id                          uuid.UUID
	by                          uuid.UUID
	operator                    string
	before, after, content      any
	versionBefore, versionAfter *int64
}

func (c change) append(ctx context.Context, tx pgx.Tx) error {
	before, err := json.Marshal(c.before)
	if err != nil {
		return fmt.Errorf("externalaccess: encode audit: %w", err)
	}
	after, err := json.Marshal(c.after)
	if err != nil {
		return fmt.Errorf("externalaccess: encode audit: %w", err)
	}
	hashed := after
	if c.content != nil {
		if hashed, err = json.Marshal(c.content); err != nil {
			return fmt.Errorf("externalaccess: encode audit: %w", err)
		}
	}
	diff, err := jsondiff.Diff(before, after)
	if err != nil {
		return fmt.Errorf("externalaccess: audit diff: %w", err)
	}
	sum := sha256.Sum256(hashed)
	e := audit.Entry{
		Domain: audit.DomainConfig, Action: c.action, SubjectType: c.subject, SubjectID: c.id,
		VersionBefore: c.versionBefore, VersionAfter: c.versionAfter,
		Actor: audit.Actor{PrincipalID: &c.by}, Source: audit.SourceUser, ContentSHA256: &sum, Diff: diff,
	}
	if c.operator != "" {
		who := "operator:" + c.operator
		e.Actor, e.Source = audit.Actor{System: &who}, audit.SourceSystem
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("externalaccess: audit: %w", err)
	}
	return nil
}

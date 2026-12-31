package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// What an audit entry says happened to a guest's code (ADR-017-E2 E2-2).
const (
	CodeReplaced = "replaced"
	CodeRevoked  = "revoked"
)

const setGuestCodeSQL = `UPDATE external_identity SET subject = $3
WHERE tenant_id = $1 AND principal_id = $2 AND method = 'guest' AND state = 'active'`

const endGuestSessionsSQL = `DELETE FROM external_session s USING external_identity i
WHERE s.tenant_id = $1 AND i.tenant_id = $1 AND i.id = s.identity_id AND i.principal_id = $2 AND i.method = 'guest'`

// SetGuestCode gives the guest another code, ends every session of theirs and
// audits it. subject is guestcode.Key.Subject of the new code; what is
// CodeReplaced or CodeRevoked. changed is false, and nothing is written, when
// guest is no guest with a ticket, for example because the ticket was claimed.
//
// The sessions go in a later statement than the code, on purpose. The UPDATE
// waits for a lookup that is adding a session with the old code, and only a
// new statement sees that session (internal/portal, sessionOfLiveCode).
func SetGuestCode(ctx context.Context, tx pgx.Tx, tenant, by, guest uuid.UUID, subject, what string) (changed bool, err error) {
	tag, err := tx.Exec(ctx, setGuestCodeSQL, tenant, guest, subject)
	if err != nil {
		return false, fmt.Errorf("externalaccess: set guest code: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, endGuestSessionsSQL, tenant, guest); err != nil {
		return false, fmt.Errorf("externalaccess: end a guest's sessions: %w", err)
	}
	return true, change{
		action: audit.ActionUpdate, subject: audit.SubjectExternalUser, id: guest, by: by,
		before: auditedPerson{}, after: auditedPerson{GuestCode: what},
	}.append(ctx, tx)
}

// lockGuestSQL locks the identity alone: principals is only read.
const lockGuestSQL = `SELECT i.principal_id
FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
WHERE i.tenant_id = $1 AND i.method = 'guest' AND i.connection_id IS NULL AND i.subject = $2
  AND i.state = 'active' AND p.enabled AND p.deleted_at IS NULL
FOR UPDATE OF i`

// LockGuest finds the enabled guest whose code has this subject and locks their
// identity until tx ends, so that nothing else changes the code meanwhile. It
// waits at most wait for another transaction's lock, then fails with SQLSTATE
// 55P03. found is false when the code is nobody's.
func LockGuest(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, subject string, wait time.Duration) (guest uuid.UUID, found bool, err error) {
	b := &pgx.Batch{}
	tenancy.QueueUnderLockTimeout(b, wait, lockGuestSQL, tenant, subject).QueryRow(func(row pgx.Row) error {
		err := row.Scan(&guest)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return uuid.Nil, false, fmt.Errorf("externalaccess: lock guest: %w", err)
	}
	return guest, found, nil
}

// RetireGuest ends the guest LockGuest found, once their ticket is by's, and
// audits it. The session check refuses a retired guest at their next request.
func RetireGuest(ctx context.Context, tx pgx.Tx, tenant, by, guest uuid.UUID) error {
	tag, err := tx.Exec(ctx, `UPDATE external_identity SET state = 'retired'
WHERE tenant_id = $1 AND principal_id = $2 AND method = 'guest' AND state = 'active'`, tenant, guest)
	if err != nil {
		return fmt.Errorf("externalaccess: retire guest: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("externalaccess: retire guest: no row changed")
	}
	return change{
		action: audit.ActionUpdate, subject: audit.SubjectExternalUser, id: guest, by: by,
		before: auditedPerson{State: StateActive}, after: auditedPerson{State: StateRetired},
	}.append(ctx, tx)
}

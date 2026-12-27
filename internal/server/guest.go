package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// useGuestWait bounds the wait for a guest's other create, as the claim of an
// idempotency key is bounded: both hold one of a few shared connections.
const useGuestWait = 2 * time.Second

// useGuestSQL is one statement, so of two creates at once the second waits for
// the first, reads the state again and changes no row.
const useGuestSQL = `UPDATE external_identity SET state = 'active'
WHERE tenant_id = $1 AND id = $2 AND method = 'guest' AND state = 'unused'`

// useGuest uses up a guest's one ticket in the transaction that creates it
// (ADR-017 D12, E1-3), so a create that fails gives it back. It does nothing
// for anyone else.
func useGuest(ctx context.Context, tx pgx.Tx, p identity.Principal) error {
	if p.ExternalMethod != externalaccess.MethodGuest {
		return nil
	}
	var used bool
	b := &pgx.Batch{}
	tenancy.QueueUnderLockTimeout(b, useGuestWait, useGuestSQL, p.TenantID, p.ExternalIdentityID).Exec(func(tag pgconn.CommandTag) error {
		used = tag.RowsAffected() == 1
		return nil
	})
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		err = fmt.Errorf("use guest: %w", err)
		if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "55P03" { // lock_not_available
			return &problemError{problem.RetryLater, nil, err}
		}
		return err
	}
	if !used {
		return &problemError{problem.GuestTicketExists, nil, errors.New("the guest has raised their ticket")}
	}
	return nil
}

// guestTicketMember is guest_ticket of GET /me: absent for anyone but a guest,
// null until the guest has raised their ticket.
func guestTicketMember(p identity.Principal) *json.RawMessage {
	if p.ExternalMethod != externalaccess.MethodGuest {
		return nil
	}
	raw := json.RawMessage("null")
	if t := p.GuestTicket; t != nil {
		b, err := json.Marshal(struct {
			EntityType string `json:"entity_type"`
			ID         string `json:"id"`
			Number     string `json:"number"`
		}{t.EntityType, t.ID.String(), t.Number})
		if err != nil { // three strings
			panic(err)
		}
		raw = b
	}
	return &raw
}

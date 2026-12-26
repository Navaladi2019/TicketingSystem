// Package guestticket finds the one ticket a guest's code opens, and says
// whether the code still works (ADR-017-E2 E2-4, ADR-017-E4 E4-3). A guest is
// a person who raised one ticket without giving an email address. See
// docs/architecture/guest-tickets.md.
package guestticket

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Ticket is the one ticket a guest's code opens.
type Ticket struct {
	EntityType string // the type's key
	ID         uuid.UUID
	Number     string
	Version    int64
}

// findSQL reads the guest's tickets of the exposed types, with the states of
// each type's current version. The LIMIT inside the LATERAL keeps PostgreSQL
// from flattening it, so records is read once per type with the first three
// columns of records_list_requester fixed. Two rows are enough to know that
// there is more than one.
const findSQL = `
SELECT d.key, r.id, r.number, r.version, r.state, r.recent, v.states
FROM entity_definitions d
JOIN entity_definition_versions v
  ON v.tenant_id = $1 AND v.definition_id = d.id AND v.version = d.current_version
CROSS JOIN LATERAL (
    SELECT id, number, version, state, updated_at > now() - interval '720 hours' AS recent
    FROM records
    WHERE tenant_id = $1 AND entity_definition_id = d.id AND requester_id = $2 AND created_by = $2
    LIMIT 2
) r
WHERE d.tenant_id = $1 AND d.key = ANY($3::text[])
LIMIT 2`

type row struct {
	Ticket
	state  string
	recent bool // changed in the last 30 days
	states metadata.StateModel
}

// live reports whether the ticket can still change state, or changed in the
// last 30 days. A transition from a state to itself is no way out.
func (r row) live() bool {
	return r.recent || slices.ContainsFunc(r.states.Transitions, func(t metadata.Transition) bool {
		return t.From == r.state && t.To != r.state
	})
}

// Find returns the live ticket guest raised and is still the requester of.
//
// exposed is externalaccess.Settings.ExposedTypes(). live is false, with an
// empty Ticket and no error, when there is no such ticket, its type is not in
// exposed, or it is not live; the caller cannot tell which. Two such tickets
// are an error, live or not: a guest can raise only one (ADR-017-E1 E1-3). On
// any error the caller must refuse the guest.
func Find(ctx context.Context, tx pgx.Tx, guest uuid.UUID, exposed []string) (t Ticket, live bool, err error) {
	if len(exposed) == 0 {
		return Ticket{}, false, nil
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Ticket{}, false, fmt.Errorf("guestticket: %w", err)
	}
	rows, _ := tx.Query(ctx, findSQL, tenant, guest, exposed) // CollectRows returns its error
	found, err := pgx.CollectRows(rows, func(c pgx.CollectableRow) (r row, err error) {
		err = c.Scan(&r.EntityType, &r.ID, &r.Number, &r.Version, &r.state, &r.recent, &r.states)
		return r, err
	})
	if err != nil {
		return Ticket{}, false, fmt.Errorf("guestticket: find: %w", err)
	}
	if len(found) > 1 {
		return Ticket{}, false, errors.New("guestticket: the guest raised more than one ticket")
	}
	if len(found) == 0 || !found[0].live() {
		return Ticket{}, false, nil
	}
	return found[0].Ticket, true, nil
}

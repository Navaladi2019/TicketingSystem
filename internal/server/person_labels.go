package server

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// defaultSupportName labels staff to an outside user when the tenant set
// neither a support name nor a display name (ADR-017-E1 E1-7).
const defaultSupportName = "Support"

// otherOutsideLabel labels another outside person: a ticket moved between
// customers keeps the earlier requester's comments, which are not support's.
const otherOutsideLabel = "Another person"

// guestLabel labels a guest to another outside person, such as the customer
// who moved the guest's ticket into their account. It is also the kind
// personLabels.kinds gives a guest.
const guestLabel = "Guest"

const personKindsSQL = `
SELECT p.id, CASE WHEN EXISTS (SELECT 1 FROM external_identity i
    WHERE i.tenant_id = $1 AND i.principal_id = p.id AND i.method = 'guest') THEN 'Guest' ELSE p.kind END
FROM principals p WHERE p.tenant_id = $1 AND p.id = ANY($2::uuid[])`

// personLabels decides how a comment's author or a change's actor is shown
// to the caller (ADR-017-E1 E1-7). Staff see every id and no label. An
// outside user sees their own id and no label, no id and no label for a
// system writer, and for anyone else no id and a label chosen by that
// person's identity (labelFor).
type personLabels struct {
	caller  identity.Principal
	support string
	kinds   map[uuid.UUID]string // principal kind of each other person named, guestLabel for a guest
}

// personLabelsFor reads, in tx, what the caller's labels need: nothing for
// staff; for an outside user the support name of the tenant's outside-access
// settings, or its display name, and the kind of each person
// in ids who is not the caller.
func personLabelsFor(ctx context.Context, tx pgx.Tx, p identity.Principal, ids []uuid.UUID) (*personLabels, error) {
	l := &personLabels{caller: p, kinds: map[uuid.UUID]string{}}
	if p.Kind != identity.PrincipalKindExternal {
		return l, nil
	}
	others := make([]string, 0, len(ids)) // text: pgx has no plan for []uuid.UUID
	for _, id := range ids {
		if id != p.PrincipalID {
			others = append(others, id.String())
		}
	}
	if len(others) == 0 {
		return l, nil
	}
	var name *string
	if err := tx.QueryRow(ctx, `SELECT NULLIF(display_name, '') FROM tenants WHERE id = $1`, p.TenantID).Scan(&name); err != nil {
		return nil, fmt.Errorf("server: read support name: %w", err)
	}
	l.support = defaultSupportName
	if name != nil {
		l.support = *name
	}
	s, err := externalaccess.Load(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	if s.Support.Name != "" {
		l.support = s.Support.Name
	}
	rows, err := tx.Query(ctx, personKindsSQL, p.TenantID, others)
	if err != nil {
		return nil, fmt.Errorf("server: read author kinds: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id   uuid.UUID
			kind string
		)
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, fmt.Errorf("server: scan author kinds: %w", err)
		}
		l.kinds[id] = kind
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server: read author kinds: %w", err)
	}
	return l, nil
}

// show returns the id and the label the caller sees for person (nil: a
// system writer).
func (l *personLabels) show(person *uuid.UUID) (*uuid.UUID, *string) {
	if l.caller.Kind != identity.PrincipalKindExternal || person == nil || *person == l.caller.PrincipalID {
		return person, nil
	}
	label := l.labelFor(l.kinds[*person])
	return nil, &label
}

// labelFor is the label of another person, by their principal kind. No person
// is ever named: another outside person reads as someone else, never as
// support, and everyone else, an unknown or missing kind included, as the
// tenant's support name. A guest reads as a guest (ADR-017-E1 E1-7).
func (l *personLabels) labelFor(kind string) string {
	switch kind {
	case identity.PrincipalKindExternal:
		return otherOutsideLabel
	case guestLabel:
		return guestLabel
	}
	return l.support
}

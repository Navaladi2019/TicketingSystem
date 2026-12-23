package server

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// defaultSupportName labels staff to an outside user when the tenant has no
// display name (ADR-017-E1 E1-7; S70 adds the tenant's own support name).
const defaultSupportName = "Support"

// personLabels decides how a comment's author or a change's actor is shown
// to the caller (ADR-017-E1 E1-7). Staff see every id and no label. An
// outside user sees their own id and no label, no id and no label for a
// system writer, and for anyone else no id and a label chosen by that
// person's identity (labelFor).
type personLabels struct {
	caller  identity.Principal
	support string
	kinds   map[uuid.UUID]string // principal kind of each other person named
}

// personLabelsFor reads, in tx, what the caller's labels need: nothing for
// staff; for an outside user the tenant's display name and the kind of each
// person in ids who is not the caller.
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
	rows, err := tx.Query(ctx, `SELECT id, kind FROM principals WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, p.TenantID, others)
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

// labelFor is the label of another person, by their principal kind. Every
// kind reads as the tenant's support name, so no person is ever named. That
// includes another outside person, whose comment on a ticket since moved to
// the caller would read as support's: S70 must change this before outside
// users can sign in, giving kind external its own neutral label together with
// its guest identity's "Guest" (ADR-017-E1 E1-7).
func (l *personLabels) labelFor(kind string) string {
	if kind == identity.PrincipalKindUser || kind == identity.PrincipalKindIntegration {
		return l.support
	}
	return l.support // external (until S70), unknown or missing: names no person either
}

package portalsession

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/guestticket"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Session is what the database says of one session on one host.
type Session struct {
	// TenantID is the row's own: it, not the cookie's, is the request's tenant.
	TenantID    uuid.UUID
	IdentityID  uuid.UUID
	PrincipalID uuid.UUID
	Method      string
	EmailDomain string // empty when the identity has none
	State       string // external_identity.state

	TenantState      string
	AddressLive      bool // the host is this tenant's live portal address
	CustomerDisabled bool // its customer, or the one its email domain belongs to, is off
	// ConnectionDisabled: it came through a company connection that is off.
	ConnectionDisabled bool
	// CompanyOnly: an emailed-code session at a domain of a customer company
	// whose people may only sign in through its own connection.
	CompanyOnly      bool
	PrincipalKind    string
	PrincipalEnabled bool
	Expired          bool // expires_at has passed
	Idle             bool // not used for 12 hours
	Stale            bool // idle_at is 5 minutes old
	Settings         externalaccess.Settings
	// GuestTicket is the one ticket of a guest who has raised it, else nil.
	GuestTicket *identity.GuestTicket
	// Company and Rights are RFC-059's K and the caller's rights by entity
	// type id, set only by PGStore.SpikeRights.
	Company uuid.UUID
	Rights  map[uuid.UUID]SpikeRight
}

// SpikeRight is what the caller's groups add up to for one ticket type: the
// entry itself is "see".
type SpikeRight struct {
	Reply bool
	Move  []string
}

// refusal names the first recheck the session fails (ADR-017 D5), or "". The
// name is for the log; the caller gets one answer for all of them.
func (s Session) refusal() string {
	switch {
	case s.TenantState != identity.TenantStateActive:
		return "tenant not active"
	case !s.AddressLive:
		return "not this tenant's address"
	case !s.Settings.Enabled:
		return "outside access off"
	case !s.Settings.MethodOn(s.Method):
		return "sign-in method off"
	case s.EmailDomain != "" && s.Settings.DomainBlocked(s.EmailDomain):
		return "domain blocked"
	case s.CustomerDisabled:
		return "customer disabled"
	case s.ConnectionDisabled:
		return "connection disabled"
	case s.CompanyOnly:
		return "company sign-in only"
	case s.State != stateActive && !s.unusedGuest():
		return "identity not active"
	case s.PrincipalKind != identity.PrincipalKindExternal:
		return "principal not external"
	case !s.PrincipalEnabled:
		return "principal disabled"
	case s.Expired:
		return "session expired"
	case s.Idle:
		return "session idle"
	}
	return ""
}

const (
	stateActive = "active"
	stateUnused = "unused" // a guest who has not raised their ticket (ADR-017 D12)
)

func (s Session) unusedGuest() bool {
	return s.Method == externalaccess.MethodGuest && s.State == stateUnused
}

// Store finds a session and marks it used. Check returns the session of tok
// with the reason it is refused, "" when it holds; found is false when there
// is no such row. An error means it could not decide.
type Store interface {
	Check(ctx context.Context, tok portalcookie.Token, host string) (s Session, refusal string, found bool, err error)
}

// PGStore is the PostgreSQL Store, on the nava_app pool.
type PGStore struct {
	Pool *pgxpool.Pool
	// SpikeRights reads the caller's company rights in the same statement
	// (RFC-059 N2, TICK-1919 case 6). False is today's check, unchanged.
	SpikeRights bool
	// The candidates of TICK-1919 for case 6, each on its own. SpikePlanned
	// (A) runs the check's statements prepared and with a generic plan, so a
	// connection plans each once; Pool must have SpikePrepare as AfterConnect.
	// SpikeSplit (B) reads the rights in a second statement, only when the
	// first says that the company shares with this person. SpikeLateMoves (C)
	// leaves the target states out; a move reads them (SpikeMoveStates).
	// SpikeMerged (D) adds the rights up by type in SQL.
	SpikePlanned, SpikeSplit, SpikeLateMoves, SpikeMerged bool
	// SpikeUnguarded is A without its guard against a plan made on small tables.
	SpikeUnguarded bool
}

// checkSQL reads everything the recheck needs in one statement: tenant $1,
// token hash $2, host $3. Row-level security limits every table to the
// transaction's tenant; the joins on tenant_id hold it too. All times are the
// database's. A customer has at most one enabled connection
// (external_connection_one_enabled), so the last join adds no row.
const checkSQL = `SELECT s.tenant_id, i.id, i.principal_id, i.method, coalesce(i.email_domain, ''), i.state,
	t.state, a.host IS NOT NULL, (i.customer_id IS NOT NULL AND c.enabled IS NOT TRUE) OR dc.enabled IS FALSE
		OR (i.method = 'oidc' AND nc.enabled IS FALSE),
	i.method = 'oidc' AND n.enabled IS NOT TRUE, i.method = 'email' AND o.id IS NOT NULL,
	p.kind, p.enabled,
	s.expires_at <= now(), s.idle_at <= now() - interval '12 hours', s.idle_at <= now() - interval '5 minutes',
	x.doc
FROM external_session s
JOIN tenants t ON t.id = s.tenant_id
JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
LEFT JOIN portal_address a ON a.tenant_id = s.tenant_id AND a.host = $3 AND a.retired_at IS NULL
LEFT JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain
LEFT JOIN external_customer dc ON dc.tenant_id = d.tenant_id AND dc.id = d.customer_id
LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id
LEFT JOIN external_customer nc ON nc.tenant_id = n.tenant_id AND nc.id = n.customer_id
LEFT JOIN external_connection o ON o.tenant_id = d.tenant_id AND o.customer_id = d.customer_id AND o.enabled AND o.sso_only
LEFT JOIN external_access_settings x ON x.tenant_id = s.tenant_id
WHERE s.tenant_id = $1 AND s.token_hash = $2`

// spikeCheckSQL is checkSQL with K and the rights of the caller's groups in one
// more row source that always gives one row, as spikes/postgres/rev-3/caps.sql
// reads them. The conditions of N2 the database knows are in it: the company
// is on and shares, no unsharing is under way, and the sign-in proves the
// company. The tenant's switch is in x.doc, checked in Go.
var spikeCheckSQL = strings.Replace(strings.Replace(checkSQL, "\tx.doc\n", "\tx.doc, i.customer_id, k.a\n", 1), "\nWHERE s.tenant_id", `
LEFT JOIN LATERAL (
	SELECT array_agg(r.entity_definition_id::text || '|' || r.can_reply || '|' || array_to_string(r.move_states, E'\x1f')) AS a
	FROM external_customer_group_member m
	JOIN external_customer_group_right r ON r.tenant_id = m.tenant_id AND r.group_id = m.group_id
	WHERE m.tenant_id = i.tenant_id AND m.principal_id = i.principal_id AND m.customer_id = i.customer_id
	  AND `+spikeN2+`
) k ON true
WHERE s.tenant_id`, 1)

// spikeStates is what candidate C leaves out of a right.
const spikeStates = `array_to_string(r.move_states, E'\x1f')`

// spikeSplitCheckSQL is candidate B's first statement: checkSQL with the
// conditions of N2 that its own joins already answer, and no new join.
var spikeSplitCheckSQL = strings.Replace(checkSQL, "\tx.doc\n", `	x.doc, i.customer_id, coalesce(c.enabled AND c.share_tickets
	  AND ((i.method = 'oidc' AND n.customer_id = i.customer_id)
	    OR (i.method = 'email' AND s.created_at > now() - interval '24 hours' AND d.customer_id = i.customer_id)), false)
`, 1)

// spikeSplitRightsSQL is candidate B's second statement: tenant $1, person $2,
// company $3. The check for an unsharing is here, so it is as new as the rights.
const spikeSplitRightsSQL = `SELECT array_agg(r.entity_definition_id::text || '|' || r.can_reply || '|' || ` + spikeStates + `)
FROM external_customer_group_member m
JOIN external_customer_group_right r ON r.tenant_id = m.tenant_id AND r.group_id = m.group_id
WHERE m.tenant_id = $1 AND m.principal_id = $2 AND m.customer_id = $3
  AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id = $1 AND u.customer_id = $3)`

// spikeN2 is the part of N2 the database knows, over the check's own aliases.
// Every statement that reads a right has it.
const spikeN2 = `c.enabled AND c.share_tickets
	  AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id = i.tenant_id AND u.customer_id = i.customer_id)
	  AND ((i.method = 'oidc' AND n.customer_id = i.customer_id)
	    OR (i.method = 'email' AND s.created_at > now() - interval '24 hours' AND d.customer_id = i.customer_id))`

// SpikeMoveSQL is candidate C's read in a move's transaction: the target
// states for ticket type $3 of the person of session $2 in tenant $1, under
// N2's conditions as they are now, the tenant's switch included.
const SpikeMoveSQL = `SELECT array_agg(DISTINCT g.st)` + spikeMoveFrom + `
CROSS JOIN LATERAL (SELECT unnest(r.move_states) AS st FROM external_customer_group_right r
	WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id AND r.entity_definition_id = $3 OFFSET 0) g` + spikeMoveWhere

// SpikeMoveAllowedSQL asks only whether target state $4 is one of them, which
// is all a move needs. The list of transitions still needs SpikeMoveSQL.
const SpikeMoveAllowedSQL = `SELECT EXISTS (SELECT 1` + spikeMoveFrom + `
CROSS JOIN LATERAL (SELECT 1 FROM external_customer_group_right r
	WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id AND r.entity_definition_id = $3
	  AND $4 = ANY (r.move_states) OFFSET 0) g` + spikeMoveWhere + `)`

// What both reads of a move share: the person's groups, and N2.
const spikeMoveFrom = `
FROM external_session s
JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
JOIN external_access_settings x ON x.tenant_id = s.tenant_id
LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain
LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id
JOIN external_customer_group_member m ON m.tenant_id = i.tenant_id AND m.principal_id = i.principal_id AND m.customer_id = i.customer_id`

const spikeMoveWhere = `
WHERE s.tenant_id = $1 AND s.token_hash = $2 AND (x.doc->>'company_sharing')::boolean
	  AND ` + spikeN2

// SpikeMoveStates runs SpikeMoveSQL in tx, planned as st says.
func (st PGStore) SpikeMoveStates(ctx context.Context, tx pgx.Tx, tok portalcookie.Token, def uuid.UUID) (states []string, err error) {
	b, q := st.spikeQueue(SpikeMoveSQL, tok.TenantID, tok.TokenHash[:], def)
	q.QueryRow(func(row pgx.Row) error { return row.Scan(&states) })
	return states, tx.SendBatch(ctx, b).Close()
}

// SpikeMoveAllowed runs SpikeMoveAllowedSQL in tx, planned as st says.
func (st PGStore) SpikeMoveAllowed(ctx context.Context, tx pgx.Tx, tok portalcookie.Token, def uuid.UUID, state string) (ok bool, err error) {
	b, q := st.spikeQueue(SpikeMoveAllowedSQL, tok.TenantID, tok.TokenHash[:], def, state)
	q.QueryRow(func(row pgx.Row) error { return row.Scan(&ok) })
	return ok, tx.SendBatch(ctx, b).Close()
}

// spikeMergedCheckSQL is candidate D, always with A: the rights are added up
// by type in SQL, so the row holds one entry for each type.
var spikeMergedCheckSQL = strings.Replace(strings.Replace(checkSQL, "\tx.doc\n", "\tx.doc, i.customer_id, k.a\n", 1), "\nWHERE s.tenant_id", `
LEFT JOIN LATERAL (
	SELECT array_agg(t.def::text || '|' || t.can_reply || '|' || t.states) AS a
	FROM (
		SELECT g.def, bool_or(g.can_reply) AS can_reply, coalesce(string_agg(DISTINCT v.st, E'\x1f'), '') AS states
		FROM external_customer_group_member m
		CROSS JOIN LATERAL (SELECT r.entity_definition_id AS def, r.can_reply, r.move_states FROM external_customer_group_right r WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id OFFSET 0) g
		LEFT JOIN LATERAL (SELECT e COLLATE "C" AS st FROM unnest(g.move_states) e) v ON true
		WHERE m.tenant_id = i.tenant_id AND m.principal_id = i.principal_id AND m.customer_id = i.customer_id
	  AND `+spikeN2+`
		GROUP BY g.def
	) t
) k ON true
WHERE s.tenant_id`, 1)

// spikeFixShape is the other half of candidate A's guard: OFFSET 0 keeps the
// planner from joining the rights any other way than group by group, by both
// key columns. Without it, a plan made while the table was empty reads all
// rights of the tenant for each group.
func spikeFixShape(sql string) string {
	const agg = "array_agg(r.entity_definition_id::text || '|' || r.can_reply || '|' || "
	i := strings.Index(sql, agg)
	if i < 0 {
		return sql
	}
	end := i + strings.Index(sql[i:], ")\n")
	if a := i + strings.Index(sql[i:], ") AS a\n"); a > i && a < end || end < i {
		end = a
	}
	expr := sql[i+len("array_agg(") : end]
	sql = sql[:i] + "array_agg(g.a" + sql[end:]
	return strings.Replace(sql, "JOIN external_customer_group_right r ON r.tenant_id = m.tenant_id AND r.group_id = m.group_id",
		"CROSS JOIN LATERAL (SELECT "+expr+" AS a FROM external_customer_group_right r WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id OFFSET 0) g", 1)
}

// SpikeSQL is the check's statements as st runs them: the second is "" but
// for candidate B.
func (st PGStore) SpikeSQL() (check, rights string) {
	switch {
	case !st.SpikeRights:
		return checkSQL, ""
	case st.SpikeMerged:
		return spikeMergedCheckSQL, ""
	case st.SpikeSplit:
		check, rights = spikeSplitCheckSQL, spikeSplitRightsSQL
	default:
		check = spikeCheckSQL
	}
	if st.SpikeLateMoves {
		check, rights = strings.Replace(check, spikeStates, "''", 1), strings.Replace(rights, spikeStates, "''", 1)
	}
	if st.SpikePlanned && !st.SpikeUnguarded {
		check, rights = spikeFixShape(check), spikeFixShape(rights)
	}
	return check, rights
}

// SpikeStatement is the name SpikePrepare gives sql.
func SpikeStatement(sql string) string {
	return fmt.Sprintf("spike_%08x", crc32.ChecksumIEEE([]byte(sql)))
}

// SpikePrepare prepares every statement of candidate A on a new connection.
func SpikePrepare(ctx context.Context, c *pgx.Conn) error {
	for _, st := range []PGStore{{}, {SpikeRights: true, SpikeUnguarded: true}, {SpikeRights: true}, {SpikeRights: true, SpikeSplit: true}, {SpikeRights: true, SpikeLateMoves: true}, {SpikeRights: true, SpikeSplit: true, SpikeLateMoves: true}, {SpikeRights: true, SpikeMerged: true}} {
		st.SpikePlanned = true
		a, b := st.SpikeSQL()
		for _, sql := range []string{a, b, SpikeMoveSQL, SpikeMoveAllowedSQL} {
			if sql == "" {
				continue
			}
			if _, err := c.Prepare(ctx, SpikeStatement(sql), sql); err != nil {
				return err
			}
		}
	}
	return nil
}

// nava_app has plan_cache_mode = force_custom_plan (db/grants.yaml, TICK-339),
// which plans a prepared statement on every run too. Candidate A lifts it for
// the check's own statement, in the same round trip. The guard: a plan made
// while a table is nearly empty would read all of it, and is kept while the
// table grows (ADR-004-E3 met the same). Every table of the check has an index
// for its lookup, so the plan is made without sequential scans, and with the
// join order of spikeFixShape. Either half alone isn't enough.
const (
	spikeGenericSQL = `SET LOCAL plan_cache_mode = force_generic_plan`
	spikeCustomSQL  = `SET LOCAL plan_cache_mode = force_custom_plan`
	spikeNoSeqSQL   = `SET LOCAL enable_seqscan = off`
	spikeSeqSQL     = `SET LOCAL enable_seqscan = on`
)

// SpikeSettings are the statements candidate A sends before and after its own.
func (st PGStore) SpikeSettings() (before, after []string) {
	switch {
	case !st.SpikePlanned:
		return nil, nil
	case st.SpikeUnguarded:
		return []string{spikeGenericSQL}, []string{spikeCustomSQL}
	}
	return []string{spikeGenericSQL, spikeNoSeqSQL}, []string{spikeCustomSQL, spikeSeqSQL}
}

// spikeQueue queues sql on a new batch, as candidate A or as today.
func (st PGStore) spikeQueue(sql string, args ...any) (*pgx.Batch, *pgx.QueuedQuery) {
	b := &pgx.Batch{}
	if !st.SpikePlanned {
		return b, b.Queue(sql, args...)
	}
	before, after := st.SpikeSettings()
	for _, set := range before {
		b.Queue(set)
	}
	q := b.Queue(SpikeStatement(sql), args...)
	for _, set := range after {
		b.Queue(set)
	}
	return b, q
}

// spikeRights adds the groups' rows up by type.
func spikeRights(rows []string) (map[uuid.UUID]SpikeRight, error) {
	out := make(map[uuid.UUID]SpikeRight, len(rows))
	type move struct {
		typ   uuid.UUID
		state string
	}
	seen := make(map[move]struct{}, len(rows))
	for _, row := range rows {
		f := strings.SplitN(row, "|", 3)
		if len(f) != 3 {
			return nil, fmt.Errorf("company right %q", row)
		}
		id, err := uuid.Parse(f[0])
		if err != nil {
			return nil, fmt.Errorf("company right: %w", err)
		}
		r := out[id]
		r.Reply = r.Reply || f[1] == "true"
		if f[2] != "" {
			for _, st := range strings.Split(f[2], "\x1f") {
				if _, ok := seen[move{id, st}]; !ok {
					seen[move{id, st}] = struct{}{}
					r.Move = append(r.Move, st)
				}
			}
		}
		out[id] = r
	}
	return out, nil
}

// touchSQL repeats the age test, so of two requests at once one writes.
const touchSQL = `UPDATE external_session SET idle_at = now()
WHERE tenant_id = $1 AND token_hash = $2 AND idle_at <= now() - interval '5 minutes'`

const endSQL = `DELETE FROM external_session WHERE tenant_id = $1 AND token_hash = $2`

// ticketGone refuses a guest whose ticket no longer opens (ADR-017-E2 E2-4).
const ticketGone = "guest ticket not live"

// Check implements Store. A refused session is not marked used. That of a
// guest whose ticket no longer opens is deleted too.
func (st PGStore) Check(ctx context.Context, tok portalcookie.Token, host string) (Session, string, bool, error) {
	var (
		s     Session
		why   string
		found bool
	)
	err := tenancy.InTenantTx(ctx, st.Pool, tok.TenantID, func(tx pgx.Tx) error {
		var doc []byte
		var customer *uuid.UUID
		var rights []string
		var shares bool
		sql, rightsSQL := st.SpikeSQL()
		b, q := st.spikeQueue(sql, tok.TenantID, tok.TokenHash[:], host)
		q.QueryRow(func(row pgx.Row) error {
			dest := []any{&s.TenantID, &s.IdentityID, &s.PrincipalID, &s.Method, &s.EmailDomain, &s.State,
				&s.TenantState, &s.AddressLive, &s.CustomerDisabled, &s.ConnectionDisabled, &s.CompanyOnly, &s.PrincipalKind, &s.PrincipalEnabled,
				&s.Expired, &s.Idle, &s.Stale, &doc}
			switch {
			case st.SpikeRights && st.SpikeSplit:
				dest = append(dest, &customer, &shares)
			case st.SpikeRights:
				dest = append(dest, &customer, &rights)
			}
			err := row.Scan(dest...)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			found = err == nil
			return err
		})
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return fmt.Errorf("read session: %w", err)
		}
		if !found {
			return nil
		}
		var err error
		if s.Settings, err = externalaccess.ParseSettings(doc); err != nil {
			return err
		}
		if why = s.refusal(); why != "" {
			return nil
		}
		if shares && s.Settings.CompanySharing {
			b, q := st.spikeQueue(rightsSQL, s.TenantID, s.PrincipalID, *customer)
			q.QueryRow(func(row pgx.Row) error { return row.Scan(&rights) })
			if err := tx.SendBatch(ctx, b).Close(); err != nil {
				return fmt.Errorf("read company rights: %w", err)
			}
		}
		if customer != nil && len(rights) > 0 && s.Settings.CompanySharing {
			if s.Rights, err = spikeRights(rights); err != nil {
				return err
			}
			s.Company = *customer
		}
		if s.Method == externalaccess.MethodGuest && s.State == stateActive {
			t, live, err := guestticket.Find(ctx, tx, s.PrincipalID, s.Settings.ExposedTypes())
			if err != nil {
				return err
			}
			if !live {
				why = ticketGone
				if _, err := tx.Exec(ctx, endSQL, s.TenantID, tok.TokenHash[:]); err != nil {
					return fmt.Errorf("end session: %w", err)
				}
				return nil // commits the delete
			}
			s.GuestTicket = &identity.GuestTicket{EntityType: t.EntityType, ID: t.ID, Number: t.Number}
		}
		if !s.Stale {
			return nil
		}
		if _, err := tx.Exec(ctx, touchSQL, s.TenantID, tok.TokenHash[:]); err != nil {
			return fmt.Errorf("mark session used: %w", err)
		}
		return nil
	}, tenancy.BeginInFirstBatch())
	if err != nil {
		return Session{}, "", false, fmt.Errorf("portalsession: %w", err)
	}
	return s, why, found, nil
}
